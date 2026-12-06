package app

import (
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

type baudProbeFakeTransport struct {
	*fake.Transport
	onSwitch func(rate int)
}

func (f *baudProbeFakeTransport) SetBaudRate(rate int) error {
	if err := f.Transport.SetBaudRate(rate); err != nil {
		return err
	}
	if f.onSwitch != nil {
		f.onSwitch(rate)
	}
	return nil
}

func TestConnectEmitsSerialBaudProbeEventsOnPassiveMatch(t *testing.T) {
	rtc := []byte{0xd3, 0, 2, 0x43, 0x50}
	crc := rtcm.CRC24Q(rtc)
	rtc = append(rtc, byte(crc>>16), byte(crc>>8), byte(crc))

	candidate := core.Candidate{Product: product.USBHost, Port: "/dev/ttyFAKE0", Name: "USBHost"}
	backend := upgradeBackend{candidate: candidate, open: func() transport.Transport {
		tr := &baudProbeFakeTransport{Transport: fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})}
		// 115200 上立即投喂一帧合法 RTCM3，让被动匹配在首个候选即命中，保持测试快速稳定。
		tr.Enqueue(fake.Step{Data: rtc})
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
		return tr
	}}

	var events []SerialBaudProbeEvent
	s := &Service{
		client:      core.New(backend, nil),
		ctx:         t.Context(),
		onBaudProbe: func(ev SerialBaudProbeEvent) { events = append(events, ev) },
	}
	t.Cleanup(func() { _ = s.detach() })

	res := s.Scan()
	if len(res.Devices) != 1 {
		t.Fatalf("unexpected scan: %+v", res)
	}
	if err := s.Connect(res.Devices[0].Key, 0, false); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if len(events) < 3 {
		t.Fatalf("expected probing + matched + locked events, got %d: %+v", len(events), events)
	}
	if events[0].Phase != "passive" || events[0].CurrentBaud != 115200 || events[0].Done {
		t.Fatalf("unexpected first event: %+v", events[0])
	}
	if len(events[0].Candidates) != 6 || events[0].Candidates[0].Status != baud.CandidateProbing {
		t.Fatalf("unexpected candidates in first event: %+v", events[0].Candidates)
	}
	last := events[len(events)-1]
	if !last.Done || last.Phase != "locked" || last.CurrentBaud != 115200 || last.Evidence != baud.PassiveRTCM || last.Port != candidate.Port {
		t.Fatalf("unexpected final event: %+v", last)
	}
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
