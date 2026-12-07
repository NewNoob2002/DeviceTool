package baud

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/rtcm"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

type baudFake struct {
	*fake.Transport
	switches    []int
	onSwitch    func(int)
	switchError func(int) error
}

func (f *baudFake) SetBaudRate(rate int) error {
	f.switches = append(f.switches, rate)
	if f.switchError != nil {
		if err := f.switchError(rate); err != nil {
			return err
		}
	}
	if err := f.Transport.SetBaudRate(rate); err != nil {
		return err
	}
	if f.onSwitch != nil {
		f.onSwitch(rate)
	}
	return nil
}

func TestMatchQuick(t *testing.T) {
	for _, tt := range []struct {
		name       string
		last, rate int
	}{
		{"default", 0, 115200},
		{"last", 76800, 76800},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tr := &baudFake{Transport: fake.New(transport.Info{BaudRate: 115200})}
			defer tr.Close()
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil || req.Command != fwup.CmdHello || tr.Info().BaudRate != tt.rate {
					t.Fatalf("HELLO at %d: %+v, %v", tr.Info().BaudRate, req, err)
				}
				body := fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512})
				resp, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
				if err != nil {
					t.Fatal(err)
				}
				wire, err := resp.Encode()
				if err != nil {
					t.Fatal(err)
				}
				return []fake.Step{{Data: wire}}
			})
			var events []ProbeEvent
			got, err := Match(t.Context(), tr, Options{LastBaud: tt.last, OnProbe: func(ev ProbeEvent) {
				events = append(events, ev)
			}})
			if err != nil || got != (Result{tt.rate, ActiveHello}) || len(tr.Sent()) != 1 {
				t.Fatalf("quick match: %+v, %v, sends=%d", got, err, len(tr.Sent()))
			}
			if len(events) != 2 || events[0].Phase != PhaseQuick || events[0].Status != CandidateProbing ||
				events[1].Phase != PhaseQuick || events[1].CurrentBaud != tt.rate ||
				events[1].Status != CandidateMatched || events[1].Evidence != ActiveHello {
				t.Fatalf("quick events: %+v", events)
			}
		})
	}
}

func TestMatchPassive(t *testing.T) {
	rtc := []byte{0xd3, 0, 2, 0x43, 0x50}
	crc := rtcm.CRC24Q(rtc)
	rtc = append(rtc, byte(crc>>16), byte(crc>>8), byte(crc))
	debug, err := dbg1.NewRequest(dbg1.CmdHello, 9, nil).Encode()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		data []byte
		want Evidence
	}{
		{rtc, PassiveRTCM},
		{debug, PassiveFrame},
	} {
		t.Run(string(tt.want), func(t *testing.T) {
			tr := &baudFake{Transport: fake.New(transport.Info{})}
			defer tr.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			got, err := Match(ctx, tr, Options{LastBaud: 76800, HelloTimeout: time.Millisecond, OnProbe: func(ev ProbeEvent) {
				if ev.Phase == PhasePassive && ev.CurrentBaud == 76800 && ev.Status == CandidateProbing {
					tr.Enqueue(fake.Step{Data: tt.data[:3]}, fake.Step{Data: tt.data[3:]})
				}
			}})
			if err != nil || got != (Result{76800, tt.want}) || len(tr.Sent()) != 1 || !slices.Equal(tr.switches, []int{76800}) {
				t.Fatalf("passive probe: %+v %v sends=%d switches=%v", got, err, len(tr.Sent()), tr.switches)
			}
		})
	}
}

func TestMatchActiveOrderAndHelloValidation(t *testing.T) {
	tr := &baudFake{Transport: fake.New(transport.Info{})}
	defer tr.Close()
	var helloRates []int
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil || req.Command != fwup.CmdHello || req.Sequence != 0 || len(req.Payload) != 0 {
			t.Fatalf("unexpected probe: %+v %v", req, err)
		}
		rate := tr.Info().BaudRate
		helloRates = append(helloRates, rate)
		body := fwup.EncodeHelloResponse(fwup.HelloResponse{Capabilities: 0x18, MaxPayload: 512})
		seq := uint32(0)
		switch rate {
		case 38400:
			seq = 7 // CRC 正确但不是对本次探测的应答。
		case 115200:
			body = []byte{1} // 成功体不合法。
		case 230400:
		default:
			return nil
		}
		resp, err := fwup.NewResponse(req.Command, seq, fwup.StatusOK, body)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := resp.Encode()
		if err != nil {
			t.Fatal(err)
		}
		return []fake.Step{{Data: wire}}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := Match(ctx, tr, Options{LastBaud: 38400, PassiveTimeout: 2 * time.Millisecond, HelloTimeout: 4 * time.Millisecond})
	if err != nil || got != (Result{230400, ActiveHello}) {
		t.Fatalf("active probe: %+v, %v", got, err)
	}
	wantPassive := []int{38400, 115200, 230400, 57600, 19200, 9600}
	wantActive := []int{38400, 115200, 230400}
	if !slices.Equal(tr.switches, append(wantPassive, wantActive...)) || !slices.Equal(helloRates, []int{38400, 38400, 115200, 230400}) {
		t.Fatalf("switches=%v HELLO=%v", tr.switches, helloRates)
	}
}

