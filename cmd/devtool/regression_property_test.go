package main

import (
	"bytes"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devicetool/core/product"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/serial"
	"devicetool/internal/proptest"
	goserial "go.bug.st/serial"
)

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// 修复 aaf7250：安装后等待固件交换期间，串口必须已经关闭，否则会占用端口并干扰 Boot 监听窗口。
func TestPropertyInstallClosesPortBeforeWaiting(t *testing.T) {
	origOpen := openSerialPort
	t.Cleanup(func() { openSerialPort = origOpen })
	proptest.Run(t, 10, func(t *testing.T, rng *rand.Rand) {
		board, revision := rng.Uint32()>>1, uint16(rng.Intn(100)+1)
		version := fwup.Version{Major: uint8(rng.Intn(100) + 1), Minor: uint8(rng.Intn(256))}
		path := filepath.Join(t.TempDir(), "app.bin")
		if err := os.WriteFile(path, buildSyntheticTestImage(0x4600, board, revision, version), 0o600); err != nil {
			t.Fatal(err)
		}
		var port *mockSerialDevicePort
		openSerialPort = func(cfg serial.Config) (transport.Transport, error) {
			port = &mockSerialDevicePort{mode: goserial.Mode{BaudRate: cfg.BaudRate, DataBits: 8}, dev: &fakeDeviceState{
				hardwareID: 0x4600, boardID: board, boardRev: revision, capacity: 0x32000,
				cfg: fwup.ProductConfig{Provisioned: true, ApplicationPID: 2, DeviceSerial: "SN1", HardwareVersion: "1.0"},
			}}
			return serial.NewWithPort(cfg.PortName, port, port.mode, 5*time.Millisecond), nil
		}
		waited := false
		stderr := writerFunc(func(p []byte) (int, error) {
			if bytes.Contains(p, []byte("waiting ")) {
				waited = true
				port.mu.Lock()
				defer port.mu.Unlock()
				if !port.closed {
					t.Error("serial port still open while waiting for the firmware swap")
				}
			}
			return len(p), nil
		})
		wait := time.Duration(rng.Intn(3)+1) * time.Millisecond
		if err := run([]string{"install", "--transport", "serial", "--port", "port", "--baud", "115200",
			"--post-install-wait", wait.String(), path}, io.Discard, stderr); err != nil {
			t.Fatal(err)
		}
		if !waited {
			t.Fatal("install returned without waiting")
		}
	})
}

// 修复 a84a068：显式等待时间始终生效；自动模式仅对串口等待，且不短于任一串口产品的固件交换时间。
func TestPropertyInstallWait(t *testing.T) {
	proptest.Run(t, 200, func(t *testing.T, rng *rand.Rand) {
		kind := proptest.Pick(rng, "serial", "usb", "fake")
		if rng.Intn(2) == 0 {
			kind = strings.ToUpper(kind)
		}
		override := time.Duration(rng.Int63n(int64(time.Hour)))
		if got := installWait(kind, override); got != override {
			t.Fatalf("explicit %s became %s", override, got)
		}
		got := installWait(kind, -time.Second)
		if !strings.EqualFold(kind, "serial") {
			if got != 0 {
				t.Fatalf("automatic %s wait = %s", kind, got)
			}
			return
		}
		for _, p := range product.All() {
			d := p.Descriptor()
			if need := time.Duration(d.PostInstallReconnectDelayMS) * time.Millisecond; d.SerialLink() && got < need {
				t.Fatalf("automatic serial wait %s is shorter than %s needs (%s)", got, d.ID, need)
			}
		}
	})
}
