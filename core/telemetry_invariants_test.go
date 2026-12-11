package core

import (
	"math/rand"
	"testing"

	"devicetool/core/protocol/dbg1"
)

// TestPropertyTelemetryDroppedMonotonicity verifies the invariant from fix 017e296:
// across arbitrary uptime sequences (including device reboots) and dropped counter updates
// (including counter resets/wraps), DebugEventsDroppedSinceConnect never exceeds
// DebugEventsDropped and never suffers uint32 underflow.
func TestPropertyTelemetryDroppedMonotonicity(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	conn := newConnection()
	for step := 0; step < 1000; step++ {
		var fields []dbg1.TLV
		if rng.Intn(5) != 0 {
			uptime := uint32(rng.Intn(1_000_000))
			fields = append(fields, dbg1.TLV{Tag: 0x01, Value: uptime})
		}
		if rng.Intn(5) != 0 {
			dropped := uint32(rng.Intn(5000))
			fields = append(fields, dbg1.TLV{Tag: 0x40, Value: dropped})
		}
		conn.recordTelemetryFields(fields)
		st := conn.TelemetryState()
		if st.HasDebugEventsDropped {
			if st.DebugEventsDroppedSinceConnect > st.DebugEventsDropped {
				t.Fatalf("step %d: sinceConnect (%d) > total (%d) (possible uint32 underflow)",
					step, st.DebugEventsDroppedSinceConnect, st.DebugEventsDropped)
			}
		}
	}
}
