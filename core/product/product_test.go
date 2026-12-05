package product

import (
	"slices"
	"testing"

	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
)

func TestProductModesAndCapabilities(t *testing.T) {
	boot := fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapAdmin | fwup.CapSlotInfo
	app := fwup.CapProductConfig | fwup.CapReboot
	for _, d := range Builtins() {
		for _, tt := range []struct {
			mode            Mode
			pid             uint16
			fwup, dbg1      uint32
			visible, hidden []string
		}{
			{ModeBoot, 1, boot, 0, []string{"install", "identity", "provision"}, []string{"enter_recovery", "rtcm", "registers"}},
			{ModeApp, 0x99, app, 0, []string{"enter_recovery", "identity"}, []string{"install", "logs", "slot_info", "provision"}},
			{ModeApp, 2, app, 0x1ff, []string{"logs", "config"}, []string{"install", "slot_info", "provision"}},
		} {
			info := transport.Info{VID: 0xcafe, PID: tt.pid}
			if mode := d.ModeFor(info, fwup.HelloResponse{Capabilities: tt.fwup}); mode != tt.mode {
				t.Fatalf("%s expected %q, got %q", d.ID, tt.mode, mode)
			}
			features := d.VisibleFeatures(tt.mode, tt.fwup, tt.dbg1)
			has := func(id string) bool {
				return slices.ContainsFunc(features, func(f Feature) bool { return f.ID == id })
			}
			for _, id := range tt.visible {
				if !has(id) {
					t.Errorf("%s/%s hides %s", d.ID, tt.mode, id)
				}
			}
			for _, id := range tt.hidden {
				if has(id) {
					t.Errorf("%s/%s shows %s", d.ID, tt.mode, id)
				}
			}
			if tt.mode == ModeBoot && (has("admin") != (d.ID == SLAM) || has("slot_info") != (d.ID == USBHost)) {
				t.Errorf("wrong %s boot features: %v", d.ID, features)
			}
			if tt.mode == ModeApp && (has("rtcm") != (d.ID == USBHost) ||
				has("registers") != (d.ID == SLAM && tt.dbg1&dbg1.CapRegRead != 0) ||
				has("reprobe") != (d.ID == USBHost && tt.dbg1&dbg1.CapReprobe != 0)) {
				t.Errorf("wrong %s app features: %v", d.ID, features)
			}
		}
	}
	d, _ := Lookup(USBHost)
	if mode := d.ModeFor(transport.Info{}, fwup.HelloResponse{Capabilities: fwup.CapReboot}); mode != ModeUnknown {
		t.Fatalf("partial App mask classified as %s", mode)
	}
}
