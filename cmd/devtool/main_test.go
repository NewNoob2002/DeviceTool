package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/serial"
	goserial "go.bug.st/serial"
)

func TestInstallPostInstallWait(t *testing.T) {
	if got := installWait("serial", -time.Second); got != 8*time.Second {
		t.Errorf("automatic serial wait = %s, want 8s", got)
	}
	if got := installWait("usb", -time.Second); got != 0 {
		t.Errorf("automatic USB wait = %s, want 0s", got)
	}
	if got := installWait("serial", 0); got != 0 {
		t.Errorf("explicit zero wait = %s", got)
	}
	for _, tt := range []struct {
		name     string
		args     []string
		wantLine string
		wantErr  error
	}{
		{name: "fake auto"},
		{name: "forced wait", args: []string{"--post-install-wait", "1ms"}, wantLine: "waiting 1ms for firmware swap and Boot listen window...\n"},
		{name: "canceled wait", args: []string{"--post-install-wait", "5s", "--timeout", "1"},
			wantLine: "waiting 5s for firmware swap and Boot listen window...\n", wantErr: context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			err := run(append([]string{"install", "--transport", "fake"}, tt.args...), &out, &stderr)
			if !errors.Is(err, tt.wantErr) || stderr.String() != tt.wantLine || !strings.Contains(out.String(), "installed version=") {
				t.Fatalf("install stdout=%q stderr=%q err=%v", &out, &stderr, err)
			}
		})
	}
}

