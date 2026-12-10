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

	"devicetool/core/framing"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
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
	// COMMIT 写入 MCUboot 升级标记后才应答，可能超过普通命令的处理时间。
	commitProcessingTime = 2 * time.Second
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
	// ErrCommitOutcomeUnknown 表示发出 COMMIT 后没有收到可确认结果的应答。
	ErrCommitOutcomeUnknown = errors.New("session: COMMIT outcome unknown")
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
// 回调在会话 goroutine 内执行，应迅速返回且不能同步调用该会话。
type Options struct {
	TagTable                *dbg1.TagTable
	Attempts                int
	NonSerialTimeout        time.Duration
	ProcessingTime          time.Duration
	ForeignSessionWait      time.Duration
	OnBypass                func([]byte)
	OnDBG1Event             func(dbg1.Event)
	OnDBG1Response          func(dbg1.Command, []byte) // 按线序交付成功响应，与事件使用同一会话线程。
	OnFramingError          func(error)
	PassiveReceive          bool                          // 空闲时持续分发事件和旁路数据，默认关闭
	OnReceiveError          func(error)                   // 空闲读取出错并停用被动模式时通知
	OnIdle                  func()                        // 空闲读超时且分帧残余已交给旁路
	OnPassiveReceiveChanged func(enabled bool, err error) // err 非空表示空闲读失败导致停用
}

// Stats 记录会话运行期间的分帧、维护帧与重试统计。
type Stats struct {
	FramingErrors     uint64
	BypassBytes       uint64
	MaintenanceFrames uint64
	Retries           uint64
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
	passive    *bool
	install    *installRequest
	respCh     chan requestResult
}

type requestResult struct {
	body   []byte
	device fwup.DeviceInfoResponse
	err    error
}

// Session 管理单个设备的通信，内部维护唯一工作 goroutine 串行化全部请求。
type Session struct {
	tr   transport.Transport
	opts Options
	tags atomic.Pointer[dbg1.TagTable]

	parser        *framing.Parser
	fwupSeq       uint32
	dbg1Seq       uint32
	hello         *fwup.HelloResponse
	fwupNeedsSync bool

	reqCh     chan requestOp
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
	closeErr  error
	closeCtx  context.Context // 关闭方在取消 s.ctx 前设置，工作 goroutine 在取消后读取
	doneCh    chan struct{}

	idleMu     sync.Mutex
	idleCancel context.CancelFunc

	framingErrors     atomic.Uint64
	bypassBytes       atomic.Uint64
	maintenanceFrames atomic.Uint64
	retries           atomic.Uint64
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

	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		tr:     tr,
		opts:   opts,
		reqCh:  make(chan requestOp, 1),
		ctx:    ctx,
		cancel: cancel,
		doneCh: make(chan struct{}),
	}

	s.SetTagTable(opts.TagTable)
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

// Stats 返回当前分帧错误、旁路字节、维护帧与重试计数。
func (s *Session) Stats() Stats {
	return Stats{
		FramingErrors:     s.framingErrors.Load(),
		BypassBytes:       s.bypassBytes.Load(),
		MaintenanceFrames: s.maintenanceFrames.Load(),
		Retries:           s.retries.Load(),
	}
}

// TransportInfo 返回底层传输设备信息。
func (s *Session) TransportInfo() transport.Info {
	return s.tr.Info()
}

// Close 停止会话 goroutine 并关闭底层传输。
func (s *Session) Close() error {
	return s.close(nil)
}

func (s *Session) close(ctx context.Context) error {
	s.closeOnce.Do(func() {
		s.closeCtx = ctx
		s.cancel()
		<-s.doneCh
		s.closeErr = s.tr.Close()
	})
	return s.closeErr
}

// CloseGracefully 取消在途请求，由工作 goroutine 在 ctx 到期前尽力清理 FWUP 会话。
func (s *Session) CloseGracefully(ctx context.Context) error {
	return s.close(ctx)
}

// SetPassiveReceive 等待唯一读者切换空闲接收模式。请求在途期间照常分流。
func (s *Session) SetPassiveReceive(ctx context.Context, enabled bool) error {
	_, err := s.enqueue(requestOp{ctx: ctx, passive: &enabled})
	return err
}

func (s *Session) run() {
	defer close(s.doneCh)
	passive := s.opts.PassiveReceive
	if passive && s.opts.OnPassiveReceiveChanged != nil {
		s.opts.OnPassiveReceiveChanged(true, nil)
	}
	readBuf := make([]byte, 1024)
	for s.ctx.Err() == nil {
		if passive {
			select {
			case op := <-s.reqCh:
				s.execute(op, &passive)
			default:
				passive = s.receiveIdle(readBuf)
			}
		} else {
			select {
			case <-s.ctx.Done():
				continue
			case op := <-s.reqCh:
				s.execute(op, &passive)
			}
		}
	}
	<-s.ctx.Done()
	if s.closeCtx != nil {
		_ = s.execAbort(s.closeCtx)
	}
}

