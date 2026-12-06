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

func TestMonitorEnableResetAndSummary(t *testing.T) {
	at := time.Unix(200, 0)
	var monitor Monitor
	if !monitor.Enabled() {
		t.Fatal("zero-value monitor should be enabled")
	}
	bad := wire(1005)
	bad[len(bad)-1] ^= 0xff
	good := wire(1077)
	monitor.FeedAt(append([]byte{0x11, 0x22}, bad...), at)
	monitor.FeedAt(good, at)
	monitor.FeedAt(good, at.Add(2*time.Second))

	sum1 := monitor.SummaryAt(at.Add(2*time.Second), 1)
	if !sum1.Enabled || sum1.TotalFrames != 2 || sum1.CRCErrorCount != 1 || sum1.NonRTCMBytes == 0 || len(sum1.Types) != 1 {
		t.Fatalf("sum1 = %+v", sum1)
	}
	if sum1.Types[0].Hz != 1.0 || sum1.Types[0].BytesPerSec != 8.0 || !slices.Equal(sum1.Types[0].LastFrame, good) {
		t.Fatalf("sum1 detail = %+v", sum1.Types[0])
	}
	sum10 := monitor.SummaryAt(at.Add(2*time.Second), 10)
	if sum10.WindowSeconds != 10 || sum10.Types[0].Hz != 0.2 {
		t.Fatalf("sum10 = %+v", sum10)
	}

	// 停用后忽略新输入且保留已有统计。
	monitor.SetEnabled(false)
	if monitor.Enabled() {
		t.Fatal("monitor still enabled")
	}
	monitor.FeedAt(wire(1005), at.Add(3*time.Second))
	if got := monitor.SummaryAt(at.Add(3*time.Second), 5); got.TotalFrames != 2 || got.Enabled {
		t.Fatalf("disabled monitor mutated stats: %+v", got)
	}
	monitor.SetEnabled(true)
	monitor.Reset()
	if got := monitor.SummaryAt(at.Add(3*time.Second), 5); got.TotalFrames != 0 || got.CRCErrorCount != 0 || got.NonRTCMBytes != 0 || len(got.Types) != 0 {
		t.Fatalf("Reset did not clear stats: %+v", got)
	}
}
