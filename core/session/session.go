// Package session 为每个设备提供单 goroutine 串行化会话管理。
//
// 负责请求串行调度、FWUP/DBG1 序号管理、流式分帧与旁路/事件分发、
// 超时计算（串口超时 = 帧字节 × 10 / 波特率 + 处理时间）以及有限重试。
package session

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
)

const (
	// DefaultAttempts 为可重试传输/CRC 错误的默认总尝试次数（与 SLAM lib.rs 一致）。
	DefaultAttempts = 3
	// DefaultNonSerialTimeout 为 USB/Fake 等非串口传输的默认单次请求超时。
	DefaultNonSerialTimeout = 2 * time.Second
	// DefaultProcessingTime 为普通串口命令默认设备处理时间。
	DefaultProcessingTime = 200 * time.Millisecond
	// DefaultBeginProcessingTime 为 BEGIN（触发 Secondary 全区擦除）的串口处理时间裕量。
	DefaultBeginProcessingTime = 4 * time.Second
	// DefaultEndProcessingTime 为 END（回读整镜计算 CRC）的串口处理时间裕量。
	DefaultEndProcessingTime = 3 * time.Second
	// DefaultSlotInfoTimeout 为 SLOT_INFO（需要校验 Secondary 签名）的单独处理时间（design §3.3）。
	DefaultSlotInfoTimeout = 3 * time.Second
	// DefaultCatchWindowInterval 为 Boot 300ms 上电监听窗口的 HELLO 探测间隔。
	DefaultCatchWindowInterval = 25 * time.Millisecond
	// BootUARTBaudRate 为 Boot 串口固定波特率。
	BootUARTBaudRate = 115200
	// DefaultForeignSessionWait 为等待上一任异常断开宿主超时释放（V1 默认 5000 ms）的上限。
	DefaultForeignSessionWait = 6 * time.Second
)

var (
	// ErrClosed 表示会话已关闭。
	ErrClosed = errors.New("session: closed")
	// ErrCapability 表示设备缺少执行操作所需的能力位。
	ErrCapability = errors.New("session: device lacks required capability")
	// ErrNotProvisioned 表示设备尚未烧录产品配置。
	ErrNotProvisioned = errors.New("session: product config is not provisioned")
	// ErrCompatMismatch 表示固件镜像兼容性信息与设备不匹配。
	ErrCompatMismatch = errors.New("session: image compatibility mismatch")
)

// SerialTimeout 按“帧字节 × 10 / 波特率 + 处理时间”计算串口传输超时。
func SerialTimeout(frameBytes int, baudRate int, processing time.Duration) time.Duration {
	if frameBytes < 0 {
		frameBytes = 0
	}
	if baudRate <= 0 {
		return processing
	}
	// 使用纳秒避免整除截断。
	wireNs := (int64(frameBytes) * 10 * int64(time.Second)) / int64(baudRate)
	return time.Duration(wireNs) + processing
}

// ComputeTimeout 根据传输是否为串口计算单次请求超时。
func ComputeTimeout(txBytes int, expectedRxBytes int, baudRate int, processing time.Duration, nonSerialDefault time.Duration) time.Duration {
	if baudRate > 0 {
		return SerialTimeout(txBytes+expectedRxBytes, baudRate, processing)
	}
	if nonSerialDefault <= 0 {
		nonSerialDefault = DefaultNonSerialTimeout
	}
	if processing > nonSerialDefault {
		return processing
	}
	return nonSerialDefault
}

// Options 配置设备会话行为与旁路/事件回调。
type Options struct {
	Attempts           int
	NonSerialTimeout   time.Duration
	ProcessingTime     time.Duration
	ForeignSessionWait time.Duration
	OnBypass           func([]byte)
	OnDBG1Event        func(dbg1.Event)
	OnFramingError     func(error)
}

// Stats 记录会话运行期间的分帧与重试统计。
type Stats struct {
	FramingErrors uint64
	BypassBytes   uint64
	Retries       uint64
}

// InstallStage 描述固件安装流程阶段。
type InstallStage string

