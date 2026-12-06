package app

import (
	"encoding/binary"
	"slices"
	"testing"

	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func debugStreamRequests(t *testing.T, link *fake.Transport) (hellos int, settings []debugStreamSetting) {
	t.Helper()
	for _, raw := range link.Sent() {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			continue
		}
		switch req.Command {
		case dbg1.CmdHello:
			hellos++
		case dbg1.CmdStreamSet:
			if hellos == 0 || len(req.Payload) != 6 {
				t.Fatalf("STREAM_SET before DBG1 HELLO or invalid payload: %x", req.Payload)
			}
			settings = append(settings, debugStreamSetting{
				periodMs: binary.LittleEndian.Uint16(req.Payload),
				mask:     binary.LittleEndian.Uint32(req.Payload[2:]),
			})
		}
	}
	return hellos, settings
}

func TestDebugStreamRestoresBySerialAndMode(t *testing.T) {
	mode, serial := product.ModeApp, "USBHOST1"
	caps := dbg1.CapTelemetry | dbg1.CapLogs
	var link *fake.Transport
	var responder func([]byte) []fake.Step
	s := connectHeartbeatTest(t, func() transport.Transport {
		deviceMode, deviceSerial, deviceCaps := mode, serial, caps
		link = fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		responder = func(raw []byte) []fake.Step {
			if req, err := dbg1.DecodeFrame(raw); err == nil {
				switch req.Command {
				case dbg1.CmdHello:
					body := []byte{dbg1.VersionMajor, dbg1.VersionMinor, 0, 1}
					body = binary.LittleEndian.AppendUint32(body, deviceCaps)
					return makeDBG1Reply(t, req, dbg1.StatusOK, append(body, 1, 0))
				case dbg1.CmdStreamSet, dbg1.CmdTelemetryGet:
					return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
				}
			}
			return heartbeatReply(t, raw, deviceMode, deviceSerial, fwup.StatusOK)
		}
		link.SetResponder(responder)
		return link
	})
	state := &heartbeatState{}
	assertStream := func(wantHellos int, wantSettings []debugStreamSetting, wantPeriod uint16, wantMask uint32) {
		t.Helper()
		hellos, settings := debugStreamRequests(t, link)
		if hellos != wantHellos || !slices.Equal(settings, wantSettings) {
			t.Fatalf("wire HELLO=%d STREAM_SET=%+v, want %d %+v", hellos, settings, wantHellos, wantSettings)
		}
		snap := s.Snapshot()
		logs, telemetry := wantMask&dbg1.CapLogs != 0, wantMask&dbg1.CapTelemetry != 0
		if snap.Debug.StreamPeriodMs != wantPeriod || snap.Debug.LogStreaming != logs || snap.LogStreaming != logs || snap.Debug.TelemetryStreaming != telemetry {
			t.Fatalf("stream state = %+v, want period %d mask %#x", snap.Debug, wantPeriod, wantMask)
		}
	}
	setStream := func(period uint16, telemetry, logs bool) {
		t.Helper()
		if err := s.SetDebugStream(period, telemetry, logs); err != nil {
			t.Fatal(err)
		}
	}
	connect := func() {
		t.Helper()
		if err := s.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if err := s.Connect(s.candidates[0].Key, 115200, false); err != nil {
			t.Fatal(err)
		}
	}
	modeChange := func(next product.Mode) {
		t.Helper()
		mode = next
		reset := false
		link.SetResponder(func(raw []byte) []fake.Step {
			status := fwup.StatusOK
			if req, err := fwup.DecodeFrame(raw); err == nil && req.Command == fwup.CmdDeviceInfo && !reset {
				reset = true
				status = fwup.StatusInvalidState
			}
			return heartbeatReply(t, raw, next, "USBHOST1", status)
		})
		s.checkHeartbeat(state)
		if device := s.Snapshot().Device; device == nil || device.Mode != next {
			t.Fatalf("expected %s after heartbeat, got %+v", next, device)
		}
	}

	defaults := debugStreamSetting{1000, dbg1.CapLogs}
	both := dbg1.CapTelemetry | dbg1.CapLogs
	chosen := debugStreamSetting{500, both}
	assertStream(1, []debugStreamSetting{defaults}, 1000, dbg1.CapLogs)
	setStream(500, true, true)
	s.checkHeartbeat(state)
	assertStream(1, []debugStreamSetting{defaults, chosen}, 500, both)
	connect()
	assertStream(1, []debugStreamSetting{chosen}, 500, both)
	modeChange(product.ModeBoot)
	assertStream(0, nil, 500, 0)
	modeChange(product.ModeApp)
	assertStream(1, []debugStreamSetting{chosen}, 500, both)

	good := responder
	link.SetResponder(func(raw []byte) []fake.Step {
		if req, err := fwup.DecodeFrame(raw); err == nil && req.Command == fwup.CmdDeviceInfo {
			return makeFWUPReply(t, req, fwup.StatusInvalidState, nil)
		}
		return good(raw)
	})
	for range heartbeatMisses {
		s.checkHeartbeat(state)
	}
	assertStream(1, []debugStreamSetting{chosen}, 500, both)

	caps = 0
	connect()
	assertStream(1, nil, 500, 0)
	caps = dbg1.CapLogs
	connect()
	assertStream(1, []debugStreamSetting{{500, dbg1.CapLogs}}, 500, dbg1.CapLogs)
	setStream(2000, false, false)
	if err := s.ResumeReceive(); err != nil {
		t.Fatal(err)
	}
	assertStream(1, []debugStreamSetting{{500, dbg1.CapLogs}, {}}, 2000, 0)
	serial = "USBHOST2"
	connect()
	assertStream(1, []debugStreamSetting{defaults}, 1000, dbg1.CapLogs)
	serial = "USBHOST1"
	connect()
	assertStream(1, nil, 2000, 0)
}

