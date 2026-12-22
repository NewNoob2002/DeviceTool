package app

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core"
	"devicetool/core/baud"
	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/internal/proptest"
	"devicetool/products/extspeaker"
)

// 修复 6e94d29：任意成功/失败序列中，只有连续 heartbeatMisses 次失败才断开重连，任一成功都会清零计数。
func TestPropertyHeartbeatReconnectsOnlyAfterConsecutiveMisses(t *testing.T) {
	proptest.Run(t, 60, func(t *testing.T, rng *rand.Rand) {
		online := true
		var opens int
		s := connectHeartbeatTest(t, func() transport.Transport {
			opens++
			tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
			tr.SetResponder(func(raw []byte) []fake.Step {
				if req, err := fwup.DecodeFrame(raw); err == nil && req.Command == fwup.CmdDeviceInfo && !online {
					online = true // 仅本次探测失败，随后的重连可以成功
					return []fake.Step{{Err: errors.New("offline")}}
				}
				return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
			})
			return tr
		})
		var state heartbeatState
		wantOpens, misses := 1, 0
		for step := range 25 {
			online = rng.Intn(3) == 0
			if online {
				misses = 0
			} else if misses++; misses == heartbeatMisses {
				misses = 0
				wantOpens++
			}
			s.checkHeartbeat(&state)
			if opens != wantOpens || s.Snapshot().Device == nil {
				t.Fatalf("step %d: opens=%d, want %d; device=%+v", step, opens, wantOpens, s.Snapshot().Device)
			}
		}
	})
}

// 修复 a84a068：重连 App 前等待描述符规定的时间，安装后改用固件交换等待时间；
// 等待时间不占用随后的 16 s 重连预算，其他目标模式不等待。
func TestPropertyReconnectDelayFollowsDescriptor(t *testing.T) {
	var serial []product.Descriptor
	for _, p := range product.All() {
		if d := p.Descriptor(); d.SerialLink() {
			serial = append(serial, d)
		}
	}
	errStop := errors.New("stop after delay")
	proptest.Run(t, 60, func(t *testing.T, rng *rand.Rand) {
		descriptor := proptest.Pick(rng, serial...)
		target := proptest.Pick(rng, product.ModeApp, product.ModeBoot, product.ModeUnknown)
		postInstall := rng.Intn(2) == 0
		var want time.Duration
		if target == product.ModeApp {
			ms := descriptor.AppReconnectDelayMS
			if postInstall && descriptor.PostInstallReconnectDelayMS > 0 {
				ms = descriptor.PostInstallReconnectDelayMS
			}
			want = time.Duration(ms) * time.Millisecond
		}
		synctest.Test(t, func(t *testing.T) {
			candidate := core.Candidate{Product: descriptor.ID, Transport: transport.KindSerial, Port: "port", SerialNumber: "SN"}
			var waits []time.Duration
			var remaining time.Duration
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := &Service{ctx: ctx, client: core.New(upgradeBackend{candidate: candidate, open: func() transport.Transport {
				if len(waits) == 0 && want > 0 {
					t.Error("port opened before the reconnect delay")
				}
				cancel()
				return fake.New(transport.Info{Kind: transport.KindSerial})
			}}, nil)}
			s.waitFn = func(ctx context.Context, delay time.Duration) error {
				waits = append(waits, delay)
				if deadline, ok := ctx.Deadline(); ok {
					remaining = time.Until(deadline)
				}
				return errStop
			}
			err := s.reconnectWithWait(ctx, core.Device{Candidate: candidate, SerialNumber: "SN"}, target, postInstall)
			if want == 0 {
				if len(waits) != 0 || errors.Is(err, errStop) {
					t.Fatalf("%s target=%q waited %v", descriptor.ID, target, waits)
				}
				return
			}
			if !errors.Is(err, errStop) || !slices.Equal(waits, []time.Duration{want}) || remaining != want+16*time.Second {
				t.Fatalf("%s postInstall=%t: waits=%v budget=%s err=%v, want %s", descriptor.ID, postInstall, waits, remaining, err, want)
			}
		})
	})
}

