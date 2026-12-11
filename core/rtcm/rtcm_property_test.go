package rtcm

import (
	"math/rand"
	"reflect"
	"testing"
)

func referenceCRC24Q(data []byte) uint32 {
	var crc uint32
	for _, b := range data {
		crc ^= uint32(b) << 16
		for range 8 {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= 0x1864cfb
			}
		}
	}
	return crc
}

func TestPropertyCRC24QTableMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	for trial := 0; trial < 1000; trial++ {
		buf := make([]byte, rng.Intn(512))
		rng.Read(buf)
		got := CRC24Q(buf)
		want := referenceCRC24Q(buf)
		if got != want {
			t.Fatalf("trial %d (len=%d): CRC24Q=0x%06x, want 0x%06x", trial, len(buf), got, want)
		}
	}
}

func makeValidRTCMFrame(msgType uint16, payload []byte) []byte {
	body := make([]byte, 2+len(payload))
	body[0] = byte(msgType >> 4)
	body[1] = byte((msgType & 0x0f) << 4)
	copy(body[2:], payload)
	out := make([]byte, 3+len(body)+3)
	out[0] = 0xd3
	out[1] = byte((len(body) >> 8) & 0x03)
	out[2] = byte(len(body) & 0xff)
	copy(out[3:], body)
	crc := CRC24Q(out[:3+len(body)])
	out[3+len(body)] = byte(crc >> 16)
	out[3+len(body)+1] = byte(crc >> 8)
	out[3+len(body)+2] = byte(crc)
	return out
}

func TestPropertyRTCMChunkInvariance(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	for trial := 0; trial < 300; trial++ {
		var stream []byte
		for s := 0; s < rng.Intn(10)+1; s++ {
			switch rng.Intn(4) {
			case 0, 1:
				p := make([]byte, rng.Intn(48))
				rng.Read(p)
				stream = append(stream, makeValidRTCMFrame(uint16(1000+rng.Intn(100)), p)...)
			case 2:
				f := makeValidRTCMFrame(1005, []byte("badcrc"))
				f[len(f)-1] ^= 0x55
				stream = append(stream, f...)
			case 3:
				n := make([]byte, rng.Intn(30)+1)
				rng.Read(n)
				stream = append(stream, n...)
			}
		}

		var ref Parser
		refMsgs := append(ref.Feed(stream), ref.Flush()...)

		var chunked Parser
		var chunkMsgs []Message
		for pos := 0; pos < len(stream); {
			step := rng.Intn(9) + 1
			if trial%10 == 0 {
				step = 1
			}
			if pos+step > len(stream) {
				step = len(stream) - pos
			}
			chunkMsgs = append(chunkMsgs, chunked.Feed(stream[pos:pos+step])...)
			pos += step
		}
		chunkMsgs = append(chunkMsgs, chunked.Flush()...)

		if !reflect.DeepEqual(refMsgs, chunkMsgs) {
			t.Fatalf("trial %d: chunk-invariance violated: ref=%v chunk=%v", trial, refMsgs, chunkMsgs)
		}
	}
}
