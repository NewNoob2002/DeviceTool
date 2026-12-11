package esprom

import (
	"bytes"
	"math/rand"
	"testing"
)

// TestPropertySLIPRoundTripAndChunkInvariance tests SLIP framing round-trip and
// arbitrary chunk splitting (covering bug fix 24e17f2 and escape boundary edge cases).
func TestPropertySLIPRoundTripAndChunkInvariance(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	special := []byte{0xc0, 0xdb, 0xdc, 0xdd}
	for trial := 0; trial < 300; trial++ {
		frameCount := rng.Intn(6) + 1
		want := make([][]byte, 0, frameCount)
		var wire []byte
		for i := 0; i < frameCount; i++ {
			n := rng.Intn(128) + 1
			payload := make([]byte, n)
			for j := range payload {
				if rng.Intn(4) == 0 {
					payload[j] = special[rng.Intn(len(special))]
				} else {
					payload[j] = byte(rng.Intn(256))
				}
			}
			want = append(want, payload)
			wire = append(wire, EncodeSLIP(payload)...)
		}

		var dec SLIPDecoder
		var got [][]byte
		for pos := 0; pos < len(wire); {
			step := rng.Intn(11) + 1
			if trial%10 == 0 {
				step = 1
			}
			if pos+step > len(wire) {
				step = len(wire) - pos
			}
			got = append(got, dec.Feed(wire[pos:pos+step])...)
			pos += step
		}

		if len(got) != len(want) {
			t.Fatalf("trial %d: decoded %d frames, want %d", trial, len(got), len(want))
		}
		for i := range want {
			if !bytes.Equal(got[i], want[i]) {
				t.Fatalf("trial %d frame %d mismatch: got len %d, want len %d", trial, i, len(got[i]), len(want[i]))
			}
		}
	}
}

// TestPropertySLIPNoPanicOnArbitraryBytes ensures malformed escape sequences,
// oversized frames, and random noise never panic and always recover on next 0xc0.
func TestPropertySLIPNoPanicOnArbitraryBytes(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	var dec SLIPDecoder
	for trial := 0; trial < 500; trial++ {
		noise := make([]byte, rng.Intn(256))
		rng.Read(noise)
		_ = dec.Feed(noise)
		// After arbitrary noise, a valid SLIP-encoded frame must still be decoded cleanly.
		sentinel := []byte("esprom-sync-ok")
		got := dec.Feed(EncodeSLIP(sentinel))
		found := false
		for _, f := range got {
			if bytes.Equal(f, sentinel) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("trial %d: decoder failed to recover valid frame after noise", trial)
		}
	}
}
