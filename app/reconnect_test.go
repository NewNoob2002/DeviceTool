package app

import (
	"context"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func TestReconnectUSBHostAppWithSilentSerialLink(t *testing.T) {
	candidate := core.Candidate{Product: product.USBHost, Port: "fake-uart"}
	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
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
				// 空闲 App 串口只在收到主动 HELLO 后应答。
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{
					MaxPayload: fwup.MaxPayload, Capabilities: fwup.CapProductConfig | fwup.CapReboot,
				}))
			case fwup.CmdProductConfigGet:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(fwup.ProductConfig{
					Provisioned: true, DeviceSerial: "USBHOST1", HardwareVersion: "1.1",
				}))
			case fwup.CmdDeviceInfo:
				return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{}))
			default:
				return makeFWUPReply(t, req, fwup.StatusUnsupportedCommand, nil)
			}
		})
		return tr
	}}
	s := &Service{client: core.New(backend, nil), ctx: t.Context()}
	t.Cleanup(func() { _ = s.detach() })
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	old := core.Device{Candidate: candidate, SerialNumber: "USBHOST1"}
	if err := s.reconnect(ctx, old, product.ModeApp); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Device; got == nil || got.SerialNumber != old.SerialNumber || got.Mode != product.ModeApp {
		t.Fatalf("App reconnect attached the wrong device: %+v", got)
	}
}
