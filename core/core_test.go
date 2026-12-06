package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/baud"
	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/rtcm"
	"github.com/hc32-proj/devicetool/core/session"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

type testBackend struct {
	candidates []Candidate
	open       func(Candidate, framing.Kind, int) (transport.Transport, error)
}

func (b testBackend) Discover(context.Context) ([]Candidate, error) {
	return b.candidates, nil
}
func (b testBackend) Open(_ context.Context, d Candidate, k framing.Kind, rate int) (transport.Transport, error) {
	return b.open(d, k, rate)
}

func fwResponse(t *testing.T, req fwup.Frame, body []byte) []byte {
	t.Helper()
	return fwResponseStatus(t, req, fwup.StatusOK, body)
}

func fwResponseStatus(t *testing.T, req fwup.Frame, status fwup.Status, body []byte) []byte {
	t.Helper()
	frame, err := fwup.NewResponse(req.Command, req.Sequence, status, body)
	if err != nil {
		t.Error(err)
		return nil
	}
	wire, err := frame.Encode()
	if err != nil {
		t.Error(err)
	}
	return wire
}

func debugWire(t *testing.T, frame dbg1.Frame) []byte {
	t.Helper()
	wire, err := frame.Encode()
	if err != nil {
		t.Error(err)
	}
	return wire
}

func testRTCM() []byte {
	b := []byte{0xd3, 0, 2, 0x43, 0x50}
	crc := rtcm.CRC24Q(b)
	return append(b, byte(crc>>16), byte(crc>>8), byte(crc))
}

func debugReply(t *testing.T, req dbg1.Frame) []fake.Step {
	body := make([]byte, 2)
	switch req.Command {
	case dbg1.CmdHello:
		body = append(body, 1, 0, 0, 1, 0xf7, 1, 0, 0, 1, 0)
	case dbg1.CmdStreamSet:
	default:
		t.Errorf("unexpected DBG1 command %s", req.Command)
	}
	return []fake.Step{{Data: debugWire(t, dbg1.Frame{
		Command: req.Command, Sequence: req.Sequence, Flags: dbg1.FlagResponse, Payload: body,
	})}}
}

