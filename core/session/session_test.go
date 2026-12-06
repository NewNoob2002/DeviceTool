package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

// FakeBootDevice 为单元测试提供完整状态的模拟 Boot Recovery 设备。
type FakeBootDevice struct {
	mu           sync.Mutex
	HardwareID   uint32
	BoardID      uint32
	BoardRev     uint16
	Capacity     uint32
	AppVersion   fwup.Version
	BootVersion  fwup.Version
	ProductCfg   fwup.ProductConfig
	Slots        fwup.SlotInfoResponse
	Capabilities uint32
	ExpectedSeq  uint32
	SessionOpen  bool
	ImageSize    uint32
	ImageCRC32   uint32
	Received     []byte
	Verified     bool
	Committed    bool
	LastReqBytes []byte
	LastResp     []byte
}

// NewFakeBootDevice 创建已配置好产品参数的模拟 Boot Recovery 设备。
func NewFakeBootDevice() *FakeBootDevice {
	return &FakeBootDevice{
		HardwareID:  0x00004600,
		BoardID:     1,
		BoardRev:    2,
		Capacity:    0x32000,
		AppVersion:  fwup.Version{Major: 1, Minor: 0, Revision: 0},
		BootVersion: fwup.Version{Major: 1, Minor: 0, Revision: 1},
		ProductCfg: fwup.ProductConfig{
			Provisioned:     true,
			ApplicationPID:  0x0002,
			DeviceSerial:    "HC32F460FAKE001",
			HardwareVersion: "1.0",
		},
		Slots: fwup.SlotInfoResponse{
			Primary: fwup.SlotRecord{
				State:                1,
				ValidFlags:           0x07,
				SwapMagic:            1,
				ImageOK:              1,
				CopyDone:             1,
				Version:              fwup.Version{Major: 1, Minor: 0, Revision: 0},
				ImageSize:            0x8000,
				HeaderAndProtTLVSize: 0x220,
				ImageHashPrefix:      [4]byte{0x12, 0x34, 0x56, 0x78},
			},
		},
		Capabilities: fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapSlotInfo,
	}
}

// HandleRequest 处理一帧 FWUP 请求并返回编码后的应答帧。
func (d *FakeBootDevice) HandleRequest(tx []byte) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.LastReqBytes) > 0 && bytes.Equal(tx, d.LastReqBytes) {
		return append([]byte(nil), d.LastResp...)
	}

	req, err := fwup.DecodeFrame(tx)
	if err != nil {
		return nil
	}
	if !d.SessionOpen && req.Command != fwup.CmdHello {
		resp, _ := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusInvalidState, nil)
		b, _ := resp.Encode()
		return b
	}
	if req.Command == fwup.CmdHello && d.SessionOpen {
		resp, _ := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusBadSequence, nil)
		b, _ := resp.Encode()
		return b
	}
	if req.Sequence != d.ExpectedSeq {
		resp, _ := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusBadSequence, nil)
		b, _ := resp.Encode()
		return b
	}

	var status fwup.Status
	var body []byte

	switch req.Command {
	case fwup.CmdHello:
		d.SessionOpen = true
		body = fwup.EncodeHelloResponse(fwup.HelloResponse{
			MaxPayload:       fwup.MaxPayload,
			Capabilities:     d.Capabilities,
			SessionTimeoutMs: 5000,
		})
	case fwup.CmdDeviceInfo:
		body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
			BoardRevision:      d.BoardRev,
			HardwareID:         d.HardwareID,
			BoardID:            d.BoardID,
			ImageCapacity:      d.Capacity,
			WriteAlignment:     4,
			EraseAlignment:     0x2000,
			ApplicationVersion: d.AppVersion,
			BootloaderVersion:  d.BootVersion,
		})
	case fwup.CmdProductConfigGet:
		body = fwup.EncodeProductConfigResponse(d.ProductCfg)
	case fwup.CmdSlotInfo:
		if d.Capabilities&fwup.CapSlotInfo == 0 {
			status = fwup.StatusUnsupportedCommand
		} else {
			body = fwup.EncodeSlotInfoResponse(d.Slots)
		}
	case fwup.CmdBegin:
		meta, err := fwup.DecodeBeginRequest(req.Payload)
		if err != nil {
			status = fwup.StatusBadFrame
		} else {
			d.ImageSize = meta.ImageSize
			d.ImageCRC32 = meta.ImageCRC32
			d.Received = d.Received[:0]
			d.Verified = false
		}
	case fwup.CmdData:
		off := binary.LittleEndian.Uint32(req.Payload[0:4])
		if int(off) != len(d.Received) {
			status = fwup.StatusOffsetMismatch
		} else {
			d.Received = append(d.Received, req.Payload[4:]...)
			body = make([]byte, 4)
			binary.LittleEndian.PutUint32(body, uint32(len(d.Received)))
		}
	case fwup.CmdEnd:
		crc := framing.CRC32(d.Received)
		if uint32(len(d.Received)) != d.ImageSize || crc != d.ImageCRC32 {
			status = fwup.StatusVerifyError
		} else {
			d.Verified = true
			body = make([]byte, 8)
			binary.LittleEndian.PutUint32(body[0:4], d.ImageSize)
			binary.LittleEndian.PutUint32(body[4:8], crc)
		}
	case fwup.CmdCommit:
		if !d.Verified {
			status = fwup.StatusInvalidState
		} else {
			d.Committed = true
			d.SessionOpen = false
			d.ExpectedSeq = 0
		}
	case fwup.CmdReboot:
		if len(req.Payload) != 1 {
			status = fwup.StatusBadFrame
		} else {
			d.SessionOpen = false
			d.ExpectedSeq = 0
		}
	case fwup.CmdAbort:
		d.SessionOpen = false
		d.ExpectedSeq = 0
	default:
		status = fwup.StatusUnsupportedCommand
	}

	respFrame, _ := fwup.NewResponse(req.Command, req.Sequence, status, body)
	encoded, _ := respFrame.Encode()
	if d.SessionOpen && (status.AdvancesSequence() || status == fwup.StatusInvalidState) {
		d.ExpectedSeq++
	}
	d.LastReqBytes = append([]byte(nil), tx...)
	d.LastResp = append([]byte(nil), encoded...)
	return encoded
}