func TestCLIHelloInfoAndInstallFake(t *testing.T) {
	var out, errOut bytes.Buffer

	if err := run([]string{"hello", "--transport", "fake"}, &out, &errOut); err != nil {
		t.Fatalf("hello failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "mode=boot-recovery") || !strings.Contains(out.String(), "max_payload=512") {
		t.Fatalf("unexpected hello output: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if err := run([]string{"info", "--transport", "fake"}, &out, &errOut); err != nil {
		t.Fatalf("info failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "hardware=0x00004600") || !strings.Contains(out.String(), "device_serial=HC32F460FAKE001") {
		t.Fatalf("unexpected info output: %s", out.String())
	}

	// 将构造的带兼容性 TLV 测试镜像写入临时文件并用 install 命令验证完整解析与安装流程。
	imgPath := filepath.Join(t.TempDir(), "app.bin")
	imgBytes := buildSyntheticTestImage(0x00004600, 1, 2, fwup.Version{Major: 2, Minor: 3, Revision: 4, Build: 5})
	if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
		t.Fatalf("write temp image: %v", err)
	}

	out.Reset()
	errOut.Reset()
	if err := run([]string{"install", "--transport", "fake", imgPath}, &out, &errOut); err != nil {
		t.Fatalf("install failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "committing") || !strings.Contains(out.String(), "installed version=2.3.4+5") {
		t.Fatalf("unexpected install output: %s", out.String())
	}

	// 验证 slot-info 子命令。
	out.Reset()
	errOut.Reset()
	if err := run([]string{"slot-info", "--transport", "fake"}, &out, &errOut); err != nil {
		t.Fatalf("slot-info failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "slot=primary state=image") ||
		!strings.Contains(out.String(), "hash=deadbeef") ||
		!strings.Contains(out.String(), "slot=secondary state=empty") {
		t.Fatalf("unexpected slot-info output: %s", out.String())
	}

	// 验证 hello --catch-window。
	out.Reset()
	errOut.Reset()
	if err := run([]string{"hello", "--catch-window", "--transport", "fake"}, &out, &errOut); err != nil {
		t.Fatalf("hello --catch-window failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(errOut.String(), "115200") || !strings.Contains(out.String(), "mode=boot-recovery") {
		t.Fatalf("unexpected catch-window output stdout=%q stderr=%q", out.String(), errOut.String())
	}
}

type mockSerialDevicePort struct {
	mu          sync.Mutex
	mode        goserial.Mode
	readTimeout time.Duration
	rxBuf       []byte
	closed      bool
	dev         *fakeDeviceState
	dropProbes  int
}

func (m *mockSerialDevicePort) SetMode(mode *goserial.Mode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = *mode
	return nil
}

func (m *mockSerialDevicePort) Read(p []byte) (int, error) {
	deadline := time.Now().Add(m.readTimeout)
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return 0, errors.New("closed")
		}
		if len(m.rxBuf) > 0 {
			n := copy(p, m.rxBuf)
			m.rxBuf = m.rxBuf[n:]
			m.mu.Unlock()
			return n, nil
		}
		m.mu.Unlock()
		if time.Now().After(deadline) {
			return 0, nil
		}
		time.Sleep(time.Millisecond)
	}
}

func (m *mockSerialDevicePort) Write(p []byte) (int, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0, errors.New("closed")
	}
	if m.dropProbes > 0 {
		m.dropProbes--
		m.mu.Unlock()
		return len(p), nil
	}
	m.mu.Unlock()
	if resp := m.dev.handle(p); len(resp) > 0 {
		m.mu.Lock()
		m.rxBuf = append(m.rxBuf, resp...)
		m.mu.Unlock()
	}
	return len(p), nil
}

func (m *mockSerialDevicePort) Drain() error             { return nil }
func (m *mockSerialDevicePort) ResetInputBuffer() error  { return nil }
func (m *mockSerialDevicePort) ResetOutputBuffer() error { return nil }
func (m *mockSerialDevicePort) SetDTR(bool) error        { return nil }
func (m *mockSerialDevicePort) SetRTS(bool) error        { return nil }
func (m *mockSerialDevicePort) GetModemStatusBits() (*goserial.ModemStatusBits, error) {
	return &goserial.ModemStatusBits{}, nil
}
func (m *mockSerialDevicePort) SetReadTimeout(t time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.readTimeout = t
	return nil
}
func (m *mockSerialDevicePort) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}
func (m *mockSerialDevicePort) Break(time.Duration) error { return nil }

func TestCLISerialTransportCatchWindowAndSlotInfo(t *testing.T) {
	origOpen := openSerialPort
	defer func() { openSerialPort = origOpen }()

	var seenCfg serial.Config
	openSerialPort = func(cfg serial.Config) (transport.Transport, error) {
		seenCfg = cfg
		dev := &fakeDeviceState{
			hardwareID:  0x00004600,
			boardID:     1,
			boardRev:    2,
			capacity:    0x32000,
			appVersion:  fwup.Version{Major: 1, Minor: 0, Revision: 0},
			bootVersion: fwup.Version{Major: 1, Minor: 1, Revision: 0},
			cfg: fwup.ProductConfig{
				Provisioned:     true,
				ApplicationPID:  0x0002,
				DeviceSerial:    "HC32SERIAL01",
				HardwareVersion: "1.1",
			},
			slots: fwup.SlotInfoResponse{
				Primary: fwup.SlotRecord{
					State:                1,
					ValidFlags:           0x07,
					SwapMagic:            1,
					ImageOK:              1,
					CopyDone:             1,
					Version:              fwup.Version{Major: 1, Minor: 0, Revision: 0},
					ImageSize:            0x7000,
					HeaderAndProtTLVSize: 0x220,
					ImageHashPrefix:      [4]byte{0xCA, 0xFE, 0xBA, 0xBE},
				},
			},
		}
		mp := &mockSerialDevicePort{
			mode:       goserial.Mode{BaudRate: cfg.BaudRate, DataBits: 8},
			dev:        dev,
			dropProbes: 2, // 模拟前两次探测 Boot 尚未进入监听窗口
		}
		return serial.NewWithPort(cfg.PortName, mp, mp.mode, 5*time.Millisecond), nil
	}

	var out, errOut bytes.Buffer
	if err := run([]string{"hello", "--catch-window", "--transport", "serial", "--port", "/dev/ttyACM0", "--baud", "230400", "--timeout", "2"}, &out, &errOut); err != nil {
		t.Fatalf("serial catch-window failed: %v (%s)", err, errOut.String())
	}
	if seenCfg.PortName != "/dev/ttyACM0" || seenCfg.BaudRate != 115200 {
		t.Fatalf("expected /dev/ttyACM0 @ 115200 for catch-window, got %+v", seenCfg)
	}
	if !strings.Contains(out.String(), "transport=serial") || !strings.Contains(out.String(), "mode=boot-recovery") {
		t.Fatalf("unexpected serial catch-window output: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if err := run([]string{"slot-info", "--transport", "serial", "--port", "/dev/ttyACM0", "--baud", "115200", "--timeout", "5"}, &out, &errOut); err != nil {
		t.Fatalf("serial slot-info failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "slot=primary state=image") || !strings.Contains(out.String(), "hash=cafebabe") {
		t.Fatalf("unexpected serial slot-info output: %s", out.String())
	}
}

func TestCLIProvision(t *testing.T) {
	origOpen := openSerialPort
	defer func() { openSerialPort = origOpen }()

	dev := &fakeDeviceState{
		hardwareID:  0x00004601,
		boardID:     2,
		boardRev:    1,
		capacity:    0x32000,
		appVersion:  fwup.Version{Major: 1, Minor: 0, Revision: 0},
		bootVersion: fwup.Version{Major: 1, Minor: 1, Revision: 0},
		cfg:         fwup.ProductConfig{ApplicationPID: 0x0002},
	}
	openSerialPort = func(cfg serial.Config) (transport.Transport, error) {
		mp := &mockSerialDevicePort{mode: goserial.Mode{BaudRate: cfg.BaudRate, DataBits: 8}, dev: dev}
		return serial.NewWithPort(cfg.PortName, mp, mp.mode, 5*time.Millisecond), nil
	}
	conn := []string{"--transport", "serial", "--port", "/dev/ttyACM1", "--timeout", "5"}
	provision := func(extra ...string) (string, error) {
		dev.mu.Lock()
		dev.expectedSeq, dev.sessionOpen, dev.lastReq, dev.lastResp = 0, false, nil, nil
		dev.mu.Unlock()
		var out, errOut bytes.Buffer
		err := run(append(append([]string{"provision"}, conn...), extra...), &out, &errOut)
		return out.String(), err
	}

	if _, err := provision("--device-serial", "BAD-SN", "--hw-version", "1.0"); err == nil {
		t.Fatal("expected host-side rejection of invalid serial")
	}
	out, err := provision("--device-serial", "USBH0001", "--hw-version", "V1.1")
	if err != nil || !strings.Contains(out, "provisioned device_serial=USBH0001 hardware_version=V1.1 app_pid=0x0002") {
		t.Fatalf("provision failed: %v %q", err, out)
	}
	if out, err = provision("--device-serial", "USBH0001", "--hw-version", "V1.1"); err != nil || !strings.Contains(out, "already provisioned") {
		t.Fatalf("idempotent rerun failed: %v %q", err, out)
	}
	if _, err = provision("--device-serial", "USBH0002", "--hw-version", "V1.1"); err == nil || !strings.Contains(err.Error(), "already provisioned") {
		t.Fatalf("expected conflict error, got %v", err)
	}
}

func TestSerialROMImageSelectsRawInstall(t *testing.T) {
	imagePath := filepath.Join(t.TempDir(), "app.bin")
	data := make([]byte, 0x120)
	data[0] = 0xe9
	binary.LittleEndian.PutUint32(data[0x20:], 0xabcd5432)
	if err := os.WriteFile(imagePath, data, 0600); err != nil {
		t.Fatal(err)
	}
	originalOpen := openSerialPort
	t.Cleanup(func() { openSerialPort = originalOpen })
	opened := 0
	errOpen := errors.New("fake serial open")
	openSerialPort = func(cfg serial.Config) (transport.Transport, error) {
		opened++
		if cfg.PortName != "fake-serial" || cfg.BaudRate != 115200 {
			t.Fatalf("open config = %+v", cfg)
		}
		return nil, errOpen
	}
	for _, opts := range [][]string{{"--product", "extspeaker"}, {"--transport", "serial"}} {
		args := append(append([]string{}, opts...), "--port", "fake-serial", "--baud", "460800", imagePath)
		if err := runInstall(args, io.Discard, io.Discard); !errors.Is(err, errOpen) {
			t.Fatalf("install %v returned %v", opts, err)
		}
	}
	if opened != 2 {
		t.Fatalf("opened %d transports", opened)
	}
}
