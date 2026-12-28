package extspeaker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

// 与固件 ExternalSpeak/test/host/Dbg1ProtoTest.c 共用的黄金向量。
var goldenSlots = append(append([]byte{1, 0, 2, 1, 12}, "V1.0.0-test2"...), 0, 0)

func TestDecodeFirmwareSlots(t *testing.T) {
	got, err := DecodeFirmwareSlots(goldenSlots)
	want := []product.FirmwareSlot{{Name: "ota_0", Running: true, Version: "V1.0.0-test2"}, {Name: "ota_1"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("slots = %+v, err = %v", got, err)
	}
	if got, err := DecodeFirmwareSlots([]byte{1, 0xFF, 2, 0, 0, 0, 0}); err != nil || got[0].Running || got[1].Running {
		t.Fatalf("unknown running slot = %+v, err = %v", got, err)
	}
	long := append([]byte{1, 0, 2, 1, 33}, strings.Repeat("a", 33)...)
	for name, body := range map[string][]byte{
		"empty":              nil,
		"format":             {2, 0, 2, 0, 0, 0, 0},
		"slot count":         {1, 0, 1, 0, 0},
		"running":            {1, 2, 2, 0, 0, 0, 0},
		"truncated":          goldenSlots[:len(goldenSlots)-1],
		"truncated version":  goldenSlots[:9],
		"trailing":           append(slices.Clone(goldenSlots), 0),
		"unknown flag":       {1, 0, 2, 2, 0, 0, 0},
		"valid without text": {1, 0, 2, 1, 0, 0, 0},
		"text without valid": {1, 0, 2, 0, 1, 'a', 0, 0},
		"control character":  {1, 0, 2, 1, 1, 7, 0, 0},
		"too long":           append(long, 0, 0),
	} {
		if _, err := DecodeFirmwareSlots(body); !errors.Is(err, dbg1.ErrInvalidPayload) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestReadFirmwareFallsBackToTelemetry(t *testing.T) {
	telemetry := append([]byte{TagFirmwareVersion, 6, 5}, "1.2.3"...)
	unavailable := errors.New("no reply")
	for _, tc := range []struct {
		name     string
		caps     uint32
		slots    []byte
		slotsErr error
		current  string
		reported int
		wantErr  bool
		commands []dbg1.Command
	}{
		{"slots", dbg1.CapTelemetry | CapFirmwareSlots, goldenSlots, nil, "V1.0.0-test2", 2, false, []dbg1.Command{CmdFirmwareSlotsGet}},
		{"old firmware", dbg1.CapTelemetry, nil, nil, "1.2.3", 0, false, []dbg1.Command{dbg1.CmdTelemetryGet}},
		{"slot failure", dbg1.CapTelemetry | CapFirmwareSlots, nil, unavailable, "1.2.3", 0, true, []dbg1.Command{CmdFirmwareSlotsGet, dbg1.CmdTelemetryGet}},
		{"no capability", 0, nil, nil, "", 0, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var commands []dbg1.Command
			got, err := (profile{}).ReadFirmware(t.Context(), tc.caps,
				func(_ context.Context, cmd dbg1.Command, _ []byte) ([]byte, error) {
					commands = append(commands, cmd)
					if cmd == CmdFirmwareSlotsGet {
						return tc.slots, tc.slotsErr
					}
					return telemetry, nil
				})
			if got.Current != tc.current || len(got.Slots) != tc.reported || (err != nil) != tc.wantErr || !slices.Equal(commands, tc.commands) {
				t.Fatalf("status = %+v, err = %v, commands = %v", got, err, commands)
			}
		})
	}
}
