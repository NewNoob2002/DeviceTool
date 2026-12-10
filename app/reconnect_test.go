package app

import (
	"context"
	"testing"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
)

func checkReconnectDelay(t *testing.T, ctx context.Context, delay, want time.Duration) {
	t.Helper()
	if delay != want {
		t.Errorf("reconnect delay = %s, want %s", delay, want)
	}
	deadline, ok := ctx.Deadline()
	if budget := time.Until(deadline); !ok || budget < want+15*time.Second || budget > want+16*time.Second {
		t.Errorf("reconnect budget = %s, want %s plus 16s", budget, want)
	}
}

func TestSwitchModeWaitsBeforeProbingSilentSerialApp(t *testing.T) {
	candidate := core.Candidate{Transport: transport.KindSerial, Port: "fake-uart", SerialNumber: "ADAPTER1",
		PossibleProducts: []product.ID{testSerialProductID}}
	boot, waited := true, false
	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
		isBoot := boot
		if !isBoot && !waited {
			t.Error("App connection opened before the reboot delay")
		}
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		tr.SetResponder(func(raw []byte) []fake.Step {
			if req, err := dbg1.DecodeFrame(raw); err == nil {
				return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
			}
			req, err := fwup.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			switch req.Command {
			case fwup.CmdHello:
				caps := fwup.CapProductConfig | fwup.CapReboot
				if isBoot {
					caps |= fwup.CapBootInstallMask
				}
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{
					MaxPayload: fwup.MaxPayload, Capabilities: caps,
				}))
			case fwup.CmdProductConfigGet:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(fwup.ProductConfig{
					Provisioned: true, DeviceSerial: "USBHOST1", HardwareVersion: "1.1",
				}))
			case fwup.CmdDeviceInfo:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{}))
			case fwup.CmdReboot:
				if !isBoot || fwup.RebootTarget(req.Payload[0]) != fwup.RebootApplication {
					t.Error("expected reboot from Boot to App")
				}
				boot = false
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
	s.waitFn = func(ctx context.Context, delay time.Duration) error {
		if boot || waited {
			t.Error("reboot delay must run once after REBOOT")
		}
		checkReconnectDelay(t, ctx, delay, time.Second)
		waited = true
		return nil
	}
	t.Cleanup(func() { _ = s.detach() })
	s.Scan()
	if err := s.Connect(key(candidate), 0, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SwitchMode(product.ModeApp); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Device; !waited || got == nil || got.SerialNumber != "USBHOST1" ||
		got.Mode != product.ModeApp || got.Candidate.Product != testSerialProductID {
		t.Fatalf("App reconnect = %+v, waited=%t", got, waited)
	}
}