func TestUSBHostConnectAutoBaudAndEventSubscription(t *testing.T) {
	for _, expected := range []string{"USBHOST1", "WRONG"} {
		t.Run(expected, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			fromPort := Candidate{Product: product.USBHost, Port: "fake-uart", SerialNumber: "ADAPTER"}
			tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 57600}, fake.Step{Data: testRTCM()})
			tr.SetResponder(func(raw []byte) []fake.Step {
				if req, err := dbg1.DecodeFrame(raw); err == nil {
					return debugReply(t, req)
				}
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				var body []byte
				switch req.Command {
				case fwup.CmdHello:
					body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: 0x18})
				case fwup.CmdProductConfigGet:
					body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{
						Provisioned: true, DeviceSerial: "USBHOST1", HardwareVersion: "1.1", ApplicationPID: 2,
					})
				case fwup.CmdAbort:
					if expected == "WRONG" {
						t.Error("ABORT sent to device with a mismatched identity")
					}
					return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusUnsupportedCommand, nil)}}
				default:
					t.Errorf("unexpected FWUP command %s", req.Command)
				}
				return []fake.Step{{Data: fwResponse(t, req, body)}}
			})
			store := &baud.FileStore{Path: t.TempDir() + "/baud.json"}
			if err := store.Remember(baud.Key{USBSerial: "ADAPTER", DeviceSerial: expected}, 57600); err != nil {
				t.Fatal(err)
			}
			backend := testBackend{candidates: []Candidate{fromPort}, open: func(d Candidate, k framing.Kind, rate int) (transport.Transport, error) {
				if d != fromPort || k != framing.KindFWUP || rate != 57600 {
					t.Fatalf("unexpected Open(%+v, %s, %d)", d, k, rate)
				}
				return tr, nil
			}}
			client := New(backend, store)
			found, err := client.Discover(ctx)
			if err != nil || !slices.Equal(found, []Candidate{fromPort}) {
				t.Fatalf("discover: %+v %v", found, err)
			}

			c, err := client.Connect(ctx, fromPort, ConnectOptions{ExpectedDeviceSerial: expected})
			if expected == "WRONG" {
				if !errors.Is(err, ErrIdentityMismatch) {
					if c != nil {
						_ = c.Close()
					}
					t.Fatalf("identity failure: %v", err)
				}
				if _, err := tr.Recv(ctx, make([]byte, 1)); !errors.Is(err, transport.ErrClosed) {
					t.Fatalf("failed connection leaked transport: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			d := c.Device()
			if d.Mode != product.ModeApp || d.SerialNumber != expected || d.BaudRate != 57600 ||
				d.BaudEvidence != baud.PassiveRTCM || d.DBG1.Capabilities != 0x1f7 || d.DebugError != "" || d.BaudCacheError != "" {
				t.Fatalf("device = %+v", d)
			}
			if !slices.ContainsFunc(d.VisibleFeatures(), func(f product.Feature) bool { return f.ID == "reprobe" }) {
				t.Fatalf("reprobe not visible: %+v", d.VisibleFeatures())
			}

			sub := c.Subscribe(ctx, 8)
			slow := c.Subscribe(ctx, 1)
			payload, err := dbg1.EncodeStreamSet(100, 3)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.RequestDBG1(ctx, dbg1.CmdStreamSet, payload); err != nil {
				t.Fatal(err)
			}
			var mixed []byte
			for seq := uint32(1); seq <= 3; seq++ {
				ev := debugWire(t, dbg1.Frame{Command: dbg1.CmdEvtTelemetry, Flags: dbg1.FlagEvent, Sequence: seq,
					Payload: []byte{0x62, 4, 8, 0, 0, 0}})
				if seq == 2 {
					rtc := testRTCM()
					mixed = append(mixed, rtc[:4]...)
					mixed = append(mixed, ev...)
					mixed = append(mixed, rtc[4:]...)
				} else {
					mixed = append(mixed, ev...)
				}
			}
			tr.Enqueue(fake.Step{Data: mixed})
			for i := uint32(1); i <= 3; i++ {
				ev := waitEvent(t, ctx, sub)
				if ev.Debug == nil || ev.Debug.Sequence != i || ev.Debug.Fields[0].Value != uint32(8) {
					t.Fatalf("unexpected event: %+v", ev)
				}
			}
			if stats := c.RTCMStats(); len(stats) != 1 || stats[0].Type != 1077 || stats[0].Count != 1 {
				t.Fatalf("RTCM report: %+v", stats)
			}
			if slow.Dropped() != 2 {
				t.Fatalf("slow subscription dropped %d events", slow.Dropped())
			}
			if !c.PassiveReceive() {
				t.Fatal("App did not enable passive receive")
			}
			linkErr := errors.New("idle read failed")
			tr.Enqueue(fake.Step{Err: linkErr})
			checkPassiveEvent(t, waitEvent(t, ctx, sub), false, linkErr.Error())
			if c.PassiveReceive() {
				t.Fatal("passive state still enabled after an idle error")
			}
			if err := c.SetPassiveReceive(ctx, true); err != nil {
				t.Fatal(err)
			}
			checkPassiveEvent(t, waitEvent(t, ctx, sub), true, "")
			tr.Enqueue(fake.Step{Data: debugWire(t, dbg1.Frame{
				Command: dbg1.CmdEvtTelemetry, Flags: dbg1.FlagEvent, Sequence: 4,
				Payload: []byte{0x62, 4, 8, 0, 0, 0},
			})})
			ev := waitEvent(t, ctx, sub)
			if ev.Debug == nil || ev.Debug.Sequence != 4 {
				t.Fatalf("passive read did not recover: %+v", ev)
			}
			if err := c.SetPassiveReceive(ctx, false); err != nil {
				t.Fatal(err)
			}
			checkPassiveEvent(t, waitEvent(t, ctx, sub), false, "")
			sub.Close()
			if _, open := <-sub.Events; open {
				t.Fatal("closed subscription remained open")
			}
		})
	}
}