func TestMatchFailureAndCancel(t *testing.T) {
	tr := fake.New(transport.Info{})
	defer tr.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := Match(ctx, tr, Options{PassiveTimeout: time.Millisecond, HelloTimeout: time.Millisecond}); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("all candidates exhausted: %v", err)
	}
	cancel()
	if _, err := Match(ctx, tr, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled probe: %v", err)
	}

	ctx, cancelQuick := context.WithCancel(t.Context())
	defer cancelQuick()
	tr.SetOnSend(func(context.Context, []byte) error {
		cancelQuick()
		return nil
	})
	var events []ProbeEvent
	if _, err := Match(ctx, tr, Options{OnProbe: func(ev ProbeEvent) { events = append(events, ev) }}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled quick probe: %v", err)
	}
	if len(events) != 1 || events[0].Phase != PhaseQuick || events[0].Status != CandidateProbing {
		t.Fatalf("probe continued after cancel: %+v", events)
	}
}

func TestFileStoreMatchesAndUpdatesIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "baud.json")
	store := &FileStore{Path: path}
	a := Key{USBSerial: "adapter", DeviceSerial: "A"}
	b := Key{USBSerial: "adapter", DeviceSerial: "B"}
	other := Key{USBSerial: "other", DeviceSerial: "A"}
	for _, entry := range []struct {
		key  Key
		rate int
	}{{a, 76800}, {b, 9600}, {other, 57600}, {a, 115200}} {
		if err := store.Remember(entry.key, entry.rate); err != nil {
			t.Fatal(err)
		}
	}
	reopened := &FileStore{Path: path}
	for _, tt := range []struct {
		key  Key
		want int
	}{{a, 115200}, {b, 9600}, {other, 57600}, {Key{USBSerial: "adapter"}, 115200},
		{Key{DeviceSerial: "B"}, 9600}, {Key{USBSerial: "adapter", DeviceSerial: "unknown"}, 0}, {Key{}, 0}} {
		if found, err := reopened.Last(tt.key); found != tt.want || err != nil {
			t.Errorf("Last(%+v) = %d, %v (want %d)", tt.key, found, err, tt.want)
		}
	}
}

func TestMatchContinuesAfterCandidateErrors(t *testing.T) {
	tr := &baudFake{Transport: fake.New(transport.Info{BaudRate: 115200})}
	defer tr.Close()
	switchErr := errors.New("unsupported baud")
	probeErr := errors.New("temporary receive error")
	wire, err := dbg1.NewRequest(dbg1.CmdHello, 0, nil).Encode()
	if err != nil {
		t.Fatal(err)
	}
	tr.switchError = func(rate int) error {
		if rate == 230400 {
			return switchErr
		}
		return nil
	}
	tr.onSwitch = func(rate int) {
		switch rate {
		case 57600:
			tr.Enqueue(fake.Step{Err: probeErr})
		case 38400:
			tr.Enqueue(fake.Step{Data: wire})
		}
	}
	var failedRates []int
	var diagnostics []error
	var misses []string
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := Match(ctx, tr, Options{
		PassiveTimeout: time.Millisecond,
		HelloTimeout:   time.Millisecond,
		OnAttemptError: func(rate int, err error) {
			failedRates = append(failedRates, rate)
			diagnostics = append(diagnostics, err)
		},
		OnProbe: func(ev ProbeEvent) {
			if ev.Phase == PhasePassive && ev.Status == CandidateNoData {
				misses = append(misses, ev.Reason)
			}
		},
	})
	if err != nil || got != (Result{38400, PassiveFrame}) ||
		!slices.Equal(failedRates, []int{230400, 57600}) ||
		!errors.Is(diagnostics[0], switchErr) || !errors.Is(diagnostics[1], probeErr) {
		t.Fatalf("match %+v, %v, failures=%v (%v)", got, err, failedRates, diagnostics)
	}
	if !slices.Equal(misses, []string{"no_valid_frame", "switch: unsupported baud", "temporary receive error"}) {
		t.Fatalf("passive misses: %v", misses)
	}
}

