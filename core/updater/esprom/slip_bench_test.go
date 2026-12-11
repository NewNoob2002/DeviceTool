package esprom

import "testing"

func BenchmarkEncodeSLIP(b *testing.B) {
	payload := make([]byte, 16*1024)
	for i := range payload {
		payload[i] = byte(i)
	}
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = EncodeSLIP(payload)
	}
}

func BenchmarkSLIPDecode(b *testing.B) {
	payload := make([]byte, 16*1024)
	for i := range payload {
		payload[i] = byte(i)
	}
	encoded := EncodeSLIP(payload)
	b.SetBytes(int64(len(encoded)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var dec SLIPDecoder
		frames := dec.Feed(encoded)
		if len(frames) != 1 || len(frames[0]) != len(payload) {
			b.Fatalf("unexpected decode result: %d", len(frames))
		}
	}
}
