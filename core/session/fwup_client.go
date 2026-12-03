package session

import (
	"context"
	"fmt"
	"time"

	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
)

// Hello 发送 FWUP HELLO 建立协议会话并返回设备能力与超时配置。
func (s *Session) Hello(ctx context.Context) (fwup.HelloResponse, error) {
	body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdHello), nil, s.opts.ProcessingTime, fwup.HeaderSize+12+fwup.CRCSize)
	if err != nil {
		return fwup.HelloResponse{}, err
	}
	return fwup.DecodeHelloResponse(body)
}

// CatchBootWindow 以 115200 波特率周期性发送 sequence=0 的 HELLO，直到捕获 Boot 300ms 上电监听窗口应答或上下文超时。
func (s *Session) CatchBootWindow(ctx context.Context, probeInterval time.Duration) (fwup.HelloResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fwup.HelloResponse{}, err
	}
	if probeInterval <= 0 {
		probeInterval = DefaultCatchWindowInterval
	}
	op := requestOp{
		ctx:        ctx,
		kind:       framing.KindFWUP,
		cmd:        uint8(fwup.CmdHello),
		processing: probeInterval,
		catchWin:   true,
		respCh:     make(chan requestResult, 1),
	}
	select {
	case <-s.closeCh:
		return fwup.HelloResponse{}, ErrClosed
	case <-s.doneCh:
		return fwup.HelloResponse{}, ErrClosed
	case s.reqCh <- op:
	}
	select {
	case <-s.doneCh:
		return fwup.HelloResponse{}, ErrClosed
	case res := <-op.respCh:
		if res.err != nil {
			return fwup.HelloResponse{}, res.err
		}
		return fwup.DecodeHelloResponse(res.body)
	}
}

// DeviceInfo 读取设备硬件标识、Flash 几何信息与 App/Bootloader 版本。
func (s *Session) DeviceInfo(ctx context.Context) (fwup.DeviceInfoResponse, error) {
	if _, err := s.Hello(ctx); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdDeviceInfo), nil, s.opts.ProcessingTime, fwup.HeaderSize+40+fwup.CRCSize)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	return fwup.DecodeDeviceInfoResponse(body)
}

// ProductConfigGet 读取一次性产品参数（设备序列号、硬件版本、App PID）。
func (s *Session) ProductConfigGet(ctx context.Context) (fwup.ProductConfig, error) {
	hello, err := s.Hello(ctx)
	if err != nil {
		return fwup.ProductConfig{}, err
	}
	if !hello.HasCapability(fwup.CapProductConfig) {
		return fwup.ProductConfig{}, fmt.Errorf("%w: PRODUCT_CONFIG (0x%08x)", ErrCapability, hello.Capabilities)
	}
	body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdProductConfigGet), nil, s.opts.ProcessingTime, fwup.HeaderSize+64+fwup.CRCSize)
	if err != nil {
		return fwup.ProductConfig{}, err
	}
	return fwup.DecodeProductConfig(body)
}

// ProductConfigSet 写入产品参数（仅未配置设备允许写入一次）。
func (s *Session) ProductConfigSet(ctx context.Context, cfg fwup.ProductConfig) (fwup.ProductConfig, error) {
	hello, err := s.Hello(ctx)
	if err != nil {
		return fwup.ProductConfig{}, err
	}
	if !hello.HasCapability(fwup.CapProductConfig) {
		return fwup.ProductConfig{}, fmt.Errorf("%w: PRODUCT_CONFIG (0x%08x)", ErrCapability, hello.Capabilities)
	}
	payload, err := fwup.EncodeProductConfigSetRequest(cfg)
	if err != nil {
		return fwup.ProductConfig{}, err
	}
	body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdProductConfigSet), payload, s.opts.ProcessingTime, fwup.HeaderSize+64+fwup.CRCSize)
	if err != nil {
		return fwup.ProductConfig{}, err
	}
	return fwup.DecodeProductConfig(body)
}

// SlotInfo 读取 Primary/Secondary 槽状态（需要能力位 6）。
func (s *Session) SlotInfo(ctx context.Context) (fwup.SlotInfoResponse, error) {
	hello, err := s.Hello(ctx)
	if err != nil {
		return fwup.SlotInfoResponse{}, err
	}
	if !hello.HasCapability(fwup.CapSlotInfo) {
		return fwup.SlotInfoResponse{}, fmt.Errorf("%w: SLOT_INFO (0x%08x)", ErrCapability, hello.Capabilities)
	}
	body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdSlotInfo), nil, DefaultSlotInfoTimeout, fwup.HeaderSize+66+fwup.CRCSize)
	if err != nil {
		return fwup.SlotInfoResponse{}, err
	}
	return fwup.DecodeSlotInfoResponse(body)
}

// Reboot 请求设备重启到 Application 或 Boot Recovery。
func (s *Session) Reboot(ctx context.Context, target fwup.RebootTarget) error {
	hello, err := s.Hello(ctx)
	if err != nil {
		return err
	}
	if !hello.HasCapability(fwup.CapReboot) {
		return fmt.Errorf("%w: REBOOT (0x%08x)", ErrCapability, hello.Capabilities)
	}
	_, err = s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdReboot), []byte{uint8(target)}, s.opts.ProcessingTime, fwup.HeaderSize+2+fwup.CRCSize)
	return err
}

