// Package dbg1 实现 Debug Link Protocol V1 的帧、命令载荷、配置项与遥测 TLV 编解码。
//
// 权威来源为 HC32F460xE_MCUBoot_SLAM/docs/protocol/DEBUG_LINK_V1.md 与 Tools/updater/src/debug_link.rs。
// USBHost 扩展以 USBHost/Vendor/HC32/Main/debug_link.cpp 为准。
package dbg1

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/hc32-proj/devicetool/core/framing"
)

const (
	VersionMajor uint8 = 1
	VersionMinor uint8 = 0

	HeaderSize   = framing.HeaderSize
	MaxPayload   = framing.MaxPayloadDBG1
	CRCSize      = framing.CRCSize
	MaxFrameSize = HeaderSize + MaxPayload + CRCSize
)

var Magic = [4]byte{'D', 'B', 'G', '1'}

// Command 表示 Debug Link V1 命令与事件 ID。
type Command uint8

const (
	CmdHello        Command = 0x01
	CmdTelemetryGet Command = 0x02
	CmdStreamSet    Command = 0x03
	CmdConfigList   Command = 0x10
	CmdConfigGet    Command = 0x11
	CmdConfigSet    Command = 0x12
	CmdConfigReset  Command = 0x13
	CmdUnlock       Command = 0x20
	CmdRegRead      Command = 0x30
	CmdReboot       Command = 0x40
	CmdStats        Command = 0x41
	CmdClearStats   Command = 0x42
	CmdDriverList   Command = 0x43
	CmdReprobe      Command = 0x44
	CmdEvtTelemetry Command = 0x80
	CmdEvtLog       Command = 0x81
)

// IsEvent 判断命令是否为主动上报事件。
func (c Command) IsEvent() bool {
	return c == CmdEvtTelemetry || c == CmdEvtLog
}

// Idempotent 判断该命令在传输超时时是否可安全重发。
// 写配置、复位、统计清零和重探测不得因超时自动重发。
func (c Command) Idempotent() bool {
	switch c {
	case CmdConfigSet, CmdConfigReset, CmdReboot, CmdClearStats, CmdReprobe:
		return false
	default:
		return true
	}
}

// String 返回命令可读名称。
func (c Command) String() string {
	switch c {
	case CmdHello:
		return "HELLO"
	case CmdTelemetryGet:
		return "TELEMETRY_GET"
	case CmdStreamSet:
		return "STREAM_SET"
	case CmdConfigList:
		return "CONFIG_LIST"
	case CmdConfigGet:
		return "CONFIG_GET"
	case CmdConfigSet:
		return "CONFIG_SET"
	case CmdConfigReset:
		return "CONFIG_RESET"
	case CmdUnlock:
		return "UNLOCK"
	case CmdRegRead:
		return "REG_READ"
	case CmdReboot:
		return "REBOOT"
	case CmdStats:
		return "STATS"
	case CmdClearStats:
		return "CLEAR_STATS"
	case CmdDriverList:
		return "DRIVER_LIST"
	case CmdReprobe:
		return "REPROBE"
	case CmdEvtTelemetry:
		return "EVT_TELEMETRY"
	case CmdEvtLog:
		return "EVT_LOG"
	default:
		return fmt.Sprintf("DBG1_CMD(0x%02x)", uint8(c))
	}
}

// 帧标志位。
const (
	FlagRequest       uint8 = 0x00
	FlagResponse      uint8 = 0x01
	FlagErrorResponse uint8 = 0x03
	FlagEvent         uint8 = 0x04
)

// 能力位定义（HELLO 响应）。
const (
	CapTelemetry  uint32 = 1 << 0
	CapLogs       uint32 = 1 << 1
	CapConfig     uint32 = 1 << 2
	CapRegRead    uint32 = 1 << 3
	CapReboot     uint32 = 1 << 4
	CapStats      uint32 = 1 << 5
	CapDriverList uint32 = 1 << 6
	CapClearStats uint32 = 1 << 7
	CapReprobe    uint32 = 1 << 8
)