func TestSLAMAppRoutesDebugToSecondUSBInterface(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	d := Candidate{Product: product.SLAM, VID: 0xcafe, PID: 0x08, SerialNumber: "SLAM1"}
	control := fake.New(transport.Info{VID: d.VID, PID: d.PID, SerialNumber: d.SerialNumber})
	control.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		if req.Command == fwup.CmdAbort {
			return []fake.Step{{Data: fwResponse(t, req, nil)}}
		}
		return []fake.Step{{Data: fwResponse(t, req, fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: 0x18}))}}
	})
	debug := fake.New(transport.Info{})
	debug.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		return debugReply(t, req)
	})
	var opened []framing.Kind
	client := New(testBackend{open: func(_ Candidate, k framing.Kind, _ int) (transport.Transport, error) {
		opened = append(opened, k)
		if k == framing.KindFWUP {
			return control, nil
		}
		return debug, nil
	}}, nil)
	c, err := client.Connect(ctx, d, ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Device().SerialNumber != "SLAM1" || c.Device().Mode != product.ModeApp || !slices.Equal(opened, []framing.Kind{framing.KindFWUP, framing.KindDBG1}) {
		t.Fatalf("connected device = %+v, opened = %v", c.Device(), opened)
	}
	subCtx, cancelSub := context.WithCancel(ctx)
	sub := c.Subscribe(subCtx, 1)
	debug.Enqueue(fake.Step{Data: debugWire(t, dbg1.Frame{
		Command: dbg1.CmdEvtLog, Flags: dbg1.FlagEvent, Payload: []byte{3, 0, 0, 0, 0, 2, 'o', 'k'},
	})})
	ev := waitEvent(t, ctx, sub)
	if ev.Debug == nil || ev.Debug.Text != "ok" {
		t.Fatalf("USB DBG1 event = %+v", ev)
	}
	cancelSub()
	select {
	case _, open := <-sub.Events:
		if open {
			t.Fatal("canceled subscription still open")
		}
	case <-ctx.Done():
		t.Fatal("subscription did not close")
	}
}

func TestBootRecoveryInstallEmitsProgressAndSerializesOperations(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	d := Candidate{Product: product.USBHost, Port: "fake-rec", SerialNumber: "ADAPTER"}
	encoded, err := os.ReadFile("image/testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil {
		t.Fatal(err)
	}

	tr := fake.New(transport.Info{BaudRate: 115200})
	atBegin := make(chan struct{}, 1)
	continueBegin := make(chan struct{})
	tr.SetOnSend(func(ctx context.Context, raw []byte) error {
		frame, err := fwup.DecodeFrame(raw)
		if err == nil && frame.Command == fwup.CmdBegin {
			atBegin <- struct{}{}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-continueBegin:
			}
		}
		return err
	})
	var installed []byte
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		var body []byte
		switch req.Command {
		case fwup.CmdHello:
			body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: 0x5f})
		case fwup.CmdProductConfigGet:
			body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{
				Provisioned: true, DeviceSerial: "USBHOST1", HardwareVersion: "1.1", ApplicationPID: 2,
			})
		case fwup.CmdDeviceInfo:
			body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
				HardwareID: 0x4600, BoardID: 1, BoardRevision: 2, ImageCapacity: 196608,
			})
		case fwup.CmdAbort:
		case fwup.CmdBegin:
			meta, err := fwup.DecodeBeginRequest(req.Payload)
			if err != nil || meta.ImageSize != uint32(len(data)) || meta.ImageCRC32 != framing.CRC32(data) {
				t.Errorf("invalid BEGIN %+v: %v", meta, err)
			}
		case fwup.CmdData:
			installed = append(installed, req.Payload[4:]...)
			body = binary.LittleEndian.AppendUint32(nil, uint32(len(installed)))
		case fwup.CmdEnd:
			body = binary.LittleEndian.AppendUint32(nil, uint32(len(installed)))
			body = binary.LittleEndian.AppendUint32(body, framing.CRC32(installed))
		case fwup.CmdCommit:
			if !bytes.Equal(installed, data) {
				t.Error("installed data mismatch")
			}
		default:
			t.Errorf("unexpected boot command %s", req.Command)
		}
		return []fake.Step{{Data: fwResponse(t, req, body)}}
	})
	c, err := New(testBackend{open: func(_ Candidate, k framing.Kind, rate int) (transport.Transport, error) {
		if k != framing.KindFWUP || rate != 115200 {
			t.Fatalf("unexpected recovery open: %s %d", k, rate)
		}
		return tr, nil
	}}, nil).Connect(ctx, d, ConnectOptions{CatchBootWindow: true, ExpectedDeviceSerial: "USBHOST1"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sub := c.Subscribe(ctx, 8)
	done := make(chan error, 1)
	go func() { _, err := c.Install(ctx, data); done <- err }()
	select {
	case <-atBegin:
	case <-ctx.Done():
		t.Fatal("installation did not reach BEGIN")
	}
	_, overlap := c.DeviceInfo(ctx)
	close(continueBegin)
	if !errors.Is(overlap, ErrBusy) {
		t.Fatalf("overlapping operation: %v", overlap)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("installation did not finish")
	}
	for _, stage := range []session.InstallStage{
		session.StageDeviceInfo, session.StageErasing, session.StageTransferring, session.StageVerifying, session.StageCommitting,
	} {
		ev := waitEvent(t, ctx, sub)
		if ev.Upgrade == nil || ev.Upgrade.Stage != stage || ev.Upgrade.TotalBytes != len(data) {
			t.Fatalf("expected %s progress, got %+v", stage, ev.Upgrade)
		}
	}
}

func waitEvent(t *testing.T, ctx context.Context, sub *Subscription) Event {
	t.Helper()
	select {
	case ev, open := <-sub.Events:
		if !open {
			t.Fatal("subscription closed unexpectedly")
		}
		return ev
	case <-ctx.Done():
		t.Fatal("timed out waiting for event")
		return Event{}
	}
}

func checkPassiveEvent(t *testing.T, ev Event, want bool, wantErr string) {
	t.Helper()
	if ev.PassiveReceive == nil || *ev.PassiveReceive != want || ev.ReceiveError != wantErr {
		t.Fatalf("passive status %v / %q: %+v", want, wantErr, ev)
	}
}

func TestConnectionCloseAbortsBeforeTransportClose(t *testing.T) {
	tr := fake.New(transport.Info{})
	abortAttempt := make(chan time.Duration, 1)
	conn := newConnection()
	conn.fw = session.New(tr, session.Options{})
	defer conn.Close()
	tr.SetOnSend(func(ctx context.Context, raw []byte) error {
		f, err := fwup.DecodeFrame(raw)
		if err == nil && f.Command == fwup.CmdAbort {
			deadline, _ := ctx.Deadline()
			abortAttempt <- time.Until(deadline)
		}
		return err
	})
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		var body []byte
		if req.Command == fwup.CmdHello {
			body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload, Capabilities: fwup.CapBootInstallMask})
		}
		return []fake.Step{{Data: fwResponse(t, req, body)}}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := conn.fw.Hello(ctx); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case duration := <-abortAttempt:
		if duration <= 0 || duration > time.Second {
			t.Fatalf("ABORT deadline remaining: %v", duration)
		}
	default:
		t.Fatal("Close did not try ABORT")
	}
	if _, err := tr.Recv(ctx, make([]byte, 1)); !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("transport still open after Close: %v", err)
	}
}

