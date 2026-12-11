package extspeaker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"reflect"
	"slices"
	"testing"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
)

func TestDescriptor(t *testing.T) {
	p, ok := product.Lookup(ID)
	if !ok {
		t.Fatal("product not registered")
	}
	d := p.Descriptor()
	port := product.PortInfo{Kind: transport.KindSerial, VID: 0x1a86, PID: 0x55d4}
	if !d.SupportsDBG1() || d.SupportsFWUP() || d.Transport.AutoBaud || d.Transport.BootBaud != 115200 ||
		!product.MatchPort(p, port) || d.PostInstallReconnectDelayMS != 2500 {
		t.Fatalf("descriptor = %+v", d)
	}
	got := d.VisibleFeatures(product.ModeApp, 0, 0)
	if len(got) != 1 || got[0].ID != "esp_flash" {
		t.Fatalf("features without capabilities = %+v", got)
	}
}

func TestSpeakerTelemetry(t *testing.T) {
	p := profile{}
	power := binary.LittleEndian.AppendUint32(nil, 0xfffffff6)
	power = binary.LittleEndian.AppendUint32(power, 3900)
	power = append(power, 80, 3)
	link := []byte{1, 2, 1, 1, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0, 0}
	for i := uint32(1); i <= 8; i++ {
		link = binary.LittleEndian.AppendUint32(link, i)
	}
	var raw []byte
	for _, f := range []struct {
		tag  byte
		data []byte
	}{
		{TagSpeakerState, []byte{0, 2, 4, 67, 1}},
		{TagPowerStatus, power},
		{TagBTIdentity, []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 3, 'A', 'B', 'C'}},
		{TagBTLink, link},
		{TagFirmwareVersion, []byte{3, '1', '.', '0'}},
		{TagScanState, []byte{1, 5}},
		{0x90, []byte{0xc0}},
	} {
		raw = append(raw, f.tag, byte(len(f.data)))
		raw = append(raw, f.data...)
	}
	fields, err := p.TelemetryTags().DecodeTLVs(raw)
	if err != nil {
		t.Fatal(err)
	}
	view, extra := p.BuildTelemetrySnapshot(fields)
	want := &TelemetryView{
		Speaker:  &SpeakerState{Tone: 2, TestTone: 4, Volume: 67, AudioReady: true},
		Power:    &PowerStatus{OnMv: -10, BatteryMv: 3900, BatteryPct: 80, USBPresent: true, Charging: true},
		Identity: &BTIdentity{LocalMAC: "AA:BB:CC:DD:EE:FF", Name: "ABC"},
		Link: &BTLinkStatus{SPPConnected: true, ReconnectState: 2, HasTarget: true, SeenStatus: true,
			TargetMAC: "AA:BB:CC:DD:EE:FF", Attempts: 1, SDPQueries: 2, Failures: 3, Connects: 4, Disconnects: 5,
			NextAttemptMs: 6, LastStatusAgeMs: 7, ControlDrops: 8},
		FirmwareVersion: "1.0",
		Scan:            &ScanState{Scanning: true, ResultCount: 5},
	}
	if !reflect.DeepEqual(view, want) || len(extra) != 1 || extra[0].Tag != 0x90 {
		t.Fatalf("view = %#v, extra = %+v", view, extra)
	}
	common, err := dbg1.CommonTags().DecodeTLVs(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := common[0].Value.([]byte); !ok {
		t.Fatal("product tag registered in common table")
	}
	for _, tag := range []byte{TagSpeakerState, TagPowerStatus, TagBTIdentity, TagBTLink, TagFirmwareVersion, TagScanState} {
		if _, err := p.TelemetryTags().DecodeTLVs([]byte{tag, 0}); !errors.Is(err, dbg1.ErrInvalidPayload) {
			t.Fatalf("tag %x accepted empty field: %v", tag, err)
		}
	}
}