const (
	StageDeviceInfo   InstallStage = "device_info"
	StageErasing      InstallStage = "begin"
	StageTransferring InstallStage = "transferring"
	StageVerifying    InstallStage = "verifying"
	StageCommitting   InstallStage = "committing"
)

// InstallProgress 上报安装进度。
type InstallProgress struct {
	Stage      InstallStage
	SentBytes  int
	TotalBytes int
	DeviceInfo *fwup.DeviceInfoResponse
}

// InstallOptions 配置 Install 流程的可选项。
type InstallOptions struct {
	// SkipProvisionCheck 允许跳过已配置产品信息检查（仅用于无配置测试设备）。
	SkipProvisionCheck bool
	OnProgress         func(InstallProgress)
}

type requestOp struct {
	ctx        context.Context
	kind       framing.Kind
	cmd        uint8
	payload    []byte
	processing time.Duration
	expectedRx int
	catchWin   bool
	respCh     chan requestResult
}

type requestResult struct {
	body []byte
	err  error
}

// Session 管理单个设备的通信，内部维护唯一工作 goroutine 串行化全部请求。
type Session struct {
	tr   transport.Transport
	opts Options

	parser    *framing.Parser
	fwupSeq   uint32
	dbg1Seq   uint32
	hello     *fwup.HelloResponse
	committed bool

	reqCh     chan requestOp
	closeOnce sync.Once
	closeCh   chan struct{}
	doneCh    chan struct{}

	framingErrors atomic.Uint64
	bypassBytes   atomic.Uint64
	retries       atomic.Uint64
}

// New 创建设备会话并启动该设备专属的处理 goroutine。
func New(tr transport.Transport, opts Options) *Session {
	if opts.Attempts <= 0 {
		opts.Attempts = DefaultAttempts
	}
	if opts.NonSerialTimeout <= 0 {
		opts.NonSerialTimeout = DefaultNonSerialTimeout
	}
	if opts.ProcessingTime <= 0 {
		opts.ProcessingTime = DefaultProcessingTime
	}
	if opts.ForeignSessionWait <= 0 {
		opts.ForeignSessionWait = DefaultForeignSessionWait
	}

	s := &Session{
		tr:      tr,
		opts:    opts,
		reqCh:   make(chan requestOp),
		closeCh: make(chan struct{}),
		doneCh:  make(chan struct{}),
	}

	s.parser = framing.NewParser(framing.Options{
		EnableFWUP: true,
		EnableDBG1: true,
		OnBypass: func(b []byte) {
			s.bypassBytes.Add(uint64(len(b)))
			if s.opts.OnBypass != nil {
				cp := append([]byte(nil), b...)
				s.opts.OnBypass(cp)
			}
		},
		OnError: func(err error) {
			s.framingErrors.Add(1)
			if s.opts.OnFramingError != nil {
				s.opts.OnFramingError(err)
			}
		},
	})

	go s.run()
	return s
}

// Stats 返回当前分帧错误、旁路字节与重试计数。
func (s *Session) Stats() Stats {
	return Stats{
		FramingErrors: s.framingErrors.Load(),
		BypassBytes:   s.bypassBytes.Load(),
		Retries:       s.retries.Load(),
	}
}

// TransportInfo 返回底层传输设备信息。
func (s *Session) TransportInfo() transport.Info {
	return s.tr.Info()
}

// Close 停止会话 goroutine 并关闭底层传输。
func (s *Session) Close() error {
	var err error
	s.closeOnce.Do(func() {
		close(s.closeCh)
		<-s.doneCh
		err = s.tr.Close()
	})
	return err
}

// CloseGracefully 在关闭前尽力发送 ABORT 结束未提交的 FWUP 会话，避免设备端等待 5 秒不活动超时。
func (s *Session) CloseGracefully(ctx context.Context) error {
	_ = s.Abort(ctx)
	return s.Close()
}

func (s *Session) run() {
	defer close(s.doneCh)
	for {
		select {
		case <-s.closeCh:
			return
		case op := <-s.reqCh:
			var body []byte
			var err error
			switch op.kind {
			case framing.KindFWUP:
				body, err = s.execFWUP(op)
			case framing.KindDBG1:
				body, err = s.execDBG1(op)
			default:
				err = fmt.Errorf("session: unsupported protocol kind %v", op.kind)
			}
			op.respCh <- requestResult{body: body, err: err}
		}
	}
}

