package slam

import (
	"encoding/binary"
	"math/rand"
	"testing"

	"devicetool/internal/proptest"
)

// 修复 75683d3：TLV 0x43 是 u32，任意取值都应无损解码，且不影响相邻字段。
func TestPropertyI2CFaultTriggerIsUint32(t *testing.T) {
	proptest.Run(t, 200, func(t *testing.T, rng *rand.Rand) {
		trigger, count := rng.Uint32(), rng.Uint32()
		raw := binary.LittleEndian.AppendUint32([]byte{TagI2CFaultTrigger, 4}, trigger)
		raw = binary.LittleEndian.AppendUint32(append(raw, TagChargerChangeCount, 4), count)
		fields, err := telemetryTags.DecodeTLVs(raw)
		if err != nil || len(fields) != 2 || fields[0].Value != trigger || fields[1].Value != count {
			t.Fatalf("%x decoded as %+v, %v", raw, fields, err)
		}
	})
}
