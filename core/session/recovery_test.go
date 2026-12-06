package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func recoveryResponse(t *testing.T, req fwup.Frame, status fwup.Status) []byte {
	t.Helper()
	frame, err := fwup.NewResponse(req.Command, req.Sequence, status, nil)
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

func TestInstallRecoversLostResponseAndBadSequence(t *testing.T) {
	for _, command := range []fwup.Command{fwup.CmdBegin, fwup.CmdData, fwup.CmdEnd} {
		t.Run(command.String(), func(t *testing.T) {
			dev := NewFakeBootDevice()
			tr := fake.New(transport.Info{})
			var lostRequest []byte
			var abortSequences []uint32
			var badRetry, completedRetry bool
			var hellos, begins uint32
			var beginSession uint32
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				switch req.Command {
				case fwup.CmdHello:
					hellos++
				case fwup.CmdBegin:
					if beginSession != hellos {
						beginSession = hellos
						begins++
					}
				case fwup.CmdAbort:
					abortSequences = append(abortSequences, req.Sequence)
				case fwup.CmdData:
					if begins == 2 && !completedRetry {
						completedRetry = true
						if off := binary.LittleEndian.Uint32(req.Payload); off != 0 {
							t.Errorf("fresh session began DATA at offset %d", off)
						}
					}
				}
				if req.Command == command && lostRequest == nil &&
					(command != fwup.CmdData || binary.LittleEndian.Uint32(req.Payload) != 0) {
					// 设备已处理一次，主机没有收到应答。
					_ = dev.HandleRequest(raw)
					lostRequest = bytes.Clone(raw)
					return []fake.Step{{Err: context.DeadlineExceeded}}
				}
				if !badRetry && bytes.Equal(lostRequest, raw) {
					badRetry = true
					// 模拟上一请求的重放缓存不可用。
					return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusBadSequence)}}
				}
				return []fake.Step{{Data: dev.HandleRequest(raw)}}
			})
			s := New(tr, Options{})
			defer s.Close()

			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			image := bytes.Repeat([]byte{0x98}, 1100)
			meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
			if _, err := s.Install(ctx, image, meta, InstallOptions{}); err != nil {
				t.Fatal(err)
			}
			lost, _ := fwup.DecodeFrame(lostRequest)
			if !badRetry || !completedRetry || hellos != 3 || begins != 2 || len(abortSequences) != 3 ||
				abortSequences[1] != lost.Sequence || abortSequences[2] != lost.Sequence+1 {
				t.Fatalf("recovery hello=%d begin=%d lost=%d abort=%v badRetry=%v", hellos, begins, lost.Sequence, abortSequences, badRetry)
			}
			if !dev.Committed || !bytes.Equal(image, dev.Received) {
				t.Fatal("fresh session failed to commit complete image")
			}
		})
	}
}

func TestReadOnlyFWUPCommandReopensAfterBadSequence(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{})
	var count int
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		wire := dev.HandleRequest(raw)
		if req.Command == fwup.CmdDeviceInfo {
			count++
			if count == 1 {
				wire = recoveryResponse(t, req, fwup.StatusBadSequence)
			}
		}
		return []fake.Step{{Data: wire}}
	})
	s := New(tr, Options{})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	info, err := s.DeviceInfo(ctx)
	if err != nil || info.HardwareID != dev.HardwareID || count != 2 {
		t.Fatalf("read after sequence recovery: %+v, err=%v attempts=%d", info, err, count)
	}
}

func TestInstallAcceptsDelayedSerialCommitResponse(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		step := fake.Step{Data: dev.HandleRequest(raw)}
		if req.Command == fwup.CmdCommit {
			step.Delay = 400 * time.Millisecond
		}
		return []fake.Step{step}
	})
	s := New(tr, Options{})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
	if _, err := s.Install(ctx, []byte("image"), meta, InstallOptions{}); err != nil {
		t.Fatalf("install with delayed COMMIT acknowledgement: %v", err)
	}
}

