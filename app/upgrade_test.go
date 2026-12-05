package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/image"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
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
	candidate := core.Candidate{Product: product.SLAM, Mode: product.ModeBoot, SerialNumber: "SLAM1", VID: 0xcafe, PID: 1}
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
	if err := reopened.Install(); err == nil || !strings.Contains(err.Error(), "请先核对前一次升级结果") || commitCount != 1 {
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
		if got := s.Snapshot().Upgrade; got.Status != unknown || !strings.Contains(got.Message, "版本号相同") {
			t.Fatalf("matching version resolved an unknown same-version COMMIT: %+v", got)
		}
		if err := s.ClearUpgradeGuard("WRONG"); err == nil {
			t.Fatal("wrong serial allowed clear")
		}
		if err := s.Install(); err == nil || !strings.Contains(err.Error(), "请先核对前一次升级结果") {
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
		if got := s.Snapshot().Upgrade; got.Status != unknown || !strings.Contains(got.Message, "无法读取") {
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
		if entry.Level == "WARN" && strings.Contains(entry.Text, text) {
			return true
		}
	}
	return false
}
