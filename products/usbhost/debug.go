// DBG1 扩展以 USBHost/Vendor/HC32/Main/debug_link.cpp 为准。
package usbhost

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf8"

	"devicetool/core/protocol/dbg1"
)

// VIDPID 表示 USB 厂商 ID 与产品 ID。
type VIDPID struct {
	VID uint16
	PID uint16
}

// DriverInfo 为 USBHost DRIVER_LIST 一项。空 IDs 表示按接口类匹配。
type DriverInfo struct {
	Total   uint8
	Index   uint8
	Enabled bool
	Name    string
	IDs     []VIDPID
}

// EncodeDriverList 编码 DRIVER_LIST 的驱动序号。CLEAR_STATS 和 REPROBE 使用空载荷。
func EncodeDriverList(index uint8) []byte {
	return []byte{index}
}

// DecodeDriverInfo 解码 DRIVER_LIST 成功体。
func DecodeDriverInfo(body []byte) (DriverInfo, error) {
	if len(body) < 5 || body[1] >= body[0] || body[2] > 1 {
		return DriverInfo{}, fmt.Errorf("%w: invalid DRIVER_LIST header", dbg1.ErrInvalidPayload)
	}
	count, nameLen := int(body[3]), int(body[4])
	if len(body) != 5+nameLen+4*count || nameLen == 0 || !utf8.Valid(body[5:5+nameLen]) {
		return DriverInfo{}, fmt.Errorf("%w: invalid DRIVER_LIST name or ID list", dbg1.ErrInvalidPayload)
	}
	d := DriverInfo{Total: body[0], Index: body[1], Enabled: body[2] == 1, Name: string(body[5 : 5+nameLen])}
	for i := 5 + nameLen; i < len(body); i += 4 {
		pair := body[i : i+4]
		d.IDs = append(d.IDs, VIDPID{binary.LittleEndian.Uint16(pair), binary.LittleEndian.Uint16(pair[2:])})
	}
	return d, nil
}

// USBPort 是遥测 tag 0x60，HubPort 为 0 表示直连。
type USBPort struct {
	VIDPID
	DeviceVersion   uint16
	ChipVersion     uint16
	BulkInMaxPacket uint16
	HubPort         uint8
	DriverIndex     uint8
	Manufacturer    string
	Product         string
	Serial          string
}

func decodeUSBPort(v []byte) (any, error) {
	if len(v) < 15 {
		return nil, fmt.Errorf("%w: truncated USB port", dbg1.ErrInvalidPayload)
	}
	p := USBPort{
		VIDPID:          VIDPID{binary.LittleEndian.Uint16(v), binary.LittleEndian.Uint16(v[2:])},
		DeviceVersion:   binary.LittleEndian.Uint16(v[4:]),
		ChipVersion:     binary.LittleEndian.Uint16(v[6:]),
		BulkInMaxPacket: binary.LittleEndian.Uint16(v[8:]),
		HubPort:         v[10], DriverIndex: v[11],
	}
	rest := v[12:]
	for _, field := range []*string{&p.Manufacturer, &p.Product, &p.Serial} {
		if len(rest) == 0 || int(rest[0]) > 43 || len(rest) < 1+int(rest[0]) || !utf8.Valid(rest[1:1+int(rest[0])]) {
			return nil, fmt.Errorf("%w: invalid USB port string", dbg1.ErrInvalidPayload)
		}
		*field = string(rest[1 : 1+int(rest[0])])
		rest = rest[1+int(rest[0]):]
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("%w: trailing USB port data", dbg1.ErrInvalidPayload)
	}
	return p, nil
}

type BaudMode uint8

const (
	BaudAuto BaudMode = iota
	BaudFixed
)

type ProbeState uint8

const (
	ProbeProbing ProbeState = iota
	ProbeLocked
	ProbeNoData
	ProbeDisconnected
)

type ProbeResult uint8

const (
	CandidateUntested ProbeResult = iota
	CandidateLocked
	CandidateNoData
	CandidateBadData
	CandidateUnsupported
	CandidateLost
)

type ProbeCandidate struct {
	Baud   uint32
	Result ProbeResult
}

