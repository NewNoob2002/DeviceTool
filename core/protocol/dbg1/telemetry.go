package dbg1

import (
	"encoding/binary"
	"fmt"
)

// TelemetryMeta 保存所有产品共用的设备运行时间（TLV 0x01）与固件事件/日志丢弃计数（TLV 0x40）。
type TelemetryMeta struct {
	UptimeMs              uint32
	HasUptime             bool
	DebugEventsDropped    uint32
	HasDebugEventsDropped bool
}

// ExtractTelemetryMeta 从 TLV 切片提取设备 uptime_ms (0x01) 与 debug_events_dropped (0x40)。
func ExtractTelemetryMeta(fields []TLV) TelemetryMeta {
	var meta TelemetryMeta
	for _, f := range fields {
		switch f.Tag {
		case 0x01:
			if v, ok := f.Value.(uint32); ok {
				meta.UptimeMs = v
				meta.HasUptime = true
			}
		case 0x40:
			if v, ok := f.Value.(uint32); ok {
				meta.DebugEventsDropped = v
				meta.HasDebugEventsDropped = true
			}
		}
	}
	return meta
}

// EncodeConfigGet 编码 CONFIG_GET 请求载荷。
func EncodeConfigGet(key uint16) []byte {
	out := make([]byte, 2)
	binary.LittleEndian.PutUint16(out, key)
	return out
}

// EncodeRegRead 编码 REG_READ 请求载荷（device 0..3，len 1..32）。
func EncodeRegRead(device, reg, length uint8) ([]byte, error) {
	if device > 3 || length < 1 || length > 32 {
		return nil, fmt.Errorf("%w: invalid REG_READ args device=%d len=%d", ErrInvalidPayload, device, length)
	}
	return []byte{device, reg, length}, nil
}

// EncodeReboot 编码 DBG1 REBOOT 请求载荷（当前仅允许 mode=0 正常复位）。
func EncodeReboot(mode uint8) ([]byte, error) {
	if mode != 0 {
		return nil, fmt.Errorf("%w: invalid DBG1 REBOOT mode %d", ErrInvalidPayload, mode)
	}
	return []byte{mode}, nil
}

// DecodeUnlockResponse 解码 UNLOCK 响应体（u16 timeout_s）。
func DecodeUnlockResponse(body []byte) (uint16, error) {
	if len(body) != 2 {
		return 0, fmt.Errorf("%w: UNLOCK response len %d", ErrInvalidPayload, len(body))
	}
	return binary.LittleEndian.Uint16(body), nil
}

// USBHostDriverName 将驱动索引映射为 USBHost 固件驱动名。
func USBHostDriverName(index uint8) string {
	names := [...]string{"ch34x", "cp210x", "ftdi", "pl2303", "cdc_acm", "ch9102"}
	if int(index) < len(names) {
		return names[index]
	}
	return fmt.Sprintf("driver_%d", index)
}