func TestConnectionInstallLostCommitOrConcurrentClose(t *testing.T) {
	encoded, err := os.ReadFile("image/testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		closing bool
		wantErr error
	}{
		{"lost COMMIT", false, session.ErrCommitOutcomeUnknown},
		{"close during BEGIN", true, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			tr := fake.New(transport.Info{})
			atBegin := make(chan struct{}, 1)
			abortDeadline := make(chan time.Time, session.DefaultAttempts+1)
			var abortsSent int
			tr.SetOnSend(func(ctx context.Context, raw []byte) error {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return err
				}
				if tc.closing && req.Command == fwup.CmdBegin {
					atBegin <- struct{}{}
					<-ctx.Done()
					return ctx.Err()
				}
				if req.Command == fwup.CmdAbort {
					abortsSent++
					if abortsSent == 1 {
						return nil
					}
					deadline, _ := ctx.Deadline()
					abortDeadline <- deadline
				}
				return nil
			})
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, _ := fwup.DecodeFrame(raw)
				var body []byte
				switch req.Command {
				case fwup.CmdHello:
					body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload,
						Capabilities: fwup.CapBootInstallMask | fwup.CapProductConfig})
				case fwup.CmdProductConfigGet:
					body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{
						Provisioned: true, DeviceSerial: "USBHOST1", HardwareVersion: "1.1",
					})
				case fwup.CmdDeviceInfo:
					body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
						HardwareID: 0x4600, BoardID: 1, BoardRevision: 2, ImageCapacity: 196608,
					})
				case fwup.CmdData:
					off := binary.LittleEndian.Uint32(req.Payload)
					body = binary.LittleEndian.AppendUint32(nil, off+uint32(len(req.Payload)-4))
				case fwup.CmdEnd:
					body = binary.LittleEndian.AppendUint32(nil, uint32(len(data)))
					body = binary.LittleEndian.AppendUint32(body, framing.CRC32(data))
				case fwup.CmdCommit:
					return []fake.Step{{Err: context.DeadlineExceeded}}
				case fwup.CmdAbort:
					if abortsSent > 1 {
						return nil
					}
				}
				return []fake.Step{{Data: fwResponse(t, req, body)}}
			})
			conn := newConnection()
			conn.fw = session.New(tr, session.Options{})
			defer conn.Close()
			installed := make(chan error, 1)
			go func() { _, err := conn.Install(ctx, data); installed <- err }()
			if tc.closing {
				select {
				case <-atBegin:
				case <-ctx.Done():
					t.Fatal("Install did not reach BEGIN")
				}
				started := time.Now()
				if err := conn.Close(); err != nil {
					t.Fatal(err)
				}
				if elapsed := time.Since(started); elapsed >= 1500*time.Millisecond {
					t.Fatalf("Close exceeded one shared budget: %v", elapsed)
				}
				select {
				case deadline := <-abortDeadline:
					if deadline.IsZero() || deadline.After(started.Add(1100*time.Millisecond)) {
						t.Fatalf("ABORT did not inherit Close deadline: %v", deadline.Sub(started))
					}
				default:
					t.Fatal("Close did not send ABORT")
				}
			}
			select {
			case err := <-installed:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Install = %v, want %v", err, tc.wantErr)
				}
			case <-ctx.Done():
				t.Fatal("Install did not finish")
			}
			if err := conn.Close(); err != nil {
				t.Fatal(err)
			}
			var commits, aborts int
			for _, raw := range tr.Sent() {
				req, _ := fwup.DecodeFrame(raw)
				switch req.Command {
				case fwup.CmdCommit:
					commits++
				case fwup.CmdAbort:
					aborts++
				}
			}
			if tc.closing && (commits != 0 || aborts != 2) || !tc.closing && (commits != 1 || aborts != 1) {
				t.Fatalf("COMMIT sent %d times, ABORT sent %d times", commits, aborts)
			}
		})
	}
}

