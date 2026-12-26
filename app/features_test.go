package app

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/rtcm"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/products/slam"
	"devicetool/products/usbhost"
)

const testAdminPEM = `-----BEGIN PRIVATE KEY-----
MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgAQIDBAUGBwgJCgsM
DQ4PEBESExQVFhcYGRobHB0eHyChRANCAARRXD1uueOWuQTT/sp/VP3NDMHpl783
XcpRWtCmw7QDX0U2vjpQ8xj7+aVHWQKiIVAr7w1X4IxTsswKVvF9n5NU
-----END PRIVATE KEY-----`

func makeRTCMTestFrame(msgType uint16) []byte {
	b := []byte{0xd3, 0, 2, byte(msgType >> 4), byte(msgType << 4)}
	crc := rtcm.CRC24Q(b)
	return append(b, byte(crc>>16), byte(crc>>8), byte(crc))
}

func makeDBG1Reply(t *testing.T, req dbg1.Frame, status dbg1.Status, body []byte) []fake.Step {
	t.Helper()
	flags := dbg1.FlagResponse
	if status != dbg1.StatusOK {
		flags = dbg1.FlagErrorResponse
		body = nil
	}
	payload := make([]byte, 2+len(body))
	binary.LittleEndian.PutUint16(payload[0:2], uint16(status))
	copy(payload[2:], body)
	wire, err := (dbg1.Frame{Command: req.Command, Flags: flags, Sequence: req.Sequence, Payload: payload}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	return []fake.Step{{Data: wire}}
}

func makeFWUPReply(t *testing.T, req fwup.Frame, status fwup.Status, body []byte) []fake.Step {
	t.Helper()
	resp, err := fwup.NewResponse(req.Command, req.Sequence, status, body)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := resp.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return []fake.Step{{Data: wire}}
}

func TestSlotInfoAndProvisionFlow(t *testing.T) {
	cfg := fwup.ProductConfig{Provisioned: false, ApplicationPID: 2}
	setCalls := 0
	candidate := core.Candidate{Product: testSerialProductID, Port: "fake-boot", SerialNumber: "ADP1"}
	slotsResp := fwup.SlotInfoResponse{
		Primary: fwup.SlotRecord{
			State: 1, ValidFlags: 0x07, SwapMagic: 1, ImageOK: 1, CopyDone: 1,
			Version: fwup.Version{Major: 1, Minor: 2, Revision: 3, Build: 4}, ImageSize: 81920, HeaderAndProtTLVSize: 512,
			ImageHashPrefix: [4]byte{0xA4, 0x7E, 0x1C, 0x90},
		},
		Secondary: fwup.SlotRecord{
			State: 1, ValidFlags: 0x03, SwapMagic: 1, ImageOK: 0, CopyDone: 0,
			Version: fwup.Version{Major: 1, Minor: 2, Revision: 3, Build: 4}, ImageSize: 81920, HeaderAndProtTLVSize: 512,
			ImageHashPrefix: [4]byte{0xA4, 0x7E, 0x1C, 0x90},
		},
	}

	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		tr.SetResponder(func(raw []byte) []fake.Step {
			req, err := fwup.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			switch req.Command {
			case fwup.CmdHello:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{
					MaxPayload:   fwup.MaxPayload,
					Capabilities: fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapSlotInfo,
				}))
			case fwup.CmdDeviceInfo:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
					ImageCapacity: 204800, WriteAlignment: 4, EraseAlignment: 8192,
				}))
			case fwup.CmdProductConfigGet:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(cfg))
			case fwup.CmdProductConfigSet:
				setCalls++
				// 解析请求体：fmt(1) + flags(1) + snLen(1) + hwLen(1) + pid(2) + sn + hw
				snLen, hwLen := int(req.Payload[2]), int(req.Payload[3])
				cfg = fwup.ProductConfig{
					Provisioned:     true,
					ApplicationPID:  binary.LittleEndian.Uint16(req.Payload[4:6]),
					DeviceSerial:    string(req.Payload[6 : 6+snLen]),
					HardwareVersion: string(req.Payload[6+snLen : 6+snLen+hwLen]),
				}
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(cfg))
			case fwup.CmdSlotInfo:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeSlotInfoResponse(slotsResp))
			case fwup.CmdAbort:
				return makeFWUPReply(t, req, fwup.StatusOK, nil)
			default:
				return makeFWUPReply(t, req, fwup.StatusUnsupportedCommand, nil)
			}
		})
		return tr
	}}

	s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.detach() })
	res := s.Scan()
	if err := s.Connect(res.Devices[0].Key, 115200, false); err != nil {
		t.Fatal(err)
	}

	// 读取槽信息。
	slots, err := s.ReadSlotInfo()
	if err != nil {
		t.Fatal(err)
	}
	if slots.Primary.Version != "1.2.3+4" || slots.Primary.HashPrefixHex != "A4 7E 1C 90" || !slots.HashMatch || slots.Secondary.ValidFlags != 0x03 {
		t.Fatalf("unexpected slots: %+v", slots)
	}
	if s.Snapshot().Slots == nil {
		t.Fatal("slots not cached in State")
	}

	// 非法格式应被拦截。
	if _, err := s.Provision("BAD-SERIAL", "1.1", 2); err == nil {
		t.Fatal("expected invalid serial error")
	}
	// 首次写入产品配置。
	wr, err := s.Provision("UH2026001", "1.1", 0x0002)
	if err != nil || wr.Status != "written" || setCalls != 1 {
		t.Fatalf("Provision = %+v, err=%v, setCalls=%d", wr, err, setCalls)
	}
	if got := s.Snapshot(); got.Config == nil || !got.Config.Provisioned || got.Device.SerialNumber != "UH2026001" {
		t.Fatalf("state not updated after provision: %+v", got)
	}
	// 幂等重跑不触发第二次写。
	wr2, err := s.Provision("UH2026001", "1.1", 0x0002)
	if err != nil || wr2.Status != "already_provisioned_match" || setCalls != 1 {
		t.Fatalf("idempotent Provision = %+v, err=%v, setCalls=%d", wr2, err, setCalls)
	}
	// 冲突参数应报错且不写入。
	if _, err := s.Provision("OTHER123", "1.1", 0x0002); err == nil || setCalls != 1 {
		t.Fatalf("conflict Provision err=%v, setCalls=%d", err, setCalls)
	}
}

