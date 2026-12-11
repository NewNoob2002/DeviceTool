package framing

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"reflect"
	"testing"
)

func encodeValidFrame(kind Kind, seq uint32, payload []byte) []byte {
	out := make([]byte, HeaderSize+len(payload)+CRCSize)
	if kind == KindFWUP {
		copy(out[0:4], "FWUP")
	} else {
		copy(out[0:4], "DBG1")
	}
	out[4], out[5], out[6], out[7] = 1, 0, 0x01, 0x01
	binary.LittleEndian.PutUint32(out[8:12], seq)
	binary.LittleEndian.PutUint16(out[12:14], uint16(len(payload)))
	copy(out[HeaderSize:HeaderSize+len(payload)], payload)
	crc := CRC32(out[:HeaderSize+len(payload)])
	binary.LittleEndian.PutUint32(out[HeaderSize+len(payload):], crc)
	return out
}

// TestPropertyFramingChunkInvarianceAndByteConservation verifies:
// 1. Chunk-invariance: arbitrary chunking produces identical frames and identical bypass bytes.
// 2. Exact byte conservation: sum(frame wire bytes) + len(bypass) == len(input).
// 3. Flush drains all buffered state (BufferedLen() == 0).
func TestPropertyFramingChunkInvarianceAndByteConservation(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	for trial := 0; trial < 400; trial++ {
		var stream []byte
		segments := rng.Intn(12) + 1
		for s := 0; s < segments; s++ {
			switch rng.Intn(6) {
			case 0, 1: // valid FWUP or DBG1 frame
				kind := KindFWUP
				maxP := 64
				if rng.Intn(2) == 0 {
					kind = KindDBG1
				}
				p := make([]byte, rng.Intn(maxP))
				rng.Read(p)
				stream = append(stream, encodeValidFrame(kind, uint32(s), p)...)
			case 2: // corrupted CRC frame
				f := encodeValidFrame(KindDBG1, uint32(s), []byte("corrupt"))
				f[len(f)-1] ^= 0xff
				stream = append(stream, f...)
			case 3: // bad header (non-zero reserved or invalid flags)
				f := encodeValidFrame(KindFWUP, uint32(s), []byte("badhdr"))
				f[7] = 0x7f
				stream = append(stream, f...)
			case 4: // partial magic prefix noise
				prefixes := []string{"F", "FW", "FWU", "D", "DB", "DBG", "FWUP", "DBG1"}
				stream = append(stream, []byte(prefixes[rng.Intn(len(prefixes))])...)
			case 5: // random noise
				n := make([]byte, rng.Intn(40)+1)
				rng.Read(n)
				stream = append(stream, n...)
			}
		}

		var refBypass []byte
		refParser := NewParser(Options{OnBypass: func(b []byte) { refBypass = append(refBypass, b...) }})
		refFrames := append(refParser.Feed(stream), refParser.Flush()...)
		if refParser.BufferedLen() != 0 {
			t.Fatalf("trial %d: ref BufferedLen = %d after Flush", trial, refParser.BufferedLen())
		}

		// Byte conservation invariant
		wireBytes := 0
		for _, f := range refFrames {
			wireBytes += HeaderSize + len(f.Payload) + CRCSize
		}
		if wireBytes+len(refBypass) != len(stream) {
			t.Fatalf("trial %d: byte conservation violated: frames=%d + bypass=%d != input=%d",
				trial, wireBytes, len(refBypass), len(stream))
		}

		// Chunk-invariance check with random chunk sizes (including 1-byte chunks)
		var chunkBypass []byte
		chunkParser := NewParser(Options{OnBypass: func(b []byte) { chunkBypass = append(chunkBypass, b...) }})
		var chunkFrames []Frame
		for pos := 0; pos < len(stream); {
			step := rng.Intn(7) + 1
			if trial%10 == 0 {
				step = 1
			}
			if pos+step > len(stream) {
				step = len(stream) - pos
			}
			chunkFrames = append(chunkFrames, chunkParser.Feed(stream[pos:pos+step])...)
			pos += step
		}
		chunkFrames = append(chunkFrames, chunkParser.Flush()...)
		if chunkParser.BufferedLen() != 0 {
			t.Fatalf("trial %d: chunk BufferedLen = %d after Flush", trial, chunkParser.BufferedLen())
		}
		if !reflect.DeepEqual(refFrames, chunkFrames) {
			t.Fatalf("trial %d: chunk-invariance violated for frames: ref=%d chunk=%d", trial, len(refFrames), len(chunkFrames))
		}
		if !bytes.Equal(refBypass, chunkBypass) {
			t.Fatalf("trial %d: chunk-invariance violated for bypass: ref=%d chunk=%d", trial, len(refBypass), len(chunkBypass))
		}
	}
}