// Status 表示 Debug Link V1 响应状态码。
type Status uint16

const (
	StatusOK             Status = 0
	StatusBadFrame       Status = 1
	StatusUnknownCommand Status = 2
	StatusLocked         Status = 3
	StatusUnknownKey     Status = 4
	StatusOutOfRange     Status = 5
	StatusStorageError   Status = 6
	StatusDeviceError    Status = 7
	StatusBusy           Status = 8
	StatusInternalError  Status = 9
)

func (s Status) String() string {
	switch s {
	case StatusOK:
		return "OK"
	case StatusBadFrame:
		return "BAD_FRAME"
	case StatusUnknownCommand:
		return "UNKNOWN_COMMAND"
	case StatusLocked:
		return "LOCKED"
	case StatusUnknownKey:
		return "UNKNOWN_KEY"
	case StatusOutOfRange:
		return "OUT_OF_RANGE"
	case StatusStorageError:
		return "STORAGE_ERROR"
	case StatusDeviceError:
		return "DEVICE_ERROR"
	case StatusBusy:
		return "BUSY"
	case StatusInternalError:
		return "INTERNAL_ERROR"
	default:
		return fmt.Sprintf("DBG1_STATUS(%d)", uint16(s))
	}
}

// DeviceError 表示设备返回非 OK 的 Debug Link 业务状态。
type DeviceError struct {
	Command Command
	Status  Status
}

func (e *DeviceError) Error() string {
	return fmt.Sprintf("dbg1: %s returned %s (%d)", e.Command, e.Status, uint16(e.Status))
}

var (
	ErrInvalidFrame   = errors.New("dbg1: invalid frame")
	ErrBadMagic       = errors.New("dbg1: invalid magic")
	ErrBadVersion     = errors.New("dbg1: unsupported version")
	ErrReservedField  = errors.New("dbg1: nonzero reserved field")
	ErrBadCRC         = errors.New("dbg1: crc32 mismatch")
	ErrInvalidPayload = errors.New("dbg1: invalid payload")
)

// Frame 表示 Debug Link V1 协议帧。
type Frame struct {
	Command  Command
	Flags    uint8
	Sequence uint32
	Payload  []byte
}

// NewRequest 构造 Debug Link V1 请求帧。
func NewRequest(cmd Command, seq uint32, payload []byte) Frame {
	return Frame{
		Command:  cmd,
		Flags:    FlagRequest,
		Sequence: seq,
		Payload:  payload,
	}
}

// Validate 校验帧标志、命令与载荷形状是否符合 DEBUG_LINK_V1 规范。
func (f Frame) Validate() error {
	if len(f.Payload) > MaxPayload {
		return fmt.Errorf("%w: payload %d > %d", ErrInvalidFrame, len(f.Payload), MaxPayload)
	}
	if !isKnownCommand(f.Command) {
		return fmt.Errorf("%w: unknown command 0x%02x", ErrInvalidFrame, uint8(f.Command))
	}
	if f.Flags != FlagRequest && f.Flags != FlagResponse && f.Flags != FlagErrorResponse && f.Flags != FlagEvent {
		return fmt.Errorf("%w: invalid flags 0x%02x", ErrInvalidFrame, f.Flags)
	}
	if f.Command.IsEvent() != (f.Flags == FlagEvent) {
		return fmt.Errorf("%w: command/event flag mismatch", ErrInvalidFrame)
	}

	if f.Flags == FlagRequest {
		if err := validateRequestPayload(f.Command, f.Payload); err != nil {
			return err
		}
	}
	if f.Flags == FlagResponse || f.Flags == FlagErrorResponse {
		if len(f.Payload) < 2 {
			return fmt.Errorf("%w: missing response status", ErrInvalidPayload)
		}
		status := Status(binary.LittleEndian.Uint16(f.Payload[0:2]))
		if status > StatusInternalError {
			return fmt.Errorf("%w: unknown status %d", ErrInvalidPayload, uint16(status))
		}
		if (status != StatusOK) != (f.Flags == FlagErrorResponse) {
			return fmt.Errorf("%w: status/flags mismatch", ErrInvalidPayload)
		}
		if len(f.Payload) != 2 && (status != StatusOK || f.Command == CmdClearStats || f.Command == CmdReprobe) {
			return fmt.Errorf("%w: %s response must have status only", ErrInvalidPayload, f.Command)
		}
	}
	return nil
}

