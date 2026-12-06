package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func heartbeatReply(t *testing.T, raw []byte, mode product.Mode, serial string, infoStatus fwup.Status) []fake.Step {
	t.Helper()
	if req, err := dbg1.DecodeFrame(raw); err == nil {
		return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
	}
	req, err := fwup.DecodeFrame(raw)
	if err != nil {
		return []fake.Step{{Err: err}}
	}
	var body []byte
	status := fwup.StatusOK
	switch req.Command {
	case fwup.CmdHello:
		caps := fwup.CapProductConfig | fwup.CapReboot
		if mode == product.ModeBoot {
			caps |= fwup.CapBootInstallMask
		}
		body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload, Capabilities: caps})
	case fwup.CmdDeviceInfo:
		status = infoStatus
		if status == fwup.StatusOK {
			body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{})
		}
	case fwup.CmdProductConfigGet:
		body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{Provisioned: true, DeviceSerial: serial, HardwareVersion: "1.1"})
	case fwup.CmdAbort:
	default:
		status = fwup.StatusUnsupportedCommand
	}
	return makeFWUPReply(t, req, status, body)
}

func connectHeartbeatTest(t *testing.T, open func() transport.Transport) *Service {
	t.Helper()
	candidate := core.Candidate{Product: product.USBHost, Port: "fake-uart"}
	ctx, cancel := context.WithCancel(t.Context())
	s := &Service{client: core.New(upgradeBackend{candidate: candidate, open: open}, nil), ctx: ctx, stop: cancel, guardDir: t.TempDir()}
	t.Cleanup(func() { _ = s.ServiceShutdown() })
	s.candidates = []Candidate{{Candidate: candidate, Key: key(candidate)}}
	if err := s.Connect(key(candidate), 115200, false); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHeartbeatReconnectsAfterThreeConsecutiveFailures(t *testing.T) {
	link := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	link.SetResponder(func(raw []byte) []fake.Step {
		return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
	})
	var opens int
	var s *Service
	s = connectHeartbeatTest(t, func() transport.Transport {
		opens++
		if opens == 1 {
			return link
		}
		if s.Snapshot().Device != nil {
			t.Error("device state was still connected during reconnect")
		}
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		tr.SetResponder(func(raw []byte) []fake.Step {
			return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
		})
		return tr
	})
	good := func(raw []byte) []fake.Step {
		return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
	}
	bad := func(raw []byte) []fake.Step {
		if req, err := fwup.DecodeFrame(raw); err == nil && req.Command == fwup.CmdDeviceInfo {
			return []fake.Step{{Err: errors.New("offline")}}
		}
		return good(raw)
	}
	original := s.conn
	var state heartbeatState
	link.SetResponder(bad)
	s.checkHeartbeat(&state)
	link.SetResponder(good)
	s.checkHeartbeat(&state)
	if state.misses != 0 {
		t.Fatalf("successful probe left %d misses", state.misses)
	}
	link.SetResponder(bad)
	for range heartbeatMisses - 1 {
		s.checkHeartbeat(&state)
		if s.conn != original || s.Snapshot().Device == nil {
			t.Fatal("heartbeat disconnected before the threshold")
		}
	}
	s.checkHeartbeat(&state)
	if opens != 2 || s.conn == original || s.Snapshot().Device == nil {
		t.Fatalf("heartbeat did not reconnect, opens = %d", opens)
	}
}

func TestHeartbeatRefreshesModeAndSerial(t *testing.T) {
	for _, tc := range []struct {
		mode   product.Mode
		serial string
	}{
		{product.ModeBoot, "USBHOST1"},
		{product.ModeApp, "USBHOST2"},
	} {
		t.Run(string(tc.mode)+"/"+tc.serial, func(t *testing.T) {
			var opens int
			first := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
			first.SetResponder(func(raw []byte) []fake.Step {
				return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
			})
			s := connectHeartbeatTest(t, func() transport.Transport {
				opens++
				if opens == 1 {
					return first
				}
				tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
				tr.SetResponder(func(raw []byte) []fake.Step { return heartbeatReply(t, raw, tc.mode, tc.serial, fwup.StatusOK) })
				return tr
			})
			var reset bool
			first.SetResponder(func(raw []byte) []fake.Step {
				status := fwup.StatusOK
				if req, err := fwup.DecodeFrame(raw); !reset && tc.mode != product.ModeApp && err == nil && req.Command == fwup.CmdDeviceInfo {
					reset = true
					status = fwup.StatusInvalidState
				}
				return heartbeatReply(t, raw, tc.mode, tc.serial, status)
			})
			s.checkHeartbeat(&heartbeatState{})
			if d := s.Snapshot().Device; opens != 2 || d == nil || d.Mode != tc.mode || d.SerialNumber != tc.serial {
				t.Fatalf("opens=%d snapshot=%+v", opens, d)
			}
		})
	}
}

func TestHeartbeatPausesAndStopsOnShutdown(t *testing.T) {
	link := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	link.SetResponder(func(raw []byte) []fake.Step {
		return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
	})
	s := connectHeartbeatTest(t, func() transport.Transport { return link })
	for _, action := range []string{"正在安装", "正在切换设备模式", "正在等待设备重连"} {
		end, err := s.begin(action)
		if err != nil {
			t.Fatal(err)
		}
		before := len(link.Sent())
		s.checkHeartbeat(&heartbeatState{})
		end()
		if len(link.Sent()) != before {
			t.Fatalf("heartbeat sent during %s", action)
		}
	}
	entered := make(chan struct{}, 1)
	canceled := make(chan struct{})
	link.SetOnSend(func(ctx context.Context, raw []byte) error {
		if req, err := fwup.DecodeFrame(raw); err == nil && req.Command == fwup.CmdDeviceInfo {
			entered <- struct{}{}
			<-ctx.Done()
			close(canceled)
			return ctx.Err()
		}
		return nil
	})
	s.startHeartbeat(time.Millisecond)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("heartbeat did not send after operation ended")
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.heartbeatDone:
	default:
		t.Fatal("heartbeat loop still running")
	}
	select {
	case <-canceled:
	default:
		t.Fatal("heartbeat request still running")
	}
}