// 修复 a84a068：等待期间取消必须立即返回，否则正好等待指定时长。
func TestPropertyReconnectDelayIsCancelable(t *testing.T) {
	proptest.Run(t, 60, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			delay := time.Duration(rng.Intn(10_000)+1) * time.Millisecond
			cancelAt := time.Duration(rng.Intn(20_000))*time.Millisecond + time.Microsecond
			ctx, cancel := context.WithTimeout(t.Context(), cancelAt)
			defer cancel()
			start := time.Now()
			err := waitReconnectDelay(ctx, delay)
			if elapsed := time.Since(start); elapsed != min(delay, cancelAt) || (err != nil) != (cancelAt < delay) {
				t.Fatalf("delay=%s cancel=%s: elapsed=%s err=%v", delay, cancelAt, elapsed, err)
			}
		})
	})
}

type baudRateBackend struct {
	candidate core.Candidate
	open      func(rate int) transport.Transport
}

func (b baudRateBackend) Discover(context.Context) ([]core.Candidate, error) {
	return []core.Candidate{b.candidate}, nil
}

func (b baudRateBackend) Open(_ context.Context, _ core.Candidate, _ framing.Kind, rate int) (transport.Transport, error) {
	return b.open(rate), nil
}

// 修复 267c928：静默设备以任意候选波特率启动后，首选波特率至多失败一次，随后一次自动匹配就应重连成功。
// 曾因单次 4 s 超时早于主动 HELLO 轮，任何重试都无法成功。
func TestPropertySilentSerialReconnectAtAnyBaud(t *testing.T) {
	proptest.Run(t, 40, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			rate := proptest.Pick(rng, baud.Candidates(0)...)
			preferred := proptest.Pick(rng, append([]int{0}, baud.Candidates(0)...)...)
			candidate := core.Candidate{Product: testSerialProductID, Transport: transport.KindSerial, Port: "port"}
			var opens int
			s := &Service{ctx: t.Context(), guardDir: t.TempDir(), preferredBaud: preferred,
				waitFn: func(context.Context, time.Duration) error { return nil }}
			s.client = core.New(baudRateBackend{candidate, func(initial int) transport.Transport {
				opens++
				tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: initial})
				tr.SetResponder(func(raw []byte) []fake.Step {
					if tr.Info().BaudRate != rate {
						return nil
					}
					return heartbeatReply(t, raw, product.ModeApp, "USBHOST1", fwup.StatusOK)
				})
				return tr
			}}, nil)
			defer func() { _ = s.detach() }()
			err := s.reconnect(t.Context(), core.Device{Candidate: candidate, SerialNumber: "USBHOST1"}, product.ModeApp)
			if err != nil {
				t.Fatalf("rate=%d preferred=%d: %v", rate, preferred, err)
			}
			wantOpens := 1
			if preferred != 0 && preferred != rate {
				wantOpens = 2
			}
			if d := s.conn.Device(); opens != wantOpens || d.BaudRate != rate {
				t.Fatalf("rate=%d preferred=%d: opens=%d device baud=%d", rate, preferred, opens, d.BaudRate)
			}
		})
	})
}

