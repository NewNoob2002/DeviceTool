package slam

import (
	"encoding/binary"
	"fmt"

	"devicetool/core/protocol/dbg1"
)

const (
	TagPowerProbeMask     uint8 = 0x10
	TagBqIdentity         uint8 = 0x11
	TagCharger            uint8 = 0x12
	TagChargerConfig      uint8 = 0x13
	TagChargeControl      uint8 = 0x14
	TagPdSource           uint8 = 0x15
	TagChargerPG          uint8 = 0x20
	TagChargerInt         uint8 = 0x21
	TagChargerChangeCount uint8 = 0x22
	TagI2CFaultTrigger    uint8 = 0x43
	TagBattery0B          uint8 = 0x50
	TagBattery0C          uint8 = 0x51
)

var telemetryTags = newTelemetryTags()

func newTelemetryTags() *dbg1.TagTable {
	tags := dbg1.NewTagTable()
	tags.RegisterUint8(TagPowerProbeMask, "power_probe_mask")
	tags.Register(TagBqIdentity, "bq_identity", decodeBqIdentity)
	tags.Register(TagCharger, "charger", decodeChargerStatus)
	tags.Register(TagChargerConfig, "charger_config", decodeChargerConfig)
	tags.Register(TagChargeControl, "charge_control", decodeChargeControl)
	tags.Register(TagPdSource, "pd_source", decodePdStatus)
	tags.RegisterUint8(TagChargerPG, "charger_pg")
	tags.RegisterUint8(TagChargerInt, "charger_int")
	tags.RegisterUint32(TagChargerChangeCount, "charger_change_count")
	tags.RegisterUint32(TagI2CFaultTrigger, "tag_0x43")
	tags.Register(TagBattery0B, "battery_0x0b", decodeBatteryStatus(TagBattery0B))
	tags.Register(TagBattery0C, "battery_0x0c", decodeBatteryStatus(TagBattery0C))
	return tags
}

// BqIdentity 为遥测 tag 0x11 的 BQ40Z50 身份块（17 字节）。
type BqIdentity struct {
	DeviceType            uint16
	DeviceNumber          uint16
	FirmwareVersion       uint16
	FirmwareBuild         uint16
	FirmwareType          uint8
	ImpedanceTrackVersion uint16
	Reserved              uint8
	ExecutionContext      uint8
	HardwareVersion       uint16
	ChemistryID           uint16
}

// BatteryStatus 为遥测 tag 0x50/0x51 的 SBS 电池状态（22 字节）。
type BatteryStatus struct {
	BatteryMode        uint16
	VoltageMv          uint16
	CurrentMa          int16
	TemperatureDk      uint16
	RelativeSocPercent uint16
	RemainingCapacity  uint16
	FullChargeCapacity uint16
	ChargingVoltageMv  uint16
	ChargingCurrentMa  uint16
	BatteryStatus      uint16
	CycleCount         uint16
}

// ChargerStatus 为遥测 tag 0x12 的 MP2762A 状态与 ADC 原始值（12 字节）。
type ChargerStatus struct {
	Status         uint8
	Fault          uint8
	BatteryVoltage uint16
	SystemVoltage  uint16
	ChargeCurrent  uint16
	InputVoltage   uint16
	InputCurrent   uint16
}

// ChargerConfig 为遥测 tag 0x13 的 MP2762A 控制寄存器回读（7 字节）。
type ChargerConfig struct {
	InputLimit    uint8
	InputLimit2   uint8
	ChargeCurrent uint8
	ChargeVoltage uint8
	Control       uint8
	JunctionTemp  uint16
}

// ChargeControl 为遥测 tag 0x14 的固件充电控制决策（12 字节）。
type ChargeControl struct {
	Mode          uint8
	Allowed       bool
	TargetMv      uint16
	TargetMa      uint16
	InputLimitMa  uint16
	SourceLimitMa uint16
	Result        int16
}

// PdStatus 为遥测 tag 0x15 的 HUSB238 状态（2 字节）。
type PdStatus struct {
	Status0 uint8
	Status1 uint8
}

func decodeBqIdentity(v []byte) (any, error) {
	if len(v) != 17 {
		return nil, fmt.Errorf("%w: tag 0x11 len %d", dbg1.ErrInvalidPayload, len(v))
	}
	return BqIdentity{
		DeviceType:            binary.LittleEndian.Uint16(v[0:2]),
		DeviceNumber:          binary.LittleEndian.Uint16(v[2:4]),
		FirmwareVersion:       binary.LittleEndian.Uint16(v[4:6]),
		FirmwareBuild:         binary.LittleEndian.Uint16(v[6:8]),
		FirmwareType:          v[8],
		ImpedanceTrackVersion: binary.LittleEndian.Uint16(v[9:11]),
		Reserved:              v[11],
		ExecutionContext:      v[12],
		HardwareVersion:       binary.LittleEndian.Uint16(v[13:15]),
		ChemistryID:           binary.LittleEndian.Uint16(v[15:17]),
	}, nil
}

func decodeChargerStatus(v []byte) (any, error) {
	if len(v) != 12 {
		return nil, fmt.Errorf("%w: tag 0x12 len %d", dbg1.ErrInvalidPayload, len(v))
	}
	return ChargerStatus{
		Status:         v[0],
		Fault:          v[1],
		BatteryVoltage: binary.LittleEndian.Uint16(v[2:4]),
		SystemVoltage:  binary.LittleEndian.Uint16(v[4:6]),
		ChargeCurrent:  binary.LittleEndian.Uint16(v[6:8]),
		InputVoltage:   binary.LittleEndian.Uint16(v[8:10]),
		InputCurrent:   binary.LittleEndian.Uint16(v[10:12]),
	}, nil
}