func validateRequestPayload(cmd Command, b []byte) error {
	switch cmd {
	case CmdHello, CmdTelemetryGet, CmdConfigReset, CmdStats, CmdClearStats, CmdReprobe:
		if len(b) != 0 {
			return fmt.Errorf("%w: expected empty payload", ErrInvalidPayload)
		}
	case CmdConfigList, CmdDriverList:
		if len(b) != 1 {
			return fmt.Errorf("%w: %s payload len %d", ErrInvalidPayload, cmd, len(b))
		}
	case CmdConfigGet:
		if len(b) != 2 {
			return fmt.Errorf("%w: CONFIG_GET payload len %d", ErrInvalidPayload, len(b))
		}
	case CmdConfigSet:
		if len(b) != 6 {
			return fmt.Errorf("%w: CONFIG_SET payload len %d", ErrInvalidPayload, len(b))
		}
	case CmdStreamSet:
		if len(b) != 6 {
			return fmt.Errorf("%w: STREAM_SET payload len %d", ErrInvalidPayload, len(b))
		}
		period := binary.LittleEndian.Uint16(b[0:2])
		mask := binary.LittleEndian.Uint32(b[2:6])
		if (period != 0 && (period < 100 || period > 5000)) || (mask&^uint32(3)) != 0 {
			return fmt.Errorf("%w: invalid stream period %d or mask 0x%x", ErrInvalidPayload, period, mask)
		}
	case CmdUnlock:
		if len(b) == 0 || b[0] == 0 || len(b) != 1+int(b[0]) || !isASCII(b[1:]) {
			return fmt.Errorf("%w: invalid UNLOCK serial", ErrInvalidPayload)
		}
	case CmdRegRead:
		if len(b) != 3 || b[0] > 3 || b[2] < 1 || b[2] > 32 {
			return fmt.Errorf("%w: invalid REG_READ args", ErrInvalidPayload)
		}
	case CmdReboot:
		if len(b) != 1 || b[0] != 0 {
			return fmt.Errorf("%w: invalid REBOOT mode", ErrInvalidPayload)
		}
	}
	return nil
}

// Encode 将帧校验并编码为线上字节切片。
func (f Frame) Encode() ([]byte, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	total := HeaderSize + len(f.Payload) + CRCSize
	out := make([]byte, total)
	copy(out[0:4], Magic[:])
	out[4] = VersionMajor
	out[5] = VersionMinor
	out[6] = uint8(f.Command)
	out[7] = f.Flags
	binary.LittleEndian.PutUint32(out[8:12], f.Sequence)
	binary.LittleEndian.PutUint16(out[12:14], uint16(len(f.Payload)))
	binary.LittleEndian.PutUint16(out[14:16], 0)
	copy(out[HeaderSize:HeaderSize+len(f.Payload)], f.Payload)
	crc := framing.CRC32(out[:total-CRCSize])
	binary.LittleEndian.PutUint32(out[total-CRCSize:], crc)
	return out, nil
}