func (s *Session) receiveIdle(buf []byte) bool {
	s.idleMu.Lock()
	// 入队方先放入请求，再在同一把锁下取消已开始的空闲读。
	if len(s.reqCh) != 0 {
		s.idleMu.Unlock()
		return true
	}
	// 线路空闲后释放伪魔数留在分帧器中的尾部。正常帧可跨多次读取。
	ctx, cancel := context.WithTimeout(s.ctx, 650*time.Millisecond)
	s.idleCancel = cancel
	s.idleMu.Unlock()

	n, err := s.tr.Recv(ctx, buf)
	s.idleMu.Lock()
	s.idleCancel = nil
	s.idleMu.Unlock()
	interrupted := errors.Is(ctx.Err(), context.Canceled)
	cancel()

	if n > 0 {
		s.dispatchEvents(s.parser.Feed(buf[:n]))
	}
	if err == nil || (interrupted && errors.Is(err, context.Canceled)) {
		return true
	}
	s.dispatchEvents(s.parser.Flush())
	if errors.Is(err, context.DeadlineExceeded) {
		if s.opts.OnIdle != nil {
			s.opts.OnIdle()
		}
		return true
	}
	if s.opts.OnReceiveError != nil {
		s.opts.OnReceiveError(err)
	}
	if s.opts.OnPassiveReceiveChanged != nil {
		s.opts.OnPassiveReceiveChanged(false, err)
	}
	return false
}

