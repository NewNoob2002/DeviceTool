package usb

import (
	"errors"
	"runtime"
	"testing"

	"devicetool/core/transport"
)

func TestModeForPID(t *testing.T) {
	if m, ok := ModeForPID(BootPID); !ok || m != ModeBoot {
		t.Fatalf("BootPID = (%v, %v), want ModeBoot", m, ok)
	}
	for _, pid := range []uint16{AppPIDMin, 0x0002, AppPIDMax} {
		if m, ok := ModeForPID(pid); !ok || m != ModeApp {
			t.Fatalf("PID 0x%04x = (%v, %v), want ModeApp", pid, m, ok)
		}
	}
	for _, pid := range []uint16{0x0000, 0x0100, 0xFFFF} {
		if _, ok := ModeForPID(pid); ok {
			t.Fatalf("PID 0x%04x should not be accepted", pid)
		}
	}
}

func TestInterfaceStringMatches(t *testing.T) {
	if !InterfaceStringMatches(InterfaceFWUP, "Fixture Firmware Update", true, "Fixture Firmware Update") {
		t.Fatalf("expected current FWUP interface string to match")
	}
	if !InterfaceStringMatches(InterfaceFWUP, "Vendor Bulk Firmware Update", true) {
		t.Fatalf("expected legacy FWUP interface string to match")
	}
	if !InterfaceStringMatches(InterfaceDBG1, "Fixture Debug Monitor", true, "Fixture Debug Monitor") {
		t.Fatalf("expected current DBG1 interface string to match")
	}
	if InterfaceStringMatches(InterfaceFWUP, "CDC Data", true) {
		t.Fatalf("unexpected match for unrelated interface string")
	}
	if got := InterfaceStringMatches(InterfaceFWUP, "", false); got != (runtime.GOOS == "windows") {
		t.Fatalf("missing FWUP interface string match = %v on %s", got, runtime.GOOS)
	}
}

func TestSelectDevice(t *testing.T) {
	candidates := []DeviceDesc{
		{VID: DefaultVID, PID: BootPID, SerialNumber: "HC32F460-001", Mode: ModeBoot},
		{VID: DefaultVID, PID: 0x0002, SerialNumber: "HC32F460-002", Mode: ModeApp},
	}

	got, err := SelectDevice(candidates, OpenConfig{Mode: ModeBoot})
	if err != nil || got.SerialNumber != "HC32F460-001" {
		t.Fatalf("SelectDevice boot = (%+v, %v)", got, err)
	}

	got, err = SelectDevice(candidates, OpenConfig{Interface: InterfaceDBG1})
	if err != nil || got.SerialNumber != "HC32F460-002" {
		t.Fatalf("SelectDevice dbg1 = (%+v, %v)", got, err)
	}

	_, err = SelectDevice(candidates, OpenConfig{Mode: ModeAny, Interface: InterfaceFWUP})
	if !errors.Is(err, transport.ErrMultipleDevices) {
		t.Fatalf("expected ErrMultipleDevices, got %v", err)
	}

	_, err = SelectDevice(candidates, OpenConfig{SerialNumber: "NONEXISTENT"})
	if !errors.Is(err, transport.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
