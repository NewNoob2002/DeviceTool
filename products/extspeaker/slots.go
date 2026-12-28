package extspeaker

import (
	"context"
	"fmt"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

const (
	// CmdFirmwareSlotsGet 读取运行槽及两个 OTA 槽的固件版本。
	CmdFirmwareSlotsGet dbg1.Command = 0x59

	// CapFirmwareSlots 产品段能力位；旧固件没有该位，只能从遥测得到当前版本。
	CapFirmwareSlots uint32 = 1 << 17

	firmwareSlotsFormat  uint8 = 1
	firmwareSlotCount          = 2
	firmwareSlotValid    uint8 = 1 << 0
	firmwareSlotPending  uint8 = 1 << 1
	firmwareSlotNone     uint8 = 0xFF
	firmwareVersionLimit       = 32
)

// DecodeFirmwareSlots 解码 0x59 响应体，按 ota_0、ota_1 顺序返回。
func DecodeFirmwareSlots(body []byte) ([]product.FirmwareSlot, error) {
	invalid := func(reason string) ([]product.FirmwareSlot, error) {
		return nil, fmt.Errorf("%w: firmware slots %s", dbg1.ErrInvalidPayload, reason)
	}
	if len(body) < 3 {
		return invalid("body < 3 bytes")
	}
	running := body[1]
	if body[0] != firmwareSlotsFormat || body[2] != firmwareSlotCount {
		return invalid("unsupported format or slot count")
	}
	if running != firmwareSlotNone && running >= firmwareSlotCount {
		return invalid("running index out of range")
	}
	slots := make([]product.FirmwareSlot, 0, firmwareSlotCount)
	rest := body[3:]
	for i := range uint8(firmwareSlotCount) {
		if len(rest) < 2 || len(rest) < 2+int(rest[1]) {
			return invalid("truncated")
		}
		flags, n := rest[0], int(rest[1])
		valid := flags&firmwareSlotValid != 0
		if flags&^(firmwareSlotValid|firmwareSlotPending) != 0 || flags == firmwareSlotPending || n > firmwareVersionLimit || valid != (n > 0) {
			return invalid("invalid slot entry")
		}
		value := rest[2 : 2+n]
		for _, c := range value {
			if c < 0x20 || c > 0x7e {
				return invalid("version is not printable ASCII")
			}
		}
		slots = append(slots, product.FirmwareSlot{
			Name: fmt.Sprintf("ota_%d", i), Running: running == i, Pending: flags&firmwareSlotPending != 0, Version: string(value),
		})
		rest = rest[2+n:]
	}
	if len(rest) != 0 {
		return invalid("trailing bytes")
	}
	return slots, nil
}

// ReadFirmware 优先读取槽版本；旧固件或读取失败时用遥测补上当前版本。
func (profile) ReadFirmware(ctx context.Context, capabilities uint32, call product.DebugRequester) (product.FirmwareStatus, error) {
	var status product.FirmwareStatus
	var slotsErr error
	if capabilities&CapFirmwareSlots != 0 {
		var body []byte
		if body, slotsErr = call(ctx, CmdFirmwareSlotsGet, nil); slotsErr == nil {
			status.Slots, slotsErr = DecodeFirmwareSlots(body)
		}
		for _, slot := range status.Slots {
			if slot.Running {
				status.Current = slot.Version
			}
		}
	}
	if status.Current != "" || capabilities&dbg1.CapTelemetry == 0 {
		return status, slotsErr
	}
	body, err := call(ctx, dbg1.CmdTelemetryGet, nil)
	if err == nil {
		var fields []dbg1.TLV
		if fields, err = telemetryTags.DecodeTLVs(body); err == nil {
			for _, f := range fields {
				if v, ok := f.Value.(string); ok && f.Tag == TagFirmwareVersion {
					status.Current = v
				}
			}
		}
	}
	if slotsErr != nil {
		return status, slotsErr
	}
	return status, err
}