// BaudProbe 是遥测 tag 0x61，描述 USB 侧波特率，而非维护串口波特率。
type BaudProbe struct {
	Mode       BaudMode
	State      ProbeState
	Baud       uint32
	Candidates []ProbeCandidate
}

func decodeBaudProbe(v []byte) (any, error) {
	if len(v) < 7 || len(v) != 7+5*int(v[6]) {
		return nil, fmt.Errorf("%w: invalid baud probe candidate list", dbg1.ErrInvalidPayload)
	}
	p := BaudProbe{Mode: BaudMode(v[0]), State: ProbeState(v[1]), Baud: binary.LittleEndian.Uint32(v[2:])}
	for i := 7; i < len(v); i += 5 {
		p.Candidates = append(p.Candidates, ProbeCandidate{binary.LittleEndian.Uint32(v[i:]), ProbeResult(v[i+4])})
	}
	return p, nil
}

const (
	TagUSBPort           uint8 = 0x60
	TagBaudProbe         uint8 = 0x61
	TagRTCMRxBytes       uint8 = 0x62
	TagRTCMTxBytes       uint8 = 0x63
	TagRTCMDropBytes     uint8 = 0x64
	TagRTCMOverflowCount uint8 = 0x65
	TagUSBErrors         uint8 = 0x66
	TagBaudWarning       uint8 = 0x67
)

var telemetryTags = newTelemetryTags()

func newTelemetryTags() *dbg1.TagTable {
	tags := dbg1.NewTagTable()
	tags.Register(TagUSBPort, "usb_port", decodeUSBPort)
	tags.Register(TagBaudProbe, "usb_baud_probe", decodeBaudProbe)
	tags.RegisterUint32(TagRTCMRxBytes, "rtcm_rx_bytes")
	tags.RegisterUint32(TagRTCMTxBytes, "rtcm_tx_bytes")
	tags.RegisterUint32(TagRTCMDropBytes, "rtcm_drop_bytes")
	tags.RegisterUint32(TagRTCMOverflowCount, "rtcm_overflow_count")
	tags.RegisterUint32(TagUSBErrors, "usb_errors")
	tags.Register(TagBaudWarning, "baud_warning", decodeBaudWarning)
	return tags
}

type BaudWarning uint8

// BaudWarningUSBExceedsUART 表示持续 USB 流量可能使转发缓冲区溢出。
const BaudWarningUSBExceedsUART BaudWarning = 1

type ConfigSetResult struct {
	StoredValue int32
	Warnings    []dbg1.TLV
}

// DecodeConfigSetResult 兼容原有四字节成功体以及带扩展警告的 USBHost 成功体。
func DecodeConfigSetResult(body []byte) (ConfigSetResult, error) {
	if len(body) < 4 {
		return ConfigSetResult{}, fmt.Errorf("%w: truncated CONFIG_SET value", dbg1.ErrInvalidPayload)
	}
	warnings, err := dbg1.DecodeTLVsWith(body[4:], func(tag uint8, v []byte) (any, error) {
		if tag != TagBaudWarning {
			return append([]byte{}, v...), nil
		}
		return decodeBaudWarning(v)
	})
	if err != nil {
		return ConfigSetResult{}, err
	}
	return ConfigSetResult{StoredValue: int32(binary.LittleEndian.Uint32(body)), Warnings: warnings}, nil
}

func decodeBaudWarning(v []byte) (any, error) {
	if len(v) != 1 {
		return nil, fmt.Errorf("%w: invalid baud warning length %d", dbg1.ErrInvalidPayload, len(v))
	}
	return BaudWarning(v[0]), nil
}

const (
	KeyUSBBaudMode uint16 = iota + 1
	KeyUSBBaud
	KeyUSBDataBits
	KeyUSBParity
	KeyUSBStopBits
	KeyUSBDTR
	KeyUSBRTS
	KeyUSBDriverEnable
	KeyUSBPortSelect
	KeyUARTBaud
	KeyLogLevel
	KeyLogPeriod
)