func decodeChargerConfig(v []byte) (any, error) {
	if len(v) != 7 {
		return nil, fmt.Errorf("%w: tag 0x13 len %d", dbg1.ErrInvalidPayload, len(v))
	}
	return ChargerConfig{
		InputLimit:    v[0],
		InputLimit2:   v[1],
		ChargeCurrent: v[2],
		ChargeVoltage: v[3],
		Control:       v[4],
		JunctionTemp:  binary.LittleEndian.Uint16(v[5:7]),
	}, nil
}

func decodeChargeControl(v []byte) (any, error) {
	if len(v) != 12 {
		return nil, fmt.Errorf("%w: tag 0x14 len %d", dbg1.ErrInvalidPayload, len(v))
	}
	return ChargeControl{
		Mode:          v[0],
		Allowed:       v[1] != 0,
		TargetMv:      binary.LittleEndian.Uint16(v[2:4]),
		TargetMa:      binary.LittleEndian.Uint16(v[4:6]),
		InputLimitMa:  binary.LittleEndian.Uint16(v[6:8]),
		SourceLimitMa: binary.LittleEndian.Uint16(v[8:10]),
		Result:        int16(binary.LittleEndian.Uint16(v[10:12])),
	}, nil
}

func decodePdStatus(v []byte) (any, error) {
	if len(v) != 2 {
		return nil, fmt.Errorf("%w: tag 0x15 len %d", dbg1.ErrInvalidPayload, len(v))
	}
	return PdStatus{Status0: v[0], Status1: v[1]}, nil
}

func decodeBatteryStatus(tag uint8) func([]byte) (any, error) {
	return func(v []byte) (any, error) {
		if len(v) != 22 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", dbg1.ErrInvalidPayload, tag, len(v))
		}
		return BatteryStatus{
			BatteryMode:        binary.LittleEndian.Uint16(v[0:2]),
			VoltageMv:          binary.LittleEndian.Uint16(v[2:4]),
			CurrentMa:          int16(binary.LittleEndian.Uint16(v[4:6])),
			TemperatureDk:      binary.LittleEndian.Uint16(v[6:8]),
			RelativeSocPercent: binary.LittleEndian.Uint16(v[8:10]),
			RemainingCapacity:  binary.LittleEndian.Uint16(v[10:12]),
			FullChargeCapacity: binary.LittleEndian.Uint16(v[12:14]),
			ChargingVoltageMv:  binary.LittleEndian.Uint16(v[14:16]),
			ChargingCurrentMa:  binary.LittleEndian.Uint16(v[16:18]),
			BatteryStatus:      binary.LittleEndian.Uint16(v[18:20]),
			CycleCount:         binary.LittleEndian.Uint16(v[20:22]),
		}, nil
	}
}

// TelemetryView 为前端提供产品专用遥测快照。
type TelemetryView struct {
	PowerProbeMask     uint8
	HasPowerProbeMask  bool
	BqIdentity         *BqIdentity
	Charger            *ChargerStatus
	ChargerConfig      *ChargerConfig
	ChargeControl      *ChargeControl
	PdStatus           *PdStatus
	ChargerPG          uint8
	HasChargerPG       bool
	ChargerInt         uint8
	HasChargerInt      bool
	ChargerChangeCount uint32
	HasChargerChanges  bool
	// I2CFaultTrigger：SLAM 0x43，bit31..24/23..16 为触发总线故障的 START 失败地址与 int8 错误码，bit15..0 为其前一次失败。
	I2CFaultTrigger    uint32
	HasI2CFaultTrigger bool
	Battery0B          *BatteryStatus
	Battery0C          *BatteryStatus
}

func (profile) BuildTelemetrySnapshot(fields []dbg1.TLV) (any, []dbg1.TLV) {
	var view TelemetryView
	var remaining []dbg1.TLV
	for _, f := range fields {
		switch f.Tag {
		case TagPowerProbeMask:
			if v, ok := f.Value.(uint8); ok {
				view.PowerProbeMask, view.HasPowerProbeMask = v, true
				continue
			}
		case TagBqIdentity:
			if v, ok := f.Value.(BqIdentity); ok {
				view.BqIdentity = &v
				continue
			}
		case TagCharger:
			if v, ok := f.Value.(ChargerStatus); ok {
				view.Charger = &v
				continue
			}
		case TagChargerConfig:
			if v, ok := f.Value.(ChargerConfig); ok {
				view.ChargerConfig = &v
				continue
			}
		case TagChargeControl:
			if v, ok := f.Value.(ChargeControl); ok {
				view.ChargeControl = &v
				continue
			}
		case TagPdSource:
			if v, ok := f.Value.(PdStatus); ok {
				view.PdStatus = &v
				continue
			}
		case TagChargerPG:
			if v, ok := f.Value.(uint8); ok {
				view.ChargerPG, view.HasChargerPG = v, true
				continue
			}
		case TagChargerInt:
			if v, ok := f.Value.(uint8); ok {
				view.ChargerInt, view.HasChargerInt = v, true
				continue
			}
		case TagChargerChangeCount:
			if v, ok := f.Value.(uint32); ok {
				view.ChargerChangeCount, view.HasChargerChanges = v, true
				continue
			}
		case TagI2CFaultTrigger:
			if v, ok := f.Value.(uint32); ok {
				view.I2CFaultTrigger, view.HasI2CFaultTrigger = v, true
				continue
			}
		case TagBattery0B:
			if v, ok := f.Value.(BatteryStatus); ok {
				view.Battery0B = &v
				continue
			}
		case TagBattery0C:
			if v, ok := f.Value.(BatteryStatus); ok {
				view.Battery0C = &v
				continue
			}
		}
		remaining = append(remaining, f)
	}
	return &view, remaining
}