// DecodeFrame 解码并校验完整 DBG1 帧。
func DecodeFrame(raw []byte) (Frame, error) {
	if len(raw) < HeaderSize+CRCSize {
		return Frame{}, fmt.Errorf("%w: length %d", ErrInvalidFrame, len(raw))
	}
	if raw[0] != Magic[0] || raw[1] != Magic[1] || raw[2] != Magic[2] || raw[3] != Magic[3] {
		return Frame{}, ErrBadMagic
	}
	if raw[4] != VersionMajor || raw[5] != VersionMinor {
		return Frame{}, fmt.Errorf("%w: %d.%d", ErrBadVersion, raw[4], raw[5])
	}
	if binary.LittleEndian.Uint16(raw[14:16]) != 0 {
		return Frame{}, ErrReservedField
	}
	payloadLen := int(binary.LittleEndian.Uint16(raw[12:14]))
	if payloadLen > MaxPayload || len(raw) != HeaderSize+payloadLen+CRCSize {
		return Frame{}, fmt.Errorf("%w: payload len %d, frame len %d", ErrInvalidFrame, payloadLen, len(raw))
	}
	expectedCRC := binary.LittleEndian.Uint32(raw[len(raw)-CRCSize:])
	if framing.CRC32(raw[:len(raw)-CRCSize]) != expectedCRC {
		return Frame{}, ErrBadCRC
	}
	payload := make([]byte, payloadLen)
	copy(payload, raw[HeaderSize:HeaderSize+payloadLen])
	f := Frame{
		Command:  Command(raw[6]),
		Flags:    raw[7],
		Sequence: binary.LittleEndian.Uint32(raw[8:12]),
		Payload:  payload,
	}
	if err := f.Validate(); err != nil {
		return Frame{}, err
	}
	return f, nil
}

// FromFraming 将 framing.Frame 转换为 dbg1.Frame 并校验版本与格式。
func FromFraming(ff framing.Frame) (Frame, error) {
	if ff.Kind != framing.KindDBG1 {
		return Frame{}, ErrBadMagic
	}
	if ff.Major != VersionMajor || ff.Minor != VersionMinor {
		return Frame{}, fmt.Errorf("%w: %d.%d", ErrBadVersion, ff.Major, ff.Minor)
	}
	f := Frame{
		Command:  Command(ff.Command),
		Flags:    ff.Flags,
		Sequence: ff.Sequence,
		Payload:  ff.Payload,
	}
	if err := f.Validate(); err != nil {
		return Frame{}, err
	}
	return f, nil
}

// DecodeResponse 提取响应帧中的 Status 与成功体。
func DecodeResponse(f Frame) (Status, []byte, error) {
	if err := f.Validate(); err != nil {
		return 0, nil, err
	}
	if f.Flags != FlagResponse && f.Flags != FlagErrorResponse {
		return 0, nil, fmt.Errorf("%w: not a response frame", ErrInvalidFrame)
	}
	status := Status(binary.LittleEndian.Uint16(f.Payload[0:2]))
	return status, f.Payload[2:], nil
}

// HelloInfo 表示 DBG1 HELLO 响应体（10 字节）。
type HelloInfo struct {
	Major            uint8
	Minor            uint8
	MaxPayload       uint16
	Capabilities     uint32
	TelemetryVersion uint16
}

// DecodeHelloInfo 解码 DBG1 HELLO 响应体。
func DecodeHelloInfo(body []byte) (HelloInfo, error) {
	if len(body) != 10 {
		return HelloInfo{}, fmt.Errorf("%w: HELLO body len %d", ErrInvalidPayload, len(body))
	}
	if body[0] != VersionMajor || body[1] != VersionMinor || binary.LittleEndian.Uint16(body[2:4]) != MaxPayload {
		return HelloInfo{}, fmt.Errorf("%w: unsupported HELLO version or max_payload", ErrInvalidPayload)
	}
	return HelloInfo{
		Major:            body[0],
		Minor:            body[1],
		MaxPayload:       binary.LittleEndian.Uint16(body[2:4]),
		Capabilities:     binary.LittleEndian.Uint32(body[4:8]),
		TelemetryVersion: binary.LittleEndian.Uint16(body[8:10]),
	}, nil
}

// EncodeStreamSet 编码 STREAM_SET 请求载荷。
func EncodeStreamSet(periodMs uint16, mask uint32) ([]byte, error) {
	if (periodMs != 0 && (periodMs < 100 || periodMs > 5000)) || (mask&^uint32(3)) != 0 {
		return nil, fmt.Errorf("%w: invalid stream period %d or mask 0x%x", ErrInvalidPayload, periodMs, mask)
	}
	out := make([]byte, 6)
	binary.LittleEndian.PutUint16(out[0:2], periodMs)
	binary.LittleEndian.PutUint32(out[2:6], mask)
	return out, nil
}