func TestSerialTimeoutFormula(t *testing.T) {
	// 532 B @ 115200 bps: 532 * 10 / 115200 ≈ 46.18 ms
	got := SerialTimeout(532, 115200, 200*time.Millisecond)
	wantMin := 246 * time.Millisecond
	wantMax := 247 * time.Millisecond
	if got < wantMin || got > wantMax {
		t.Fatalf("SerialTimeout(532, 115200, 200ms) = %v, want between %v and %v", got, wantMin, wantMax)
	}
}

func TestSessionHandlesNoiseTruncatedAndCRCErrors(t *testing.T) {
	dev := NewFakeBootDevice()
	var bypassMu sync.Mutex
	var bypass []byte

	tr := fake.New(transport.Info{Kind: transport.KindSerial, Name: "fake-serial", BaudRate: 115200})
	callCount := 0
	tr.SetResponder(func(tx []byte) []fake.Step {
		callCount++
		resp := dev.HandleRequest(tx)
		switch callCount {
		case 1:
			// 第 1 次 HELLO：前面混入 RTCM 噪声 + 截断帧 + 1 字节分片返回。
			noise := []byte{0xD3, 0x00, 0x05, 0xAA, 0xBB}
			trunc := append([]byte(nil), resp[:8]...)
			return []fake.Step{
				{Data: noise},
				{Data: trunc},
				{Data: resp[:7]},
				{Data: resp[7:], Delay: 2 * time.Millisecond},
			}
		case 2:
			// 第 2 次 DEVICE_INFO：先返回 CRC 损坏帧，触发同一帧重发（设备缓存回放）后再正常返回。
			bad := append([]byte(nil), resp...)
			bad[len(bad)-1] ^= 0xff
			return []fake.Step{{Data: bad}}
		default:
			return []fake.Step{{Data: resp}}
		}
	})

	sess := New(tr, Options{
		Attempts:       3,
		ProcessingTime: 30 * time.Millisecond,
		OnBypass: func(b []byte) {
			bypassMu.Lock()
			bypass = append(bypass, b...)
			bypassMu.Unlock()
		},
	})
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	hello, err := sess.Hello(ctx)
	if err != nil {
		t.Fatalf("Hello failed: %v", err)
	}
	if !hello.IsBootRecovery() {
		t.Fatalf("expected Boot Recovery capabilities, got 0x%x", hello.Capabilities)
	}

	info, err := sess.DeviceInfo(ctx)
	if err != nil {
		t.Fatalf("DeviceInfo failed after CRC retry: %v", err)
	}
	if info.HardwareID != dev.HardwareID || info.ImageCapacity != dev.Capacity {
		t.Fatalf("unexpected DeviceInfo: %+v", info)
	}

	stats := sess.Stats()
	if stats.FramingErrors < 2 || stats.Retries < 1 || stats.BypassBytes == 0 {
		t.Fatalf("expected framing errors, retries, and bypass bytes, got %+v", stats)
	}
	bypassMu.Lock()
	hasNoise := bytes.Contains(bypass, []byte{0xD3, 0x00, 0x05, 0xAA, 0xBB})
	bypassMu.Unlock()
	if !hasNoise {
		t.Fatalf("expected RTCM noise bytes forwarded to bypass, got %x", bypass)
	}
}