func TestAdminAuthAndFactoryEraseFlow(t *testing.T) {
	adminKey, err := fwup.ParseAdminKeyPEM([]byte(testAdminPEM))
	if err != nil {
		t.Fatal(err)
	}
	var currentChallenge [fwup.AdminChallengeSize]byte
	var challengeActive, authed, erased bool
	round := byte(0)

	candidate := core.Candidate{Product: testUSBProductID, Mode: product.ModeBoot, VID: 0xcafe, PID: 1, SerialNumber: "SLAMBOOT01"}
	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
		tr := fake.New(transport.Info{Kind: transport.KindUSB, VID: candidate.VID, PID: candidate.PID, SerialNumber: candidate.SerialNumber})
		tr.SetResponder(func(raw []byte) []fake.Step {
			req, err := fwup.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			switch req.Command {
			case fwup.CmdHello:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{
					MaxPayload:   fwup.MaxPayload,
					Capabilities: fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapAdmin,
				}))
			case fwup.CmdDeviceInfo:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{}))
			case fwup.CmdProductConfigGet:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(fwup.ProductConfig{
					Provisioned: true, DeviceSerial: "SLAMBOOT01", HardwareVersion: "1.1", ApplicationPID: 2,
				}))
			case fwup.CmdAdminChallenge:
				round++
				for i := range currentChallenge {
					currentChallenge[i] = round + byte(i)
				}
				challengeActive, authed = true, false
				return makeFWUPReply(t, req, fwup.StatusOK, currentChallenge[:])
			case fwup.CmdAdminAuth:
				if !challengeActive {
					return makeFWUPReply(t, req, fwup.StatusInvalidState, nil)
				}
				challengeActive = false
				var sig [fwup.AdminSignatureSize]byte
				copy(sig[:], req.Payload)
				if !fwup.VerifyAdminSignature(&adminKey.PublicKey, currentChallenge, sig) {
					return makeFWUPReply(t, req, fwup.StatusVerifyError, nil)
				}
				authed = true
				return makeFWUPReply(t, req, fwup.StatusOK, nil)
			case fwup.CmdFactoryErase:
				if !authed {
					return makeFWUPReply(t, req, fwup.StatusInvalidState, nil)
				}
				erased = true
				return makeFWUPReply(t, req, fwup.StatusOK, nil)
			case fwup.CmdAbort:
				return makeFWUPReply(t, req, fwup.StatusOK, nil)
			default:
				return makeFWUPReply(t, req, fwup.StatusUnsupportedCommand, nil)
			}
		})
		return tr
	}}

	s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.detach() })
	res := s.Scan()
	if err := s.Connect(res.Devices[0].Key, 0, false); err != nil {
		t.Fatal(err)
	}

	// 加载私钥，先测外部错误签名会消费挑战。
	info, err := s.loadAdminKeyPEM("admin.pem", []byte(testAdminPEM))
	if err != nil || len(info.Fingerprint) != 16 {
		t.Fatalf("loadAdminKeyPEM = %+v, %v", info, err)
	}
	chHex, err := s.RequestAdminChallenge()
	if err != nil || len(chHex) != 64 {
		t.Fatalf("RequestAdminChallenge = %q, %v", chHex, err)
	}
	badHex := strings.Repeat("01", 64)
	if err := s.AuthenticateAdminWithSignature(badHex); err == nil {
		t.Fatal("expected bad signature error")
	}
	if s.Snapshot().Admin.ChallengeHex != "" || s.Snapshot().Admin.Authenticated {
		t.Fatalf("challenge should be consumed after failed auth: %+v", s.Snapshot().Admin)
	}

	// 重新获取挑战并签名认证。
	if _, err := s.RequestAdminChallenge(); err != nil {
		t.Fatal(err)
	}
	if err := s.AuthenticateAdminWithKey(); err != nil {
		t.Fatalf("AuthenticateAdminWithKey: %v", err)
	}
	if !s.Snapshot().Admin.Authenticated {
		t.Fatal("expected Authenticated=true")
	}
	// 错误确认序列号应拒绝擦除。
	if err := s.FactoryErase("WRONG"); err == nil || erased {
		t.Fatalf("wrong serial allowed erase: err=%v erased=%v", err, erased)
	}
	if err := s.FactoryErase("SLAMBOOT01"); err != nil {
		t.Fatalf("FactoryErase: %v", err)
	}
	if !erased || s.Snapshot().Device != nil {
		t.Fatalf("erased=%v device=%v", erased, s.Snapshot().Device)
	}
}