func TestMatchExhaustedSwitchFailuresAndClosedTransport(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		tr := &baudFake{Transport: fake.New(transport.Info{})}
		switchErr := errors.New("unsupported baud")
		if stopped {
			switchErr = transport.ErrClosed
		}
		tr.switchError = func(int) error { return switchErr }
		_, err := Match(t.Context(), tr, Options{})
		_ = tr.Close()
		if stopped {
			if !errors.Is(err, transport.ErrClosed) || len(tr.switches) != 1 {
				t.Fatalf("closed transport continued: %v, %v", err, tr.switches)
			}
		} else if !errors.Is(err, ErrNoMatch) || !errors.Is(err, switchErr) ||
			len(tr.switches) != 1+2*len(Candidates(0)) {
			t.Fatalf("switch errors not reported as exhausted: %v, %v", err, tr.switches)
		}
	}
}

type probeDeadlineFake struct {
	*fake.Transport
	sendCtx, recvCtx context.Context
}

func (tr *probeDeadlineFake) Send(ctx context.Context, data []byte) error {
	tr.sendCtx = ctx
	return tr.Transport.Send(ctx, data)
}

func (tr *probeDeadlineFake) Recv(ctx context.Context, buf []byte) (int, error) {
	tr.recvCtx = ctx
	return tr.Transport.Recv(ctx, buf)
}

func TestActiveHelloSharesSendAndReceiveDeadline(t *testing.T) {
	tr := &probeDeadlineFake{Transport: fake.New(transport.Info{})}
	defer tr.Close()
	tr.SetResponder(func([]byte) []fake.Step {
		return []fake.Step{{Err: context.DeadlineExceeded}}
	})
	start := time.Now()
	_, err := probe(t.Context(), tr, true, HelloWindow)
	if !errors.Is(err, context.DeadlineExceeded) || tr.sendCtx == nil || tr.sendCtx != tr.recvCtx {
		t.Fatalf("separate send and receive contexts: send=%v recv=%v err=%v", tr.sendCtx, tr.recvCtx, err)
	}
	dl, ok := tr.recvCtx.Deadline()
	if !ok || dl.Sub(start) < HelloWindow || dl.Sub(start) > HelloWindow+50*time.Millisecond {
		t.Fatalf("incorrect HELLO deadline: %v", dl.Sub(start))
	}
}

func TestMatchOnProbeReportsPassiveAndActiveCandidates(t *testing.T) {
	tr := &baudFake{Transport: fake.New(transport.Info{})}
	defer tr.Close()
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if tr.Info().BaudRate != 57600 {
			return nil
		}
		body := fwup.EncodeHelloResponse(fwup.HelloResponse{Capabilities: 0x18, MaxPayload: 512})
		resp, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := resp.Encode()
		if err != nil {
			t.Fatal(err)
		}
		return []fake.Step{{Data: wire}}
	})

	var events []ProbeEvent
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := Match(ctx, tr, Options{
		LastBaud:       230400,
		PassiveTimeout: time.Millisecond,
		HelloTimeout:   3 * time.Millisecond,
		OnProbe: func(ev ProbeEvent) {
			events = append(events, ev)
		},
	})
	if err != nil || got != (Result{57600, ActiveHello}) {
		t.Fatalf("match=%+v err=%v", got, err)
	}
	wantRates := []int{230400, 115200, 57600, 38400, 19200, 9600}
	// 快速阶段 1 档，被动阶段 6 档，主动阶段 3 档，每档各两条事件。
	if len(events) != 20 {
		t.Fatalf("unexpected probe event count %d: %+v", len(events), events)
	}
	for i, ev := range events {
		if !slices.Equal(ev.Candidates, wantRates) {
			t.Fatalf("event[%d] candidates=%v want=%v", i, ev.Candidates, wantRates)
		}
		phase, rate, status, reason := PhaseQuick, wantRates[0], CandidateFailed, "no_reply"
		switch {
		case i >= 14:
			phase, rate = PhaseActive, wantRates[(i-14)/2]
		case i >= 2:
			phase, rate, status, reason = PhasePassive, wantRates[(i-2)/2], CandidateNoData, "no_valid_frame"
		}
		if i%2 == 0 {
			status, reason = CandidateProbing, ""
		} else if i == len(events)-1 {
			status, reason = CandidateMatched, ""
		}
		if ev.Phase != phase || ev.CurrentBaud != rate || ev.Status != status || ev.Reason != reason {
			t.Fatalf("unexpected event[%d]: %+v", i, ev)
		}
	}
	last := events[len(events)-1]
	if last.Evidence != ActiveHello {
		t.Fatalf("unexpected final event: %+v", last)
	}
}
