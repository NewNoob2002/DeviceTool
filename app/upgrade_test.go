package app

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devicetool/core"
	"devicetool/core/framing"
	"devicetool/core/image"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater/esprom"
	"devicetool/internal/esptest"
	"devicetool/products/extspeaker"
)

type upgradeBackend struct {
	candidate core.Candidate
	open      func() transport.Transport
	debug     *fake.Transport
}

func (b upgradeBackend) Discover(context.Context) ([]core.Candidate, error) {
	return []core.Candidate{b.candidate}, nil
}

func (b upgradeBackend) Open(_ context.Context, _ core.Candidate, kind framing.Kind, _ int) (transport.Transport, error) {
	if kind == framing.KindDBG1 && b.debug != nil {
		return b.debug, nil
	}
	if kind != framing.KindFWUP {
		return nil, os.ErrNotExist
	}
	return b.open(), nil
}

type closeErrorTransport struct {
	*fake.Transport
}

func (tr closeErrorTransport) Close() error {
	return errors.Join(tr.Transport.Close(), errors.New("fake close failure"))
}

func TestLostCommitBlocksInstallAfterReopen(t *testing.T) {
	encoded, err := os.ReadFile("../core/image/testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := image.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	meta := parsed.Meta
	info := fwup.DeviceInfoResponse{
		HardwareID: meta.HardwareID, BoardID: meta.BoardID, BoardRevision: meta.BoardRevision,
		ImageCapacity: 196608, ApplicationVersion: fwup.Version{Major: 99},
	}
	candidate := core.Candidate{Product: testUSBProductID, Mode: product.ModeBoot, SerialNumber: "SLAM1", VID: 0xcafe, PID: 1}
	commitCount := 0
	slotInfo, closeFailure := false, false
	backend := &upgradeBackend{candidate: candidate, open: func() transport.Transport {
		tr := fake.New(transport.Info{Kind: transport.KindUSB, VID: candidate.VID, PID: candidate.PID, SerialNumber: candidate.SerialNumber})
		tr.SetResponder(func(raw []byte) []fake.Step {
			req, err := fwup.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			var body []byte
			switch req.Command {
			case fwup.CmdHello:
				caps := fwup.CapBootInstallMask | fwup.CapProductConfig
				if slotInfo {
					caps |= fwup.CapSlotInfo
				}
				body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload,
					Capabilities: caps})
			case fwup.CmdSlotInfo:
				body = fwup.EncodeSlotInfoResponse(fwup.SlotInfoResponse{})
			case fwup.CmdProductConfigGet:
				body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{Provisioned: true, DeviceSerial: "SLAM1", HardwareVersion: "1.1"})
			case fwup.CmdDeviceInfo:
				body = fwup.EncodeDeviceInfoResponse(info)
			case fwup.CmdData:
				next := binary.LittleEndian.Uint32(req.Payload) + uint32(len(req.Payload)-4)
				body = binary.LittleEndian.AppendUint32(nil, next)
			case fwup.CmdEnd:
				body = binary.LittleEndian.AppendUint32(nil, uint32(len(data)))
				body = binary.LittleEndian.AppendUint32(body, framing.CRC32(data))
			case fwup.CmdCommit:
				commitCount++
				return []fake.Step{{Err: context.DeadlineExceeded}}
			}
			response, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			wire, err := response.Encode()
			return []fake.Step{{Data: wire, Err: err}}
		})
		if closeFailure {
			return closeErrorTransport{tr}
		}
		return tr
	}}
	guardDir := t.TempDir()
	open := func(t *testing.T) *Service {
		t.Helper()
		s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: guardDir}
		t.Cleanup(func() { _ = s.detach() })
		res := s.Scan()
		if len(res.Devices) != 1 {
			t.Fatalf("unexpected discovery: %+v", res)
		}
		if err := s.Connect(res.Devices[0].Key, 0, false); err != nil {
			t.Fatal(err)
		}
		return s
	}
	prepared := &firmware{bytes: data, preview: ImagePreview{Size: len(data), Version: meta.Version.String(),
		HardwareID: meta.HardwareID, BoardID: meta.BoardID, BoardRevision: meta.BoardRevision}}
	s := open(t)
	s.prepared = prepared
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot(); got.Upgrade.Status != unknown || got.Device != nil || commitCount != 1 {
		t.Fatalf("lost COMMIT: upgrade=%+v connected=%v COMMITs=%d", got.Upgrade, got.Device != nil, commitCount)
	}

	reopened := open(t)
	if err := reopened.VerifyUpgrade(); err != nil {
		t.Fatal(err)
	}
	if got := reopened.Snapshot().Upgrade; got.Status != unknown || got.Target != meta.Version.String() {
		t.Fatalf("Boot without SLOT_INFO cleared guard: %+v", got)
	}
	if err := reopened.Install(); err == nil || err.Error() != `i18n:["backend.upgrade.verifyPrevious"]` || commitCount != 1 {
		t.Fatalf("repeat upgrade: error=%v COMMITs=%d", err, commitCount)
	}
	if err := reopened.Disconnect(); err != nil {
		t.Fatal(err)
	}
	candidate.Mode, candidate.PID = product.ModeApp, 2
	backend.candidate = candidate
	if err := reopened.VerifyUpgrade(); err != nil {
		t.Fatal(err)
	}
	if got := reopened.Snapshot().Upgrade; got.Status != unknown || got.Observed != info.ApplicationVersion.String() {
		t.Fatalf("old App without slot evidence cleared guard: %+v", got)
	}
	if err := reopened.Disconnect(); err != nil {
		t.Fatal(err)
	}
	info.ApplicationVersion = meta.Version
	if err := reopened.VerifyUpgrade(); err != nil {
		t.Fatal(err)
	}
	if got := reopened.Snapshot().Upgrade; got.Status != verified || got.Observed != meta.Version.String() {
		t.Fatalf("target App did not clear guard: %+v", got)
	}
	if _, err := os.Stat(reopened.guardPath(reopened.conn.Device())); !os.IsNotExist(err) {
		t.Fatalf("verified guard remains: %v", err)
	}
	if err := reopened.Disconnect(); err != nil {
		t.Fatal(err)
	}

	t.Run("same version requires explicit confirmation", func(t *testing.T) {
		candidate.Mode, candidate.PID = product.ModeBoot, 1
		backend.candidate = candidate
		closeFailure = true
		s := open(t)
		closeFailure = false
		s.prepared = prepared
		if err := s.Install(); err != nil {
			t.Fatalf("detach error escaped unknown COMMIT state: %v", err)
		}
		if got := s.Snapshot(); got.Upgrade.Status != unknown || got.Device != nil || commitCount != 2 {
			t.Fatalf("same-version COMMIT: upgrade=%+v connected=%v COMMITs=%d", got.Upgrade, got.Device != nil, commitCount)
		}
		if !hasWarning(s, "fake close failure") {
			t.Fatal("detach failure missing from WARN log")
		}
		if err := s.ClearUpgradeGuard("SLAM1"); err == nil {
			t.Fatal("disconnected device allowed clear")
		}
		candidate.Mode, candidate.PID = product.ModeApp, 2
		backend.candidate = candidate
		s = open(t)
		if err := s.VerifyUpgrade(); err != nil {
			t.Fatal(err)
		}
		if got := s.Snapshot().Upgrade; got.Status != unknown || got.Message != `i18n:["backend.upgrade.sameVersion"]` {
			t.Fatalf("matching version resolved an unknown same-version COMMIT: %+v", got)
		}
		if err := s.ClearUpgradeGuard("WRONG"); err == nil {
			t.Fatal("wrong serial allowed clear")
		}
		if err := s.Install(); err == nil || err.Error() != `i18n:["backend.upgrade.verifyPrevious"]` {
			t.Fatalf("wrong serial lifted install block: %v", err)
		}
		if err := s.ClearUpgradeGuard("SLAM1"); err != nil {
			t.Fatal(err)
		}
		if got := s.Snapshot().Upgrade; got.Status != "" || !hasWarning(s, "SLAM1 的升级核对记录") {
			t.Fatalf("manual clear state=%+v, logs=%+v", got, s.ReadLogs(0))
		}
		if err := s.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if got := open(t).Snapshot().Upgrade; got.Status != "" {
			t.Fatalf("manual clear did not survive reconnect: %+v", got)
		}
	})

	t.Run("unreadable record remains blocked until removal succeeds", func(t *testing.T) {
		path := reopened.guardPath(*reopened.reconnectFrom)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		child := path + "/invalid"
		if err := os.WriteFile(child, nil, 0600); err != nil {
			t.Fatal(err)
		}
		s := open(t)
		if got := s.Snapshot().Upgrade; got.Status != unknown || got.Message != `i18n:["backend.upgrade.guardUnreadable"]` {
			t.Fatalf("unreadable record did not block: %+v", got)
		}
		if err := s.ClearUpgradeGuard("SLAM1"); err == nil || !blocksInstall(s.Snapshot().Upgrade.Status) || hasWarning(s, "用户手动清除") {
			t.Fatalf("failed removal changed guard state or logged success: %v", err)
		}
		if err := os.Remove(child); err != nil {
			t.Fatal(err)
		}
		if err := s.ClearUpgradeGuard("SLAM1"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unreadable record remains after clear: %v", err)
		}
	})

	t.Run("slot evidence applies only to its source device", func(t *testing.T) {
		candidate.Mode, candidate.PID = product.ModeBoot, 1
		backend.candidate = candidate
		slotInfo = true
		path := reopened.guardPath(*reopened.reconnectFrom)
		if err := writeGuard(path, upgradeGuard{Before: info.ApplicationVersion.String(), Target: "2.0.0"}); err != nil {
			t.Fatal(err)
		}
		s := open(t)
		if err := s.VerifyUpgrade(); err != nil {
			t.Fatal(err)
		}
		source := s.noPendingSerial
		if err := s.Disconnect(); err != nil {
			t.Fatal(err)
		}
		candidate.Mode, candidate.PID = product.ModeApp, 2
		backend.candidate = candidate
		s.noPendingSerial = "ANOTHER-DEVICE"
		if err := s.VerifyUpgrade(); err != nil {
			t.Fatal(err)
		}
		if got := s.Snapshot().Upgrade; got.Status != unknown {
			t.Fatalf("foreign slot evidence lifted install block: %+v", got)
		}
		s.noPendingSerial = source
		if err := s.VerifyUpgrade(); err != nil {
			t.Fatal(err)
		}
		if got := s.Snapshot().Upgrade; got.Status != retryable {
			t.Fatalf("original device slot evidence did not lift install block: %+v", got)
		}
	})
}

