package usbhost

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"testing"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

func TestUSBHostCommands(t *testing.T) {
	for _, tt := range []struct {
		command dbg1.Command
		wire    byte
		payload []byte
		retry   bool
	}{
		{dbg1.CmdClearStats, 0x42, nil, false},
		{dbg1.CmdDriverList, 0x43, []byte{4}, true},
		{dbg1.CmdReprobe, 0x44, nil, false},
	} {
		raw, err := dbg1.NewRequest(tt.command, 13, tt.payload).Encode()
		if err != nil || raw[6] != tt.wire || tt.command.Idempotent() != tt.retry {
			t.Fatalf("bad command %s: %x (%v)", tt.command, raw, err)
		}
		if frame, err := dbg1.DecodeFrame(raw); err != nil || !bytes.Equal(frame.Payload, tt.payload) {
			t.Fatalf("round trip: %+v %v", frame, err)
		}
	}
	if !bytes.Equal(EncodeDriverList(4), []byte{4}) {
		t.Fatal("bad driver request")
	}
	cdc, err := DecodeDriverInfo([]byte{6, 4, 1, 0, 3, 'a', 'c', 'm'})
	if err != nil || cdc.Total != 6 || cdc.Index != 4 || !cdc.Enabled || cdc.Name != "acm" || len(cdc.IDs) != 0 {
		t.Fatalf("CDC: %+v %v", cdc, err)
	}
	body := []byte{6, 0, 0, 1, 5, 'c', 'h', '3', '4', 'x', 0x86, 0x1a, 0x23, 0x75}
	ch, err := DecodeDriverInfo(body)
	if err != nil || ch.Enabled || len(ch.IDs) != 1 || ch.IDs[0] != (VIDPID{0x1a86, 0x7523}) {
		t.Fatalf("CH34x: %+v %v", ch, err)
	}
	if _, err := DecodeDriverInfo(body[:len(body)-1]); !errors.Is(err, dbg1.ErrInvalidPayload) {
		t.Fatalf("expected truncated driver error, got %v", err)
	}
}

func TestUSBHostTelemetry(t *testing.T) {
	body := []byte{
		0x60, 19, 0x86, 0x1a, 0x23, 0x75, 0x02, 0x01, 0x31, 0, 64, 0, 2, 0,
		2, 0xc3, 0xa9, 0, 2, '4', '2',
		0x61, 17, 0, 1, 0x00, 0xc2, 1, 0, 2,
		0x00, 0x84, 3, 0, 3, 0x00, 0xc2, 1, 0, 1,
		0x62, 4, 1, 2, 3, 4,
		0x63, 4, 2, 0, 0, 0,
		0x64, 4, 3, 0, 0, 0,
		0x65, 4, 4, 0, 0, 0,
		0x66, 4, 5, 0, 0, 0,
		0xee, 2, 0xde, 0xad,
	}
	ev, err := telemetryTags.DecodeEvent(dbg1.Frame{Command: dbg1.CmdEvtTelemetry, Flags: dbg1.FlagEvent, Payload: body})
	if err != nil || len(ev.Fields) != 8 {
		t.Fatalf("telemetry: %+v %v", ev, err)
	}
	p, ok := ev.Fields[0].Value.(USBPort)
	if !ok || p.VID != 0x1a86 || p.PID != 0x7523 || p.DeviceVersion != 0x0102 || p.ChipVersion != 0x31 ||
		p.BulkInMaxPacket != 64 || p.HubPort != 2 || p.Manufacturer != "é" || p.Serial != "42" {
		t.Fatalf("port: %+v", p)
	}
	probe, ok := ev.Fields[1].Value.(BaudProbe)
	if !ok || probe.State != ProbeLocked || probe.Mode != BaudAuto || probe.Baud != 115200 ||
		len(probe.Candidates) != 2 || probe.Candidates[0] != (ProbeCandidate{230400, CandidateBadData}) {
		t.Fatalf("probe: %+v", probe)
	}
	for i, expected := range []uint32{0x04030201, 2, 3, 4, 5} {
		if f := ev.Fields[i+2]; f.Value != expected || f.Name() == "" {
			t.Errorf("counter %d = %+v", i, f)
		}
	}
	body[len(body)-1] = 0
	if f := ev.Fields[7]; !bytes.Equal(f.Raw, []byte{0xde, 0xad}) || !bytes.Equal(f.Value.([]byte), f.Raw) {
		t.Fatalf("unknown field: %+v", f)
	}
	for _, invalid := range [][]byte{
		{0x60, 15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 44, 0, 0},
		{0x61, 7, 0, 0, 0, 0, 0, 0, 1},
		{0x66, 1, 0},
	} {
		if _, err := telemetryTags.DecodeTLVs(invalid); !errors.Is(err, dbg1.ErrInvalidPayload) {
			t.Errorf("malformed telemetry %x: %v", invalid, err)
		}
	}
}

func TestUSBHostConfigAndWarnings(t *testing.T) {
	p, ok := product.Lookup(ID)
	if !ok {
		t.Fatal("product missing from registry")
	}
	catalog := p.(product.DebugConfigCatalog)
	encoder := p.(product.DebugConfigEncoder)
	defs := catalog.DebugConfigDefinitions()
	if choices := catalog.DebugConfigChoices(KeyUSBParity); len(choices) != 3 || choices[2].Name != "even" {
		t.Fatalf("parity choices: %+v", choices)
	}
	if len(defs) != 12 || defs[KeyUSBDriverEnable-1].Default != 63 ||
		defs[KeyLogPeriod-1].Unit != dbg1.UnitMillisecond || defs[KeyUSBPortSelect-1].Min != math.MinInt32 {
		t.Fatalf("config definitions: %+v", defs)
	}
	for _, def := range defs {
		if payload, err := encoder.EncodeDebugConfigSet(def.Key, def.Default); err != nil ||
			binary.LittleEndian.Uint16(payload) != def.Key || int32(binary.LittleEndian.Uint32(payload[2:])) != def.Default {
			t.Fatalf("default not encodable: %+v (%v)", def, err)
		}
	}
	for _, value := range []int32{4, 0x1a867523, -559029823} {
		if _, err := encoder.EncodeDebugConfigSet(KeyUSBPortSelect, value); err != nil {
			t.Errorf("valid port selection %08x: %v", uint32(value), err)
		}
	}
	for _, value := range []int32{5, 65535} {
		if _, err := encoder.EncodeDebugConfigSet(KeyUSBPortSelect, value); !errors.Is(err, dbg1.ErrInvalidPayload) {
			t.Errorf("invalid port selection %08x: %v", uint32(value), err)
		}
	}
	warning, err := DecodeConfigSetResult([]byte{0, 0xc2, 1, 0, 0x67, 1, 1, 0x60, 1, 0xff})
	if err != nil || warning.StoredValue != 115200 || len(warning.Warnings) != 2 ||
		warning.Warnings[0].Value != BaudWarningUSBExceedsUART || !bytes.Equal(warning.Warnings[1].Raw, []byte{0xff}) {
		t.Fatalf("warnings: %+v %v", warning, err)
	}
	if r, err := DecodeConfigSetResult([]byte{0xff, 0xff, 0xff, 0xff}); err != nil || r.StoredValue != -1 || len(r.Warnings) != 0 {
		t.Fatalf("base response: %+v %v", r, err)
	}
	if _, err := DecodeConfigSetResult([]byte{0, 0, 0, 0, 0x67, 0}); !errors.Is(err, dbg1.ErrInvalidPayload) {
		t.Fatalf("invalid warning length: %v", err)
	}
}
