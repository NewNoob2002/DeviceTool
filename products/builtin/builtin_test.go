package builtin

import (
	"slices"
	"testing"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/products/slam"
	"devicetool/products/usbhost"
)

func TestProductModesAndCapabilities(t *testing.T) {
	boot := fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapAdmin | fwup.CapSlotInfo
	app := fwup.CapProductConfig | fwup.CapReboot
	for _, p := range product.All() {
		d := p.Descriptor()
		if !d.SupportsFWUP() {
			continue
		}
		for _, tt := range []struct {
			mode            product.Mode
			pid             uint16
			fwup, dbg1      uint32
			visible, hidden []string
		}{
			{product.ModeBoot, 1, boot, 0, []string{"install", "identity", "provision"}, []string{"enter_recovery", "rtcm", "registers"}},
			{product.ModeApp, 0x99, app, 0, []string{"enter_recovery", "identity"}, []string{"install", "logs", "slot_info", "provision"}},
			{product.ModeApp, 2, app, 0x1ff, []string{"logs", "config"}, []string{"install", "slot_info", "provision"}},
		} {
			info := transport.Info{VID: 0xcafe, PID: tt.pid}
			if mode := d.ModeFor(info, fwup.HelloResponse{Capabilities: tt.fwup}); mode != tt.mode {
				t.Fatalf("%s expected %q, got %q", d.ID, tt.mode, mode)
			}
			features := d.VisibleFeatures(tt.mode, tt.fwup, tt.dbg1)
			has := func(id string) bool {
				return slices.ContainsFunc(features, func(f product.Feature) bool { return f.ID == id })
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
			if tt.mode == product.ModeBoot && (has("admin") != (d.ID == slam.ID) || has("slot_info") != (d.ID == usbhost.ID)) {
				t.Errorf("wrong %s boot features: %v", d.ID, features)
			}
			if tt.mode == product.ModeApp && (has("rtcm") != (d.ID == usbhost.ID) ||
				has("registers") != (d.ID == slam.ID && tt.dbg1&dbg1.CapRegRead != 0) ||
				has("reprobe") != (d.ID == usbhost.ID && tt.dbg1&dbg1.CapReprobe != 0)) {
				t.Errorf("wrong %s app features: %v", d.ID, features)
			}
		}
	}
	p, ok := product.Lookup(usbhost.ID)
	if !ok {
		t.Fatal("USBHost was not registered")
	}
	d := p.Descriptor()
	if mode := d.ModeFor(transport.Info{}, fwup.HelloResponse{Capabilities: fwup.CapReboot}); mode != product.ModeUnknown {
		t.Fatalf("partial App mask classified as %s", mode)
	}
}
