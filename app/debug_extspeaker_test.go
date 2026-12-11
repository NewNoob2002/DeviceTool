package app

import (
	"errors"
	"testing"

	"devicetool/core"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/products/extspeaker"
)

func TestExtSpeakerDebugInChargeOnlyMode(t *testing.T) {
	candidate := core.Candidate{Product: extspeaker.ID, Port: "fake-speaker", SerialNumber: "SPK1"}
	hello, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{
		Major: 1, MaxPayload: 256, TelemetryVersion: 1, ProductID: string(extspeaker.ID),
		Capabilities: dbg1.CapTelemetry | dbg1.CapConfig | dbg1.CapRegRead,
	})
	if err != nil {
		t.Fatal(err)
	}
	tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		switch req.Command {
		case dbg1.CmdHello:
			return makeDBG1Reply(t, req, dbg1.StatusOK, hello)
		case dbg1.CmdTelemetryGet:
			return makeDBG1Reply(t, req, dbg1.StatusOK, []byte{extspeaker.TagSpeakerState, 5, 1, 0, 0, 60, 0})
		case dbg1.CmdConfigSet, dbg1.CmdConfigReset, extspeaker.CmdTestTone, extspeaker.CmdBTScanStart:
			return makeDBG1Reply(t, req, dbg1.StatusDeviceError, nil)
		case dbg1.CmdRegRead:
			if req.Payload[1] == 1 {
				return makeDBG1Reply(t, req, dbg1.StatusDeviceError, nil)
			}
			return makeDBG1Reply(t, req, dbg1.StatusOK, []byte{0x17})
		case extspeaker.CmdBTScanStop:
			return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
		default:
			return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
		}
	})
	backend := upgradeBackend{candidate: candidate, debug: tr}
	s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.detach() })
	found := s.Scan()
	if len(found.Devices) != 1 {
		t.Fatalf("discovery = %+v", found)
	}
	if err := s.Connect(found.Devices[0].Key, 115200, false); err != nil {
		t.Fatal(err)
	}
	snap, err := s.FetchTelemetry()
	if err != nil {
		t.Fatal(err)
	}
	view, ok := snap.Product.(*extspeaker.TelemetryView)
	if !ok || view.Speaker == nil || view.Speaker.Mode != 1 || view.Speaker.AudioReady || view.Speaker.Volume != 60 {
		t.Fatalf("unexpected charge-only telemetry: %+v", snap.Product)
	}

	for _, tc := range []struct {
		name    string
		command dbg1.Command
		key     string
		run     func() error
	}{
		{"debug config", dbg1.CmdConfigSet, "backend.speaker.normalModeRequired", func() error {
			_, err := s.SetDebugConfig(1, 60)
			return err
		}},
		{"speaker volume", dbg1.CmdConfigSet, "backend.speaker.normalModeRequired", func() error {
			_, err := s.InvokeProductAction("set_volume", map[string]any{"volume": 60})
			return err
		}},
		{"reset config", dbg1.CmdConfigReset, "backend.speaker.normalModeRequired", s.ResetDebugConfig},
		{"test tone", extspeaker.CmdTestTone, "backend.speaker.testToneRejected", func() error {
			_, err := s.InvokeProductAction("test_tone", map[string]any{"tone": 1})
			return err
		}},
		{"start scan", extspeaker.CmdBTScanStart, "backend.speaker.scanStartRejected", func() error {
			_, err := s.InvokeProductAction("bt_scan_start", nil)
			return err
		}},
		{"charger read", dbg1.CmdRegRead, "backend.speaker.chargerReadFailed", func() error {
			_, err := s.ReadDebugRegisters(0, 1, 1)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.run()
			var devErr *dbg1.DeviceError
			if !errors.As(err, &devErr) || devErr.Status != dbg1.StatusDeviceError || devErr.Command != tc.command {
				t.Fatalf("device error lost: %v", err)
			}
			if want := i18nMessage(tc.key, messageArgs{"error": devErr.Error()}); err.Error() != want {
				t.Fatalf("error = %v, want %s", err, want)
			}
		})
	}

	if _, err := s.InvokeProductAction("bt_scan_stop", nil); err == nil ||
		err.Error() != (&dbg1.DeviceError{Command: extspeaker.CmdBTScanStop, Status: dbg1.StatusLocked}).Error() {
		t.Fatalf("non-DEVICE_ERROR status changed: %v", err)
	}
	if _, err := s.SetDebugConfig(1, 101); err == nil ||
		err.Error() != i18nMessage("backend.debug.actionRange", messageArgs{"arg": "audio.volume", "min": 0, "max": 100}) {
		t.Fatalf("volume range error = %v", err)
	}
	if _, err := s.ReadDebugRegisters(0, 0x0b, 2); err == nil ||
		err.Error() != i18nMessage("backend.speaker.chargerRegisterRange", nil) {
		t.Fatalf("charger range error = %v", err)
	}
	if result, err := s.ReadDebugRegisters(0, 0, 1); err != nil || len(result.Bytes) != 1 || result.Bytes[0] != 0x17 {
		t.Fatalf("valid charger read = %+v, %v", result, err)
	}
}