func hasWarning(s *Service, text string) bool {
	for _, entry := range s.ReadLogs(0).Entries {
		if entry.Level == "WARN" && strings.Contains(plainMessage(entry.Text), text) {
			return true
		}
	}
	return false
}

func TestUpgradeEightStepPipelineFromAppAndBoot(t *testing.T) {
	encoded, err := os.ReadFile("../core/image/testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := image.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	meta := parsed.Meta
	oldVersion := fwup.Version{Major: 0, Minor: 9, Revision: 0}

	runFlow := func(t *testing.T, startInApp, serialLink bool) UpgradeState {
		t.Helper()
		mode := product.ModeBoot
		pid := uint16(1)
		appVer := oldVersion
		if startInApp {
			mode = product.ModeApp
			pid = 2
		}
		commitCount, waits := 0, 0
		candidate := core.Candidate{Product: testUSBProductID, Mode: mode, SerialNumber: "PIPELINE1", VID: 0xcafe, PID: pid}
		rate := 0
		if serialLink {
			candidate = core.Candidate{Transport: transport.KindSerial, Mode: mode, Port: "fake-uart", SerialNumber: "ADAPTER",
				PossibleProducts: []product.ID{testSerialProductID}}
			rate = 115200
		}
		var backend *upgradeBackend
		backend = &upgradeBackend{
			candidate: candidate,
			open: func() transport.Transport {
				if serialLink && commitCount > 0 && waits == 0 {
					t.Error("serial reconnect opened before the post-install delay")
				}
				curMode := backend.candidate.Mode
				tr := fake.New(transport.Info{
					Kind: candidate.TransportKind(), VID: backend.candidate.VID, PID: backend.candidate.PID,
					SerialNumber: backend.candidate.SerialNumber, BaudRate: rate,
				})
				tr.SetResponder(func(raw []byte) []fake.Step {
					if req, err := dbg1.DecodeFrame(raw); err == nil {
						return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
					}
					req, err := fwup.DecodeFrame(raw)
					if err != nil {
						return []fake.Step{{Err: err}}
					}
					var body []byte
					switch req.Command {
					case fwup.CmdHello:
						caps := fwup.CapProductConfig | fwup.CapReboot
						if curMode == product.ModeBoot {
							caps |= fwup.CapBootInstallMask
						}
						body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload, Capabilities: caps})
					case fwup.CmdProductConfigGet:
						body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{Provisioned: true, DeviceSerial: "PIPELINE1", HardwareVersion: "1.1"})
					case fwup.CmdDeviceInfo:
						body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
							HardwareID: meta.HardwareID, BoardID: meta.BoardID, BoardRevision: meta.BoardRevision,
							ImageCapacity: 196608, ApplicationVersion: appVer,
						})
					case fwup.CmdReboot:
						if len(req.Payload) == 1 && fwup.RebootTarget(req.Payload[0]) == fwup.RebootRecovery {
							backend.candidate.Mode = product.ModeBoot
							backend.candidate.PID = 1
						} else {
							backend.candidate.Mode = product.ModeApp
							backend.candidate.PID = 2
						}
					case fwup.CmdData:
						next := binary.LittleEndian.Uint32(req.Payload) + uint32(len(req.Payload)-4)
						body = binary.LittleEndian.AppendUint32(nil, next)
					case fwup.CmdEnd:
						body = binary.LittleEndian.AppendUint32(nil, uint32(len(data)))
						body = binary.LittleEndian.AppendUint32(body, framing.CRC32(data))
					case fwup.CmdCommit:
						commitCount++
						// 模拟 Boot 提交并交换完成后重枚举为新版本 App。
						backend.candidate.Mode = product.ModeApp
						backend.candidate.PID = 2
						appVer = meta.Version
					}
					response, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
					if err != nil {
						return []fake.Step{{Err: err}}
					}
					wire, err := response.Encode()
					return []fake.Step{{Data: wire, Err: err}}
				})
				return tr
			},
		}

		s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
		s.waitFn = func(ctx context.Context, delay time.Duration) error {
			if !serialLink || commitCount != 1 {
				t.Error("unexpected post-install reconnect delay")
			}
			checkReconnectDelay(t, ctx, delay, 8*time.Second)
			waits++
			return nil
		}
		t.Cleanup(func() { _ = s.detach() })
		res := s.Scan()
		if len(res.Devices) != 1 {
			t.Fatalf("unexpected scan: %+v", res)
		}
		if err := s.Connect(res.Devices[0].Key, 0, false); err != nil {
			t.Fatal(err)
		}
		s.prepared = &firmware{bytes: data, preview: ImagePreview{
			Name: "app.bin", Size: len(data), Version: meta.Version.String(),
			HardwareID: meta.HardwareID, BoardID: meta.BoardID, BoardRevision: meta.BoardRevision,
		}}
		if err := s.Install(); err != nil {
			t.Fatalf("Install failed: %v", err)
		}
		if commitCount != 1 {
			t.Fatalf("COMMIT count = %d, want 1", commitCount)
		}
		if serialLink && waits != 1 || !serialLink && waits != 0 {
			t.Fatalf("post-install wait count = %d for serial=%t", waits, serialLink)
		}
		return s.Snapshot().Upgrade
	}

	t.Run("from App traverses all 8 steps", func(t *testing.T) {
		up := runFlow(t, true, false)
		if up.Status != verified || !up.StartedInApp || up.Step != StepReconnectApp || up.Observed != meta.Version.String() {
			t.Fatalf("unexpected App upgrade result: %+v", up)
		}
		seen := map[UpgradeStep]bool{}
		for _, entry := range up.Logs {
			seen[entry.Step] = true
		}
		for _, want := range []UpgradeStep{
			StepPrepareApp, StepEnterRecovery, StepConnectBoot, StepVerifyBoot,
			StepBegin, StepTransfer, StepVerifyCommit, StepReconnectApp,
		} {
			if !seen[want] {
				t.Errorf("missing upgrade log for step %q; logs=%+v", want, up.Logs)
			}
		}
	})

	t.Run("from Boot skips steps 1-3", func(t *testing.T) {
		up := runFlow(t, false, false)
		if up.Status != verified || up.StartedInApp || up.Step != StepReconnectApp {
			t.Fatalf("unexpected Boot upgrade result: %+v", up)
		}
		seen := map[UpgradeStep]bool{}
		for _, entry := range up.Logs {
			seen[entry.Step] = true
		}
		for _, skipped := range []UpgradeStep{StepPrepareApp, StepEnterRecovery, StepConnectBoot} {
			if seen[skipped] {
				t.Errorf("Boot-entry upgrade should skip step %q; logs=%+v", skipped, up.Logs)
			}
		}
		for _, want := range []UpgradeStep{StepVerifyBoot, StepBegin, StepTransfer, StepVerifyCommit, StepReconnectApp} {
			if !seen[want] {
				t.Errorf("missing Boot-entry upgrade log for step %q; logs=%+v", want, up.Logs)
			}
		}
	})

	t.Run("serial waits for swap after COMMIT", func(t *testing.T) {
		up := runFlow(t, false, true)
		if up.Status != verified || up.Observed != meta.Version.String() {
			t.Fatalf("unexpected serial upgrade result: %+v", up)
		}
	})
}

