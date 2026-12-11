package baud

import (
	"math/rand"
	"slices"
	"testing"
)

// TestPropertyCandidatesOrderingAndUniqueness verifies:
// 1. No duplicate baud rates ever appear.
// 2. All standard rates are always present.
// 3. Any valid last rate in [9600, 230400] is placed first.
func TestPropertyCandidatesOrderingAndUniqueness(t *testing.T) {
	standard := []int{115200, 230400, 57600, 38400, 19200, 9600}
	rng := rand.New(rand.NewSource(20261211))
	inputs := []int{-1, 0, 1, 9599, 9600, 19200, 38400, 57600, 115200, 230400, 230401, 460800, 921600}
	for i := 0; i < 500; i++ {
		inputs = append(inputs, rng.Intn(500000)-10000)
	}
	for _, last := range inputs {
		got := Candidates(last)
		seen := make(map[int]bool, len(got))
		for _, r := range got {
			if seen[r] {
				t.Fatalf("Candidates(%d) contains duplicate rate %d: %v", last, r, got)
			}
			seen[r] = true
		}
		for _, std := range standard {
			if !slices.Contains(got, std) {
				t.Fatalf("Candidates(%d) missing standard rate %d: %v", last, std, got)
			}
		}
		if last >= 9600 && last <= 230400 {
			if got[0] != last {
				t.Fatalf("Candidates(%d)[0] = %d, want %d", last, got[0], last)
			}
		} else if got[0] != 115200 {
			t.Fatalf("Candidates(%d)[0] = %d, want default 115200", last, got[0])
		}
	}
}