// 修复 017e296：任意设置、换设备和能力变化后，重连恢复该序列号最后确认的数据流设置，
// 并只请求设备支持的部分；显式关闭必须保留。
func TestPropertyDebugStreamRestoredPerSerial(t *testing.T) {
	proptest.Run(t, 40, func(t *testing.T, rng *rand.Rand) {
		const all = dbg1.CapTelemetry | dbg1.CapLogs
		serial, caps := "USBHOST1", all
		var link *fake.Transport
		s := connectHeartbeatTest(t, func() transport.Transport {
			deviceSerial, deviceCaps := serial, caps
			link = fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
			link.SetResponder(func(raw []byte) []fake.Step {
				if req, err := dbg1.DecodeFrame(raw); err == nil {
					switch req.Command {
					case dbg1.CmdHello:
						body := binary.LittleEndian.AppendUint32([]byte{dbg1.VersionMajor, dbg1.VersionMinor, 0, 1}, deviceCaps)
						return makeDBG1Reply(t, req, dbg1.StatusOK, append(body, 1, 0))
					case dbg1.CmdStreamSet, dbg1.CmdTelemetryGet:
						return makeDBG1Reply(t, req, dbg1.StatusOK, nil)
					}
				}
				return heartbeatReply(t, raw, product.ModeApp, deviceSerial, fwup.StatusOK)
			})
			return link
		})
		saved := map[string]debugStreamSetting{}
		for step := range 12 {
			if rng.Intn(2) == 0 {
				telemetry := caps&dbg1.CapTelemetry != 0 && rng.Intn(2) == 0
				logs := caps&dbg1.CapLogs != 0 && rng.Intn(2) == 0
				setting := debugStreamSetting{periodMs: uint16(rng.Intn(4901) + 100)}
				if telemetry {
					setting.mask |= dbg1.CapTelemetry
				}
				if logs {
					setting.mask |= dbg1.CapLogs
				}
				if err := s.SetDebugStream(setting.periodMs, telemetry, logs); err != nil {
					t.Fatalf("step %d: %v", step, err)
				}
				saved[serial] = setting
				continue
			}
			serial = proptest.Pick(rng, "USBHOST1", "USBHOST2", "USBHOST3")
			caps = proptest.Pick(rng, all, all, dbg1.CapTelemetry, dbg1.CapLogs, 0)
			if err := s.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if err := s.Connect(s.candidates[0].Key, 115200, false); err != nil {
				t.Fatal(err)
			}
			want, ok := saved[serial]
			if !ok {
				want = debugStreamSetting{periodMs: 1000, mask: dbg1.CapLogs}
			}
			want.mask &= caps
			var wantWire []debugStreamSetting
			if want.mask != 0 {
				wantWire = append(wantWire, want)
			}
			_, wire := debugStreamRequests(t, link)
			dbg := s.Snapshot().Debug
			if !slices.Equal(wire, wantWire) || dbg.TelemetryStreaming != (want.mask&dbg1.CapTelemetry != 0) ||
				dbg.LogStreaming != (want.mask&dbg1.CapLogs != 0) {
				t.Fatalf("step %d %s caps=%#x: wire=%+v state=%+v, want %+v", step, serial, caps, wire, dbg, want)
			}
		}
	})
}

// 修复 13a1310：进度回调返回时状态已更新。每次阶段变化恰好记录一条日志且顺序不变，
// 重复进度不重复记录，COMMIT 后不可取消。
func TestPropertyUpgradeProgressIsAppliedSynchronously(t *testing.T) {
	proptest.Run(t, 200, func(t *testing.T, rng *rand.Rand) {
		s := &Service{}
		s.state.CanCancel = true
		total := rng.Intn(100_000) + 1
		wantSteps := []UpgradeStep{}
		apply := func(stage session.InstallStage, step UpgradeStep, sent int) {
			t.Helper()
			wantSteps = append(wantSteps, step)
			for range rng.Intn(3) + 1 {
				s.applyUpgradeProgress(session.InstallProgress{Stage: stage, SentBytes: sent, TotalBytes: total})
				if u := s.state.Upgrade; u.Stage != stage || u.Step != step || u.Sent != sent || u.Total != total || len(u.Logs) != len(wantSteps) {
					t.Fatalf("%s: state=%+v, want step=%s logs=%d", stage, u, step, len(wantSteps))
				}
			}
		}
		apply(session.StageDeviceInfo, StepVerifyBoot, 0)
		for attempt := range rng.Intn(2) + 1 {
			apply(session.StageErasing, StepBegin, 0)
			if level := s.state.Upgrade.Logs[len(wantSteps)-1].Level; (level == "WARN") != (attempt > 0) {
				t.Fatalf("attempt %d erase level = %s", attempt, level)
			}
			apply(session.StageTransferring, StepTransfer, rng.Intn(total)+1)
		}
		apply(session.StageVerifying, StepVerifyCommit, total)
		if !s.state.CanCancel {
			t.Fatal("cancel disabled before COMMIT")
		}
		apply(session.StageCommitting, StepVerifyCommit, total)
		if s.state.CanCancel {
			t.Fatal("cancel still allowed after COMMIT")
		}
		var steps []UpgradeStep
		for _, entry := range s.state.Upgrade.Logs {
			steps = append(steps, entry.Step)
		}
		if !slices.Equal(steps, wantSteps) {
			t.Fatalf("log steps = %v, want %v", steps, wantSteps)
		}
	})
}

