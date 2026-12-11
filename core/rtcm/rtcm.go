// Package rtcm 解析 RTCM3 字节流并按消息类型统计帧数与速率。
package rtcm

import (
	"bytes"
	"slices"
	"sync"
	"time"
)

const (
	headerSize = 3
	crcSize    = 3
	// RateWindow 为统计消息速率使用的最近五个一秒桶，含当前秒。
	RateWindow     = 5 * time.Second
	bucketCount    = 5
	bucketCountMax = 10
)

var crc24qTable = func() [256]uint32 {
	var t [256]uint32
	for i := range 256 {
		crc := uint32(i) << 16
		for range 8 {
			crc <<= 1
			if crc&0x1000000 != 0 {
				crc ^= 0x1864cfb
			}
		}
		t[i] = crc & 0xffffff
	}
	return t
}()

// CRC24Q 计算 RTCM3 使用的 CRC，初值为 0，多项式为 0x1864CFB。
func CRC24Q(data []byte) uint32 {
	var crc uint32
	for _, b := range data {
		crc = ((crc << 8) ^ crc24qTable[byte(crc>>16)^b]) & 0xffffff
	}
	return crc
}

// Message 表示 CRC 正确且包含 12 位消息类型的一帧。
type Message struct {
	Type  uint16
	Bytes int // 含帧头与 CRC
}

// Parser 的零值可直接使用。每个字节流由一个调用方按顺序喂入。
type Parser struct {
	pending []byte
}

// Feed 输入任意分片，跳过噪声和 CRC 错误，保留待续帧。
func (p *Parser) Feed(data []byte) []Message {
	if len(p.pending) == 0 {
		frames, _, _ := p.parseSlice(data, false, false)
		return framesToMessages(frames)
	}
	p.pending = append(p.pending, data...)
	return p.parse(false)
}

// Flush 在输入结束或已知的线路空闲后，尝试从截断候选中恢复后续完整帧。
func (p *Parser) Flush() []Message {
	return p.parse(true)
}

type parsedFrame struct {
	msg Message
	raw []byte
}

func framesToMessages(frames []parsedFrame) []Message {
	if len(frames) == 0 {
		return nil
	}
	messages := make([]Message, len(frames))
	for i, f := range frames {
		messages[i] = f.msg
	}
	return messages
}

func (p *Parser) parse(flush bool) []Message {
	frames, _, _ := p.parseDetailed(flush, false)
	return framesToMessages(frames)
}

func (p *Parser) parseDetailed(flush bool, needRaw bool) ([]parsedFrame, uint64, uint64) {
	return p.parseSlice(p.pending, flush, needRaw)
}

func (p *Parser) parseSlice(b []byte, flush bool, needRaw bool) ([]parsedFrame, uint64, uint64) {
	var frames []parsedFrame
	var crcErrors, nonRTCMBytes uint64
	for len(b) > 0 {
		i := bytes.IndexByte(b, 0xd3)
		if i < 0 {
			nonRTCMBytes += uint64(len(b))
			b = nil
			break
		}
		if i > 0 {
			nonRTCMBytes += uint64(i)
		}
		b = b[i:]
		if len(b) < headerSize {
			if flush {
				nonRTCMBytes += uint64(len(b))
				b = nil
			}
			break
		}
		if b[1]&0xfc != 0 {
			nonRTCMBytes++
			b = b[1:]
			continue
		}
		payload := int(b[1])<<8 | int(b[2])
		end := headerSize + payload
		if len(b) < end+crcSize {
			if flush {
				nonRTCMBytes++
				b = b[1:]
				continue
			}
			break
		}
		want := uint32(b[end])<<16 | uint32(b[end+1])<<8 | uint32(b[end+2])
		if CRC24Q(b[:end]) != want {
			crcErrors++
			nonRTCMBytes++
			b = b[1:]
			continue
		}
		if payload >= 2 {
			var raw []byte
			if needRaw {
				raw = make([]byte, end+crcSize)
				copy(raw, b[:end+crcSize])
			}
			frames = append(frames, parsedFrame{
				msg: Message{Type: uint16(b[3])<<4 | uint16(b[4])>>4, Bytes: end + crcSize},
				raw: raw,
			})
		}
		b = b[end+crcSize:]
	}
	if len(b) == 0 {
		p.pending = p.pending[:0]
	} else {
		p.pending = append(p.pending[:0], b...)
	}
	return frames, crcErrors, nonRTCMBytes
}

// TypeStats 为一个消息类型的累计帧数、字节数和最近窗口平均速率。
type TypeStats struct {
	Type  uint16
	Count uint64
	Bytes uint64
	Hz    float64
}

// TypeDetail 为单个 RTCM 消息类型的详细统计与最近一帧预览。
type TypeDetail struct {
	Type        uint16
	Count       uint64
	Bytes       uint64
	Hz          float64
	BytesPerSec float64
	LastBytes   int
	LastSeenAt  time.Time
	LastFrame   []byte
}

// Summary 为 RTCM 监视器的整体分流与速率汇总快照。
type Summary struct {
	Enabled       bool
	WindowSeconds int
	TotalFrames   uint64
	TotalBytes    uint64
	CRCErrorCount uint64
	NonRTCMBytes  uint64
	TotalHz       float64
	TotalBytesSec float64
	Types         []TypeDetail
}

type bucket struct {
	second int64
	count  uint64
	bytes  uint64
}

type counter struct {
	count     uint64
	bytes     uint64
	lastBytes int
	lastSeen  time.Time
	lastFrame []byte
	buckets   [bucketCountMax]bucket
}

