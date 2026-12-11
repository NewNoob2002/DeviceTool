package framing

import (
	"encoding/binary"
	"testing"
)

func buildBenchStream(frames int, noisePerFrame int) []byte {
	var out []byte
	payload := make([]byte, 64)
	for i := range payload {
		payload[i] = byte(i)
	}
	noise := make([]byte, noisePerFrame)
	for i := range noise {
		noise[i] = byte((i*31 + 7) & 0xff)
		if noise[i] == 'F' || noise[i] == 'D' {
			noise[i] = 0xaa
		}
	}
	for seq := uint32(0); seq < uint32(frames); seq++ {
		if noisePerFrame > 0 {
			out = append(out, noise...)
		}
		hdr := make([]byte, HeaderSize+len(payload)+CRCSize)
		copy(hdr[0:4], "DBG1")
		hdr[4], hdr[5], hdr[6], hdr[7] = 1, 0, 0x02, 0x01
		binary.LittleEndian.PutUint32(hdr[8:12], seq)
		binary.LittleEndian.PutUint16(hdr[12:14], uint16(len(payload)))
		copy(hdr[HeaderSize:HeaderSize+len(payload)], payload)
		crc := CRC32(hdr[:HeaderSize+len(payload)])
		binary.LittleEndian.PutUint32(hdr[HeaderSize+len(payload):], crc)
		out = append(out, hdr...)
	}
	return out
}

func BenchmarkParserLargeMixedStream(b *testing.B) {
	stream := buildBenchStream(500, 128)
	b.SetBytes(int64(len(stream)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := NewParser(Options{OnBypass: func([]byte) {}})
		frames := p.Feed(stream)
		if len(frames) != 500 {
			b.Fatalf("got %d frames, want 500", len(frames))
		}
	}
}

func BenchmarkParserNoisyBypass(b *testing.B) {
	noise := make([]byte, 64*1024)
	for i := range noise {
		noise[i] = byte(i)
	}
	b.SetBytes(int64(len(noise)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := NewParser(Options{OnBypass: func([]byte) {}})
		_ = p.Feed(noise)
		_ = p.Flush()
	}
}
