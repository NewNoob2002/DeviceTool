package dbg1

import (
	"encoding/binary"
	"fmt"
	"maps"
	"sync"
)

type tagDecoder struct {
	name   string
	decode func([]byte) (any, error)
}

// TagTable 保存共用和产品专属的遥测字段定义。
type TagTable struct {
	mu      sync.RWMutex
	entries map[uint8]tagDecoder
}

var commonTags *TagTable

// CommonTags 返回只读的共用字段表。
func CommonTags() *TagTable { return commonTags }

// NewTagTable 返回可扩展的共用字段表副本。
func NewTagTable() *TagTable {
	return &TagTable{entries: maps.Clone(commonTags.entries)}
}

// Register 注册字段。修改共用表或在同一张表内重复注册会 panic。
func (t *TagTable) Register(tag uint8, name string, decode func([]byte) (any, error)) {
	if t == commonTags {
		panic("dbg1: common tag table is read-only")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, exists := t.entries[tag]; exists {
		panic(fmt.Sprintf("dbg1: duplicate tag 0x%02x", tag))
	}
	if t.entries == nil {
		t.entries = make(map[uint8]tagDecoder)
	}
	t.entries[tag] = tagDecoder{name: name, decode: decode}
}

func (t *TagTable) lookup(tag uint8) (tagDecoder, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	entry, ok := t.entries[tag]
	return entry, ok
}

// Name 返回字段名，未知 tag 使用十六进制编号。
func (t *TagTable) Name(tag uint8) string {
	if entry, ok := t.lookup(tag); ok {
		return entry.name
	}
	return fmt.Sprintf("tag_0x%02x", tag)
}

func (t *TagTable) RegisterUint8(tag uint8, name string) {
	t.Register(tag, name, func(v []byte) (any, error) {
		if len(v) != 1 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
		}
		return v[0], nil
	})
}

func (t *TagTable) RegisterUint32(tag uint8, name string) {
	t.Register(tag, name, func(v []byte) (any, error) {
		if len(v) != 4 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
		}
		return binary.LittleEndian.Uint32(v), nil
	})
}

func init() {
	t := &TagTable{}
	t.RegisterUint32(0x01, "uptime_ms")
	t.RegisterUint32(0x02, "loop_count")
	t.RegisterUint8(0x30, "update_manager_state")
	t.RegisterUint32(0x31, "usb_update_errors")
	t.RegisterUint32(0x40, "debug_events_dropped")
	t.RegisterUint32(0x41, "last_reset_cause")
	t.RegisterUint32(0x42, "i2c_recoveries")
	commonTags = t
}
