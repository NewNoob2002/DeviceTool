package rtcm

import (
	"slices"
	"testing"
	"time"

	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
)

func wire(typ uint16) []byte {
	b := []byte{0xd3, 0, 2, byte(typ >> 4), byte(typ << 4)}
	crc := CRC24Q(b)
	return append(b, byte(crc>>16), byte(crc>>8), byte(crc))
}

func TestCRC24QAndResync(t *testing.T) {
	if crc := CRC24Q([]byte("123456789")); crc != 0xcde703 {
		t.Fatalf("CRC24Q = %06x", crc)
	}
	var p Parser
	bad := wire(1005)
	bad[len(bad)-1] ^= 1
	b := append([]byte{0x55, 0xd3, 0xff}, bad...)
	b = append(b, wire(1077)...)
	b = append(b, 0xd3, 3, 0xff) // 截断的 1023 B 候选会遮住下一帧。
	b = append(b, wire(1087)...)
	var got []Message
	for _, c := range b {
		got = append(got, p.Feed([]byte{c})...)
	}
	if !slices.Equal(got, []Message{{1077, 8}}) || !slices.Equal(p.Flush(), []Message{{1087, 8}}) {
		t.Fatalf("resynchronization: %+v", got)
	}
	maxPayload := make([]byte, 3+1023)
	copy(maxPayload, []byte{0xd3, 3, 255, 0x43, 0x50})
	crc := CRC24Q(maxPayload)
	maxPayload = append(maxPayload, byte(crc>>16), byte(crc>>8), byte(crc))
	if got := p.Feed(maxPayload); !slices.Equal(got, []Message{{1077, 1029}}) {
		t.Fatalf("max payload: %+v", got)
	}
}

func TestBypassAndWindowStatistics(t *testing.T) {
	at := time.Unix(100, 0)
	var monitor Monitor
	p := framing.NewParser(framing.Options{OnBypass: func(b []byte) { monitor.FeedAt(b, at) }})
	dbg, err := dbg1.NewRequest(dbg1.CmdHello, 7, nil).Encode()
	if err != nil {
		t.Fatal(err)
	}
	rtc := wire(1077)
	mixed := append(slices.Clone(rtc[:4]), dbg...)
	mixed = append(mixed, rtc[4:]...)
	mixed = append(mixed, wire(1005)...)
	for _, b := range mixed {
		p.Feed([]byte{b})
	}
	monitor.FeedAt(rtc, at.Add(4*time.Second))
	want := []TypeStats{{1005, 1, 8, 0.2}, {1077, 2, 16, 0.4}}
	if s := monitor.SnapshotAt(at.Add(4 * time.Second)); !slices.Equal(s, want) {
		t.Fatalf("stats = %+v", s)
	}
	want[0].Hz, want[1].Hz = 0, 0.2
	if s := monitor.SnapshotAt(at.Add(5 * time.Second)); !slices.Equal(s, want) {
		t.Fatalf("aged stats = %+v", s)
	}
	want[1].Hz = 0
	if s := monitor.SnapshotAt(at.Add(10 * time.Second)); !slices.Equal(s, want) {
		t.Fatalf("idle stats = %+v", s)
	}
}