func (s *Session) submit(ctx context.Context, kind framing.Kind, cmd uint8, payload []byte, processing time.Duration, expectedRx int) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	op := requestOp{
		ctx:        ctx,
		kind:       kind,
		cmd:        cmd,
		payload:    payload,
		processing: processing,
		expectedRx: expectedRx,
		respCh:     make(chan requestResult, 1),
	}
	select {
	case <-s.closeCh:
		return nil, ErrClosed
	case <-s.doneCh:
		return nil, ErrClosed
	case s.reqCh <- op:
	}

	select {
	case <-s.doneCh:
		return nil, ErrClosed
	case res := <-op.respCh:
		return res.body, res.err
	}
}

func (s *Session) execFWUP(op requestOp) ([]byte, error) {
	if op.catchWin {
		return s.execCatchBootWindow(op.ctx, op.processing)
	}
	cmd := fwup.Command(op.cmd)
	if cmd == fwup.CmdHello {
		return s.execFWUPHello(op)
	}
	return s.execFWUPAttempted(op.ctx, cmd, op.payload, op.processing, op.expectedRx)
}

func (s *Session) execCatchBootWindow(ctx context.Context, probeInterval time.Duration) ([]byte, error) {
	if s.hello != nil && s.hello.IsBootRecovery() {
		return fwup.EncodeHelloResponse(*s.hello), nil
	}
	if probeInterval <= 0 {
		probeInterval = DefaultCatchWindowInterval
	}
	if bc, ok := s.tr.(transport.BaudController); ok && s.tr.Info().BaudRate != BootUARTBaudRate {
		if err := bc.SetBaudRate(BootUARTBaudRate); err != nil {
			return nil, err
		}
	}

	reqBytes, err := fwup.NewRequest(fwup.CmdHello, 0, nil).Encode()
	if err != nil {
		return nil, err
	}

	readBuf := make([]byte, 1024)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.fwupSeq = 0
		if err := s.tr.Send(ctx, reqBytes); err != nil {
			return nil, err
		}

		sliceCtx, cancel := context.WithTimeout(ctx, probeInterval)
		for {
			n, err := s.tr.Recv(sliceCtx, readBuf)
			if err != nil {
				cancel()
				if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
					break
				}
				if frames := s.parser.Flush(); len(frames) > 0 {
					if body, ok := s.matchBootWindowHello(frames); ok {
						return body, nil
					}
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, err
			}
			if n == 0 {
				continue
			}
			if body, ok := s.matchBootWindowHello(s.parser.Feed(readBuf[:n])); ok {
				cancel()
				return body, nil
			}
		}
	}
}

func (s *Session) matchBootWindowHello(frames []framing.Frame) ([]byte, bool) {
	for _, ff := range frames {
		if ff.Kind == framing.KindDBG1 {
			if df, err := dbg1.FromFraming(ff); err == nil && df.Flags == dbg1.FlagEvent {
				if ev, err := dbg1.DecodeEvent(df); err == nil && s.opts.OnDBG1Event != nil {
					s.opts.OnDBG1Event(ev)
				}
			}
			continue
		}
		if ff.Kind != framing.KindFWUP {
			continue
		}
		frame, err := fwup.FromFraming(ff)
		if err != nil || frame.Flags == fwup.FlagRequest {
			continue
		}
		if frame.Command != fwup.CmdHello || frame.Sequence != 0 {
			continue
		}
		status, body, decErr := fwup.DecodeResponse(frame)
		if decErr != nil || status != fwup.StatusOK {
			continue
		}
		info, decErr := fwup.DecodeHelloResponse(body)
		if decErr != nil || !info.IsBootRecovery() {
			continue
		}
		s.hello = &info
		s.fwupSeq = 1
		s.committed = false
		return body, true
	}
	return nil, false
}

