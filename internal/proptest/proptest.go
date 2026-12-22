// Package proptest 为性质测试提供可重放的随机种子和可调的试验次数。
package proptest

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"
)

const (
	// SeedEnv 指定首个试验的种子，用于重放失败用例或在夜间任务中扩展搜索。
	SeedEnv = "DEVICETOOL_PROP_SEED"
	// ScaleEnv 按倍数放大试验次数；设为 0 时只运行一次，配合 SeedEnv 重放。
	ScaleEnv = "DEVICETOOL_PROP_SCALE"

	defaultSeed = 20261222
)

// Run 以连续种子运行 trials 次试验。每次试验是独立子测试，因此 t.Cleanup 在试验结束时执行。
// 默认种子固定，保证 PR 门禁结果可复现。
func Run(t *testing.T, trials int, property func(t *testing.T, rng *rand.Rand)) {
	t.Helper()
	seed := envInt(t, SeedEnv, defaultSeed)
	scale := envInt(t, ScaleEnv, 1)
	if scale < 0 {
		t.Fatalf("%s must not be negative", ScaleEnv)
	}
	total := max(int64(trials)*scale, 1)
	for i := range total {
		current := seed + i
		ok := t.Run(fmt.Sprintf("seed=%d", current), func(t *testing.T) {
			property(t, rand.New(rand.NewSource(current)))
		})
		if !ok {
			t.Fatalf("replay: %s=%d %s=0 go test -run '^%s$'", SeedEnv, current, ScaleEnv, t.Name())
		}
	}
}

func envInt(t *testing.T, name string, fallback int64) int64 {
	t.Helper()
	text := os.Getenv(name)
	if text == "" {
		return fallback
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return value
}

// Pick 从非空候选中均匀选取一个值。
func Pick[T any](rng *rand.Rand, values ...T) T { return values[rng.Intn(len(values))] }