func TestFirmwareDropsFollowWireOrderAndConnection(t *testing.T) {
	type sample struct{ uptime, dropped uint32 }
	fields := func(s sample) []byte {
		body := binary.LittleEndian.AppendUint32([]byte{0x01, 4}, s.uptime)
		return binary.LittleEndian.AppendUint32(append(body, 0x40, 4), s.dropped)
	}
	event := func(s sample) []byte {
		t.Helper()
		wire, err := (dbg1.Frame{Command: dbg1.CmdEvtTelemetry, Flags: dbg1.FlagEvent, Sequence: 1, Payload: fields(s)}).Encode()
		if err != nil {
			t.Fatal(err)
		}
		return wire
	}
	var opens int
	var link *fake.Transport
	var responder func([]byte) []fake.Step
	s := connectHeartbeatTest(t, func() transport.Transport {
		opens++
		reads := 0
		link = fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		responder = func(raw []byte) []fake.Step {
			if req, err := dbg1.DecodeFrame(raw); err == nil {
				switch req.Command {
				case dbg1.CmdHello:
					return makeDBG1Reply(t, req, dbg1.StatusOK, []byte{1, 0, 0, 1, byte(dbg1.CapTelemetry | dbg1.CapLogs | dbg1.CapClearStats), 0, 0, 0, 1, 0})
				case dbg1.CmdStreamSet:
					return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
				case dbg1.CmdTelemetryGet:
					reads++
					sequence := []sample{{1000, 280}, {1200, 282}, {1300, 2}, {1400, 3}, {50, 5}, {60, 7}}
					if opens > 1 {
						sequence = []sample{{200, 10}, {300, 11}}
					}
					reply := makeDBG1Reply(t, req, dbg1.StatusOK, fields(sequence[reads-1]))
					if opens == 1 && reads == 2 {
						reply[0].Data = append(append(event(sample{1100, 281}), reply[0].Data...), event(sample{1250, 285})...)
					}
					return reply
				case dbg1.CmdClearStats:
					reply := makeDBG1Reply(t, req, dbg1.StatusOK, nil)
					reply[0].Data = append(reply[0].Data, event(sample{1600, 1})...)
					return reply
				}
			}
			return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
		}
		link.SetResponder(responder)
		return link
	})
	assertDrops := func(total, delta uint32) {
		t.Helper()
		if dbg := s.Snapshot().Debug; !dbg.HasFirmwareDropped || dbg.FirmwareEventsDropped != total || dbg.FirmwareEventsDroppedSinceConnect != delta {
			t.Fatalf("drop state = %+v, want total=%d delta=%d", dbg, total, delta)
		}
	}
	assertDrops(280, 0)
	for _, want := range []struct{ total, delta uint32 }{{285, 5}, {2, 0}, {3, 1}, {5, 0}, {7, 2}} {
		if _, err := s.FetchTelemetry(); err != nil {
			t.Fatal(err)
		}
		assertDrops(want.total, want.delta)
	}
	good := responder
	link.SetResponder(func(raw []byte) []fake.Step {
		if req, err := dbg1.DecodeFrame(raw); err == nil && req.Command == dbg1.CmdClearStats {
			return makeDBG1Reply(t, req, dbg1.StatusLocked, nil)
		}
		return good(raw)
	})
	if err := s.ClearDebugStats(); err == nil {
		t.Fatal("expected rejected CLEAR_STATS")
	}
	assertDrops(7, 2)
	link.SetResponder(good)
	if err := s.ClearDebugStats(); err != nil {
		t.Fatal(err)
	}
	assertDrops(1, 1)
	if err := s.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(s.candidates[0].Key, 115200, false); err != nil {
		t.Fatal(err)
	}
	assertDrops(10, 0)
	if _, err := s.FetchTelemetry(); err != nil {
		t.Fatal(err)
	}
	assertDrops(11, 1)
}
