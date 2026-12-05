package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func TestReconnectEnablesLogsAfterInfoContextExpires(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	candidate := core.Candidate{Product: product.SLAM, Mode: product.ModeApp, VID: 0xcafe, PID: 8, SerialNumber: "SLAM1"}
	control := fake.New(transport.Info{Kind: transport.KindUSB, VID: candidate.VID, PID: candidate.PID, SerialNumber: candidate.SerialNumber})
	control.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		var body []byte
		switch req.Command {
		case fwup.CmdHello:
			body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload})
		case fwup.CmdDeviceInfo:
			cancel()
			body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{})
		}
		response, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		wire, err := response.Encode()
		return []fake.Step{{Data: wire, Err: err}}
	})
	debug := fake.New(transport.Info{})
	streamRequests := make(chan []byte, 2)
	debug.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		body := make([]byte, 2)
		switch req.Command {
		case dbg1.CmdHello:
			body = append(body, dbg1.VersionMajor, dbg1.VersionMinor)
			body = binary.LittleEndian.AppendUint16(body, dbg1.MaxPayload)
			body = binary.LittleEndian.AppendUint32(body, dbg1.CapLogs)
			body = binary.LittleEndian.AppendUint16(body, 1)
		case dbg1.CmdStreamSet:
			select {
			case streamRequests <- req.Payload:
			default:
				return []fake.Step{{Err: fmt.Errorf("unexpected extra STREAM_SET")}}
			}
		}
		wire, err := (dbg1.Frame{Command: req.Command, Flags: dbg1.FlagResponse, Sequence: req.Sequence, Payload: body}).Encode()
		return []fake.Step{{Data: wire, Err: err}}
	})
	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport { return control }, debug: debug}
	s := &Service{client: core.New(backend, nil), ctx: t.Context()}
	t.Cleanup(func() { _ = s.detach() })
	old := core.Device{Candidate: candidate, SerialNumber: candidate.SerialNumber}
	if err := s.reconnect(ctx, old, product.ModeApp); err != nil {
		t.Fatal(err)
	}
	if state := s.Snapshot(); ctx.Err() == nil || !state.LogStreaming {
		t.Fatalf("log subscription depended on reconnect context: ctx=%v receive=%q", ctx.Err(), state.ReceiveError)
	}
	if err := s.Disconnect(); err != nil {
		t.Fatal(err)
	}
	close(streamRequests)
	for _, want := range [][]byte{{0xe8, 0x03, 2, 0, 0, 0}, {0, 0, 0, 0, 0, 0}} {
		if got := <-streamRequests; !bytes.Equal(got, want) {
			t.Fatalf("STREAM_SET payload = %x, want %x", got, want)
		}
	}
}

func TestStopLogsWithoutConnection(t *testing.T) {
	s := &Service{state: State{LogStreaming: true}}
	if err := s.stopLogs(); err != nil {
		t.Fatal(err)
	}
}