type directUpgradeBackend struct {
	candidate core.Candidate
	open      func(core.Candidate, framing.Kind, int) (transport.Transport, error)
}

func (b directUpgradeBackend) Discover(context.Context) ([]core.Candidate, error) {
	return []core.Candidate{b.candidate}, nil
}

func (b directUpgradeBackend) Open(_ context.Context, c core.Candidate, kind framing.Kind, baud int) (transport.Transport, error) {
	return b.open(c, kind, baud)
}

func TestDirectFirmwareChooseInstallReconnect(t *testing.T) {
	for _, tc := range []struct{ name, observed, status string }{
		{"target running", "2.5.0", verified},
		{"version unreadable", "", verified},
		{"other version running", "2.4.0", failed},
	} {
		t.Run(tc.name, func(t *testing.T) { testDirectFirmwareInstall(t, tc.observed, tc.status) })
	}
}

// romResponder 模拟 ROM 下载模式。ops 记录除寄存器读写外的命令，flash 按写入地址保存原始数据。
func romResponder(ops *[]byte, flash map[uint32][]byte) func([]byte) []fake.Step {
	var base uint32
	return func(raw []byte) []fake.Step {
		var d esprom.SLIPDecoder
		frames := d.Feed(raw)
		if len(frames) != 1 || len(frames[0]) < 8 {
			return []fake.Step{{Err: fmt.Errorf("invalid ROM packet %x", raw)}}
		}
		op, data := frames[0][1], frames[0][8:]
		if op != esprom.OpReadReg && op != esprom.OpWriteReg {
			*ops = append(*ops, op)
		}
		var value uint32
		var body []byte
		switch op {
		case esprom.OpReadReg:
			value = esptest.Register(binary.LittleEndian.Uint32(data))
		case esprom.OpFlashBegin, esprom.OpFlashDeflBegin:
			base = binary.LittleEndian.Uint32(data[12:])
			flash[base] = nil
		case esprom.OpFlashData, esprom.OpFlashDeflData:
			flash[base] = append(flash[base], data[16:]...)
		case esprom.OpSPIFlashMD5:
			offset, size := binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[4:])
			if z, err := zlib.NewReader(bytes.NewReader(flash[offset])); err == nil {
				if flash[offset], err = io.ReadAll(z); err != nil {
					return []fake.Step{{Err: err}}
				}
			}
			if uint32(len(flash[offset])) != size {
				return []fake.Step{{Err: fmt.Errorf("wrong verify range 0x%x+0x%x", offset, size)}}
			}
			body = fmt.Appendf(nil, "%x", md5.Sum(flash[offset]))
		}
		res := binary.LittleEndian.AppendUint16([]byte{1, op}, uint16(len(body)+4))
		res = binary.LittleEndian.AppendUint32(res, value)
		res = append(append(res, body...), 0, 0, 0, 0)
		wire := esprom.EncodeSLIP(res)
		if op == esprom.OpSync {
			wire = bytes.Repeat(wire, 8)
		}
		return []fake.Step{{Data: wire}}
	}
}