func TestSessionFullInstallAndSerialRequests(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{Kind: transport.KindFake, Name: "fake-boot"})
	tr.SetResponder(func(tx []byte) []fake.Step {
		return []fake.Step{{Data: dev.HandleRequest(tx)}}
	})

	sess := New(tr, Options{})
	defer sess.Close()

	// 构造 > 508 字节测试镜像以覆盖多帧 DATA 分片与末尾非对齐片段。
	image := make([]byte, 1200)
	for i := range image {
		image[i] = byte((i * 17) ^ 0x5a)
	}
	meta := fwup.BeginRequest{
		HardwareID:    dev.HardwareID,
		BoardID:       dev.BoardID,
		BoardRevision: dev.BoardRev,
		Version:       fwup.Version{Major: 2, Minor: 1, Revision: 0, Build: 9},
	}

	var stages []InstallStage
	info, err := sess.Install(context.Background(), image, meta, InstallOptions{
		OnProgress: func(p InstallProgress) {
			stages = append(stages, p.Stage)
		},
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if info.HardwareID != dev.HardwareID || !dev.Committed || !bytes.Equal(dev.Received, image) {
		t.Fatalf("install did not commit matching image")
	}
	if len(stages) < 5 {
		t.Fatalf("expected progress stages, got %v", stages)
	}
}

func TestSessionDBG1FiltersAsyncEventsAndSerializesConcurrency(t *testing.T) {
	var evMu sync.Mutex
	var events []dbg1.Event

	tr := fake.New(transport.Info{Kind: transport.KindFake, Name: "fake-dbg"})
	tr.SetResponder(func(tx []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(tx)
		if err != nil {
			return nil
		}
		// 在应答前夹带一个异步日志事件，测试会话 goroutine 能正确分流事件与应答。
		evt, _ := (dbg1.Frame{
			Command:  dbg1.CmdEvtLog,
			Flags:    dbg1.FlagEvent,
			Sequence: 99,
			Payload:  []byte{3, 10, 0, 0, 0, 3, 'l', 'o', 'g'},
		}).Encode()
		resp, _ := (dbg1.Frame{
			Command:  req.Command,
			Flags:    dbg1.FlagResponse,
			Sequence: req.Sequence,
			Payload:  []byte{0, 0, 1, 0, 0, 1, 63, 0, 0, 0, 1, 0},
		}).Encode()
		return []fake.Step{{Data: evt}, {Data: resp}}
	})

	sess := New(tr, Options{
		OnDBG1Event: func(ev dbg1.Event) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	})
	defer sess.Close()

	// 并发发起多次请求，验证单 goroutine 串行调度无竞态。
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body, err := sess.RequestDBG1(context.Background(), dbg1.CmdHello, nil)
			if err != nil {
				errs <- err
				return
			}
			if _, err := dbg1.DecodeHelloInfo(body); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, nil) {
			t.Fatalf("concurrent RequestDBG1 error: %v", err)
		}
	}

	evMu.Lock()
	evCount := len(events)
	evMu.Unlock()
	if evCount != 4 {
		t.Fatalf("expected 4 async events delivered, got %d", evCount)
	}
}

func TestDBG1ResponseMustMatchCurrentRequest(t *testing.T) {
	for _, tc := range []struct {
		name     string
		command  dbg1.Command
		seqDelta int32
		wantErr  bool
	}{
		{"old response", dbg1.CmdStats, -1, false},
		{"wrong command", dbg1.CmdStats, 0, true},
		{"future response", dbg1.CmdHello, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := fake.New(transport.Info{})
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := dbg1.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				first := dbg1.Frame{Command: tc.command, Flags: dbg1.FlagResponse, Sequence: req.Sequence + uint32(tc.seqDelta),
					Payload: []byte{0, 0}}
				firstWire, _ := first.Encode()
				correct := dbg1.Frame{Command: req.Command, Flags: dbg1.FlagResponse, Sequence: req.Sequence,
					Payload: []byte{0, 0, 1, 0, 0, 1, 63, 0, 0, 0, 1, 0}}
				correctWire, _ := correct.Encode()
				return []fake.Step{{Data: firstWire}, {Data: correctWire}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			body, err := s.RequestDBG1(ctx, dbg1.CmdHello, nil)
			if tc.wantErr {
				if !errors.Is(err, dbg1.ErrInvalidFrame) {
					t.Fatalf("response error = %v, want protocol error", err)
				}
			} else if _, decodeErr := dbg1.DecodeHelloInfo(body); err != nil || decodeErr != nil {
				t.Fatalf("HELLO after stale response: request=%v decode=%v", err, decodeErr)
			}
		})
	}
}