func TestUSBHostDebugAndRTCMFlow(t *testing.T) {
	candidate := core.Candidate{Product: testSerialProductID, Port: "fake-app", SerialNumber: "ADP2"}
	var tr *fake.Transport
	unlocked := false
	clearedStats, reprobed, resetCfg := false, false, false

	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
		tr = fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		tr.SetResponder(func(raw []byte) []fake.Step {
			if req, err := dbg1.DecodeFrame(raw); err == nil {
				switch req.Command {
				case dbg1.CmdHello:
					body := []byte{1, 0, 0, 1, 0xf7, 1, 0, 0, 1, 0}
					return makeDBG1Reply(t, req, dbg1.StatusOK, body)
				case dbg1.CmdStreamSet:
					return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
				case dbg1.CmdTelemetryGet:
					body := []byte{
						0x01, 4, 0x88, 0x13, 0x00, 0x00, // uptime = 5000 ms
						0x40, 4, 0x03, 0x00, 0x00, 0x00, // dropped = 3
						0x41, 4, 0x01, 0x01, 0x00, 0x00, // PORF | SWRF
						0x60, 19, 0x86, 0x1a, 0x23, 0x75, 0x64, 0x02, 0x31, 0, 64, 0, 0, 0,
						2, 'Q', 'H', 0, 2, '0', '1',
						0x61, 12, 0, 1, 0x00, 0xc2, 1, 0, 1, 0x00, 0xc2, 1, 0, 1,
						0x62, 4, 100, 0, 0, 0,
						0x63, 4, 90, 0, 0, 0,
						0x64, 4, 0, 0, 0, 0,
						0x65, 4, 2, 0, 0, 0,
						0x66, 4, 1, 0, 0, 0,
						0x10, 1, 0xab, // 属于其他产品的 tag 仍应保留为未知字段。
					}
					return makeDBG1Reply(t, req, dbg1.StatusOK, body)
				case dbg1.CmdUnlock:
					if string(req.Payload[1:]) != "UHAPP001" {
						return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
					}
					unlocked = true
					return makeDBG1Reply(t, req, dbg1.StatusOK, []byte{60, 0})
				case dbg1.CmdConfigSet:
					if !unlocked {
						return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
					}
					val := binary.LittleEndian.Uint32(req.Payload[2:6])
					body := binary.LittleEndian.AppendUint32(nil, val)
					// 模拟 usb.baud > uart.baud 返回 TLV 67 01 01。
					body = append(body, 0x67, 0x01, 0x01)
					return makeDBG1Reply(t, req, dbg1.StatusOK, body)
				case dbg1.CmdConfigReset:
					if !unlocked {
						return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
					}
					resetCfg = true
					return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
				case dbg1.CmdDriverList:
					idx := req.Payload[0]
					if idx == 0 {
						return makeDBG1Reply(t, req, dbg1.StatusOK, []byte{2, 0, 1, 1, 5, 'c', 'h', '3', '4', 'x', 0x86, 0x1a, 0x23, 0x75})
					}
					return makeDBG1Reply(t, req, dbg1.StatusOK, []byte{2, 1, 1, 0, 7, 'c', 'd', 'c', '_', 'a', 'c', 'm'})
				case dbg1.CmdClearStats:
					if !unlocked {
						return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
					}
					clearedStats = true
					return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
				case dbg1.CmdReprobe:
					if !unlocked {
						return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
					}
					reprobed = true
					return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
				}
			}
			req, err := fwup.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			switch req.Command {
			case fwup.CmdHello:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: 0x18}))
			case fwup.CmdProductConfigGet:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(fwup.ProductConfig{
					Provisioned: true, DeviceSerial: "UHAPP001", HardwareVersion: "1.1", ApplicationPID: 2,
				}))
			case fwup.CmdDeviceInfo:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{}))
			default:
				return makeFWUPReply(t, req, fwup.StatusUnsupportedCommand, nil)
			}
		})
		return tr
	}}

	s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.detach() })
	res := s.Scan()
	if err := s.Connect(res.Devices[0].Key, 115200, false); err != nil {
		t.Fatal(err)
	}

	// 1. 拉取遥测并核对 TLV 0x01/0x40/0x60..0x66。
	tel, err := s.FetchTelemetry()
	if err != nil {
		t.Fatal(err)
	}
	view, ok := tel.Product.(*usbhost.TelemetryView)
	if !ok || tel.UptimeMs != 5000 || tel.DebugEventsDropped != 3 || view.OverflowCount != 2 || view.USBPort == nil || view.USBPort.DriverName != "ch34x" || view.BaudProbe == nil || view.BaudProbe.Baud != 115200 {
		t.Fatalf("unexpected telemetry: %+v", tel)
	}
	if !slices.Equal(tel.UnknownTLVs, []UnknownTLVView{{Tag: 0x10, Hex: "AB"}}) {
		t.Fatalf("unexpected unknown TLVs: %+v", tel.UnknownTLVs)
	}
	if device := s.Snapshot().Device; device.ProductName != "USBHost" || device.Descriptor.Transport.Kind != transport.KindSerial {
		t.Fatalf("unexpected device descriptor: %+v", device)
	}
	if dbg := s.Snapshot().Debug; !dbg.HasDeviceUptime || dbg.DeviceUptimeMs != 5000 || !dbg.HasFirmwareDropped || dbg.FirmwareEventsDropped != 3 {
		t.Fatalf("Debug state not synced: %+v", dbg)
	}

	// 2. 驱动列表、流开关、解锁、配置（含 0x67 警告）、清零、重探测。
	result, err := s.InvokeProductAction("driver_list", nil)
	drivers, ok := result.([]usbhost.DriverInfo)
	if err != nil || !ok || len(drivers) != 2 || drivers[0].Name != "ch34x" || drivers[1].Name != "cdc_acm" {
		t.Fatalf("drivers = %+v, %v", drivers, err)
	}
	if err := s.SetDebugStream(500, true, true); err != nil {
		t.Fatal(err)
	}
	if !s.Snapshot().Debug.TelemetryStreaming || s.Snapshot().Debug.StreamPeriodMs != 500 {
		t.Fatalf("stream state = %+v", s.Snapshot().Debug)
	}
	if _, err := s.UnlockDebug("UHAPP001"); err != nil {
		t.Fatal(err)
	}
	cfgRes, err := s.SetDebugConfig(usbhost.KeyUSBBaud, 460800)
	if err != nil || !slices.Equal(cfgRes.Warnings, []string{"baud_usb_exceeds_uart"}) || cfgRes.StoredValue != 460800 {
		t.Fatalf("SetDebugConfig = %+v, %v", cfgRes, err)
	}
	if err := s.ResetDebugConfig(); err != nil || !resetCfg {
		t.Fatalf("ResetDebugConfig err=%v reset=%v", err, resetCfg)
	}
	if err := s.ClearDebugStats(); err != nil || !clearedStats {
		t.Fatalf("ClearDebugStats err=%v cleared=%v", err, clearedStats)
	}
	if err := s.TriggerUSBReprobe(); err != nil || !reprobed {
		t.Fatalf("TriggerUSBReprobe err=%v reprobed=%v", err, reprobed)
	}

	// 3. 录制 RTCM 原始流 + 混流 EVT_LOG(带 uptime) 验收。
	recPath := filepath.Join(t.TempDir(), "capture.rtcm3")
	if err := s.startRTCMRecordingToPath(s.conn, recPath); err != nil {
		t.Fatal(err)
	}
	rtcFrame := makeRTCMTestFrame(1077)
	logWire, err := (dbg1.Frame{
		Command: dbg1.CmdEvtLog, Flags: dbg1.FlagEvent, Sequence: 1,
		Payload: []byte{2, 0x10, 0x27, 0x00, 0x00, 4, 'w', 'a', 'r', 'n'}, // uptime = 10000 ms
	}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	mixed := append(append([]byte(nil), rtcFrame[:3]...), logWire...)
	mixed = append(mixed, rtcFrame[3:]...)
	tr.Enqueue(fake.Step{Data: mixed})

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if snap := s.GetRTCMSnapshot(5); snap.TotalFrames >= 1 && s.Snapshot().Debug.DeviceUptimeMs == 10000 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	rtcmSnap := s.GetRTCMSnapshot(5)
	if rtcmSnap.TotalFrames != 1 || len(rtcmSnap.Types) != 1 || rtcmSnap.Types[0].Type != 1077 || !rtcmSnap.Recording {
		t.Fatalf("rtcmSnap = %+v", rtcmSnap)
	}
	recRes, err := s.StopRTCMRecording()
	if err != nil || recRes.BytesWritten != uint64(len(rtcFrame)) {
		t.Fatalf("StopRTCMRecording = %+v, %v", recRes, err)
	}
	saved, err := os.ReadFile(recPath)
	if err != nil || !bytes.Equal(saved, rtcFrame) {
		t.Fatalf("recorded bytes = %x, want %x (%v)", saved, rtcFrame, err)
	}
	if err := s.SetRTCMMonitorEnabled(false); err != nil || s.GetRTCMSnapshot(5).Enabled {
		t.Fatalf("SetRTCMMonitorEnabled(false) failed: %v", err)
	}
	if err := s.ResetRTCMStats(); err != nil || s.GetRTCMSnapshot(5).TotalFrames != 0 {
		t.Fatalf("ResetRTCMStats failed: %v", err)
	}
	// 验证日志条目携带设备 uptime。
	foundLog := false
	for _, entry := range s.ReadLogs(0).Entries {
		if entry.Text == "warn" && entry.HasUptime && entry.UptimeMs == 10000 && entry.Level == "WARN" {
			foundLog = true
		}
	}
	if !foundLog {
		t.Fatalf("device log with uptime not found: %+v", s.ReadLogs(0).Entries)
	}
}

