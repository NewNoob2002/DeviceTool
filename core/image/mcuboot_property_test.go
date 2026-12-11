package image

import (
	"math/rand"
	"testing"
)

// TestPropertyParseNoPanicAndStructuralInvariants verifies that Parse never panics
// on arbitrary binary or Intel HEX-like inputs and that any accepted image satisfies
// strict structural bounds.
func TestPropertyParseNoPanicAndStructuralInvariants(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	for trial := 0; trial < 1000; trial++ {
		n := rng.Intn(512)
		buf := make([]byte, n)
		rng.Read(buf)
		if trial%3 == 0 && len(buf) > 0 {
			// Exercise Intel HEX parser path too.
			buf[0] = ':'
		}
		img, err := Parse(buf)
		if err != nil {
			continue
		}
		if len(img.Bytes) < 32 {
			t.Fatalf("trial %d: accepted truncated image len=%d", trial, len(img.Bytes))
		}
	}
}