func (s *Session) execFWUPHello(op requestOp) ([]byte, error) {
	if s.hello != nil {
		return fwup.EncodeHelloResponse(*s.hello), nil
	}
	// 若上一任主机异常退出未发 ABORT，设备会对 HELLO 返回 BAD_SEQUENCE 直至会话超时释放。
	deadline := time.Now().Add(s.opts.ForeignSessionWait)
	for {
		s.fwupSeq = 0
		body, err := s.execFWUPAttempted(op.ctx, fwup.CmdHello, op.payload, op.processing, op.expectedRx)
		if err == nil {
			info, decErr := fwup.DecodeHelloResponse(body)
			if decErr != nil {
				return nil, decErr
			}
			s.hello = &info
			s.committed = false
			return body, nil
		}
		var devErr *fwup.DeviceError
		if errors.As(err, &devErr) && devErr.Status == fwup.StatusBadSequence && time.Now().Before(deadline) {
			wait := 500 * time.Millisecond
			if rem := time.Until(deadline); rem < wait {
				wait = rem
			}
			timer := time.NewTimer(wait)
			select {
			case <-s.closeCh:
				timer.Stop()
				return nil, ErrClosed
			case <-op.ctx.Done():
				timer.Stop()
				return nil, op.ctx.Err()
			case <-timer.C:
				continue
			}
		}
		return nil, err
	}
}

func (s *Session) execFWUPAttempted(ctx context.Context, cmd fwup.Command, payload []byte, processing time.Duration, expectedRx int) ([]byte, error) {
	seq := s.fwupSeq
	reqBytes, err := fwup.NewRequest(cmd, seq, payload).Encode()
	if err != nil {
		return nil, err
	}

	if processing <= 0 {
		processing = s.opts.ProcessingTime
	}
	if expectedRx <= 0 {
		expectedRx = fwup.MaxFrameSize
	}

	baud := s.tr.Info().BaudRate
	attemptTimeout := ComputeTimeout(len(reqBytes), expectedRx, baud, processing, s.opts.NonSerialTimeout)

	var lastErr error
	for attempt := 0; attempt < s.opts.Attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if attempt > 0 {
			s.retries.Add(1)
		}

		attemptCtx, cancel := context.WithTimeout(ctx, attemptTimeout)
		body, err := s.sendAndAwaitFWUP(attemptCtx, reqBytes, cmd, seq)
		cancel()
		if err == nil {
			return body, nil
		}

		if errors.Is(err, context.Canceled) || errors.Is(err, transport.ErrClosed) {
			return nil, err
		}
		var devErr *fwup.DeviceError
		if errors.As(err, &devErr) {
			return nil, err
		}
		// 仅在超时时重发同一帧字节。
		if !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = context.DeadlineExceeded
	}
	return nil, lastErr
}

func (s *Session) sendAndAwaitFWUP(ctx context.Context, reqBytes []byte, cmd fwup.Command, seq uint32) ([]byte, error) {
	if err := s.tr.Send(ctx, reqBytes); err != nil {
		return nil, err
	}

	readBuf := make([]byte, 1024)
	for {
		n, err := s.tr.Recv(ctx, readBuf)
		if err != nil {
			// 超时前如流式缓冲里残留了未收全前缀后的完整帧，尝试 Flush 挽救。
			if frames := s.parser.Flush(); len(frames) > 0 {
				if body, matched, matchErr := s.consumeParsedFWUP(frames, cmd, seq); matched {
					if matchErr != nil {
						return nil, matchErr
					}
					return body, nil
				}
			}
			return nil, err
		}
		if n == 0 {
			continue
		}
		frames := s.parser.Feed(readBuf[:n])
		if body, matched, matchErr := s.consumeParsedFWUP(frames, cmd, seq); matched {
			if matchErr != nil {
				return nil, matchErr
			}
			return body, nil
		}
	}
}

