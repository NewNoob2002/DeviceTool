package baud

import (
	"math/rand"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/internal/proptest"
)

// 修复 75683d3：静默设备在上次波特率上首个 HELLO 即匹配，不再等待约 7.2 s 的被动监听；
// 其他档位必须在一次重连预算（12 s，见 app/reconnect.go）内找到，被动无数据不算失败。
func TestPropertySilentDeviceMatch(t *testing.T) {
	proptest.Run(t, 120, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			last := proptest.Pick(rng, 0, -1, 9600, 57600, 76800, 115200, 230400, 921600, rng.Intn(300000))
			rates := Candidates(last)
			rate := proptest.Pick(rng, rates...)
			tr := fake.New(transport.Info{BaudRate: 115200})
			tr.SetResponder(func(raw []byte) []fake.Step {
				req, err := fwup.DecodeFrame(raw)
				if err != nil || tr.Info().BaudRate != rate {
					return nil
				}
				resp, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK,
					fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload}))
				if err != nil {
					t.Error(err)
				}
				wire, err := resp.Encode()
				return []fake.Step{{Data: wire, Err: err}}
			})
			start := time.Now()
			got, err := Match(t.Context(), tr, Options{LastBaud: last, OnProbe: func(ev ProbeEvent) {
				if ev.Phase == PhasePassive && ev.Status == CandidateFailed {
					t.Errorf("silent candidate %d reported as failed", ev.CurrentBaud)
				}
			}})
			elapsed := time.Since(start)
			if err != nil || got != (Result{rate, ActiveHello}) || tr.Info().BaudRate != rate {
				t.Fatalf("last=%d rate=%d: %+v, %v", last, rate, got, err)
			}
			if rate == rates[0] && (elapsed > HelloWindow || len(tr.Sent()) != 1) {
				t.Fatalf("known baud took %s and %d probes", elapsed, len(tr.Sent()))
			}
			if elapsed >= 12*time.Second {
				t.Fatalf("baud match took %s, exceeds the reconnect budget", elapsed)
			}
		})
	})
}
