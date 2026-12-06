package session

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

func TestExpiredFWUPSessionOpensHelloBeforeMutation(t *testing.T) {
	for _, command := range []fwup.Command{fwup.CmdReboot, fwup.CmdBegin} {
		t.Run(command.String(), func(t *testing.T) {
			const idle = 7 * time.Second
			var clock atomic.Int64
			var last time.Duration
			dev := NewFakeBootDevice()
			tr := fake.New(transport.Info{})
			tr.SetResponder(func(raw []byte) []fake.Step {
				now := time.Duration(clock.Load())
				if now-last >= 5*time.Second {
					dev.SessionOpen = false
					dev.ExpectedSeq = 0
					dev.LastReqBytes = nil
					dev.LastResp = nil
				}
				last = now
				return []fake.Step{{Data: dev.HandleRequest(raw)}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := s.Hello(ctx); err != nil {
				t.Fatal(err)
			}
			clock.Add(int64(idle))
			if command == fwup.CmdReboot {
				if err := s.Reboot(ctx, fwup.RebootApplication); err != nil {
					t.Fatal(err)
				}
			} else {
				meta := fwup.BeginRequest{HardwareID: dev.HardwareID, BoardID: dev.BoardID, BoardRevision: dev.BoardRev}
				_, err := s.Install(ctx, []byte("image"), meta, InstallOptions{OnProgress: func(p InstallProgress) {
					if p.Stage == StageErasing {
						// 验证设备信息已经读取、会话又过期时，BEGIN 仍可执行。
						clock.Add(int64(idle))
					}
				}})
				if err != nil || !dev.Committed {
					t.Fatalf("Install = %v, committed = %v", err, dev.Committed)
				}
			}
			var requests []fwup.Frame
			for _, raw := range tr.Sent() {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					t.Fatal(err)
				}
				requests = append(requests, req)
			}
			i := slices.IndexFunc(requests, func(req fwup.Frame) bool { return req.Command == command })
			if i < 2 || requests[i-1].Command != fwup.CmdHello || requests[i-1].Sequence != 0 || requests[i].Sequence != 1 {
				t.Fatalf("expected fresh HELLO(0), %s(1), got %+v", command, requests)
			}
			if slices.ContainsFunc(requests[i+1:], func(req fwup.Frame) bool { return req.Command == command }) {
				t.Fatalf("%s was repeated", command)
			}
		})
	}
}
