package rtcm

import "testing"

func buildRTCMBenchStream(count int, payloadLen int) []byte {
	var out []byte
	for i := 0; i < count; i++ {
		frame := make([]byte, 3+payloadLen+3)
		frame[0] = 0xd3
		frame[1] = byte((payloadLen >> 8) & 0x03)
		frame[2] = byte(payloadLen & 0xff)
		// Message type 1005 (0x3ed)
		frame[3] = 0x3e
		frame[4] = 0xd0
		for j := 5; j < 3+payloadLen; j++ {
			frame[j] = byte(j + i)
		}
		crc := CRC24Q(frame[:3+payloadLen])
		frame[3+payloadLen] = byte(crc >> 16)
		frame[3+payloadLen+1] = byte(crc >> 8)
		frame[3+payloadLen+2] = byte(crc)
		out = append(out, frame...)
	}
	return out
}

func BenchmarkCRC24Q(b *testing.B) {
	data := make([]byte, 1024)
	for i := range data {
		data[i] = byte(i * 17)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint32
	for i := 0; i < b.N; i++ {
		sink ^= CRC24Q(data)
	}
	_ = sink
}

func BenchmarkRTCMParserStream(b *testing.B) {
	stream := buildRTCMBenchStream(200, 128)
	b.SetBytes(int64(len(stream)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var p Parser
		msgs := p.Feed(stream)
		if len(msgs) != 200 {
			b.Fatalf("got %d msgs, want 200", len(msgs))
		}
	}
}
