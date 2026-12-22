package extspeaker

import (
	"math"
	"math/rand"
	"testing"

	"devicetool/internal/proptest"
)

// 修复 4088810：充电芯片寄存器读取只能落在 0x00..0x0B；start+length 不得按 uint8 回绕后通过检查。
func TestPropertyChargerRegisterRange(t *testing.T) {
	for start := range 256 {
		for length := range 256 {
			for _, device := range []uint8{0, 1, 255} {
				_, err := profile{}.EncodeDebugRegisterRead(device, uint8(start), uint8(length))
				if want := device == 0 && length > 0 && start+length <= 0x0c; (err == nil) != want {
					t.Fatalf("device=%d start=%#x length=%d: err=%v", device, start, length, err)
				}
			}
		}
	}
}

// 修复 4088810：音量只接受 0..100，其他配置键不受此范围限制。
func TestPropertyVolumeConfigRange(t *testing.T) {
	proptest.Run(t, 300, func(t *testing.T, rng *rand.Rand) {
		value := proptest.Pick(rng, -1, 0, 100, 101, math.MinInt32, math.MaxInt32, int32(rng.Intn(400)-150), int32(rng.Uint32()))
		if _, err := (profile{}).EncodeDebugConfigSet(volumeKey, value); (err == nil) != (value >= 0 && value <= 100) {
			t.Fatalf("volume %d: %v", value, err)
		}
		if _, err := (profile{}).EncodeDebugConfigSet(uint16(rng.Intn(1000)+volumeKey+1), value); err != nil {
			t.Fatalf("unrelated key rejected %d: %v", value, err)
		}
	})
}