// EncodeUnlock 编码 UNLOCK 请求载荷。
func EncodeUnlock(serial string) ([]byte, error) {
	if len(serial) == 0 || len(serial) > MaxPayload-1 || !isASCII([]byte(serial)) {
		return nil, fmt.Errorf("%w: invalid unlock serial", ErrInvalidPayload)
	}
	out := make([]byte, 1+len(serial))
	out[0] = uint8(len(serial))
	copy(out[1:], serial)
	return out, nil
}

// EncodeConfigSet 编码 CONFIG_SET 请求载荷。
func EncodeConfigSet(key uint16, value int32) []byte {
	out := make([]byte, 6)
	binary.LittleEndian.PutUint16(out[0:2], key)
	binary.LittleEndian.PutUint32(out[2:6], uint32(value))
	return out
}

// ValueType 表示配置项值类型。
type ValueType uint8

const (
	ValueI32  ValueType = 0
	ValueBool ValueType = 1
)

// ConfigUnit 表示配置项单位。
type ConfigUnit uint8

const (
	UnitNone        ConfigUnit = 0
	UnitMilliamp    ConfigUnit = 1
	UnitMillivolt   ConfigUnit = 2
	UnitMillisecond ConfigUnit = 3
	UnitDeciCelsius ConfigUnit = 4
)

// ConfigEntry 表示 CONFIG_LIST 返回的单条配置定义。
type ConfigEntry struct {
	Key       uint16
	ValueType ValueType
	Flags     uint8
	Min       int32
	Max       int32
	Default   int32
	Current   int32
	Unit      ConfigUnit
	Name      string
}

// ConfigPage 表示 CONFIG_LIST 单页解码结果。
type ConfigPage struct {
	Total   uint8
	Entries []ConfigEntry
}

// DecodeConfigPage 解码 CONFIG_LIST 响应体并校验游标推进与数值范围。
func DecodeConfigPage(body []byte, start uint8) (ConfigPage, error) {
	if len(body) < 2 {
		return ConfigPage{}, fmt.Errorf("%w: truncated config page", ErrInvalidPayload)
	}
	total := body[0]
	count := body[1]
	if int(start)+int(count) > int(total) || (start < total && count == 0) || start > total {
		return ConfigPage{}, fmt.Errorf("%w: invalid config page progress start=%d count=%d total=%d", ErrInvalidPayload, start, count, total)
	}
	rem := body[2:]
	entries := make([]ConfigEntry, 0, count)
	for i := uint8(0); i < count; i++ {
		if len(rem) < 22 {
			return ConfigPage{}, fmt.Errorf("%w: truncated config entry", ErrInvalidPayload)
		}
		nameLen := int(rem[21])
		if len(rem) < 22+nameLen || !isASCII(rem[22:22+nameLen]) {
			return ConfigPage{}, fmt.Errorf("%w: invalid config entry name", ErrInvalidPayload)
		}
		vt := ValueType(rem[2])
		if vt != ValueI32 && vt != ValueBool {
			return ConfigPage{}, fmt.Errorf("%w: unknown config type %d", ErrInvalidPayload, rem[2])
		}
		if rem[3]&^uint8(7) != 0 {
			return ConfigPage{}, fmt.Errorf("%w: reserved config flags 0x%02x", ErrInvalidPayload, rem[3])
		}
		unit := ConfigUnit(rem[20])
		if unit > UnitDeciCelsius {
			return ConfigPage{}, fmt.Errorf("%w: unknown config unit %d", ErrInvalidPayload, rem[20])
		}
		entry := ConfigEntry{
			Key:       binary.LittleEndian.Uint16(rem[0:2]),
			ValueType: vt,
			Flags:     rem[3],
			Min:       int32(binary.LittleEndian.Uint32(rem[4:8])),
			Max:       int32(binary.LittleEndian.Uint32(rem[8:12])),
			Default:   int32(binary.LittleEndian.Uint32(rem[12:16])),
			Current:   int32(binary.LittleEndian.Uint32(rem[16:20])),
			Unit:      unit,
			Name:      string(rem[22 : 22+nameLen]),
		}
		if entry.Min > entry.Max || entry.Default < entry.Min || entry.Default > entry.Max ||
			entry.Current < entry.Min || entry.Current > entry.Max ||
			(vt == ValueBool && (entry.Min < 0 || entry.Max > 1)) {
			return ConfigPage{}, fmt.Errorf("%w: invalid config range for %q", ErrInvalidPayload, entry.Name)
		}
		entries = append(entries, entry)
		rem = rem[22+nameLen:]
	}
	if len(rem) != 0 {
		return ConfigPage{}, fmt.Errorf("%w: trailing bytes in config page", ErrInvalidPayload)
	}
	return ConfigPage{Total: total, Entries: entries}, nil
}

