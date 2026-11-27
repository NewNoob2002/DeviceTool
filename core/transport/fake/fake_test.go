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