func TestActions(t *testing.T) {
	for _, tc := range []struct {
		id      string
		args    map[string]any
		cmd     dbg1.Command
		payload []byte
	}{
		{"bt_scan_start", nil, CmdBTScanStart, []byte{8}},
		{"bt_scan_start", map[string]any{"duration_s": 15.0}, CmdBTScanStart, []byte{15}},
		{"bt_scan_stop", nil, CmdBTScanStop, nil},
		{"bt_pair", map[string]any{"mac": "aa:12:34:56:78:ff"}, CmdBTPair, []byte{0xaa, 0x12, 0x34, 0x56, 0x78, 0xff}},
		{"bt_unpair", nil, CmdBTUnpair, nil},
		{"test_tone", map[string]any{"tone": 4.0}, CmdTestTone, []byte{4}},
		{"power_off", nil, CmdPowerOff, nil},
		{"set_volume", map[string]any{"volume": 100.0}, dbg1.CmdConfigSet, []byte{1, 0, 100, 0, 0, 0}},
		{"bt_pair", map[string]any{"mac": "00:00:00:00:00:00"}, 0, nil},
		{"bt_pair", map[string]any{"mac": "FF:FF:FF:FF:FF:FF"}, 0, nil},
		{"bt_pair", map[string]any{"mac": "aa-12-34-56-78-ff"}, 0, nil},
		{"bt_scan_start", map[string]any{"duration_s": 1.0}, 0, nil},
		{"test_tone", map[string]any{"tone": 2.5}, 0, nil},
		{"set_volume", map[string]any{"volume": -1}, 0, nil},
	} {
		t.Run(tc.id, func(t *testing.T) {
			p := profile{}
			if info, ok := p.DebugActionInfo(tc.id); !ok || info.RequiredDBG1 == 0 {
				t.Fatalf("action info = %+v, found=%v", info, ok)
			}
			calls := 0
			result, err := p.HandleAction(t.Context(), tc.id, tc.args, func(_ context.Context, cmd dbg1.Command, data []byte) ([]byte, error) {
				calls++
				if cmd != tc.cmd || !bytes.Equal(data, tc.payload) {
					t.Fatalf("request = %x %x", uint8(cmd), data)
				}
				return []byte{99, 0, 0, 0}, nil
			})
			if tc.cmd == 0 && (err == nil || calls != 0) || tc.cmd != 0 && (err != nil || calls != 1) {
				t.Fatalf("err = %v, calls = %d", err, calls)
			}
			if tc.cmd == dbg1.CmdConfigSet && result != int32(99) {
				t.Fatalf("volume stored = %v", result)
			}
		})
	}
}

func TestDebugConfigEncoding(t *testing.T) {
	p := profile{}
	for _, value := range []int32{-1, 0, 100, 101} {
		payload, err := p.EncodeDebugConfigSet(volumeKey, value)
		if value < 0 || value > maxVolume {
			if err == nil || payload != nil {
				t.Fatalf("invalid volume %d: %x, %v", value, payload, err)
			}
		} else if err != nil || !bytes.Equal(payload, dbg1.EncodeConfigSet(volumeKey, value)) {
			t.Fatalf("volume %d: %x, %v", value, payload, err)
		}
	}
	if payload, err := p.EncodeDebugConfigSet(2, -1); err != nil || !bytes.Equal(payload, dbg1.EncodeConfigSet(2, -1)) {
		t.Fatalf("other config key: %x, %v", payload, err)
	}
}

func TestDebugRegisterReadEncoding(t *testing.T) {
	p := profile{}
	for _, tc := range []struct {
		device, start, length uint8
		valid                 bool
	}{
		{0, 0, 12, true},
		{0, 0x0b, 1, true},
		{0, 0x0b, 2, false},
		{0, 0, 0, false},
		{0, 255, 2, false},
		{1, 0, 1, false},
	} {
		payload, err := p.EncodeDebugRegisterRead(tc.device, tc.start, tc.length)
		if tc.valid {
			if err != nil || !bytes.Equal(payload, []byte{tc.device, tc.start, tc.length}) {
				t.Fatalf("valid charger range %+v: %x, %v", tc, payload, err)
			}
		} else if err == nil || payload != nil {
			t.Fatalf("invalid charger range %+v: %x, %v", tc, payload, err)
		}
	}
}

func TestScanResultsPagination(t *testing.T) {
	var offsets []byte
	result, err := (profile{}).HandleAction(t.Context(), "bt_scan_results", nil, func(_ context.Context, cmd dbg1.Command, data []byte) ([]byte, error) {
		if cmd != CmdBTScanResults || len(data) != 1 {
			t.Fatalf("request = %x %x", uint8(cmd), data)
		}
		i := data[0]
		offsets = append(offsets, i)
		return []byte{1 - i, 2, 1, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, i, 0xd7, 1, 'A' + i}, nil
	})
	want := ScanResults{Devices: []ScannedDevice{
		{MAC: "AA:BB:CC:DD:EE:00", RSSI: -41, Name: "A"},
		{MAC: "AA:BB:CC:DD:EE:01", RSSI: -41, Name: "B"},
	}}
	if err != nil || !reflect.DeepEqual(result, want) || !slices.Equal(offsets, []byte{0, 1}) {
		t.Fatalf("result = %+v, offsets = %v, err = %v", result, offsets, err)
	}
	for _, page := range [][]byte{{1, 2}, {1, 2, 0}, {1, 2, 1, 0, 0}, {0, 0, 0, 0}} {
		if _, err := scanResults(t.Context(), func(context.Context, dbg1.Command, []byte) ([]byte, error) {
			return page, nil
		}); !errors.Is(err, dbg1.ErrInvalidPayload) {
			t.Fatalf("accepted scan data %x: %v", page, err)
		}
	}
}

func TestInspectFirmware(t *testing.T) {
	raw := make([]byte, 0x120)
	raw[0] = 0xe9
	binary.LittleEndian.PutUint32(raw[0x20:], 0xabcd5432)
	copy(raw[0x50:], "external_speak")
	got, err := (profile{}).InspectFirmware(raw)
	if err != nil || got.FlashOffset != 0x10000 || got.ProjectName != "external_speak" {
		t.Fatalf("inspection = %+v, err = %v", got, err)
	}
	if _, err := (profile{}).InspectFirmware(make([]byte, 0x120)); err == nil {
		t.Fatal("accepted non-ESP32 binary")
	}
}