// DebugConfigDefinitions 返回独立的静态配置元数据。使用 CONFIG_LIST 获取当前值。
func (profile) DebugConfigDefinitions() []dbg1.ConfigEntry {
	return []dbg1.ConfigEntry{
		{Key: KeyUSBBaudMode, Name: "usb.baud_mode", Flags: 7, Min: 0, Max: 1, Default: 0},
		{Key: KeyUSBBaud, Name: "usb.baud", Flags: 7, Min: 1200, Max: 921600, Default: 115200},
		{Key: KeyUSBDataBits, Name: "usb.data_bits", Flags: 7, Min: 5, Max: 8, Default: 8},
		{Key: KeyUSBParity, Name: "usb.parity", Flags: 7, Min: 0, Max: 2, Default: 0},
		{Key: KeyUSBStopBits, Name: "usb.stop_bits", Flags: 7, Min: 1, Max: 2, Default: 1},
		{Key: KeyUSBDTR, Name: "usb.dtr", Flags: 7, Min: 0, Max: 1, Default: 1, ValueType: dbg1.ValueBool},
		{Key: KeyUSBRTS, Name: "usb.rts", Flags: 7, Min: 0, Max: 1, Default: 1, ValueType: dbg1.ValueBool},
		{Key: KeyUSBDriverEnable, Name: "usb.driver_enable", Flags: 7, Min: 0, Max: 63, Default: 63},
		{Key: KeyUSBPortSelect, Name: "usb.port_select", Flags: 7, Min: math.MinInt32, Max: math.MaxInt32, Default: 0},
		{Key: KeyUARTBaud, Name: "uart.baud", Flags: 7, Min: 9600, Max: 230400, Default: 115200},
		{Key: KeyLogLevel, Name: "log.level", Flags: 7, Min: 1, Max: 4, Default: 3},
		{Key: KeyLogPeriod, Name: "log.period_ms", Flags: 7, Min: 1000, Max: 60000, Default: 5000, Unit: dbg1.UnitMillisecond},
	}
}

// EncodeDebugConfigSet 按照固件定义范围与端口位型。
func (p profile) EncodeDebugConfigSet(key uint16, value int32) ([]byte, error) {
	defs := p.DebugConfigDefinitions()
	if key == 0 || int(key) > len(defs) {
		return nil, fmt.Errorf("%w: unknown USBHost config key %d", dbg1.ErrInvalidPayload, key)
	}
	d := defs[key-1]
	if value < d.Min || value > d.Max || (key == KeyUSBPortSelect && value > 4 && uint32(value)>>16 == 0) {
		return nil, fmt.Errorf("%w: %s value %d out of range", dbg1.ErrInvalidPayload, d.Name, value)
	}
	return dbg1.EncodeConfigSet(key, value), nil
}

// DebugConfigChoices 返回配置枚举选项。KeyUSBDriverEnable 的各项为可组合的位值。
func (profile) DebugConfigChoices(key uint16) []dbg1.ConfigChoice {
	switch key {
	case KeyUSBBaudMode:
		return []dbg1.ConfigChoice{{Value: 0, Name: "auto"}, {Value: 1, Name: "fixed"}}
	case KeyUSBParity:
		return []dbg1.ConfigChoice{{Value: 0, Name: "none"}, {Value: 1, Name: "odd"}, {Value: 2, Name: "even"}}
	case KeyUSBDriverEnable:
		return []dbg1.ConfigChoice{
			{Value: 1 << 0, Name: "ch34x"}, {Value: 1 << 1, Name: "cp210x"}, {Value: 1 << 2, Name: "ftdi"},
			{Value: 1 << 3, Name: "pl2303"}, {Value: 1 << 4, Name: "cdc_acm"}, {Value: 1 << 5, Name: "ch9102"},
		}
	case KeyLogLevel:
		return []dbg1.ConfigChoice{{Value: 1, Name: "error"}, {Value: 2, Name: "warn"}, {Value: 3, Name: "info"}, {Value: 4, Name: "debug"}}
	default:
		return nil
	}
}

// DriverName 将驱动索引映射为 USBHost 固件驱动名。
func DriverName(index uint8) string {
	names := [...]string{"ch34x", "cp210x", "ftdi", "pl2303", "cdc_acm", "ch9102"}
	if int(index) < len(names) {
		return names[index]
	}
	return fmt.Sprintf("driver_%d", index)
}
