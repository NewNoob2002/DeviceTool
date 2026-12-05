package session

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

type observedRead struct {
	*fake.Transport
	started        chan struct{}
	readers        atomic.Int32
	concurrent     atomic.Bool
	returnOnCancel []byte
}

func (tr *observedRead) Recv(ctx context.Context, buf []byte) (int, error) {
	if tr.readers.Add(1) > 1 {
		tr.concurrent.Store(true)
	}
	defer tr.readers.Add(-1)
	tr.started <- struct{}{}
	if tr.returnOnCancel != nil {
		<-ctx.Done()
		n := copy(buf, tr.returnOnCancel)
		tr.returnOnCancel = nil
		return n, ctx.Err()
	}
	return tr.Transport.Recv(ctx, buf)
}

func awaitRead(t *testing.T, ctx context.Context, tr *observedRead) {
	t.Helper()
	select {
	case <-tr.started:
	case <-ctx.Done():
		t.Fatal("session did not start reading")
	}
}

func debugEvent(t *testing.T, seq uint32) []byte {
	t.Helper()
	raw, err := (dbg1.Frame{Command: dbg1.CmdEvtLog, Flags: dbg1.FlagEvent, Sequence: seq,
		Payload: []byte{3, 0, 0, 0, 0, 1, 'x'}}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPassiveReadHandoffKeepsBytesAndEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	event := debugEvent(t, 10)
	following := debugEvent(t, 11)
	tr := &observedRead{Transport: fake.New(transport.Info{BaudRate: 115200}),
		started: make(chan struct{}, 16), returnOnCancel: append([]byte("raw"), event[:8]...)}
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		resp, err := (dbg1.Frame{Command: req.Command, Flags: dbg1.FlagResponse, Sequence: req.Sequence, Payload: []byte{0, 0}}).Encode()
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		mixed := append(bytes.Clone(event[8:]), resp...)
		mixed = append(mixed, following...)
		return []fake.Step{{Data: mixed}}
	})
	events := make(chan dbg1.Event, 4)
	bypass := make(chan []byte, 4)
	s := New(tr, Options{OnDBG1Event: func(ev dbg1.Event) { events <- ev }, OnBypass: func(b []byte) { bypass <- b }})
	defer s.Close()
	if err := s.SetPassiveReceive(ctx, true); err != nil {
		t.Fatal(err)
	}
	awaitRead(t, ctx, tr)
	if _, err := s.RequestDBG1(ctx, dbg1.CmdClearStats, nil); err != nil {
		t.Fatal(err)
	}
	for _, seq := range []uint32{10, 11} {
		select {
		case ev := <-events:
			if ev.Sequence != seq {
				t.Fatalf("event sequence = %d, want %d", ev.Sequence, seq)
			}
		case <-ctx.Done():
			t.Fatalf("lost event %d", seq)
		}
	}
	if b := <-bypass; string(b) != "raw" {
		t.Fatalf("canceled read lost bypass bytes: %q", b)
	}
	if tr.concurrent.Load() {
		t.Fatal("more than one transport reader")
	}
	if err := s.SetPassiveReceive(ctx, false); err != nil {
		t.Fatal(err)
	}
	if tr.readers.Load() != 0 {
		t.Fatal("reader still active after disabling passive receive")
	}
	tr.Enqueue(fake.Step{Data: debugEvent(t, 12)})
	if err := s.SetPassiveReceive(ctx, true); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Sequence != 12 {
			t.Fatalf("idle event: %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("idle event not delivered")
	}
}

func TestPassiveErrorCanBeReenabledAndCloseInterrupts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	linkErr := errors.New("injected failure")
	tr := &observedRead{
		Transport: fake.New(transport.Info{}, fake.Step{Err: linkErr}),
		started:   make(chan struct{}, 16),
	}
	readErrors := make(chan error, 1)
	s := New(tr, Options{PassiveReceive: true, OnReceiveError: func(err error) { readErrors <- err }})
	defer s.Close()
	awaitRead(t, ctx, tr)
	select {
	case err := <-readErrors:
		if !errors.Is(err, linkErr) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("no notification of passive failure")
	}
	if err := s.SetPassiveReceive(ctx, true); err != nil {
		t.Fatal(err)
	}
	awaitRead(t, ctx, tr)
	done := make(chan error, 1)
	go func() { done <- s.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("Close did not cancel idle receive")
	}
}
