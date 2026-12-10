package dbg1

import (
	"encoding/binary"
	"fmt"
	"sync"
)

type tagDecoder struct {
	name   string
	decode func([]byte) (any, error)
}

// TODO(P2): 按连接选择产品的 tag 解码表，支持不同产品复用同一个 tag。
var tagDecoders = struct {
	sync.RWMutex
	entries map[uint8]tagDecoder
}{entries: make(map[uint8]tagDecoder)}

// RegisterTagDecoder 注册 tag 名和解码函数。重复注册会 panic。
func RegisterTagDecoder(tag uint8, name string, decode func([]byte) (any, error)) {
	tagDecoders.Lock()
	defer tagDecoders.Unlock()
	if _, exists := tagDecoders.entries[tag]; exists {
		panic(fmt.Sprintf("dbg1: duplicate tag 0x%02x", tag))
	}
	tagDecoders.entries[tag] = tagDecoder{name: name, decode: decode}
}

func lookupTagDecoder(tag uint8) (tagDecoder, bool) {
	tagDecoders.RLock()
	defer tagDecoders.RUnlock()
	entry, ok := tagDecoders.entries[tag]
	return entry, ok
}

func RegisterUint8Tag(tag uint8, name string) {
	RegisterTagDecoder(tag, name, func(v []byte) (any, error) {
		if len(v) != 1 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
		}
		return v[0], nil
	})
}

func RegisterUint32Tag(tag uint8, name string) {
	RegisterTagDecoder(tag, name, func(v []byte) (any, error) {
		if len(v) != 4 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
		}
		return binary.LittleEndian.Uint32(v), nil
	})
}

func init() {
	RegisterUint32Tag(0x01, "uptime_ms")
	RegisterUint32Tag(0x02, "loop_count")
	RegisterUint8Tag(0x30, "update_manager_state")
	RegisterUint32Tag(0x31, "usb_update_errors")
	RegisterUint32Tag(0x40, "debug_events_dropped")
	RegisterUint32Tag(0x41, "last_reset_cause")
	RegisterUint32Tag(0x42, "i2c_recoveries")
}