func (s *Session) execute(op requestOp, passive *bool) {
	if s.ctx.Err() != nil {
		op.respCh <- requestResult{err: ErrClosed}
		return
	}
	ctx, cancel := context.WithCancel(op.ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	defer cancel()
	if ctx.Err() != nil {
		op.respCh <- requestResult{err: ctx.Err()}
		return
	}
	op.ctx = ctx
	var result requestResult
	switch {
	case op.passive != nil:
		if *passive != *op.passive {
			*passive = *op.passive
			if s.opts.OnPassiveReceiveChanged != nil {
				s.opts.OnPassiveReceiveChanged(*passive, nil)
			}
		}
	case op.install != nil:
		result.device, result.err = s.execInstall(ctx, *op.install)
	case op.kind == framing.KindFWUP:
		result.body, result.err = s.execFWUP(op)
	case op.kind == framing.KindDBG1:
		result.body, result.err = s.execDBG1(op)
	default:
		result.err = fmt.Errorf("session: unsupported protocol kind %v", op.kind)
	}
	op.respCh <- result
}

func (s *Session) submit(ctx context.Context, kind framing.Kind, cmd uint8, payload []byte, processing time.Duration, expectedRx int) ([]byte, error) {
	return s.enqueue(requestOp{
		ctx: ctx, kind: kind, cmd: cmd, payload: payload,
		processing: processing, expectedRx: expectedRx,
	})
}

func (s *Session) enqueue(op requestOp) ([]byte, error) {
	res := s.enqueueResult(op)
	return res.body, res.err
}

func (s *Session) enqueueResult(op requestOp) requestResult {
	if op.ctx == nil {
		op.ctx = context.Background()
	}
	if err := op.ctx.Err(); err != nil {
		return requestResult{err: err}
	}
	op.respCh = make(chan requestResult, 1)
	op.payload = append([]byte(nil), op.payload...)
	select {
	case <-s.ctx.Done():
		return requestResult{err: ErrClosed}
	case <-op.ctx.Done():
		return requestResult{err: op.ctx.Err()}
	case s.reqCh <- op:
	}

	s.idleMu.Lock()
	if s.idleCancel != nil {
		s.idleCancel()
	}
	s.idleMu.Unlock()

	waitCtx := op.ctx.Done()
	if op.install != nil {
		// 让安装完成清理后再返回，期间调用方仍持有镜像字节。
		waitCtx = nil
	}
	select {
	case <-s.doneCh:
		select {
		case res := <-op.respCh:
			return res
		default:
			return requestResult{err: ErrClosed}
		}
	case <-waitCtx:
		return requestResult{err: op.ctx.Err()}
	case res := <-op.respCh:
		return res
	}
}

// SetTagTable 切换后续遥测事件的字段定义，可在产品识别后更新。
func (s *Session) SetTagTable(tags *dbg1.TagTable) {
	if tags == nil {
		tags = dbg1.CommonTags()
	}
	s.tags.Store(tags)
}

// dispatchEvents 在寻找请求应答之前遍历整批帧，确保同批应答之后的事件也能交付。
func (s *Session) dispatchEvents(frames []framing.Frame) []framing.Frame {
	if len(frames) > 0 {
		s.maintenanceFrames.Add(uint64(len(frames)))
	}
	for _, ff := range frames {
		if ff.Kind != framing.KindDBG1 || ff.Flags != dbg1.FlagEvent || s.opts.OnDBG1Event == nil {
			continue
		}
		if df, err := dbg1.FromFraming(ff); err == nil {
			if ev, err := s.tags.Load().DecodeEvent(df); err == nil {
				s.opts.OnDBG1Event(ev)
			}
		}
	}
	return frames
}

func (s *Session) execFWUP(op requestOp) ([]byte, error) {
	if op.catchWin {
		return s.execCatchBootWindow(op.ctx, op.processing)
	}
	cmd := fwup.Command(op.cmd)
	switch cmd {
	case fwup.CmdHello:
		if s.fwupNeedsSync && s.hello != nil {
			return s.reopenFWUP(op.ctx)
		}
		return s.execFWUPHello(op)
	case fwup.CmdAbort:
		return nil, s.execAbort(op.ctx)
	case fwup.CmdReboot:
		return s.execFreshFWUP(op, fwup.CapReboot)
	case fwup.CmdProductConfigSet:
		return s.execFreshFWUP(op, fwup.CapProductConfig)
	case fwup.CmdAdminChallenge:
		return s.execFreshFWUP(op, fwup.CapAdmin)
	case fwup.CmdDeviceInfo, fwup.CmdProductConfigGet, fwup.CmdSlotInfo:
		if s.fwupNeedsSync {
			if _, err := s.reopenFWUP(op.ctx); err != nil {
				return nil, err
			}
			return s.execFWUPAttempted(op.ctx, cmd, op.payload, op.processing, op.expectedRx)
		}
		body, err := s.execFWUPAttempted(op.ctx, cmd, op.payload, op.processing, op.expectedRx)
		if fwupSyncError(err) == nil {
			return body, err
		}
		if _, syncErr := s.reopenFWUP(op.ctx); syncErr != nil {
			return nil, errors.Join(err, syncErr)
		}
	}
	return s.execFWUPAttempted(op.ctx, cmd, op.payload, op.processing, op.expectedRx)
}

// 在一个工作项内重开会话并发送命令，避免其他请求插在 HELLO 与命令之间。
func (s *Session) execFreshFWUP(op requestOp, capability uint32) ([]byte, error) {
	if _, err := s.reopenFWUP(op.ctx); err != nil {
		return nil, err
	}
	cmd := fwup.Command(op.cmd)
	if !s.hello.HasCapability(capability) {
		return nil, fmt.Errorf("%w: %s (0x%08x)", ErrCapability, cmd, s.hello.Capabilities)
	}
	return s.execFWUPAttempted(op.ctx, cmd, op.payload, op.processing, op.expectedRx)
}

func hasStatus(err error, status fwup.Status) bool {
	var devErr *fwup.DeviceError
	return errors.As(err, &devErr) && devErr.Status == status
}

func fwupSyncError(err error) *fwup.DeviceError {
	var devErr *fwup.DeviceError
	if errors.As(err, &devErr) && (devErr.Status == fwup.StatusBadSequence || devErr.Status == fwup.StatusInvalidState) {
		return devErr
	}
	return nil
}

func (s *Session) execAbort(ctx context.Context) error {
	if s.hello == nil {
		return nil
	}
	seq := s.fwupSeq
	const replySize = fwup.HeaderSize + 2 + fwup.CRCSize
	_, err := s.execFWUPAttempted(ctx, fwup.CmdAbort, nil, s.opts.ProcessingTime, replySize)
	if hasStatus(err, fwup.StatusBadSequence) {
		// 对端可能已处理上一请求并将序号推进一位，应答却没有到达。
		s.fwupSeq = seq + 1
		_, err = s.execFWUPAttempted(ctx, fwup.CmdAbort, nil, s.opts.ProcessingTime, replySize)
		if hasStatus(err, fwup.StatusBadSequence) {
			s.fwupSeq = seq
		}
	}
	if hasStatus(err, fwup.StatusInvalidState) {
		// Boot 已回到 IDLE 或已接受 COMMIT，旧会话无法再清理。
		s.hello, s.fwupSeq, s.fwupNeedsSync = nil, 0, false
	}
	return err
}

func (s *Session) reopenFWUP(ctx context.Context) ([]byte, error) {
	err := s.execAbort(ctx)
	if err != nil && !hasStatus(err, fwup.StatusBadSequence) &&
		!hasStatus(err, fwup.StatusInvalidState) && !hasStatus(err, fwup.StatusUnsupportedCommand) {
		return nil, err
	}
	// Boot 只在 IDLE 接受 HELLO，USBHost App 的 HELLO(0) 可以重置会话。
	previousHello, previousSeq := s.hello, s.fwupSeq
	s.hello = nil
	body, err := s.execFWUPHello(requestOp{ctx: ctx, expectedRx: fwup.HeaderSize + 12 + fwup.CRCSize})
	if err != nil && previousHello != nil {
		// ABORT 未获确认。保留上次的序号，供安装失败时再尝试清理。
		s.hello, s.fwupSeq, s.fwupNeedsSync = previousHello, previousSeq, true
	}
	return body, err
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
			if body, ok := s.matchBootWindowHello(s.parser.Feed(readBuf[:n])); ok {
				cancel()
				return body, nil
			}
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
		}
	}
}