func TestFailedInstallLeavesSessionReadyForAnotherHello(t *testing.T) {
	for _, command := range []fwup.Command{fwup.CmdData, fwup.CmdCommit} {
		t.Run(command.String(), func(t *testing.T) {
			dev := NewFakeBootDevice()
			tr := fake.New(transport.Info{})
			var aborts, commits, failures int
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				switch req.Command {
				case fwup.CmdAbort:
					aborts++
				case fwup.CmdCommit:
					commits++
				}
				if req.Command == command {
					failures++
					if command == fwup.CmdCommit {
						// 语义错误消耗当前 seq，但不能将镜像标记为 pending。
						dev.ExpectedSeq++
						return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusBootControlError)}}
					}
					return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusBadSequence)}}
				}
				return []fake.Step{{Data: dev.HandleRequest(raw)}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
			_, err := s.Install(ctx, []byte("image"), meta, InstallOptions{})
			wantStatus, wantFailures := fwup.StatusBadSequence, 2
			if command == fwup.CmdCommit {
				wantStatus, wantFailures = fwup.StatusBootControlError, 1
			}
			if !hasStatus(err, wantStatus) || dev.SessionOpen || failures != wantFailures || aborts != wantFailures+1 {
				t.Fatalf("failed install err=%v sessionOpen=%v aborts=%d failures=%d", err, dev.SessionOpen, aborts, failures)
			}
			if command == fwup.CmdCommit && commits != 1 {
				t.Fatalf("COMMIT sent %d times", commits)
			}
			if _, err := s.Hello(ctx); err != nil {
				t.Fatalf("reopen after install failure: %v", err)
			}
			if err := s.Abort(ctx); err != nil || dev.SessionOpen {
				t.Fatalf("abort reopened session: %v, sessionOpen=%v", err, dev.SessionOpen)
			}
		})
	}
}

type bytesAndErrorTransport struct {
	*fake.Transport
	err error
}

func (tr *bytesAndErrorTransport) Recv(ctx context.Context, buf []byte) (int, error) {
	n, err := tr.Transport.Recv(ctx, buf)
	if n > 0 && tr.err != nil {
		err = tr.err
		tr.err = nil
	}
	return n, err
}

func TestCatchBootWindowProcessesBytesBeforeReadError(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := &bytesAndErrorTransport{
		Transport: fake.New(transport.Info{BaudRate: 115200}),
		err:       context.DeadlineExceeded,
	}
	tr.SetResponder(func(raw []byte) []fake.Step { return []fake.Step{{Data: dev.HandleRequest(raw)}} })
	s := New(tr, Options{})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	hello, err := s.CatchBootWindow(ctx, 10*time.Millisecond)
	if err != nil || !hello.IsBootRecovery() || len(tr.Sent()) != 1 {
		t.Fatalf("boot window dropped bytes from interrupted read: %+v %v", hello, err)
	}
	if _, err := s.DeviceInfo(ctx); err != nil {
		t.Fatalf("sequence after catch: %v", err)
	}
}

func TestInstallCancellationStillAbortsWithCurrentSequence(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		wire := dev.HandleRequest(raw)
		if req.Command == fwup.CmdData {
			cancel() // 设备已接收 DATA，主机的安装上下文已失效。
			return nil
		}
		return []fake.Step{{Data: wire}}
	})
	s := New(tr, Options{})
	defer s.Close()
	meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
	if _, err := s.Install(ctx, []byte("image"), meta, InstallOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Install: %v", err)
	}
	if dev.SessionOpen {
		t.Fatal("canceled install did not clean up receiving session")
	}
}