func TestAdminChallengeAuthAndFactoryErase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	const keyPEM = `-----BEGIN PRIVATE KEY-----
MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgAQIDBAUGBwgJCgsM
DQ4PEBESExQVFhcYGRobHB0eHyChRANCAARRXD1uueOWuQTT/sp/VP3NDMHpl783
XcpRWtCmw7QDX0U2vjpQ8xj7+aVHWQKiIVAr7w1X4IxTsswKVvF9n5NU
-----END PRIVATE KEY-----`
	adminKey, err := fwup.ParseAdminKeyPEM([]byte(keyPEM))
	if err != nil {
		t.Fatal(err)
	}

	var currentChallenge [fwup.AdminChallengeSize]byte
	var challengeActive, authed, erased bool
	var helloCount, authAttempts int
	d := Candidate{Product: product.SLAM, VID: 0xcafe, PID: 1, SerialNumber: "SLAM-BOOT"}
	tr := fake.New(transport.Info{Kind: transport.KindUSB, VID: d.VID, PID: d.PID, SerialNumber: d.SerialNumber})
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		switch req.Command {
		case fwup.CmdHello:
			helloCount++
			challengeActive, authed = false, false
			body := fwup.EncodeHelloResponse(fwup.HelloResponse{
				MaxPayload:   fwup.MaxPayload,
				Capabilities: fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapAdmin,
			})
			return []fake.Step{{Data: fwResponse(t, req, body)}}
		case fwup.CmdAdminChallenge:
			for i := range currentChallenge {
				currentChallenge[i] = byte(0x20 + i + authAttempts)
			}
			challengeActive = true
			authed = false
			return []fake.Step{{Data: fwResponse(t, req, currentChallenge[:])}}
		case fwup.CmdAdminAuth:
			authAttempts++
			if !challengeActive {
				return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusInvalidState, nil)}}
			}
			challengeActive = false
			if len(req.Payload) != fwup.AdminSignatureSize {
				return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusBadFrame, nil)}}
			}
			var sig [fwup.AdminSignatureSize]byte
			copy(sig[:], req.Payload)
			if !fwup.VerifyAdminSignature(&adminKey.PublicKey, currentChallenge, sig) {
				return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusVerifyError, nil)}}
			}
			authed = true
			return []fake.Step{{Data: fwResponse(t, req, nil)}}
		case fwup.CmdFactoryErase:
			if !authed {
				return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusInvalidState, nil)}}
			}
			erased = true
			return []fake.Step{{Data: fwResponse(t, req, nil)}}
		case fwup.CmdAbort:
			return []fake.Step{{Data: fwResponse(t, req, nil)}}
		default:
			t.Errorf("unexpected command %s", req.Command)
			return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusUnsupportedCommand, nil)}}
		}
	})

	client := New(testBackend{open: func(_ Candidate, k framing.Kind, _ int) (transport.Transport, error) {
		if k != framing.KindFWUP {
			t.Fatalf("unexpected kind %s", k)
		}
		return tr, nil
	}}, nil)
	conn, err := client.Connect(ctx, d, ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// 先测试错误签名返回 VERIFY_ERROR 且不会自动重试。
	ch1, err := conn.AdminChallenge(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var badSig [fwup.AdminSignatureSize]byte
	badSig[0] = 1
	badSig[32] = 1
	var devErr *fwup.DeviceError
	if err := conn.AdminAuth(ctx, badSig); !errors.As(err, &devErr) || devErr.Status != fwup.StatusVerifyError {
		t.Fatalf("expected VERIFY_ERROR, got %v", err)
	}
	if authAttempts != 1 {
		t.Fatalf("expected 1 auth attempt, got %d", authAttempts)
	}

	// 重新获取挑战并在同一会话内签名认证与出厂擦除。
	ch2, err := conn.AdminChallenge(ctx)
	if err != nil || ch2 == ch1 {
		t.Fatalf("second challenge = %x (err=%v)", ch2, err)
	}
	sig, err := fwup.SignAdminChallenge(adminKey, ch2)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.AdminAuth(ctx, sig); err != nil {
		t.Fatalf("AdminAuth failed: %v", err)
	}
	if err := conn.FactoryErase(ctx); err != nil {
		t.Fatalf("FactoryErase failed: %v", err)
	}
	if !erased || helloCount != 3 {
		t.Fatalf("erased=%v helloCount=%d (want true, 3)", erased, helloCount)
	}
	var previous fwup.Frame
	for _, raw := range tr.Sent() {
		req, _ := fwup.DecodeFrame(raw)
		if req.Command == fwup.CmdAdminChallenge && (previous.Command != fwup.CmdHello || previous.Sequence != 0 || req.Sequence != 1) {
			t.Fatalf("admin challenge was not preceded by a fresh HELLO: %+v, %+v", previous, req)
		}
		previous = req
	}
}

type failWriter struct {
	err error
}

func (f failWriter) Write([]byte) (int, error) { return 0, f.err }

func TestRTCMControlResetRecordingAndTelemetryMeta(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	fromPort := Candidate{Product: product.USBHost, Port: "fake-rtcm", SerialNumber: "ADP"}
	tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	tr.SetResponder(func(raw []byte) []fake.Step {
		if req, err := dbg1.DecodeFrame(raw); err == nil {
			body := make([]byte, 2)
			switch req.Command {
			case dbg1.CmdHello:
				body = append(body, 1, 0, 0, 1, 0xf7, 1, 0, 0, 1, 0)
			case dbg1.CmdTelemetryGet:
				// uptime_ms = 12345 (0x00003039), debug_events_dropped = 7
				body = append(body,
					0x01, 4, 0x39, 0x30, 0x00, 0x00,
					0x40, 4, 0x07, 0x00, 0x00, 0x00,
				)
			default:
				t.Errorf("unexpected DBG1 %s", req.Command)
			}
			return []fake.Step{{Data: debugWire(t, dbg1.Frame{
				Command: req.Command, Sequence: req.Sequence, Flags: dbg1.FlagResponse, Payload: body,
			})}}
		}
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		var body []byte
		switch req.Command {
		case fwup.CmdHello:
			body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: 512, Capabilities: 0x18})
		case fwup.CmdProductConfigGet:
			body = fwup.EncodeProductConfigResponse(fwup.ProductConfig{
				Provisioned: true, DeviceSerial: "UHRTCM1", HardwareVersion: "1.1", ApplicationPID: 2,
			})
		case fwup.CmdAbort:
			return []fake.Step{{Data: fwResponseStatus(t, req, fwup.StatusUnsupportedCommand, nil)}}
		}
		return []fake.Step{{Data: fwResponse(t, req, body)}}
	})

	conn, err := New(testBackend{open: func(_ Candidate, _ framing.Kind, _ int) (transport.Transport, error) {
		return tr, nil
	}}, nil).Connect(ctx, fromPort, ConnectOptions{BaudRate: 115200})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// 拉取一次 TELEMETRY_GET，检查 uptime 与 TLV 0x40 丢弃计数。
	fields, err := conn.Telemetry(ctx)
	if err != nil || len(fields) != 2 {
		t.Fatalf("Telemetry = %+v, %v", fields, err)
	}
	meta := conn.TelemetryState()
	if !meta.HasUptime || meta.UptimeMs != 12345 || !meta.HasDebugEventsDropped || meta.DebugEventsDropped != 7 {
		t.Fatalf("TelemetryState after TELEMETRY_GET = %+v", meta)
	}

	// 启动原始流录制，并注入混流 RTCM + EVT_TELEMETRY + EVT_LOG。
	var recorded bytes.Buffer
	if err := conn.StartRTCMRecording(&recorded); err != nil {
		t.Fatal(err)
	}
	if err := conn.StartRTCMRecording(&recorded); !errors.Is(err, ErrRecordingActive) {
		t.Fatalf("expected ErrRecordingActive, got %v", err)
	}
	sub := conn.Subscribe(ctx, 8)
	rtc := testRTCM()
	evTel := debugWire(t, dbg1.Frame{
		Command: dbg1.CmdEvtTelemetry, Flags: dbg1.FlagEvent, Sequence: 1,
		Payload: []byte{0x01, 4, 0x40, 0x30, 0x00, 0x00, 0x40, 4, 0x09, 0x00, 0x00, 0x00},
	})
	evLog := debugWire(t, dbg1.Frame{
		Command: dbg1.CmdEvtLog, Flags: dbg1.FlagEvent, Sequence: 2,
		Payload: []byte{3, 0x50, 0x30, 0x00, 0x00, 2, 'h', 'i'},
	})
	mixed := append(slices.Clone(rtc[:4]), evTel...)
	mixed = append(mixed, rtc[4:]...)
	mixed = append(mixed, evLog...)
	tr.Enqueue(fake.Step{Data: mixed})

	waitEvent(t, ctx, sub)
	waitEvent(t, ctx, sub)

	meta = conn.TelemetryState()
	if meta.UptimeMs != 0x3050 || meta.DebugEventsDropped != 9 {
		t.Fatalf("TelemetryState after events = %+v", meta)
	}
	recStats, err := conn.StopRTCMRecording()
	if err != nil || recStats.Active || recStats.BytesWritten != uint64(len(rtc)) || !bytes.Equal(recorded.Bytes(), rtc) {
		t.Fatalf("recording stats=%+v err=%v data=%x want=%x", recStats, err, recorded.Bytes(), rtc)
	}
	if sum := conn.RTCMSummary(5); sum.TotalFrames != 1 || conn.SessionStats().MaintenanceFrames == 0 {
		t.Fatalf("summary=%+v sessionStats=%+v", sum, conn.SessionStats())
	}

	// 停用 RTCM 监视、清零统计以及录制写入出错。
	conn.SetRTCMEnabled(false)
	if conn.RTCMEnabled() {
		t.Fatal("expected RTCM disabled")
	}
	conn.ResetRTCMStats()
	if sum := conn.RTCMSummary(5); sum.TotalFrames != 0 {
		t.Fatalf("expected cleared RTCM summary, got %+v", sum)
	}
	writeErr := errors.New("disk full")
	if err := conn.StartRTCMRecording(failWriter{err: writeErr}); err != nil {
		t.Fatal(err)
	}
	tr.Enqueue(fake.Step{Data: append(slices.Clone(rtc), evLog...)})
	waitEvent(t, ctx, sub)
	if _, err := conn.StopRTCMRecording(); !errors.Is(err, writeErr) {
		t.Fatalf("expected recording write error %v, got %v", writeErr, err)
	}
}
