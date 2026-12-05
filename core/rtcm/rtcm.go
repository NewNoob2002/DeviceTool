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
	RateWindow  = 5 * time.Second
	bucketCount = 5
)

// CRC24Q 计算 RTCM3 使用的 CRC，初值为 0，多项式为 0x1864CFB。
func CRC24Q(data []byte) uint32 {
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
	p.pending = append(p.pending, data...)
	return p.parse(false)
}

// Flush 在输入结束或已知的线路空闲后，尝试从截断候选中恢复后续完整帧。
func (p *Parser) Flush() []Message {
	return p.parse(true)
}

func (p *Parser) parse(flush bool) []Message {
	var messages []Message
	b := p.pending
	for len(b) > 0 {
		i := bytes.IndexByte(b, 0xd3)
		if i < 0 {
			b = nil
			break
		}
		b = b[i:]
		if len(b) < headerSize {
			if flush {
				b = nil
			}
			break
		}
		if b[1]&0xfc != 0 {
			b = b[1:]
			continue
		}
		payload := int(b[1])<<8 | int(b[2])
		end := headerSize + payload
		if len(b) < end+crcSize {
			if flush {
				b = b[1:]
				continue
			}
			break
		}
		want := uint32(b[end])<<16 | uint32(b[end+1])<<8 | uint32(b[end+2])
		if CRC24Q(b[:end]) != want {
			b = b[1:]
			continue
		}
		if payload >= 2 {
			messages = append(messages, Message{Type: uint16(b[3])<<4 | uint16(b[4])>>4, Bytes: end + crcSize})
		}
		b = b[end+crcSize:]
	}
	p.pending = p.pending[:copy(p.pending, b)]
	return messages
}

// TypeStats 为一个消息类型的累计帧数、字节数和最近窗口平均速率。
type TypeStats struct {
	Type  uint16
	Count uint64
	Bytes uint64
	Hz    float64
}

type bucket struct {
	second int64
	count  uint64
}

type counter struct {
	count   uint64
	bytes   uint64
	buckets [bucketCount]bucket
}

// Monitor 接收一个有序字节流，可从其他 goroutine 获取快照。零值可直接使用。
type Monitor struct {
	mu     sync.Mutex
	parser Parser
	counts map[uint16]*counter
}

// Feed 可直接用作 framing.Options.OnBypass 或 session.Options.OnBypass。
func (m *Monitor) Feed(data []byte) {
	m.FeedAt(data, time.Now())
}

// FeedAt 用给定时间为本次收齐的帧计时。
func (m *Monitor) FeedAt(data []byte, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.record(m.parser.Feed(data), at)
}

// Flush 尝试恢复缓冲中被截断帧遮挡的完整消息。
func (m *Monitor) Flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.record(m.parser.Flush(), time.Now())
}

func (m *Monitor) record(messages []Message, at time.Time) {
	if len(messages) == 0 {
		return
	}
	if m.counts == nil {
		m.counts = make(map[uint16]*counter)
	}
	second := at.Unix()
	slot := ((second % bucketCount) + bucketCount) % bucketCount
	for _, msg := range messages {
		c := m.counts[msg.Type]
		if c == nil {
			c = new(counter)
			m.counts[msg.Type] = c
		}
		c.count++
		c.bytes += uint64(msg.Bytes)
		b := &c.buckets[slot]
		if b.second != second {
			*b = bucket{second: second}
		}
		b.count++
	}
}

// Snapshot 返回按消息类型排序的统计。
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
