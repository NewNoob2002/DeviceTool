package session

import (
	"bytes"
	"context"
	"errors"
	"math/rand"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/internal/proptest"
)

func (d *FakeBootDevice) expire() {
	d.SessionOpen, d.ExpectedSeq, d.LastReqBytes, d.LastResp = false, 0, nil, nil
}

func (d *FakeBootDevice) beginMeta() fwup.BeginRequest {
	return fwup.BeginRequest{HardwareID: d.HardwareID, BoardID: d.BoardID, BoardRevision: d.BoardRev}
}

// 修复 6e94d29：设备空闲 5 s 后释放会话。任意命令与任意空闲间隔交错时，命令都不得因会话过期失败；
// 改变状态的命令只发送一次，且紧跟同一工作项内的 HELLO(0)。
func TestPropertyIdleSessionNeverBreaksCommands(t *testing.T) {
	proptest.Run(t, 80, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			dev := NewFakeBootDevice()
			dev.Capabilities |= fwup.CapAdmin
			last := time.Now()
			var log []fwup.Frame
			tr := fake.New(transport.Info{})
			tr.SetResponder(func(raw []byte) []fake.Step {
				if time.Since(last) >= 5*time.Second {
					dev.expire()
				}
				last = time.Now()
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				log = append(log, req)
				return []fake.Step{{Data: dev.HandleRequest(raw)}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx := t.Context()
			idle := func() { time.Sleep(time.Duration(rng.Int63n(int64(12 * time.Second)))) }
			for step := range rng.Intn(8) + 2 {
				idle()
				log = nil
				var command fwup.Command
				var err error
				switch rng.Intn(7) {
				case 0:
					_, err = s.DeviceInfo(ctx)
				case 1:
					_, err = s.ProductConfigGet(ctx)
				case 2:
					_, err = s.SlotInfo(ctx)
				case 3:
					command = fwup.CmdReboot
					err = s.Reboot(ctx, fwup.RebootApplication)
				case 4: // 替身不实现下面两条命令；UNSUPPORTED 说明会话有效且命令已送达。
					command = fwup.CmdProductConfigSet
					_, err = s.ProductConfigSet(ctx, dev.ProductCfg)
				case 5:
					command = fwup.CmdAdminChallenge
					_, err = s.AdminChallenge(ctx)
				case 6:
					command = fwup.CmdBegin
					dev.Committed = false
					image := make([]byte, rng.Intn(1500)+1)
					rng.Read(image)
					_, err = s.Install(ctx, image, dev.beginMeta(), InstallOptions{OnProgress: func(p InstallProgress) {
						if p.Stage == StageErasing {
							idle() // 读完设备信息后会话再次过期
						}
					}})
					if err == nil && (!dev.Committed || !bytes.Equal(dev.Received, image)) {
						t.Fatalf("step %d: installed %d of %d bytes, committed=%t", step, len(dev.Received), len(image), dev.Committed)
					}
				}
				if (command == fwup.CmdProductConfigSet || command == fwup.CmdAdminChallenge) && hasStatus(err, fwup.StatusUnsupportedCommand) {
					err = nil
				}
				if err != nil {
					t.Fatalf("step %d %s: %v", step, command, err)
				}
				if command == 0 {
					continue
				}
				sends := 0
				for i, req := range log {
					if req.Command != command {
						continue
					}
					sends++
					if i == 0 || log[i-1].Command != fwup.CmdHello || log[i-1].Sequence != 0 || req.Sequence != 1 {
						t.Fatalf("step %d: %s is not preceded by a fresh HELLO(0): %+v", step, command, log)
					}
				}
				if sends != 1 {
					t.Fatalf("step %d: %s sent %d times", step, command, sends)
				}
			}
		})
	})
}

// 修复 267c928：设备写完 Flash 标记后才应答 COMMIT。2 s 预算内的任意延迟都应成功；
// 超出预算只能报告结果未知。两种情况都只发送一次 COMMIT。
func TestPropertyCommitAckLatency(t *testing.T) {
	proptest.Run(t, 80, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			late := rng.Intn(3) == 0
			delay := time.Duration(rng.Int63n(int64(commitProcessingTime)))
			if late {
				delay = commitProcessingTime*2 + delay
			}
			dev := NewFakeBootDevice()
			var commits int
			tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: proptest.Pick(rng, 9600, 57600, 115200, 230400)})
			tr.SetResponder(func(raw []byte) []fake.Step {
				step := fake.Step{Data: dev.HandleRequest(raw)}
				if req, err := fwup.DecodeFrame(raw); err == nil && req.Command == fwup.CmdCommit {
					commits++
					step.Delay = delay
				}
				return []fake.Step{step}
			})
			s := New(tr, Options{})
			defer s.Close()
			_, err := s.Install(t.Context(), []byte("image"), dev.beginMeta(), InstallOptions{})
			if commits != 1 || (late && !errors.Is(err, ErrCommitOutcomeUnknown)) || (!late && err != nil) {
				t.Fatalf("delay=%s commits=%d err=%v", delay, commits, err)
			}
		})
	})
}

// 评审缺陷（notes_p3_core）：BEGIN、DATA、END 中任意一条请求遇到一次故障，安装都应恢复，
// 设备最终收到完整镜像，且 COMMIT 只发送一次。
func TestPropertyInstallSurvivesAnySingleFault(t *testing.T) {
	proptest.Run(t, 150, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			image := make([]byte, rng.Intn(4000)+1)
			rng.Read(image)
			const chunk = fwup.MaxPayload - 4
			faultAt := rng.Intn((len(image)+chunk-1)/chunk + 2)
			fault := proptest.Pick(rng, "lost reply", "lost reply without replay cache", "lost request", "session expired")
			dev := NewFakeBootDevice()
			var transfers, commits int
			var lost []byte
			tr := fake.New(transport.Info{})
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil {
					return []fake.Step{{Err: err}}
				}
				if lost != nil && bytes.Equal(raw, lost) && fault == "lost reply without replay cache" {
					lost = nil
					return []fake.Step{{Data: recoveryResponse(t, req, fwup.StatusBadSequence)}}
				}
				switch req.Command {
				case fwup.CmdCommit:
					commits++
				case fwup.CmdBegin, fwup.CmdData, fwup.CmdEnd:
					transfers++
					if transfers != faultAt+1 {
						break
					}
					lost = bytes.Clone(raw)
					switch fault {
					case "session expired":
						dev.expire()
					case "lost request":
						return nil
					default:
						_ = dev.HandleRequest(raw)
						return nil
					}
				}
				return []fake.Step{{Data: dev.HandleRequest(raw)}}
			})
			s := New(tr, Options{})
			defer s.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			if _, err := s.Install(ctx, image, dev.beginMeta(), InstallOptions{}); err != nil {
				t.Fatalf("%s at transfer %d: %v", fault, faultAt, err)
			}
			if !dev.Committed || commits != 1 || !bytes.Equal(dev.Received, image) {
				t.Fatalf("%s at transfer %d: committed=%t commits=%d received=%d/%d",
					fault, faultAt, dev.Committed, commits, len(dev.Received), len(image))
			}
		})
	})
}
