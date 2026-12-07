package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/baud"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/rtcm"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func TestConnectEmitsSerialBaudProbeEvents(t *testing.T) {
	rtc := []byte{0xd3, 0, 2, 0x43, 0x50}
	crc := rtcm.CRC24Q(rtc)
	rtc = append(rtc, byte(crc>>16), byte(crc>>8), byte(crc))

	for _, tt := range []struct {
		name       string
		last, rate int
		evidence   baud.Evidence
		phases     []string
	}{
		{"default", 0, 115200, baud.ActiveHello, []string{"quick", "locked"}},
		{"cached", 57600, 57600, baud.ActiveHello, []string{"quick", "locked"}},
		{"wrong cache", 38400, 115200, baud.ActiveHello, []string{"quick", "passive", "active", "locked"}},
		{"passive", 0, 115200, baud.PassiveRTCM, []string{"quick", "passive", "locked"}},
		{"cancel", 0, 0, "", []string{"quick", "failed"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			initial := tt.last
			if initial == 0 {
				initial = 115200
			}
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			candidate := core.Candidate{Product: product.USBHost, Port: "/dev/ttyFAKE0", Name: "USBHost", SerialNumber: "ADAPTER"}
			tr := &baudProbeReadScript{Transport: fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: initial})}
			t.Cleanup(func() { _ = tr.Close() })
			dropFirstHello := tt.evidence == baud.PassiveRTCM
			tr.SetResponder(func(raw []byte) []fake.Step {
				if req, err := dbg1.DecodeFrame(raw); err == nil {
					return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
				}
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				switch req.Command {
				case fwup.CmdHello:
					if tt.rate == 0 {
						cancel()
					}
					if tr.Info().BaudRate != tt.rate || dropFirstHello {
						dropFirstHello = false
						return []fake.Step{{Err: context.DeadlineExceeded}}
					}
					return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeHelloResponse(fwup.HelloResponse{
						MaxPayload: fwup.MaxPayload, Capabilities: fwup.CapProductConfig | fwup.CapReboot,
					}))
				case fwup.CmdProductConfigGet:
					return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeProductConfigResponse(fwup.ProductConfig{
						Provisioned: true, DeviceSerial: "UHPROBE1", HardwareVersion: "1.1",
					}))
				case fwup.CmdDeviceInfo:
					return makeFWUPReply(t, req, fwup.StatusOK, fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{}))
				default:
					return makeFWUPReply(t, req, fwup.StatusUnsupportedCommand, nil)
				}
			})
			backend := upgradeBackend{candidate: candidate, open: func() transport.Transport { return tr }}
			dir := t.TempDir()
			store := &baud.FileStore{Path: filepath.Join(dir, "baud.json")}
			if tt.last != 0 {
				if err := store.Remember(baud.Key{USBSerial: candidate.SerialNumber}, tt.last); err != nil {
					t.Fatal(err)
				}
			}
			var events []SerialBaudProbeEvent
			// 被动轮使用脚本化读取，避免等待完整监听窗口。
			passiveStep := fake.Step{Err: context.DeadlineExceeded}
			if tt.evidence == baud.PassiveRTCM {
				passiveStep = fake.Step{Data: rtc}
			}
			s := &Service{client: core.New(backend, store), ctx: ctx, guardDir: dir, onBaudProbe: func(ev SerialBaudProbeEvent) {
				events = append(events, ev)
				if ev.Phase == "passive" {
					for _, c := range ev.Candidates {
						if c.Baud == ev.CurrentBaud && c.Status == baud.CandidateProbing {
							tr.next = &passiveStep
							break
						}
					}
				}
			}}
			t.Cleanup(func() { _ = s.detach() })

			res := s.Scan()
			if len(res.Devices) != 1 {
				t.Fatalf("unexpected scan: %+v", res)
			}
			err := s.Connect(res.Devices[0].Key, 0, false)
			var phases []string
			for _, ev := range events {
				if len(phases) == 0 || phases[len(phases)-1] != ev.Phase {
					phases = append(phases, ev.Phase)
				}
			}
			if !slices.Equal(phases, tt.phases) {
				t.Fatalf("Connect: %v, phases=%v, want %v", err, phases, tt.phases)
			}
			first, last := events[0], events[len(events)-1]
			if first.CurrentBaud != initial || first.Done || len(first.Candidates) != 6 || first.Candidates[0].Status != baud.CandidateProbing {
				t.Fatalf("unexpected first event: %+v", first)
			}
			if tt.rate == 0 {
				if !errors.Is(err, context.Canceled) || !last.Done || last.Error != context.Canceled.Error() ||
					last.Candidates[0].Status != baud.CandidateFailed || last.Candidates[0].Reason != last.Error || len(tr.Sent()) != 1 {
					t.Fatalf("canceled Connect: %v, event=%+v", err, last)
				}
				return
			}
			if err != nil || !last.Done || last.CurrentBaud != tt.rate || last.Evidence != tt.evidence || last.Port != candidate.Port {
				t.Fatalf("Connect: %v, final event=%+v", err, last)
			}
			if tt.last != 0 && tt.last != tt.rate {
				if len(events) != 19 {
					t.Fatalf("expected 19 fallback events, got %d: %+v", len(events), events)
				}
				quickMiss := events[1].Candidates[0]
				passiveMiss := events[3].Candidates[0]
				activeFirst := events[14].Candidates[0]
				if quickMiss.Status != baud.CandidateFailed || quickMiss.Reason != "no_reply" ||
					passiveMiss.Status != baud.CandidateNoData || passiveMiss.Reason != "no_valid_frame" ||
					activeFirst.Status != baud.CandidateProbing || activeFirst.Reason != "" {
					t.Fatalf("fallback events: quick=%+v passive=%+v active=%+v", quickMiss, passiveMiss, activeFirst)
				}
			}
		})
	}
}

type baudProbeReadScript struct {
	*fake.Transport
	next *fake.Step
}

func (tr *baudProbeReadScript) Recv(ctx context.Context, buf []byte) (int, error) {
	if step := tr.next; step != nil {
		tr.next = nil
		return copy(buf, step.Data), step.Err
	}
	return tr.Transport.Recv(ctx, buf)
}

func TestConnectEmitsBootWindowEventsOnCatchBootFailure(t *testing.T) {
	candidate := core.Candidate{Product: product.USBHost, Port: "/dev/ttyFAKE1", Name: "USBHost"}
	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		tr.SetResponder(func([]byte) []fake.Step {
			return []fake.Step{{Err: transport.ErrClosed}}
		})
		return tr
	}}

	var events []SerialBaudProbeEvent
	s := &Service{
		client:      core.New(backend, nil),
		ctx:         t.Context(),
		onBaudProbe: func(ev SerialBaudProbeEvent) { events = append(events, ev) },
	}
	res := s.Scan()
	if err := s.Connect(res.Devices[0].Key, 0, true); err == nil {
		t.Fatal("expected catch boot connect to fail")
	}
	if len(events) != 2 {
		t.Fatalf("expected boot_window start + failed done, got %d: %+v", len(events), events)
	}
	if events[0].Phase != "boot_window" || events[0].CurrentBaud != 115200 || events[0].Done {
		t.Fatalf("unexpected boot window start event: %+v", events[0])
	}
	if events[1].Phase != "failed" || !events[1].Done || events[1].Error == "" {
		t.Fatalf("unexpected boot window finish event: %+v", events[1])
	}
}
