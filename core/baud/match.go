// Package baud 实现 RS232 波特率匹配与本地记录。
package baud

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"devicetool/core/framing"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/rtcm"
	"devicetool/core/transport"
)

const (
	PassiveWindow = 1200 * time.Millisecond
	HelloWindow   = 150 * time.Millisecond
)

// ErrNoMatch 表示全部候选均失败。调用方可提示重新上电并启动 Boot 窗口探测。
var ErrNoMatch = errors.New("baud: no RS232 match; power cycle and try the 115200 Boot recovery window")

type Evidence string

const (
	PassiveRTCM  Evidence = "rtcm"
	PassiveFrame Evidence = "maintenance"
	ActiveHello  Evidence = "hello"
)

type Result struct {
	BaudRate int
	Evidence Evidence
}

// ProbePhase 表示 RS232 波特率自动匹配的当前阶段。
type ProbePhase string

const (
	PhaseQuick   ProbePhase = "quick"
	PhasePassive ProbePhase = "passive"
	PhaseActive  ProbePhase = "active"
)

// CandidateStatus 表示单个候选波特率的探测状态。
type CandidateStatus string

const (
	CandidatePending CandidateStatus = "pending"
	CandidateProbing CandidateStatus = "probing"
	CandidateNoData  CandidateStatus = "no_data"
	CandidateFailed  CandidateStatus = "failed"
	CandidateMatched CandidateStatus = "matched"
)

// ProbeEvent 描述一次候选波特率探测的状态变更。
type ProbeEvent struct {
	Phase       ProbePhase
	Candidates  []int
	CurrentBaud int
	Status      CandidateStatus
	Evidence    Evidence
	Reason      string
}

type Options struct {
	// 两者均未启用时，仅主动探测 FWUP。
	EnableFWUP bool
	EnableDBG1 bool

	// LastBaud 为最近验证的 App 波特率，0 表示没有记录。
	LastBaud       int
	PassiveTimeout time.Duration
	HelloTimeout   time.Duration
	// OnAttemptError 可记录某档的切换或通信错误，正常监听超时不回调。
	OnAttemptError func(rate int, err error)
	// OnProbe 为可选逐候选探测进度回调，不改变匹配算法与超时。
	OnProbe func(ProbeEvent)
}

// Candidates 按设计 §4.3 返回去重后的探测顺序。
func Candidates(last int) []int {
	rates := []int{115200, 230400, 57600, 38400, 19200, 9600}
	if last >= 9600 && last <= 230400 {
		if i := slices.Index(rates, last); i >= 0 {
			rates = slices.Delete(rates, i, i+1)
		}
		rates = append([]int{last}, rates...)
	}
	return rates
}

