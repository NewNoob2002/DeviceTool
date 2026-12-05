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
	resetErr    error
	resets      int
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

func (m *mockPort) Drain() error { return nil }
func (m *mockPort) ResetInputBuffer() error {
	m.resets++
	if m.resetErr != nil {
		return m.resetErr
	}
	m.rxChunks = nil
	return nil
}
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

func TestSerialOpenClearsInputAndClosesOnResetFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		mp := &mockPort{rxChunks: [][]byte{[]byte("stale")}}
		if fail {
			mp.resetErr = errors.New("cannot flush")
		}
		tr, err := open(Config{PortName: "fake", BaudRate: 115200},
			func(_ string, mode *goserial.Mode) (goserial.Port, error) {
				mp.mode = *mode
				return mp, nil
			})
		if mp.resets != 1 {
			t.Fatalf("open cleared input %d times", mp.resets)
		}
		if fail {
			if tr != nil || !errors.Is(err, mp.resetErr) || !mp.closed {
				t.Fatalf("flush error did not close port: %+v %v", tr, err)
			}
			continue
		}
		if err != nil || len(mp.rxChunks) != 0 {
			t.Fatalf("open retained stale serial input: %v, %q", err, mp.rxChunks)
		}
		_ = tr.Close()
	}
}

type blockingWritePort struct {
	*mockPort
	writing, resume chan struct{}
}

func (m *blockingWritePort) Write(p []byte) (int, error) {
	close(m.writing)
	<-m.resume
	return m.mockPort.Write(p)
}

func TestSerialWriteCannotBeInterruptedInsidePortWrite(t *testing.T) {
	port := &blockingWritePort{mockPort: &mockPort{}, writing: make(chan struct{}), resume: make(chan struct{})}
	tr := NewWithPort("blocked", port, goserial.Mode{}, time.Millisecond)
	defer tr.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- tr.Send(ctx, []byte("hello")) }()
	<-port.writing
	cancel()
	select {
	case err := <-done:
		close(port.resume)
		t.Fatalf("write returned before the port was released: %v", err)
	case <-time.After(10 * time.Millisecond):
	}
	close(port.resume)
	if err := <-done; err != nil {
		t.Fatalf("completed write: %v", err)
	}
}