// Abort 主动结束当前未提交的 FWUP 会话。
func (s *Session) Abort(ctx context.Context) error {
	_, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdAbort), nil, s.opts.ProcessingTime, fwup.HeaderSize+2+fwup.CRCSize)
	return err
}

// Install 执行完整的 Boot Recovery 固件安装流程：
// HELLO -> (PRODUCT_CONFIG_GET) -> DEVICE_INFO -> BEGIN -> DATA... -> END -> COMMIT。
func (s *Session) Install(ctx context.Context, image []byte, meta fwup.BeginRequest, opts InstallOptions) (fwup.DeviceInfoResponse, error) {
	hello, err := s.Hello(ctx)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	if !hello.IsBootRecovery() {
		return fwup.DeviceInfoResponse{}, fmt.Errorf("%w: boot install capabilities missing (0x%08x)", ErrCapability, hello.Capabilities)
	}
	if !opts.SkipProvisionCheck {
		cfg, err := s.ProductConfigGet(ctx)
		if err != nil {
			return fwup.DeviceInfoResponse{}, err
		}
		if !cfg.Provisioned {
			return fwup.DeviceInfoResponse{}, ErrNotProvisioned
		}
	}

	info, err := s.DeviceInfo(ctx)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	emitProgress(opts.OnProgress, InstallProgress{Stage: StageDeviceInfo, TotalBytes: len(image), DeviceInfo: &info})

	if meta.HardwareID != info.HardwareID || meta.BoardID != info.BoardID || meta.BoardRevision != info.BoardRevision {
		return fwup.DeviceInfoResponse{}, fmt.Errorf("%w: image(%08x/%d/%d) != device(%08x/%d/%d)",
			ErrCompatMismatch, meta.HardwareID, meta.BoardID, meta.BoardRevision,
			info.HardwareID, info.BoardID, info.BoardRevision)
	}
	if uint64(len(image)) == 0 || uint64(len(image)) > uint64(info.ImageCapacity) {
		return fwup.DeviceInfoResponse{}, fmt.Errorf("session: invalid image size %d (capacity %d)", len(image), info.ImageCapacity)
	}

	meta.ImageSize = uint32(len(image))
	meta.ImageCRC32 = framing.CRC32(image)

	emitProgress(opts.OnProgress, InstallProgress{Stage: StageErasing, TotalBytes: len(image), DeviceInfo: &info})
	if _, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdBegin), meta.Encode(), DefaultBeginProcessingTime, fwup.HeaderSize+2+fwup.CRCSize); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}

	chunkSize := int(hello.MaxPayload) - 4
	if chunkSize <= 0 || chunkSize > fwup.MaxPayload-4 {
		chunkSize = fwup.MaxPayload - 4
	}
	for offset := 0; offset < len(image); {
		end := offset + chunkSize
		if end > len(image) {
			end = len(image)
		}
		payload, err := fwup.EncodeDataRequest(uint32(offset), image[offset:end])
		if err != nil {
			return fwup.DeviceInfoResponse{}, err
		}
		body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdData), payload, s.opts.ProcessingTime, fwup.HeaderSize+6+fwup.CRCSize)
		if err != nil {
			return fwup.DeviceInfoResponse{}, err
		}
		nextOff, err := fwup.DecodeDataResponse(body)
		if err != nil {
			return fwup.DeviceInfoResponse{}, err
		}
		if int(nextOff) != end {
			return fwup.DeviceInfoResponse{}, fmt.Errorf("session: device next_offset=%d, want %d", nextOff, end)
		}
		offset = end
		emitProgress(opts.OnProgress, InstallProgress{
			Stage:      StageTransferring,
			SentBytes:  offset,
			TotalBytes: len(image),
			DeviceInfo: &info,
		})
	}

	emitProgress(opts.OnProgress, InstallProgress{Stage: StageVerifying, SentBytes: len(image), TotalBytes: len(image), DeviceInfo: &info})
	endBody, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdEnd), nil, DefaultEndProcessingTime, fwup.HeaderSize+10+fwup.CRCSize)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	endResp, err := fwup.DecodeEndResponse(endBody)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	if endResp.VerifiedSize != meta.ImageSize || endResp.ImageCRC32 != meta.ImageCRC32 {
		return fwup.DeviceInfoResponse{}, fmt.Errorf("session: verify mismatch size=%d/%d crc=0x%08x/0x%08x",
			endResp.VerifiedSize, meta.ImageSize, endResp.ImageCRC32, meta.ImageCRC32)
	}

	emitProgress(opts.OnProgress, InstallProgress{Stage: StageCommitting, SentBytes: len(image), TotalBytes: len(image), DeviceInfo: &info})
	if _, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdCommit), nil, s.opts.ProcessingTime, fwup.HeaderSize+2+fwup.CRCSize); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	return info, nil
}

// RequestDBG1 在同一设备会话 goroutine 中串行发送 Debug Link V1 请求。
func (s *Session) RequestDBG1(ctx context.Context, cmd dbg1.Command, payload []byte) ([]byte, error) {
	return s.submit(ctx, framing.KindDBG1, uint8(cmd), payload, s.opts.ProcessingTime, dbg1.MaxFrameSize)
}

func emitProgress(cb func(InstallProgress), ev InstallProgress) {
	if cb != nil {
		cb(ev)
	}
}