// Match 独占传输的读写权，应在启动会话之前调用。成功时传输保持在匹配速率。
func Match(ctx context.Context, tr transport.Transport, opts Options) (Result, error) {
	bc, ok := tr.(transport.BaudController)
	if !ok {
		return Result{}, errors.New("baud: transport cannot change baud rate")
	}
	if opts.PassiveTimeout <= 0 {
		opts.PassiveTimeout = PassiveWindow
	}
	if opts.HelloTimeout <= 0 {
		opts.HelloTimeout = HelloWindow
	}
	if !opts.EnableFWUP && !opts.EnableDBG1 {
		opts.EnableFWUP = true
	}
	var failures []error
	rates := Candidates(opts.LastBaud)
	currentRate := tr.Info().BaudRate
	for _, phase := range [...]ProbePhase{PhaseQuick, PhasePassive, PhaseActive} {
		phaseRates := rates
		if phase == PhaseQuick {
			// 只快速试首档，完整主动轮仍重试该档，覆盖设备晚于首轮就绪的情况。
			phaseRates = rates[:1]
		}
		active := phase != PhasePassive
		timeout := opts.PassiveTimeout
		if active {
			timeout = opts.HelloTimeout
		}
		for _, rate := range phaseRates {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			if opts.OnProbe != nil {
				opts.OnProbe(ProbeEvent{
					Phase:       phase,
					Candidates:  append([]int(nil), rates...),
					CurrentBaud: rate,
					Status:      CandidateProbing,
				})
			}
			var evidence Evidence
			var err error
			if currentRate != rate {
				if err = bc.SetBaudRate(rate); err != nil {
					currentRate = 0
					err = fmt.Errorf("switch: %w", err)
				} else {
					currentRate = rate
				}
			}
			switchFailed := err != nil
			if !switchFailed {
				protocol := framing.Kind(0)
				if active {
					protocol = framing.KindFWUP
					if !opts.EnableFWUP {
						protocol = framing.KindDBG1
					}
				}
				evidence, err = probe(ctx, tr, protocol, timeout)
				if active && opts.EnableFWUP && opts.EnableDBG1 && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
					evidence, err = probe(ctx, tr, framing.KindDBG1, timeout)
				}
			}
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			if errors.Is(err, transport.ErrClosed) || errors.Is(err, context.Canceled) {
				return Result{}, err
			}
			if err != nil && (switchFailed || !errors.Is(err, context.DeadlineExceeded)) {
				if opts.OnAttemptError != nil {
					opts.OnAttemptError(rate, err)
				}
				failures = append(failures, fmt.Errorf("baud %d: %w", rate, err))
			}
			if evidence != "" {
				if opts.OnProbe != nil {
					opts.OnProbe(ProbeEvent{
						Phase:       phase,
						Candidates:  append([]int(nil), rates...),
						CurrentBaud: rate,
						Status:      CandidateMatched,
						Evidence:    evidence,
					})
				}
				return Result{BaudRate: rate, Evidence: evidence}, nil
			}
			if opts.OnProbe != nil {
				status := CandidateNoData
				reason := "no_valid_frame"
				if active {
					status = CandidateFailed
					reason = "no_reply"
				}
				if err != nil && !errors.Is(err, context.DeadlineExceeded) {
					reason = err.Error()
				}
				opts.OnProbe(ProbeEvent{
					Phase:       phase,
					Candidates:  append([]int(nil), rates...),
					CurrentBaud: rate,
					Status:      status,
					Reason:      reason,
				})
			}
		}
	}
	if len(failures) == 0 {
		return Result{}, ErrNoMatch
	}
	return Result{}, errors.Join(append([]error{ErrNoMatch}, failures...)...)
}

func probe(ctx context.Context, tr transport.Transport, protocol framing.Kind, timeout time.Duration) (Evidence, error) {
	active := protocol != 0
	var rtc rtcm.Parser
	var validRTCM bool
	parser := framing.NewParser(framing.Options{OnBypass: func(data []byte) {
		if !active && len(rtc.Feed(data)) != 0 {
			validRTCM = true
		}
	}})
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if active {
		var req []byte
		var err error
		if protocol == framing.KindDBG1 {
			req, err = dbg1.NewRequest(dbg1.CmdHello, 0, nil).Encode()
		} else {
			req, err = fwup.NewRequest(fwup.CmdHello, 0, nil).Encode()
		}
		if err != nil {
			return "", err
		}
		if err := tr.Send(ctx, req); err != nil {
			return "", err
		}
	}

	var buf [1024]byte
	for {
		n, err := tr.Recv(ctx, buf[:])
		frames := parser.Feed(buf[:n])
		if errors.Is(err, context.DeadlineExceeded) {
			frames = append(frames, parser.Flush()...)
			if !active && len(rtc.Flush()) != 0 {
				validRTCM = true
			}
		}
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		if active {
			for _, f := range frames {
				if f.Kind == protocol && isHelloResponse(f) {
					return ActiveHello, nil
				}
			}
		} else {
			if validRTCM {
				return PassiveRTCM, nil
			}
			if len(frames) != 0 {
				return PassiveFrame, nil
			}
		}
		if err != nil {
			return "", err
		}
	}
}

func isHelloResponse(ff framing.Frame) bool {
	if ff.Kind == framing.KindDBG1 {
		if ff.Command != uint8(dbg1.CmdHello) || ff.Sequence != 0 {
			return false
		}
		frame, err := dbg1.FromFraming(ff)
		return err == nil && (frame.Flags == dbg1.FlagResponse || frame.Flags == dbg1.FlagErrorResponse)
	}
	if ff.Kind != framing.KindFWUP || ff.Command != uint8(fwup.CmdHello) || ff.Sequence != 0 {
		return false
	}
	frame, err := fwup.FromFraming(ff)
	if err != nil {
		return false
	}
	status, body, err := fwup.DecodeResponse(frame)
	if err != nil {
		return false
	}
	if status != fwup.StatusOK {
		// 上一任主机占用会话时，当前波特率仍然已经匹配。
		return true
	}
	_, err = fwup.DecodeHelloResponse(body)
	return err == nil
}