func TestSessionSlotInfoAndAppRejection(t *testing.T) {
	// 验证串口 SLOT_INFO 超时公式：帧字节×10/波特率 + 3s。
	slotTimeout := ComputeTimeout(20, 86, 115200, DefaultSlotInfoTimeout, 0)
	if slotTimeout <= DefaultSlotInfoTimeout || slotTimeout > DefaultSlotInfoTimeout+20*time.Millisecond {
		t.Fatalf("unexpected SLOT_INFO serial timeout: %v", slotTimeout)
	}

	// Boot 模式支持 SLOT_INFO 并返回双槽记录。
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{Kind: transport.KindSerial, Name: "/dev/ttyACM0", BaudRate: 115200})
	tr.SetResponder(func(tx []byte) []fake.Step {
		return []fake.Step{{Data: dev.HandleRequest(tx)}}
	})
	sess := New(tr, Options{})
	defer sess.Close()

	slots, err := sess.SlotInfo(context.Background())
	if err != nil {
		t.Fatalf("SlotInfo failed: %v", err)
	}
	if slots.Primary.State != 1 || slots.Primary.ValidFlags != 0x07 || slots.Secondary.State != 0 {
		t.Fatalf("unexpected SlotInfo: %+v", slots)
	}

	// App 模式（无 CapSlotInfo）拒绝执行 SLOT_INFO。
	appDev := NewFakeBootDevice()
	appDev.Capabilities = fwup.CapProductConfig | fwup.CapReboot
	appTr := fake.New(transport.Info{Kind: transport.KindSerial, Name: "/dev/ttyACM0", BaudRate: 115200})
	appTr.SetResponder(func(tx []byte) []fake.Step {
		return []fake.Step{{Data: appDev.HandleRequest(tx)}}
	})
	appSess := New(appTr, Options{})
	defer appSess.Close()

	_, err = appSess.SlotInfo(context.Background())
	if !errors.Is(err, ErrCapability) {
		t.Fatalf("expected ErrCapability in App mode, got %v", err)
	}
}

func TestSessionCatchBootWindow(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{Kind: transport.KindSerial, Name: "/dev/ttyACM0", BaudRate: 230400})

	var probes int
	tr.SetResponder(func(tx []byte) []fake.Step {
		probes++
		switch probes {
		case 1:
			// 第 1 次探测：仅回传 RTCM 噪声，Boot 尚未上电。
			return []fake.Step{{Data: []byte{0xD3, 0x00, 0x03, 0xAA, 0xBB, 0xCC}}}
		case 2:
			// 第 2 次探测：复位前的 App 应答（无 Boot 安装能力位），应被忽略继续等待 Boot。
			req, _ := fwup.DecodeFrame(tx)
			appResp, _ := fwup.NewResponse(fwup.CmdHello, req.Sequence, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{
				MaxPayload:       fwup.MaxPayload,
				Capabilities:     fwup.CapProductConfig | fwup.CapReboot,
				SessionTimeoutMs: 5000,
			}))
			appHello, _ := appResp.Encode()
			return []fake.Step{{Data: appHello}}
		default:
			return []fake.Step{{Data: dev.HandleRequest(tx)}}
		}
	})

	sess := New(tr, Options{})
	defer sess.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	hello, err := sess.CatchBootWindow(ctx, 10*time.Millisecond)
	if err != nil {
		t.Fatalf("CatchBootWindow failed: %v", err)
	}
	if !hello.IsBootRecovery() || !hello.HasCapability(fwup.CapSlotInfo) {
		t.Fatalf("expected Boot Recovery hello, got %+v", hello)
	}
	if tr.Info().BaudRate != BootUARTBaudRate {
		t.Fatalf("expected baud switched to %d, got %d", BootUARTBaudRate, tr.Info().BaudRate)
	}

	// 验证窗口应答后会话序号连续（seq=1），后续 DEVICE_INFO 可直接通信。
	info, err := sess.DeviceInfo(ctx)
	if err != nil {
		t.Fatalf("DeviceInfo after CatchBootWindow failed: %v", err)
	}
	if info.HardwareID != dev.HardwareID {
		t.Fatalf("unexpected DeviceInfo: %+v", info)
	}

	// 无应答时应在总超时处退出。
	silentTr := fake.New(transport.Info{Kind: transport.KindSerial, Name: "/dev/ttyACM0", BaudRate: 115200})
	silentSess := New(silentTr, Options{})
	defer silentSess.Close()
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 35*time.Millisecond)
	defer shortCancel()
	if _, err := silentSess.CatchBootWindow(shortCtx, 10*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
}
