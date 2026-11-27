package dbg1

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/hc32-proj/devicetool/core/framing"
)

func TestGoldenHelloAndFrames(t *testing.T) {
	// 与 SLAM Tools/updater/tests/debug_link.rs 完全一致的 HELLO 请求黄金向量。
	goldenHello := []byte{
		0x44, 0x42, 0x47, 0x31, 1, 0, 1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0x90, 0x75, 0xdf, 0x32,
	}
	hello := NewRequest(CmdHello, 1, nil)
	encoded, err := hello.Encode()
	if err != nil {
		t.Fatalf("Encode hello: %v", err)
	}
	if !bytes.Equal(encoded, goldenHello) {
		t.Fatalf("encoded hello = %x, want %x", encoded, goldenHello)
	}
	decoded, err := DecodeFrame(goldenHello)
	if err != nil {
		t.Fatalf("DecodeFrame hello: %v", err)
	}
	if decoded.Command != CmdHello || decoded.Flags != FlagRequest || decoded.Sequence != 1 {
		t.Fatalf("unexpected decoded hello: %+v", decoded)
	}

	// 验证 HelloInfo 解码。
	hi, err := DecodeHelloInfo([]byte{1, 0, 0, 1, 63, 0, 0, 0, 1, 0})
	if err != nil {
		t.Fatalf("DecodeHelloInfo: %v", err)
	}
	if hi.MaxPayload != 256 || hi.Capabilities != 63 || hi.TelemetryVersion != 1 {
		t.Fatalf("unexpected HelloInfo: %+v", hi)
	}
}

func TestConfigPageAndEventCodecs(t *testing.T) {
	// 构造单条 ConfigEntry（key=1, i32, flags=3, min=-100, max=100, def=0, cur=42, unit=mA, name="ilim"）。
	entry := make([]byte, 22+4)
	binary.LittleEndian.PutUint16(entry[0:2], 1)
	entry[2] = uint8(ValueI32)
	entry[3] = 3
	minVal := int32(-100)
	maxVal := int32(100)
	binary.LittleEndian.PutUint32(entry[4:8], uint32(minVal))
	binary.LittleEndian.PutUint32(entry[8:12], uint32(maxVal))
	binary.LittleEndian.PutUint32(entry[12:16], 0)
	binary.LittleEndian.PutUint32(entry[16:20], 42)
	entry[20] = uint8(UnitMilliamp)
	entry[21] = 4
	copy(entry[22:], "ilim")

	pageBytes := append([]byte{1, 1}, entry...)
	page, err := DecodeConfigPage(pageBytes, 0)
	if err != nil {
		t.Fatalf("DecodeConfigPage: %v", err)
	}
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].Name != "ilim" || page.Entries[0].Current != 42 {
		t.Fatalf("unexpected page: %+v", page)
	}

	// 日志事件经过 framing -> dbg1 -> DecodeEvent。
	logFrame := Frame{
		Command:  CmdEvtLog,
		Flags:    FlagEvent,
		Sequence: 9,
		Payload:  []byte{3, 100, 0, 0, 0, 2, 'o', 'k'},
	}
	raw, err := logFrame.Encode()
	if err != nil {
		t.Fatalf("Encode logFrame: %v", err)
	}
	p := framing.NewParser(framing.Options{EnableDBG1: true})
	ff := p.Feed(raw)
	if len(ff) != 1 {
		t.Fatalf("framing returned %d frames", len(ff))
	}
	df, err := FromFraming(ff[0])
	if err != nil {
		t.Fatalf("FromFraming: %v", err)
	}
	ev, err := DecodeEvent(df)
	if err != nil {
		t.Fatalf("DecodeEvent: %v", err)
	}
	if ev.Kind != EventLog || ev.Level != 3 || ev.UptimeMs != 100 || ev.Text != "ok" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestTLVDecodePreservesUnknown(t *testing.T) {
	raw := []byte{
		0x01, 4, 0x78, 0x56, 0x34, 0x12, // uptime_ms
		0x20, 1, 1, // charger_pg
		0xee, 3, 1, 2, 3, // unknown tag
		0x11, 17, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, // bq_identity
	}
	tlvs, err := DecodeTLVs(raw)
	if err != nil {
		t.Fatalf("DecodeTLVs: %v", err)
	}
	if len(tlvs) != 4 {
		t.Fatalf("got %d TLVs, want 4", len(tlvs))
	}
	if v, ok := tlvs[0].Value.(uint32); !ok || v != 0x12345678 {
		t.Fatalf("tlv[0] = %#v", tlvs[0])
	}
	if v, ok := tlvs[1].Value.(uint8); !ok || v != 1 {
		t.Fatalf("tlv[1] = %#v", tlvs[1])
	}
	if rawBytes, ok := tlvs[2].Value.([]byte); !ok || !bytes.Equal(rawBytes, []byte{1, 2, 3}) {
		t.Fatalf("tlv[2] = %#v", tlvs[2])
	}
	if id, ok := tlvs[3].Value.(BqIdentity); !ok || id.DeviceType != 0x0201 || id.ChemistryID != 0x1110 {
		t.Fatalf("tlv[3] = %#v", tlvs[3])
	}
}

func TestRejectsInvalidFramesAndArgs(t *testing.T) {
	if _, err := EncodeStreamSet(50, 1); err == nil {
		t.Fatalf("expected invalid stream period error")
	}
	if _, err := EncodeUnlock(""); err == nil {
		t.Fatalf("expected empty unlock serial error")
	}
	if err := (Frame{Command: CmdStats, Flags: FlagResponse, Sequence: 1, Payload: []byte{3, 0}}).Validate(); err == nil {
		t.Fatalf("expected error status with non-error flags to fail")
	}
	if err := (Frame{Command: CmdStats, Flags: FlagErrorResponse, Sequence: 1, Payload: []byte{0, 0}}).Validate(); err == nil {
		t.Fatalf("expected OK status with error flags to fail")
	}
	if err := (Frame{Command: CmdRegRead, Flags: FlagRequest, Sequence: 1, Payload: []byte{4, 0, 1}}).Validate(); err == nil {
		t.Fatalf("expected invalid REG_READ device to fail")
	}
}