// EventKind 表示 DBG1 异步事件类型。
type EventKind uint8

const (
	EventTelemetry EventKind = 1
	EventLog       EventKind = 2
)

// Event 表示解码后的 DBG1 遥测或日志事件。
type Event struct {
	Kind     EventKind
	Sequence uint32
	// Telemetry 字段（当 Kind == EventTelemetry 时有效）
	Fields []TLV
	// Log 字段（当 Kind == EventLog 时有效）
	Level    uint8
	UptimeMs uint32
	Text     string
}

// DecodeEvent 解码 EVT_TELEMETRY / EVT_LOG 事件帧。
func DecodeEvent(f Frame) (Event, error) {
	if f.Flags != FlagEvent {
		return Event{}, fmt.Errorf("%w: expected event flag", ErrInvalidFrame)
	}
	switch f.Command {
	case CmdEvtTelemetry:
		fields, err := DecodeTLVs(f.Payload)
		if err != nil {
			return Event{}, err
		}
		return Event{
			Kind:     EventTelemetry,
			Sequence: f.Sequence,
			Fields:   fields,
		}, nil
	case CmdEvtLog:
		if len(f.Payload) < 6 {
			return Event{}, fmt.Errorf("%w: truncated log event", ErrInvalidPayload)
		}
		textLen := int(f.Payload[5])
		if len(f.Payload) != 6+textLen {
			return Event{}, fmt.Errorf("%w: log event len mismatch", ErrInvalidPayload)
		}
		return Event{
			Kind:     EventLog,
			Sequence: f.Sequence,
			Level:    f.Payload[0],
			UptimeMs: binary.LittleEndian.Uint32(f.Payload[1:5]),
			Text:     string(f.Payload[6:]),
		}, nil
	default:
		return Event{}, fmt.Errorf("%w: non-event command %s", ErrInvalidFrame, f.Command)
	}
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

// TLV 表示遥测或统计快照中的单个 TLV 条目。
type TLV struct {
	Tag   uint8
	Raw   []byte
	Value any // 已知 tag 的类型化值，或未知 tag 的原始 []byte
}

// Name 返回已知 TLV Tag 的字段名。
func (t TLV) Name() string {
	switch t.Tag {
	case 0x01:
		return "uptime_ms"
	case 0x02:
		return "loop_count"
	case 0x10:
		return "power_probe_mask"
	case 0x11:
		return "bq_identity"
	case 0x12:
		return "charger"
	case 0x13:
		return "charger_config"
	case 0x14:
		return "charge_control"
	case 0x15:
		return "pd_source"
	case 0x20:
		return "charger_pg"
	case 0x21:
		return "charger_int"
	case 0x22:
		return "charger_change_count"
	case 0x30:
		return "update_manager_state"
	case 0x31:
		return "usb_update_errors"
	case 0x40:
		return "debug_events_dropped"
	case 0x41:
		return "last_reset_cause"
	case 0x42:
		return "i2c_recoveries"
	case 0x50:
		return "battery_0x0b"
	case 0x51:
		return "battery_0x0c"
	case 0x60:
		return "usb_port"
	case 0x61:
		return "usb_baud_probe"
	case 0x62:
		return "rtcm_rx_bytes"
	case 0x63:
		return "rtcm_tx_bytes"
	case 0x64:
		return "rtcm_drop_bytes"
	case 0x65:
		return "rtcm_overflow_count"
	case 0x66:
		return "usb_errors"
	case TagBaudWarning:
		return "baud_warning"
	default:
		return fmt.Sprintf("tag_0x%02x", t.Tag)
	}
}

// DecodeTLVs 解码 TLV 序列，未知 tag 会原样保留在 Raw 与 Value([]byte) 中。
func DecodeTLVs(b []byte) ([]TLV, error) {
	return decodeTLVs(b, decodeTLVValue)
}

func decodeTLVs(b []byte, decode func(uint8, []byte) (any, error)) ([]TLV, error) {
	var fields []TLV
	for len(b) > 0 {
		if len(b) < 2 || len(b) < 2+int(b[1]) {
			return nil, fmt.Errorf("%w: truncated TLV", ErrInvalidPayload)
		}
		tag := b[0]
		length := int(b[1])
		valBytes := b[2 : 2+length]
		rawCopy := make([]byte, length)
		copy(rawCopy, valBytes)

		val, err := decode(tag, valBytes)
		if err != nil {
			return nil, err
		}
		fields = append(fields, TLV{
			Tag:   tag,
			Raw:   rawCopy,
			Value: val,
		})
		b = b[2+length:]
	}
	return fields, nil
}

func decodeTLVValue(tag uint8, v []byte) (any, error) {
	switch tag {
	case 0x01, 0x02, 0x22, 0x31, 0x40, 0x41, 0x42, 0x43, 0x62, 0x63, 0x64, 0x65, 0x66:
		if len(v) != 4 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
		}
		return binary.LittleEndian.Uint32(v), nil
	case 0x10, 0x20, 0x21, 0x30:
		if len(v) != 1 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
		}
		return v[0], nil
	case 0x11:
		if len(v) != 17 {
			return nil, fmt.Errorf("%w: tag 0x11 len %d", ErrInvalidPayload, len(v))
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
	case 0x12:
		if len(v) != 12 {
			return nil, fmt.Errorf("%w: tag 0x12 len %d", ErrInvalidPayload, len(v))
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
	case 0x13:
		if len(v) != 7 {
			return nil, fmt.Errorf("%w: tag 0x13 len %d", ErrInvalidPayload, len(v))
		}
		return ChargerConfig{
			InputLimit:    v[0],
			InputLimit2:   v[1],
			ChargeCurrent: v[2],
			ChargeVoltage: v[3],
			Control:       v[4],
			JunctionTemp:  binary.LittleEndian.Uint16(v[5:7]),
		}, nil
	case 0x14:
		if len(v) != 12 {
			return nil, fmt.Errorf("%w: tag 0x14 len %d", ErrInvalidPayload, len(v))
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
	case 0x15:
		if len(v) != 2 {
			return nil, fmt.Errorf("%w: tag 0x15 len %d", ErrInvalidPayload, len(v))
		}
		return PdStatus{Status0: v[0], Status1: v[1]}, nil
	case 0x50, 0x51:
		if len(v) != 22 {
			return nil, fmt.Errorf("%w: tag 0x%02x len %d", ErrInvalidPayload, tag, len(v))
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
	case 0x60:
		return decodeUSBPort(v)
	case 0x61:
		return decodeBaudProbe(v)
	case TagBaudWarning:
		return decodeWarning(tag, v)
	default:
		return append([]byte{}, v...), nil
	}
}

func isKnownCommand(c Command) bool {
	switch c {
	case CmdHello, CmdTelemetryGet, CmdStreamSet,
		CmdConfigList, CmdConfigGet, CmdConfigSet, CmdConfigReset,
		CmdUnlock, CmdRegRead, CmdReboot, CmdStats, CmdClearStats, CmdDriverList, CmdReprobe,
		CmdEvtTelemetry, CmdEvtLog:
		return true
	default:
		return false
	}
}

func isASCII(b []byte) bool {
	for _, c := range b {
		if c > 0x7f {
			return false
		}
	}
	return true
}
