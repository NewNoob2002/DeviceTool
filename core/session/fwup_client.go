package session

import (
	"context"
	"errors"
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
	body, err := s.enqueue(requestOp{
		ctx: ctx, kind: framing.KindFWUP, processing: probeInterval, catchWin: true,
	})
	if err != nil {
		return fwup.HelloResponse{}, err
	}
	return fwup.DecodeHelloResponse(body)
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

// AdminChallenge 获取 32 字节 TRNG 管理员挑战（需要能力位 5）。每次调用仅尝试一次。
func (s *Session) AdminChallenge(ctx context.Context) ([fwup.AdminChallengeSize]byte, error) {
	var zero [fwup.AdminChallengeSize]byte
	hello, err := s.Hello(ctx)
	if err != nil {
		return zero, err
	}
	if !hello.HasCapability(fwup.CapAdmin) {
		return zero, fmt.Errorf("%w: ADMIN (0x%08x)", ErrCapability, hello.Capabilities)
	}
	body, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdAdminChallenge), nil, s.opts.ProcessingTime, fwup.HeaderSize+2+fwup.AdminChallengeSize+fwup.CRCSize)
	if err != nil {
		return zero, err
	}
	return fwup.DecodeAdminChallengeResponse(body)
}

// AdminAuth 提交 64 字节 r||s ECDSA-P256 签名完成管理员认证。必须在获取挑战的同一 FWUP 会话内执行。
func (s *Session) AdminAuth(ctx context.Context, signature [fwup.AdminSignatureSize]byte) error {
	_, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdAdminAuth), signature[:], s.opts.ProcessingTime, fwup.HeaderSize+2+fwup.CRCSize)
	return err
}

// FactoryErase 在已完成管理员认证的同一会话内触发出厂擦除（Secondary→Scratch→Primary→product_kv，保留 app_kv）并复位。
func (s *Session) FactoryErase(ctx context.Context) error {
	_, err := s.submit(ctx, framing.KindFWUP, uint8(fwup.CmdFactoryErase), nil, s.opts.ProcessingTime, fwup.HeaderSize+2+fwup.CRCSize)
	return err
}

type installRequest struct {
	image []byte
	meta  fwup.BeginRequest
	opts  InstallOptions
}

// Install 在同一个设备工作 goroutine 中执行完整升级。进度回调应迅速返回且不能同步调用该会话。
func (s *Session) Install(ctx context.Context, image []byte, meta fwup.BeginRequest, opts InstallOptions) (fwup.DeviceInfoResponse, error) {
	res := s.enqueueResult(requestOp{ctx: ctx, install: &installRequest{image, meta, opts}})
	return res.device, res.err
}

func (s *Session) execInstall(ctx context.Context, req installRequest) (info fwup.DeviceInfoResponse, err error) {
	defer func() {
		if err == nil || errors.Is(err, ErrCommitOutcomeUnknown) || s.ctx.Err() != nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		// 关闭时由工作 goroutine 用关闭方的期限接管清理。
		stop := context.AfterFunc(s.ctx, cancel)
		defer stop()
		_ = s.execAbort(cleanup)
	}()
	info, err = s.installOnce(ctx, req)
	devErr := fwupSyncError(err)
	if ctx.Err() != nil || devErr == nil {
		return info, err
	}
	switch devErr.Command {
	case fwup.CmdBegin, fwup.CmdData, fwup.CmdEnd:
		if _, syncErr := s.reopenFWUP(ctx); syncErr != nil {
			return info, errors.Join(err, syncErr)
		}
		// 新会话没有之前的 DATA 偏移，也没有待验证镜像，必须从 BEGIN 开始。
		return s.installOnce(ctx, req)
	default:
		return info, err
	}
}

func (s *Session) installOnce(ctx context.Context, req installRequest) (fwup.DeviceInfoResponse, error) {
	image, meta, opts := req.image, req.meta, req.opts
	exchange := func(cmd fwup.Command, payload []byte, processing time.Duration, responseBodyBytes int) ([]byte, error) {
		return s.execFWUP(requestOp{ctx: ctx, cmd: uint8(cmd), payload: payload, processing: processing,
			expectedRx: fwup.HeaderSize + 2 + responseBodyBytes + fwup.CRCSize})
	}
	body, err := exchange(fwup.CmdHello, nil, 0, 10)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	hello, err := fwup.DecodeHelloResponse(body)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	if !hello.IsBootRecovery() {
		return fwup.DeviceInfoResponse{}, fmt.Errorf("%w: boot install capabilities missing (0x%08x)", ErrCapability, hello.Capabilities)
	}
	if !opts.SkipProvisionCheck {
		if !hello.HasCapability(fwup.CapProductConfig) {
			return fwup.DeviceInfoResponse{}, fmt.Errorf("%w: PRODUCT_CONFIG (0x%08x)", ErrCapability, hello.Capabilities)
		}
		body, err := exchange(fwup.CmdProductConfigGet, nil, 0, 62)
		if err != nil {
			return fwup.DeviceInfoResponse{}, err
		}
		cfg, err := fwup.DecodeProductConfig(body)
		if err != nil {
			return fwup.DeviceInfoResponse{}, err
		}
		if !cfg.Provisioned {
			return fwup.DeviceInfoResponse{}, ErrNotProvisioned
		}
	}

	body, err = exchange(fwup.CmdDeviceInfo, nil, 0, 38)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	info, err := fwup.DecodeDeviceInfoResponse(body)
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
	if _, err := exchange(fwup.CmdBegin, meta.Encode(), DefaultBeginProcessingTime, 0); err != nil {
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
		body, err := exchange(fwup.CmdData, payload, 0, 4)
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
	endBody, err := exchange(fwup.CmdEnd, nil, DefaultEndProcessingTime, 8)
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
	if _, err := exchange(fwup.CmdCommit, nil, commitProcessingTime, 0); err != nil {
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