func testDirectFirmwareInstall(t *testing.T, observed, wantStatus string) {
	data := esptest.App("2.5.0", "external_speak", nil)
	dir := t.TempDir()
	path := filepath.Join(dir, "speaker.bin")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	candidate := core.Candidate{Product: extspeaker.ID, Port: "fake-serial", Transport: transport.KindSerial}
	hello, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{
		Major: dbg1.VersionMajor, Minor: dbg1.VersionMinor, MaxPayload: dbg1.MaxPayload,
		Capabilities: dbg1.CapTelemetry | extspeaker.CapFirmwareSlots, ProductID: string(extspeaker.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	var opened []*fake.Transport
	var ops []byte
	b := directUpgradeBackend{candidate: candidate, open: func(c core.Candidate, kind framing.Kind, baud int) (transport.Transport, error) {
		if c.Port != candidate.Port || c.Product != candidate.Product || kind != framing.KindDBG1 || baud != 115200 {
			t.Fatalf("wrong port opened: %+v kind=%v baud=%v", c, kind, baud)
		}
		if n := len(opened); n != 0 && !errors.Is(opened[n-1].Send(t.Context(), nil), transport.ErrClosed) {
			t.Fatal("previous transport still open")
		}
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: baud})
		opened = append(opened, tr)
		if len(opened) == 2 {
			tr.SetResponder(romResponder(&ops, map[uint32][]byte{}))
		} else {
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := dbg1.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				var body []byte
				switch req.Command {
				case dbg1.CmdHello:
					body = hello
				case extspeaker.CmdFirmwareSlotsGet:
					running := "2.4.0"
					if len(opened) > 2 {
						running = observed
					}
					valid := byte(0)
					if running != "" {
						valid = 1
					}
					body = append([]byte{1, 0, 2, valid, byte(len(running))}, running...)
					body = append(body, 1, 5)
					body = append(body, "2.3.0"...)
				case dbg1.CmdTelemetryGet:
					body = []byte{extspeaker.TagBTIdentity, 8, 0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 1, 'S'}
				default:
					return []fake.Step{{Err: fmt.Errorf("unexpected DBG1 command %v", req.Command)}}
				}
				return makeDBG1Reply(t, req, dbg1.StatusOK, body)
			})
		}
		return tr, nil
	}}
	var waits []time.Duration
	s := &Service{client: core.New(b, nil), ctx: t.Context(), guardDir: dir,
		chooseFirmwareFile: func(_, _ string) (string, error) { return path, nil },
		waitFn: func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			return nil
		},
	}
	t.Cleanup(func() { _ = s.detach() })
	found := s.Scan()
	if len(found.Devices) != 1 {
		t.Fatalf("discovery = %+v", found)
	}
	if err := s.Connect(found.Devices[0].Key, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := s.ChooseFirmware(); err != nil {
		t.Fatal(err)
	}
	before := s.Snapshot()
	if before.Info != nil || before.Config != nil || before.Device.SerialNumber != "12:34:56:78:9A:BC" ||
		before.Image == nil || before.Image.Name != "speaker.bin" || before.Image.Format != "esp32-app" ||
		before.Image.ProjectName != "external_speak" || before.Image.Version != "2.5.0" || before.Image.FlashOffset != 0x10000 {
		t.Fatalf("before = %+v, image = %+v", before, before.Image)
	}
	wantSlots := []product.FirmwareSlot{{Name: "ota_0", Running: true, Version: "2.4.0"}, {Name: "ota_1", Version: "2.3.0"}}
	if before.Firmware == nil || before.Firmware.Current != "2.4.0" || before.FirmwareError != "" || !slices.Equal(before.Firmware.Slots, wantSlots) {
		t.Fatalf("firmware = %+v, err = %q", before.Firmware, before.FirmwareError)
	}
	if err := s.Install(); (err != nil) != (wantStatus == failed) {
		t.Fatal(err)
	}
	after := s.Snapshot()
	wantOps := []byte{esprom.OpSync, esprom.OpSPIAttach, esprom.OpSPISetParams, esprom.OpChangeBaud,
		esprom.OpFlashBegin, esprom.OpFlashData, esprom.OpFlashData, esprom.OpFlashData, esprom.OpFlashData,
		esprom.OpFlashData, esprom.OpFlashData, esprom.OpFlashData, esprom.OpFlashData,
		esprom.OpFlashDeflBegin, esprom.OpFlashDeflData, esprom.OpSPIFlashMD5, esprom.OpSPIFlashMD5}
	if len(opened) != 3 || !slices.Equal(ops, wantOps) || !slices.Equal(waits, []time.Duration{2500 * time.Millisecond}) {
		t.Fatalf("opened=%d ops=%x waits=%v", len(opened), ops, waits)
	}
	if after.Upgrade.Status != wantStatus || after.Upgrade.Before != "2.4.0" || after.Upgrade.Target != "2.5.0" || after.Upgrade.Observed != observed || after.Upgrade.Sent != len(data) || after.Upgrade.Step != StepReconnectApp ||
		len(after.Upgrade.Logs) != 8 || !after.Upgrade.DirectFlash || after.Device == nil ||
		after.Device.SerialNumber != before.Device.SerialNumber || after.Telemetry == nil || after.CanCancel {
		t.Fatalf("after = %+v, upgrade = %+v", after, after.Upgrade)
	}
}