func TestSLAMDebugTelemetryConfigAndRegistersFlow(t *testing.T) {
	candidate := core.Candidate{Product: testUSBProductID, Mode: product.ModeApp, VID: 0xcafe, PID: 2, SerialNumber: "SLAMAPP01"}
	control := fake.New(transport.Info{Kind: transport.KindUSB, VID: candidate.VID, PID: candidate.PID, SerialNumber: candidate.SerialNumber})
	control.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		switch req.Command {
		case fwup.CmdHello:
			return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: 0x18}))
		case fwup.CmdDeviceInfo:
			return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{}))
		case fwup.CmdProductConfigGet:
			return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(fwup.ProductConfig{
				Provisioned: true, DeviceSerial: "SLAMAPP01", HardwareVersion: "1.1", ApplicationPID: 2,
			}))
		default:
			return makeFWUPReply(t, req, fwup.StatusOK, nil)
		}
	})
	debug := fake.New(transport.Info{})
	debug.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		switch req.Command {
		case dbg1.CmdHello:
			caps := dbg1.CapTelemetry | dbg1.CapLogs | dbg1.CapConfig | dbg1.CapRegRead | dbg1.CapReboot | dbg1.CapStats
			body := []byte{1, 0, 0, 1}
			body = binary.LittleEndian.AppendUint32(body, caps)
			body = binary.LittleEndian.AppendUint16(body, 1)
			return makeDBG1Reply(t, req, dbg1.StatusOK, body)
		case dbg1.CmdStreamSet:
			return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
		case dbg1.CmdTelemetryGet:
			var body []byte
			body = append(body, 0x01, 4, 0x20, 0x4e, 0x00, 0x00) // uptime = 20000 ms
			body = append(body, 0x02, 4, 42, 0, 0, 0)            // loop_count = 42
			body = append(body, 0x10, 1, 0x0f)                   // all 4 power chips online
			body = append(body, 0x40, 4, 5, 0, 0, 0)             // dropped = 5
			body = append(body, 0x42, 4, 1, 0, 0, 0)             // i2c_recoveries = 1
			// Battery 0x50 (22 bytes)
			bat := make([]byte, 22)
			binary.LittleEndian.PutUint16(bat[2:4], 7800) // 7800 mV
			binary.LittleEndian.PutUint16(bat[4:6], 500)  // +500 mA
			binary.LittleEndian.PutUint16(bat[6:8], 2982) // 25.05 C
			binary.LittleEndian.PutUint16(bat[8:10], 85)  // 85%
			body = append(body, 0x50, 22)
			body = append(body, bat...)
			// Charger 0x12 (12 bytes)
			chg := make([]byte, 12)
			chg[0] = 0x08 // fast charge (bits 3:2 = 2)
			body = append(body, 0x12, 12)
			body = append(body, chg...)
			return makeDBG1Reply(t, req, dbg1.StatusOK, body)
		case dbg1.CmdConfigList:
			name := "charge_enable"
			entry := make([]byte, 22+len(name))
			binary.LittleEndian.PutUint16(entry[0:2], 1)
			entry[2] = uint8(dbg1.ValueBool)
			entry[3] = 7
			binary.LittleEndian.PutUint32(entry[8:12], 1)  // max
			binary.LittleEndian.PutUint32(entry[12:16], 1) // default
			binary.LittleEndian.PutUint32(entry[16:20], 1) // current
			entry[21] = uint8(len(name))
			copy(entry[22:], name)
			body := append([]byte{1, 1}, entry...)
			return makeDBG1Reply(t, req, dbg1.StatusOK, body)
		case dbg1.CmdConfigSet:
			return makeDBG1Reply(t, req, dbg1.StatusOK, req.Payload[2:])
		case dbg1.CmdRegRead:
			n := int(req.Payload[2])
			out := make([]byte, n)
			for i := range out {
				out[i] = byte(0xA0 + i)
			}
			return makeDBG1Reply(t, req, dbg1.StatusOK, out)
		default:
			return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
		}
	})

	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport { return control }, debug: debug}
	s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.detach() })
	res := s.Scan()
	if err := s.Connect(res.Devices[0].Key, 0, false); err != nil {
		t.Fatal(err)
	}

	tel, err := s.FetchTelemetry()
	if err != nil {
		t.Fatal(err)
	}
	view, ok := tel.Product.(*slam.TelemetryView)
	if !ok || view.PowerProbeMask != 0x0f || view.Battery0B == nil || view.Battery0B.VoltageMv != 7800 || view.Charger == nil || tel.DebugEventsDropped != 5 || tel.I2CRecoveries != 1 {
		t.Fatalf("unexpected SLAM telemetry: %+v", tel)
	}
	cfgs, err := s.ListDebugConfig()
	if err != nil || len(cfgs) != 1 || cfgs[0].Name != "charge_enable" {
		t.Fatalf("ListDebugConfig = %+v, %v", cfgs, err)
	}
	cfgRes, err := s.SetDebugConfig(1, 0)
	if err != nil || cfgRes.StoredValue != 0 || len(cfgRes.Warnings) != 0 {
		t.Fatalf("SetDebugConfig = %+v, %v", cfgRes, err)
	}
	if _, err := s.InvokeProductAction("driver_list", nil); err == nil || !strings.Contains(err.Error(), "backend.debug.actionUnsupported") {
		t.Fatalf("InvokeProductAction for unsupported product: %v", err)
	}
	regs, err := s.ReadDebugRegisters(0, 0x10, 4)
	if err != nil || len(regs.Bytes) != 4 || regs.Bytes[0] != 0xA0 || regs.Bytes[3] != 0xA3 {
		t.Fatalf("ReadDebugRegisters = %+v, %v", regs, err)
	}
	if _, err := s.ReadDebugRegisters(5, 0, 1); err == nil {
		t.Fatal("expected invalid register chip error")
	}
	// Verify hex helper sanity
	if hex.EncodeToString([]byte{0xA0}) != "a0" {
		t.Fatal("hex sanity")
	}
}

func TestProducts(t *testing.T) {
	descriptors := (&Service{}).Products()
	for _, p := range []struct {
		id   product.ID
		name string
		kind transport.Kind
	}{
		{slam.ID, "SLAM", transport.KindUSB},
		{usbhost.ID, "USBHost", transport.KindSerial},
	} {
		if !slices.ContainsFunc(descriptors, func(d product.Descriptor) bool {
			return d.ID == p.id && d.Name == p.name && d.Transport.Kind == p.kind
		}) {
			t.Errorf("missing product descriptor for %s: %+v", p.id, descriptors)
		}
	}
}