// Monitor 接收一个有序字节流，可从其他 goroutine 获取快照。零值可直接使用（默认启用）。
type Monitor struct {
	mu           sync.Mutex
	disabled     bool
	parser       Parser
	counts       map[uint16]*counter
	crcErrors    uint64
	nonRTCMBytes uint64
}

// Enabled 返回 RTCM 监视解析是否处于启用状态。
func (m *Monitor) Enabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.disabled
}

// SetEnabled 启停 RTCM 监视解析；停用时保留已有统计，重新启用时清空残留半帧。
func (m *Monitor) SetEnabled(enabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !enabled {
		m.disabled = true
		return
	}
	if m.disabled {
		m.parser.pending = nil
		m.disabled = false
	}
}

// Reset 清零累计计数、速率桶、错误统计与半帧缓冲。
func (m *Monitor) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.parser.pending = nil
	m.counts = nil
	m.crcErrors = 0
	m.nonRTCMBytes = 0
}

// Feed 可直接用作 framing.Options.OnBypass 或 session.Options.OnBypass。
func (m *Monitor) Feed(data []byte) {
	m.FeedAt(data, time.Now())
}

// FeedAt 用给定时间为本次收齐的帧计时。
func (m *Monitor) FeedAt(data []byte, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.disabled {
		return
	}
	m.parser.pending = append(m.parser.pending, data...)
	frames, crcErrs, nonRTCM := m.parser.parseDetailed(false, true)
	m.crcErrors += crcErrs
	m.nonRTCMBytes += nonRTCM
	m.record(frames, at)
}

// Flush 尝试恢复缓冲中被截断帧遮挡的完整消息。
func (m *Monitor) Flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.disabled {
		return
	}
	frames, crcErrs, nonRTCM := m.parser.parseDetailed(true, true)
	m.crcErrors += crcErrs
	m.nonRTCMBytes += nonRTCM
	m.record(frames, time.Now())
}

func (m *Monitor) record(frames []parsedFrame, at time.Time) {
	if len(frames) == 0 {
		return
	}
	if m.counts == nil {
		m.counts = make(map[uint16]*counter)
	}
	second := at.Unix()
	slot := ((second % bucketCountMax) + bucketCountMax) % bucketCountMax
	for _, frame := range frames {
		msg := frame.msg
		c := m.counts[msg.Type]
		if c == nil {
			c = new(counter)
			m.counts[msg.Type] = c
		}
		c.count++
		c.bytes += uint64(msg.Bytes)
		c.lastBytes = msg.Bytes
		c.lastSeen = at
		c.lastFrame = frame.raw
		b := &c.buckets[slot]
		if b.second != second {
			*b = bucket{second: second}
		}
		b.count++
		b.bytes += uint64(msg.Bytes)
	}
}

// Snapshot 返回按消息类型排序的统计（固定 5 秒窗口）。
func (m *Monitor) Snapshot() []TypeStats {
	return m.SnapshotAt(time.Now())
}

// SnapshotAt 以给定时间计算速率，空闲后速率自然归零。
func (m *Monitor) SnapshotAt(at time.Time) []TypeStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	stats := make([]TypeStats, 0, len(m.counts))
	for typ, c := range m.counts {
		var recent uint64
		for _, b := range c.buckets {
			age := at.Unix() - b.second
			if age >= 0 && age < bucketCount {
				recent += b.count
			}
		}
		stats = append(stats, TypeStats{Type: typ, Count: c.count, Bytes: c.bytes, Hz: float64(recent) / RateWindow.Seconds()})
	}
	slices.SortFunc(stats, func(a, b TypeStats) int { return int(a.Type) - int(b.Type) })
	return stats
}

// Summary 返回指定滑窗秒数（1..10，默认 5）的详细 RTCM 监视汇总。
func (m *Monitor) Summary(windowSeconds int) Summary {
	return m.SummaryAt(time.Now(), windowSeconds)
}

// SummaryAt 在给定时间点计算详细 RTCM 监视汇总。
func (m *Monitor) SummaryAt(at time.Time, windowSeconds int) Summary {
	if windowSeconds <= 0 {
		windowSeconds = bucketCount
	}
	if windowSeconds > bucketCountMax {
		windowSeconds = bucketCountMax
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	summary := Summary{
		Enabled:       !m.disabled,
		WindowSeconds: windowSeconds,
		CRCErrorCount: m.crcErrors,
		NonRTCMBytes:  m.nonRTCMBytes,
		Types:         make([]TypeDetail, 0, len(m.counts)),
	}
	windowFloat := float64(windowSeconds)
	for typ, c := range m.counts {
		var recentFrames, recentBytes uint64
		for _, b := range c.buckets {
			age := at.Unix() - b.second
			if age >= 0 && age < int64(windowSeconds) {
				recentFrames += b.count
				recentBytes += b.bytes
			}
		}
		hz := float64(recentFrames) / windowFloat
		bps := float64(recentBytes) / windowFloat
		summary.TotalFrames += c.count
		summary.TotalBytes += c.bytes
		summary.TotalHz += hz
		summary.TotalBytesSec += bps
		summary.Types = append(summary.Types, TypeDetail{
			Type:        typ,
			Count:       c.count,
			Bytes:       c.bytes,
			Hz:          hz,
			BytesPerSec: bps,
			LastBytes:   c.lastBytes,
			LastSeenAt:  c.lastSeen,
			LastFrame:   append([]byte(nil), c.lastFrame...),
		})
	}
	slices.SortFunc(summary.Types, func(a, b TypeDetail) int { return int(a.Type) - int(b.Type) })
	return summary
}