func (s *Session) matchBootWindowHello(frames []framing.Frame) ([]byte, bool) {
	for _, ff := range s.dispatchEvents(frames) {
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
		s.fwupNeedsSync = false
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
			s.fwupNeedsSync = false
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
			case <-s.ctx.Done():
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
	attempts := s.opts.Attempts
	switch cmd {
	case fwup.CmdCommit, fwup.CmdReboot, fwup.CmdFactoryErase, fwup.CmdProductConfigSet,
		fwup.CmdAdminChallenge, fwup.CmdAdminAuth:
		attempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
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

		var devErr *fwup.DeviceError
		if errors.As(err, &devErr) {
			return nil, err
		}
		if cmd == fwup.CmdCommit {
			// 发送出错也可能已写出完整请求。设备接受后会重启，不能再清理旧会话。
			s.hello, s.fwupSeq, s.fwupNeedsSync = nil, 0, false
			return nil, fmt.Errorf("%w: %w", ErrCommitOutcomeUnknown, err)
		}
		s.fwupNeedsSync = true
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
		frames := s.parser.Feed(readBuf[:n])
		if err != nil {
			frames = append(frames, s.parser.Flush()...)
		}
		if body, matched, matchErr := s.consumeParsedFWUP(frames, cmd, seq); matched {
			if matchErr != nil {
				return nil, matchErr
			}
			return body, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func (s *Session) consumeParsedFWUP(frames []framing.Frame, cmd fwup.Command, seq uint32) ([]byte, bool, error) {
	for _, ff := range s.dispatchEvents(frames) {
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
			s.fwupNeedsSync = status == fwup.StatusBadSequence || status == fwup.StatusInvalidState
			if status.AdvancesSequence() {
				s.fwupSeq++
			}
			if status != fwup.StatusOK {
				return nil, true, &fwup.DeviceError{Command: cmd, Status: status}
			}
			switch cmd {
			case fwup.CmdAbort, fwup.CmdCommit, fwup.CmdReboot, fwup.CmdFactoryErase:
				s.hello, s.fwupSeq = nil, 0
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
		n, readErr := s.tr.Recv(ctx, readBuf)
		frames := s.parser.Feed(readBuf[:n])
		if readErr != nil {
			frames = append(frames, s.parser.Flush()...)
		}
		for i, ff := range frames {
			if ff.Kind != framing.KindDBG1 || (ff.Flags != dbg1.FlagResponse && ff.Flags != dbg1.FlagErrorResponse) {
				continue
			}
			if int32(ff.Sequence-seq) < 0 {
				continue
			}
			s.dispatchEvents(frames[:i+1])
			defer s.dispatchEvents(frames[i+1:])
			if ff.Sequence != seq || dbg1.Command(ff.Command) != cmd {
				return nil, fmt.Errorf("%w: got %s sequence %d, want %s sequence %d",
					dbg1.ErrInvalidFrame, dbg1.Command(ff.Command), ff.Sequence, cmd, seq)
			}
			df, err := dbg1.FromFraming(ff)
			if err != nil {
				return nil, err
			}
			status, body, err := dbg1.DecodeResponse(df)
			if err != nil {
				return nil, err
			}
			if status != dbg1.StatusOK {
				return nil, &dbg1.DeviceError{Command: cmd, Status: status}
			}
			if s.opts.OnDBG1Response != nil {
				s.opts.OnDBG1Response(cmd, body)
			}
			return body, nil
		}
		s.dispatchEvents(frames)
		if readErr != nil {
			return nil, readErr
		}
	}
}
