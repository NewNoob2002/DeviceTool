package fake

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/transport"
)

func TestFakeTransportScriptAndResponder(t *testing.T) {
	tr := New(transport.Info{Name: "fake-uart", BaudRate: 115200})
	tr.SetResponder(func(tx []byte) []Step {
		// 将收到的数据拆成两个分片延迟返回，模拟流式分片。
		mid := len(tx) / 2
		return []Step{
			{Data: tx[:mid], Delay: 2 * time.Millisecond},
			{Data: tx[mid:], Delay: 2 * time.Millisecond},
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	req := []byte("HELLO_WORLD")
	if err := tr.Send(ctx, req); err != nil {
		t.Fatalf("Send: %v", err)
	}

	var got []byte
	buf := make([]byte, 4)
	for len(got) < len(req) {
		n, err := tr.Recv(ctx, buf)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		got = append(got, buf[:n]...)
	}
	if !bytes.Equal(got, req) {
		t.Fatalf("got %q, want %q", got, req)
	}
	if sent := tr.Sent(); len(sent) != 1 || !bytes.Equal(sent[0], req) {
		t.Fatalf("unexpected Sent: %v", sent)
	}
}

func TestFakeTransportTimeoutAndClose(t *testing.T) {
	tr := New(transport.Info{}, Step{Delay: 200 * time.Millisecond, Data: []byte("late")})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	buf := make([]byte, 16)
	_, err := tr.Recv(ctx, buf)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}

	if err := tr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, err = tr.Recv(context.Background(), buf)
	if !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("expected ErrClosed, got %v", err)
	}
}

func TestCanceledReadKeepsDelayedBytes(t *testing.T) {
	tr := New(transport.Info{}, Step{Delay: 25 * time.Millisecond, Data: []byte("late")})
	defer tr.Close()
	short, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	var buf [4]byte
	if _, err := tr.Recv(short, buf[:]); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first Recv: %v", err)
	}
	long, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if n, err := tr.Recv(long, buf[:]); err != nil || string(buf[:n]) != "late" {
		t.Fatalf("read after cancellation: %q, %v", buf[:n], err)
	}
}

func TestFakeInputResetAndRateChangeDiscardOldBytes(t *testing.T) {
	for _, switchBaud := range []bool{false, true} {
		tr := New(transport.Info{BaudRate: 115200}, Step{Data: []byte("old")}, Step{Data: []byte("queued")})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		buf := make([]byte, 1)
		if n, err := tr.Recv(ctx, buf); err != nil || n != 1 || string(buf) != "o" {
			t.Fatalf("read before reset = %q, %v", buf, err)
		}
		if switchBaud {
			if err := tr.SetBaudRate(230400); err != nil {
				t.Fatal(err)
			}
		} else if err := tr.ResetInputBuffer(); err != nil {
			t.Fatal(err)
		}
		tr.Enqueue(Step{Data: []byte("fresh")})
		buf = make([]byte, 5)
		if n, err := tr.Recv(ctx, buf); err != nil || string(buf[:n]) != "fresh" {
			t.Fatalf("read after reset = %q, %v", buf[:n], err)
		}
		_ = tr.Close()
		cancel()
	}
}