func TestInstallCanAbortWhenResynchronizingHelloFails(t *testing.T) {
	dev := NewFakeBootDevice()
	tr := fake.New(transport.Info{})
	var aborts int
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := fwup.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		switch req.Command {
		case fwup.CmdData:
			_ = dev.HandleRequest(raw)
			return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusBadSequence)}}
		case fwup.CmdAbort:
			aborts++
			if aborts == 2 || aborts == 3 {
				return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusBadSequence)}}
			}
		case fwup.CmdHello:
			if dev.SessionOpen {
				return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusInvalidState)}}
			}
		}
		return []fake.Step{{Data: dev.HandleRequest(raw)}}
	})
	s := New(tr, Options{})
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
	if _, err := s.Install(ctx, []byte("image"), meta, InstallOptions{}); !hasStatus(err, fwup.StatusBadSequence) {
		t.Fatalf("Install: %v", err)
	}
	if dev.SessionOpen || aborts != 5 {
		t.Fatalf("cleanup lost old sequence after HELLO: session=%v ABORTs=%d", dev.SessionOpen, aborts)
	}
}

func TestFWUPRecoversInvalidState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command fwup.Command
		active  bool
	}{
		{"expired during query", fwup.CmdDeviceInfo, false},
		{"expired during install", fwup.CmdData, false},
		{"active command rejection", fwup.CmdData, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dev := NewFakeBootDevice()
			tr := fake.New(transport.Info{})
			var wantAbort, gotAbort []uint32
			var injected bool
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				if req.Command == tc.command && !injected {
					injected = true
					wantAbort = append(wantAbort, req.Sequence)
					if tc.active {
						// 活动会话中的状态错误已消耗当前序号。
						dev.ExpectedSeq++
						wantAbort = append(wantAbort, dev.ExpectedSeq)
						return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusInvalidState)}}
					}
					dev.SessionOpen, dev.ExpectedSeq, dev.LastReqBytes = false, 0, nil
				}
				if req.Command == fwup.CmdAbort {
					gotAbort = append(gotAbort, req.Sequence)
				}
				return []fake.Step{{Data: dev.HandleRequest(raw)}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if tc.command == fwup.CmdDeviceInfo {
				if info, err := s.DeviceInfo(ctx); err != nil || info.HardwareID != dev.HardwareID {
					t.Fatalf("DeviceInfo after recovery = %+v, %v", info, err)
				}
			} else {
				// 安装在读完设备信息后先结束旧会话，再为 BEGIN 握手。
				wantAbort = []uint32{3}
				meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
				if _, err := s.Install(ctx, []byte("image"), meta, InstallOptions{}); err != nil || !dev.Committed {
					t.Fatalf("Install after recovery: committed=%v, err=%v", dev.Committed, err)
				}
			}
			if len(wantAbort) == 0 || !slices.Equal(gotAbort, wantAbort) {
				t.Fatalf("ABORT sequences = %v, want %v", gotAbort, wantAbort)
			}
		})
	}
}

func TestNonIdempotentFWUPCommandsNotRetriedOnTimeout(t *testing.T) {
	for _, cmd := range []fwup.Command{fwup.CmdReboot, fwup.CmdFactoryErase, fwup.CmdProductConfigSet,
		fwup.CmdAdminChallenge, fwup.CmdAdminAuth} {
		t.Run(cmd.String(), func(t *testing.T) {
			tr := fake.New(transport.Info{})
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				if req.Command == fwup.CmdHello {
					body := fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload,
						Capabilities: fwup.CapProductConfig | fwup.CapReboot | fwup.CapAdmin})
					resp, _ := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
					wire, _ := resp.Encode()
					return []fake.Step{{Data: wire}}
				}
				if req.Command != cmd {
					t.Errorf("unexpected %s", req.Command)
				}
				return []fake.Step{{Err: context.DeadlineExceeded}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := s.submit(ctx, framing.KindFWUP, uint8(cmd), nil, 0, 0); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("%s error = %v", cmd, err)
			}
			var sends int
			for _, raw := range tr.Sent() {
				req, _ := fwup.DecodeFrame(raw)
				if req.Command == cmd {
					sends++
				}
			}
			if sends != 1 {
				t.Fatalf("%s sent %d times", cmd, sends)
			}
		})
	}
}