func (s *Session) consumeParsedFWUP(frames []framing.Frame, cmd fwup.Command, seq uint32) ([]byte, bool, error) {
	for _, ff := range frames {
		if ff.Kind == framing.KindDBG1 {
			if df, err := dbg1.FromFraming(ff); err == nil && df.Flags == dbg1.FlagEvent {
				if ev, err := dbg1.DecodeEvent(df); err == nil && s.opts.OnDBG1Event != nil {
					s.opts.OnDBG1Event(ev)
				}
			}
			continue
		}
		if ff.Kind != framing.KindFWUP {
			continue
		}
		frame, err := fwup.FromFraming(ff)
		if err != nil {
			continue
		}
		if frame.Flags == fwup.FlagRequest {
			continue
		}
		if frame.Command == cmd && frame.Sequence == seq {
			status, body, decErr := fwup.DecodeResponse(frame)
			if decErr != nil {
				return nil, true, decErr
			}
			if status.AdvancesSequence() {
				s.fwupSeq++
			}
			if cmd == fwup.CmdAbort && status == fwup.StatusOK {
				s.hello = nil
				s.fwupSeq = 0
				s.committed = false
			}
			if (cmd == fwup.CmdCommit || cmd == fwup.CmdReboot || cmd == fwup.CmdFactoryErase) && status == fwup.StatusOK {
				s.committed = true
				s.hello = nil
				s.fwupSeq = 0
			}
			if status != fwup.StatusOK {
				return nil, true, &fwup.DeviceError{Command: cmd, Status: status}
			}
			return body, true, nil
		}
		// 丢弃旧序号延迟到达的陈旧应答，继续等待当前序号。
	}
	return nil, false, nil
}

// execDBG1 在同一设备 goroutine 中串行执行 Debug Link V1 请求，并分流异步事件与旁路字节。
func (s *Session) execDBG1(op requestOp) ([]byte, error) {
	cmd := dbg1.Command(op.cmd)
	s.dbg1Seq++
	seq := s.dbg1Seq
	reqBytes, err := dbg1.NewRequest(cmd, seq, op.payload).Encode()
	if err != nil {
		return nil, err
	}

	processing := op.processing
	if processing <= 0 {
		processing = s.opts.ProcessingTime
	}
	expectedRx := op.expectedRx
	if expectedRx <= 0 {
		expectedRx = dbg1.MaxFrameSize
	}
	attemptTimeout := ComputeTimeout(len(reqBytes), expectedRx, s.tr.Info().BaudRate, processing, s.opts.NonSerialTimeout)

	attempts := 1
	if cmd.Idempotent() {
		attempts = s.opts.Attempts
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			s.retries.Add(1)
		}
		attemptCtx, cancel := context.WithTimeout(op.ctx, attemptTimeout)
		body, err := s.sendAndAwaitDBG1(attemptCtx, reqBytes, cmd, seq)
		cancel()
		if err == nil {
			return body, nil
		}
		var devErr *dbg1.DeviceError
		if errors.As(err, &devErr) || errors.Is(err, context.Canceled) || errors.Is(err, transport.ErrClosed) {
			return nil, err
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

func (s *Session) sendAndAwaitDBG1(ctx context.Context, reqBytes []byte, cmd dbg1.Command, seq uint32) ([]byte, error) {
	if err := s.tr.Send(ctx, reqBytes); err != nil {
		return nil, err
	}
	readBuf := make([]byte, 1024)
	for {
		n, err := s.tr.Recv(ctx, readBuf)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		for _, ff := range s.parser.Feed(readBuf[:n]) {
			if ff.Kind != framing.KindDBG1 {
				continue
			}
			df, err := dbg1.FromFraming(ff)
			if err != nil {
				continue
			}
			if df.Flags == dbg1.FlagEvent {
				if ev, err := dbg1.DecodeEvent(df); err == nil && s.opts.OnDBG1Event != nil {
					s.opts.OnDBG1Event(ev)
				}
				continue
			}
			if df.Sequence < seq {
				continue
			}
			if df.Sequence != seq || df.Command != cmd {
				return nil, fmt.Errorf("session: dbg1 response mismatch cmd=%s seq=%d", df.Command, df.Sequence)
			}
			status, body, err := dbg1.DecodeResponse(df)
			if err != nil {
				return nil, err
			}
			if status != dbg1.StatusOK {
				return nil, &dbg1.DeviceError{Command: cmd, Status: status}
			}
			return body, nil
		}
	}
}
