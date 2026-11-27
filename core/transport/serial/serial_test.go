package serial

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/transport"
	goserial "go.bug.st/serial"
)

type mockPort struct {
	mode        goserial.Mode
	readTimeout time.Duration
	rxChunks    [][]byte
	txBuf       []byte
	closed      bool
}

func (m *mockPort) SetMode(mode *goserial.Mode) error {
	m.mode = *mode
	return nil
}

func (m *mockPort) Read(p []byte) (int, error) {
	if m.closed {
		return 0, errors.New("closed")
	}
	if len(m.rxChunks) == 0 {
		time.Sleep(m.readTimeout)
		return 0, nil
	}
	chunk := m.rxChunks[0]
	n := copy(p, chunk)
	if n < len(chunk) {
		m.rxChunks[0] = chunk[n:]
	} else {
		m.rxChunks = m.rxChunks[1:]
	}
	return n, nil
}

func (m *mockPort) Write(p []byte) (int, error) {
	if m.closed {
		return 0, errors.New("closed")
	}
	m.txBuf = append(m.txBuf, p...)
	return len(p), nil
}

func (m *mockPort) Drain() error             { return nil }
func (m *mockPort) ResetInputBuffer() error  { return nil }
func (m *mockPort) ResetOutputBuffer() error { return nil }
func (m *mockPort) SetDTR(bool) error        { return nil }
func (m *mockPort) SetRTS(bool) error        { return nil }
func (m *mockPort) GetModemStatusBits() (*goserial.ModemStatusBits, error) {
	return &goserial.ModemStatusBits{}, nil
}
func (m *mockPort) SetReadTimeout(t time.Duration) error {
	m.readTimeout = t
	return nil
}
func (m *mockPort) Close() error {
	m.closed = true
	return nil
}
func (m *mockPort) Break(time.Duration) error { return nil }

func TestSerialTransportMockPort(t *testing.T) {
	mp := &mockPort{
		mode:     goserial.Mode{BaudRate: 115200, DataBits: 8},
		rxChunks: [][]byte{[]byte("FWUP"), []byte("1234")},
	}
	tr := NewWithPort("/dev/ttyMock0", mp, mp.mode, 5*time.Millisecond)
	if tr.Info().Kind != transport.KindSerial || tr.Info().BaudRate != 115200 {
		t.Fatalf("unexpected info: %+v", tr.Info())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	if err := tr.Send(ctx, []byte("ping")); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !bytes.Equal(mp.txBuf, []byte("ping")) {
		t.Fatalf("txBuf = %q, want ping", mp.txBuf)
	}

	buf := make([]byte, 16)
	var got []byte
	for len(got) < 8 {
		n, err := tr.Recv(ctx, buf)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		got = append(got, buf[:n]...)
	}
	if !bytes.Equal(got, []byte("FWUP1234")) {
		t.Fatalf("got %q, want FWUP1234", got)
	}

	// 验证波特率切换。
	if err := tr.SetBaudRate(230400); err != nil {
		t.Fatalf("SetBaudRate: %v", err)
	}
	if tr.Info().BaudRate != 230400 || mp.mode.BaudRate != 230400 {
		t.Fatalf("baud not updated: info=%d port=%d", tr.Info().BaudRate, mp.mode.BaudRate)
	}

	// 验证无数据时遵循 context 超时。
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer shortCancel()
	_, err := tr.Recv(shortCtx, buf)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}

	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !mp.closed {
		t.Fatalf("expected underlying port closed")
	}
}