// 修复 4088810：任意命令和错误状态经提示文案转换后仍保留原始设备错误；
// 只有 DEVICE_ERROR 会被改写，只有 LOCKED 会清除解锁状态。
func TestPropertySpeakerDeviceErrorsKeepCause(t *testing.T) {
	hello, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{
		Major: 1, MaxPayload: 256, TelemetryVersion: 1, ProductID: string(extspeaker.ID), Capabilities: dbg1.CapTelemetry,
	})
	if err != nil {
		t.Fatal(err)
	}
	proptest.Run(t, 100, func(t *testing.T, rng *rand.Rand) {
		status := dbg1.Status(rng.Intn(int(dbg1.StatusInternalError)) + 1)
		cmd := proptest.Pick(rng, dbg1.CmdConfigSet, dbg1.CmdConfigReset, dbg1.CmdRegRead, dbg1.CmdStats, dbg1.CmdReprobe,
			extspeaker.CmdBTScanStart, extspeaker.CmdBTScanStop, extspeaker.CmdBTPair, extspeaker.CmdBTUnpair,
			extspeaker.CmdTestTone, extspeaker.CmdPowerOff)
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		tr.SetResponder(func(raw []byte) []fake.Step {
			req, err := dbg1.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			if req.Command == dbg1.CmdHello {
				return makeDBG1Reply(t, req, dbg1.StatusOK, hello)
			}
			return makeDBG1Reply(t, req, status, nil)
		})
		candidate := core.Candidate{Product: extspeaker.ID, Port: "fake-speaker", SerialNumber: "SPK1"}
		s := &Service{client: core.New(upgradeBackend{candidate: candidate, debug: tr}, nil), ctx: t.Context(), guardDir: t.TempDir()}
		defer func() { _ = s.detach() }()
		if err := s.Connect(s.Scan().Devices[0].Key, 115200, false); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.state.Debug.Unlocked = true
		s.mu.Unlock()
		var payload []byte
		switch cmd { // 主机会先校验这两条命令的参数
		case dbg1.CmdRegRead:
			payload = []byte{0, 0, 1}
		case dbg1.CmdConfigSet:
			payload = dbg1.EncodeConfigSet(1, 1)
		}
		_, err := s.callDBG1(t.Context(), cmd, payload)
		var devErr *dbg1.DeviceError
		if !errors.As(err, &devErr) || devErr.Status != status || devErr.Command != cmd {
			t.Fatalf("%s status %d lost: %v", cmd, status, err)
		}
		if status != dbg1.StatusDeviceError && err.Error() != devErr.Error() {
			t.Fatalf("%s status %d rewritten: %v", cmd, status, err)
		}
		if unlocked := s.Snapshot().Debug.Unlocked; unlocked != (status != dbg1.StatusLocked) {
			t.Fatalf("status %d: unlocked = %t", status, unlocked)
		}
	})
}
