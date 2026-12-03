// Package fwup 实现 Firmware Update Protocol V1 的帧与载荷编解码。
//
// 权威来源为 HC32F460xE_MCUBoot_SLAM 的 PROTOCOL_V1.md、components/fw_update 源码、
// golden_vectors.csv 以及 USBHost/docs/design/maintenance_and_host_tool.md（SLOT_INFO 扩展）。
package fwup

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/hc32-proj/devicetool/core/framing"
)

const (
	// VersionMajor 为 Protocol V1 主版本号。
	VersionMajor uint8 = 1
	// VersionMinor 为 Protocol V1 次版本号。
	VersionMinor uint8 = 0

	// HeaderSize 为 FWUP 固定帧头长度。
	HeaderSize = framing.HeaderSize
	// MaxPayload 为 FWUP 最大载荷长度。
	MaxPayload = framing.MaxPayloadFWUP
	// CRCSize 为 CRC-32 字段长度。
	CRCSize = framing.CRCSize
	// MaxFrameSize 为 FWUP 单帧最大总长度（532 字节）。
	MaxFrameSize = HeaderSize + MaxPayload + CRCSize

	// ProductConfigFormatVersion 为当前产品配置线格式版本。
	ProductConfigFormatVersion uint8 = 3
	// DeviceSerialMaxLen 为设备序列号最大长度。
	DeviceSerialMaxLen = 32
	// HardwareVersionMaxLen 为硬件版本字符串最大长度。
	HardwareVersionMaxLen = 16
	// AdminChallengeSize 为管理员认证挑战长度（32 字节）。
	AdminChallengeSize = 32
	// AdminSignatureSize 为管理员认证 ECDSA-P256 原始签名长度（64 字节 r||s）。
	AdminSignatureSize = 64
	// SlotRecordSize 为 SLOT_INFO 单槽记录长度（32 字节）。
	SlotRecordSize = 32
)

var Magic = [4]byte{'F', 'W', 'U', 'P'}

// Command 表示 Protocol V1 命令字。
type Command uint8

const (
	CmdHello            Command = 0x01
	CmdDeviceInfo       Command = 0x02
	CmdProductConfigGet Command = 0x03
	CmdProductConfigSet Command = 0x04
	CmdReboot           Command = 0x05
	CmdSlotInfo         Command = 0x06 // 来自 maintenance_and_host_tool.md §3.3 的 P1 Boot 扩展
	CmdBegin            Command = 0x10
	CmdData             Command = 0x11
	CmdEnd              Command = 0x12
	CmdCommit           Command = 0x13
	CmdAbort            Command = 0x14
	CmdAdminChallenge   Command = 0x20
	CmdAdminAuth        Command = 0x21
	CmdFactoryErase     Command = 0x22
)

// String 返回命令可读名称。
func (c Command) String() string {
	switch c {
	case CmdHello:
		return "HELLO"
	case CmdDeviceInfo:
		return "DEVICE_INFO"
	case CmdProductConfigGet:
		return "PRODUCT_CONFIG_GET"
	case CmdProductConfigSet:
		return "PRODUCT_CONFIG_SET"
	case CmdReboot:
		return "REBOOT"
	case CmdSlotInfo:
		return "SLOT_INFO"
	case CmdBegin:
		return "BEGIN"
	case CmdData:
		return "DATA"
	case CmdEnd:
		return "END"
	case CmdCommit:
		return "COMMIT"
	case CmdAbort:
		return "ABORT"
	case CmdAdminChallenge:
		return "ADMIN_CHALLENGE"
	case CmdAdminAuth:
		return "ADMIN_AUTH"
	case CmdFactoryErase:
		return "FACTORY_ERASE"
	default:
		return fmt.Sprintf("CMD(0x%02x)", uint8(c))
	}
}

// 帧标志位。
const (
	FlagRequest  uint8 = 0x00
	FlagResponse uint8 = 0x01
	FlagError    uint8 = 0x02
)

// Status 表示 Protocol V1 响应载荷头 2 字节的稳定线协议状态码。
type Status uint16

const (
	StatusOK                  Status = 0
	StatusBadFrame            Status = 1
	StatusIncompatibleVersion Status = 2
	StatusUnsupportedCommand  Status = 3
	StatusBadSequence         Status = 4
	StatusInvalidState        Status = 5
	StatusInvalidArgument     Status = 6
	StatusImageTooLarge       Status = 7
	StatusOffsetMismatch      Status = 8
	StatusStorageError        Status = 9
	StatusVerifyError         Status = 10
	StatusBootControlError    Status = 11
	StatusTimeout             Status = 12
	StatusInternalError       Status = 13
)

// AdvancesSequence 指示收到该状态码时会话 sequence 是否应递增。
// 根据 PROTOCOL_V1.md：BadFrame / IncompatibleVersion / BadSequence 不递增序号。
func (s Status) AdvancesSequence() bool {
	return s != StatusBadFrame && s != StatusIncompatibleVersion && s != StatusBadSequence
}

// String 返回状态码名称。
func (s Status) String() string {
	switch s {
	case StatusOK:
		return "OK"
	case StatusBadFrame:
		return "BAD_FRAME"
	case StatusIncompatibleVersion:
		return "INCOMPATIBLE_VERSION"
	case StatusUnsupportedCommand:
		return "UNSUPPORTED_COMMAND"
	case StatusBadSequence:
		return "BAD_SEQUENCE"
	case StatusInvalidState:
		return "INVALID_STATE"
	case StatusInvalidArgument:
		return "INVALID_ARGUMENT"
	case StatusImageTooLarge:
		return "IMAGE_TOO_LARGE"
	case StatusOffsetMismatch:
		return "OFFSET_MISMATCH"
	case StatusStorageError:
		return "STORAGE_ERROR"
	case StatusVerifyError:
		return "VERIFY_ERROR"
	case StatusBootControlError:
		return "BOOT_CONTROL_ERROR"
	case StatusTimeout:
		return "TIMEOUT"
	case StatusInternalError:
		return "INTERNAL_ERROR"
	default:
		return fmt.Sprintf("STATUS(%d)", uint16(s))
	}
}

// HELLO 能力位定义。
const (
	CapTestUpgrade   uint32 = 1 << 0
	CapReadbackCRC   uint32 = 1 << 1
	CapStrictData    uint32 = 1 << 2
	CapProductConfig uint32 = 1 << 3
	CapReboot        uint32 = 1 << 4
	CapAdmin         uint32 = 1 << 5
	CapSlotInfo      uint32 = 1 << 6 // 来自 maintenance_and_host_tool.md §3.3

	// CapBootInstallMask 为 Boot Recovery 必须声明的安装能力组合（bits 0..2）。
	CapBootInstallMask uint32 = CapTestUpgrade | CapReadbackCRC | CapStrictData
)

// RebootTarget 指定 REBOOT 目标模式。
type RebootTarget uint8

const (
	RebootApplication RebootTarget = 0
	RebootRecovery    RebootTarget = 1
)

var (
	ErrInvalidLength  = errors.New("fwup: invalid frame or payload length")
	ErrBadMagic       = errors.New("fwup: invalid magic")
	ErrReservedField  = errors.New("fwup: nonzero reserved field")
	ErrInvalidFlags   = errors.New("fwup: invalid flags")
	ErrBadCRC         = errors.New("fwup: crc32 mismatch")
	ErrBadVersion     = errors.New("fwup: incompatible protocol version")
	ErrUnknownCommand = errors.New("fwup: unknown command")
	ErrUnknownStatus  = errors.New("fwup: unknown status")
	ErrInvalidPayload = errors.New("fwup: invalid payload")
)

// DeviceError 封装设备返回非 OK 状态码的业务错误。
type DeviceError struct {
	Command Command
	Status  Status
}

func (e *DeviceError) Error() string {
	return fmt.Sprintf("fwup: %s returned %s (%d)", e.Command, e.Status, uint16(e.Status))
}

// Frame 表示完整编码或解码后的 FWUP 帧。
type Frame struct {
	Major    uint8
	Minor    uint8
	Command  Command
	Flags    uint8
	Sequence uint32
	Payload  []byte
}

// NewRequest 构造协议 V1.0 的请求帧。
func NewRequest(cmd Command, seq uint32, payload []byte) Frame {
	return Frame{
		Major:    VersionMajor,
		Minor:    VersionMinor,
		Command:  cmd,
		Flags:    FlagRequest,
		Sequence: seq,
		Payload:  payload,
	}
}

// NewResponse 构造协议 V1.0 的响应帧（由 status 与可选成功体组成）。
func NewResponse(cmd Command, seq uint32, status Status, body []byte) (Frame, error) {
	if status != StatusOK && len(body) != 0 {
		return Frame{}, fmt.Errorf("%w: error response must have empty body", ErrInvalidPayload)
	}
	payload := make([]byte, 2+len(body))
	binary.LittleEndian.PutUint16(payload[0:2], uint16(status))
	copy(payload[2:], body)
	flags := FlagResponse
	if status != StatusOK {
		flags |= FlagError
	}
	return Frame{
		Major:    VersionMajor,
		Minor:    VersionMinor,
		Command:  cmd,
		Flags:    flags,
		Sequence: seq,
		Payload:  payload,
	}, nil
}

// Encode 将帧编码为线上字节切片（含魔数与 CRC-32）。
func (f Frame) Encode() ([]byte, error) {
	if len(f.Payload) > MaxPayload {
		return nil, fmt.Errorf("%w: payload %d > %d", ErrInvalidLength, len(f.Payload), MaxPayload)
	}
	if !isValidFlags(f.Flags) {
		return nil, fmt.Errorf("%w: 0x%02x", ErrInvalidFlags, f.Flags)
	}

	total := HeaderSize + len(f.Payload) + CRCSize
	out := make([]byte, total)
	copy(out[0:4], Magic[:])
	out[4] = f.Major
	out[5] = f.Minor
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

// DecodeFrame 解码完整单帧，校验魔数、长度、保留字段、标志位与 CRC-32。
func DecodeFrame(raw []byte) (Frame, error) {
	if len(raw) < HeaderSize+CRCSize {
		return Frame{}, fmt.Errorf("%w: length %d", ErrInvalidLength, len(raw))
	}
	if raw[0] != Magic[0] || raw[1] != Magic[1] || raw[2] != Magic[2] || raw[3] != Magic[3] {
		return Frame{}, ErrBadMagic
	}
	if binary.LittleEndian.Uint16(raw[14:16]) != 0 {
		return Frame{}, ErrReservedField
	}
	flags := raw[7]
	if !isValidFlags(flags) {
		return Frame{}, fmt.Errorf("%w: 0x%02x", ErrInvalidFlags, flags)
	}
	payloadLen := int(binary.LittleEndian.Uint16(raw[12:14]))
	if payloadLen > MaxPayload {
		return Frame{}, fmt.Errorf("%w: payload %d > %d", ErrInvalidLength, payloadLen, MaxPayload)
	}
	expectedLen := HeaderSize + payloadLen + CRCSize
	if len(raw) != expectedLen {
		return Frame{}, fmt.Errorf("%w: got %d, want %d", ErrInvalidLength, len(raw), expectedLen)
	}

	expectedCRC := binary.LittleEndian.Uint32(raw[expectedLen-CRCSize:])
	actualCRC := framing.CRC32(raw[:expectedLen-CRCSize])
	if actualCRC != expectedCRC {
		return Frame{}, ErrBadCRC
	}

	cmd := Command(raw[6])
	if !isKnownCommand(cmd) {
		return Frame{}, fmt.Errorf("%w: 0x%02x", ErrUnknownCommand, raw[6])
	}

	payload := make([]byte, payloadLen)
	copy(payload, raw[HeaderSize:HeaderSize+payloadLen])
	return Frame{
		Major:    raw[4],
		Minor:    raw[5],
		Command:  cmd,
		Flags:    flags,
		Sequence: binary.LittleEndian.Uint32(raw[8:12]),
		Payload:  payload,
	}, nil
}

// FromFraming 将 framing.Frame 转换为 fwup.Frame。
func FromFraming(f framing.Frame) (Frame, error) {
	if f.Kind != framing.KindFWUP {
		return Frame{}, ErrBadMagic
	}
	if !isValidFlags(f.Flags) {
		return Frame{}, fmt.Errorf("%w: 0x%02x", ErrInvalidFlags, f.Flags)
	}
	cmd := Command(f.Command)
	if !isKnownCommand(cmd) {
		return Frame{}, fmt.Errorf("%w: 0x%02x", ErrUnknownCommand, f.Command)
	}
	return Frame{
		Major:    f.Major,
		Minor:    f.Minor,
		Command:  cmd,
		Flags:    f.Flags,
		Sequence: f.Sequence,
		Payload:  f.Payload,
	}, nil
}

// DecodeResponse 校验响应帧头版本、标志位与状态码，并返回状态码与响应体切片。
func DecodeResponse(f Frame) (Status, []byte, error) {
	if f.Major != VersionMajor || f.Minor != VersionMinor {
		return 0, nil, fmt.Errorf("%w: %d.%d", ErrBadVersion, f.Major, f.Minor)
	}
	if len(f.Payload) < 2 {
		return 0, nil, fmt.Errorf("%w: response payload < 2 bytes", ErrInvalidLength)
	}
	status := Status(binary.LittleEndian.Uint16(f.Payload[0:2]))
	if !isKnownStatus(status) {
		return 0, nil, fmt.Errorf("%w: %d", ErrUnknownStatus, uint16(status))
	}
	if status == StatusOK && f.Flags != FlagResponse {
		return 0, nil, fmt.Errorf("%w: OK status with flags 0x%02x", ErrInvalidFlags, f.Flags)
	}
	if status != StatusOK && (f.Flags != (FlagResponse|FlagError) || len(f.Payload) != 2) {
		return 0, nil, fmt.Errorf("%w: error status %s with flags 0x%02x len %d", ErrInvalidFlags, status, f.Flags, len(f.Payload))
	}
	return status, f.Payload[2:], nil
}

func isValidFlags(flags uint8) bool {
	return flags == FlagRequest || flags == FlagResponse || flags == (FlagResponse|FlagError)
}

func isKnownCommand(cmd Command) bool {
	switch cmd {
	case CmdHello, CmdDeviceInfo, CmdProductConfigGet, CmdProductConfigSet, CmdReboot, CmdSlotInfo,
		CmdBegin, CmdData, CmdEnd, CmdCommit, CmdAbort,
		CmdAdminChallenge, CmdAdminAuth, CmdFactoryErase:
		return true
	default:
		return false
	}
}

func isKnownStatus(s Status) bool {
	return s <= StatusInternalError
}

// Version 表示固件或 Bootloader 的 8 字节版本号。
type Version struct {
	Major    uint8
	Minor    uint8
	Revision uint16
	Build    uint32
}

// String 格式化为 MAJOR.MINOR.REVISION[+BUILD]。
func (v Version) String() string {
	if v.Build != 0 {
		return fmt.Sprintf("%d.%d.%d+%d", v.Major, v.Minor, v.Revision, v.Build)
	}
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Revision)
}

// EncodeVersion 将 Version 编码为 8 字节小端序。
func EncodeVersion(v Version) [8]byte {
	var out [8]byte
	out[0] = v.Major
	out[1] = v.Minor
	binary.LittleEndian.PutUint16(out[2:4], v.Revision)
	binary.LittleEndian.PutUint32(out[4:8], v.Build)
	return out
}

// DecodeVersion 从 8 字节解码 Version。
func DecodeVersion(b []byte) (Version, error) {
	if len(b) != 8 {
		return Version{}, fmt.Errorf("%w: version length %d", ErrInvalidLength, len(b))
	}
	return Version{
		Major:    b[0],
		Minor:    b[1],
		Revision: binary.LittleEndian.Uint16(b[2:4]),
		Build:    binary.LittleEndian.Uint32(b[4:8]),
	}, nil
}

// HelloResponse 表示 HELLO 响应体（10 字节）。
type HelloResponse struct {
	MaxPayload       uint16
	Capabilities     uint32
	SessionTimeoutMs uint32
}

// IsBootRecovery 根据能力位 0..2 判断设备是否处于 Boot Recovery 模式。
func (h HelloResponse) IsBootRecovery() bool {
	return h.Capabilities&CapBootInstallMask == CapBootInstallMask
}

// HasCapability 检查指定能力位是否置位。
func (h HelloResponse) HasCapability(capBit uint32) bool {
	return h.Capabilities&capBit != 0
}

// DecodeHelloResponse 解码 HELLO 响应体。
func DecodeHelloResponse(body []byte) (HelloResponse, error) {
	if len(body) != 10 {
		return HelloResponse{}, fmt.Errorf("%w: HELLO body length %d", ErrInvalidLength, len(body))
	}
	info := HelloResponse{
		MaxPayload:       binary.LittleEndian.Uint16(body[0:2]),
		Capabilities:     binary.LittleEndian.Uint32(body[2:6]),
		SessionTimeoutMs: binary.LittleEndian.Uint32(body[6:10]),
	}
	if int(info.MaxPayload) > MaxPayload || info.MaxPayload <= 4 {
		return HelloResponse{}, fmt.Errorf("%w: invalid max_payload %d", ErrInvalidPayload, info.MaxPayload)
	}
	return info, nil
}

// EncodeHelloResponse 编码 HELLO 响应体（主要用于测试与 fake 设备）。
func EncodeHelloResponse(h HelloResponse) []byte {
	out := make([]byte, 10)
	binary.LittleEndian.PutUint16(out[0:2], h.MaxPayload)
	binary.LittleEndian.PutUint32(out[2:6], h.Capabilities)
	binary.LittleEndian.PutUint32(out[6:10], h.SessionTimeoutMs)
	return out
}

// DeviceInfoResponse 表示 DEVICE_INFO 响应体（38 字节）。
type DeviceInfoResponse struct {
	BoardRevision      uint16
	HardwareID         uint32
	BoardID            uint32
	ImageCapacity      uint32
	WriteAlignment     uint32
	EraseAlignment     uint32
	ApplicationVersion Version
	BootloaderVersion  Version
}

// DecodeDeviceInfoResponse 解码 DEVICE_INFO 响应体。
func DecodeDeviceInfoResponse(body []byte) (DeviceInfoResponse, error) {
	if len(body) != 38 {
		return DeviceInfoResponse{}, fmt.Errorf("%w: DEVICE_INFO body length %d", ErrInvalidLength, len(body))
	}
	appVer, err := DecodeVersion(body[22:30])
	if err != nil {
		return DeviceInfoResponse{}, err
	}
	bootVer, err := DecodeVersion(body[30:38])
	if err != nil {
		return DeviceInfoResponse{}, err
	}
	return DeviceInfoResponse{
		BoardRevision:      binary.LittleEndian.Uint16(body[0:2]),
		HardwareID:         binary.LittleEndian.Uint32(body[2:6]),
		BoardID:            binary.LittleEndian.Uint32(body[6:10]),
		ImageCapacity:      binary.LittleEndian.Uint32(body[10:14]),
		WriteAlignment:     binary.LittleEndian.Uint32(body[14:18]),
		EraseAlignment:     binary.LittleEndian.Uint32(body[18:22]),
		ApplicationVersion: appVer,
		BootloaderVersion:  bootVer,
	}, nil
}

// EncodeDeviceInfoResponse 编码 DEVICE_INFO 响应体（用于测试与 fake 设备）。
func EncodeDeviceInfoResponse(d DeviceInfoResponse) []byte {
	out := make([]byte, 38)
	binary.LittleEndian.PutUint16(out[0:2], d.BoardRevision)
	binary.LittleEndian.PutUint32(out[2:6], d.HardwareID)
	binary.LittleEndian.PutUint32(out[6:10], d.BoardID)
	binary.LittleEndian.PutUint32(out[10:14], d.ImageCapacity)
	binary.LittleEndian.PutUint32(out[14:18], d.WriteAlignment)
	binary.LittleEndian.PutUint32(out[18:22], d.EraseAlignment)
	appVer := EncodeVersion(d.ApplicationVersion)
	bootVer := EncodeVersion(d.BootloaderVersion)
	copy(out[22:30], appVer[:])
	copy(out[30:38], bootVer[:])
	return out
}

// ProductConfig 表示 PRODUCT_CONFIG_GET / SET 线结构。
type ProductConfig struct {
	Provisioned     bool
	ApplicationPID  uint16
	DeviceSerial    string
	HardwareVersion string
}

// ValidDeviceSerial 校验设备序列号格式（1..32 位 ASCII 字母或数字）。
func ValidDeviceSerial(s string) bool {
	if len(s) == 0 || len(s) > DeviceSerialMaxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isUpper := c >= 'A' && c <= 'Z'
		isLower := c >= 'a' && c <= 'z'
		if !isDigit && !isUpper && !isLower {
			return false
		}
	}
	return true
}

// ValidHardwareVersion 校验硬件版本格式（1..16 位 ASCII 字母、数字或 '.'）。
func ValidHardwareVersion(s string) bool {
	if len(s) == 0 || len(s) > HardwareVersionMaxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isUpper := c >= 'A' && c <= 'Z'
		isLower := c >= 'a' && c <= 'z'
		if !isDigit && !isUpper && !isLower && c != '.' {
			return false
		}
	}
	return true
}

// EncodeProductConfigSetRequest 编码 PRODUCT_CONFIG_SET 请求载荷。
func EncodeProductConfigSetRequest(cfg ProductConfig) ([]byte, error) {
	if !ValidDeviceSerial(cfg.DeviceSerial) {
		return nil, fmt.Errorf("%w: invalid device serial", ErrInvalidPayload)
	}
	if !ValidHardwareVersion(cfg.HardwareVersion) {
		return nil, fmt.Errorf("%w: invalid hardware version", ErrInvalidPayload)
	}
	out := make([]byte, 6+len(cfg.DeviceSerial)+len(cfg.HardwareVersion))
	out[0] = ProductConfigFormatVersion
	out[1] = 0
	out[2] = uint8(len(cfg.DeviceSerial))
	out[3] = uint8(len(cfg.HardwareVersion))
	binary.LittleEndian.PutUint16(out[4:6], cfg.ApplicationPID)
	copy(out[6:], cfg.DeviceSerial)
	copy(out[6+len(cfg.DeviceSerial):], cfg.HardwareVersion)
	return out, nil
}

// EncodeProductConfigResponse 编码 PRODUCT_CONFIG_GET / SET 响应体（用于测试与 fake 设备）。
func EncodeProductConfigResponse(cfg ProductConfig) []byte {
	out := make([]byte, 6+len(cfg.DeviceSerial)+len(cfg.HardwareVersion))
	out[0] = ProductConfigFormatVersion
	if cfg.Provisioned {
		out[1] = 1
	}
	out[2] = uint8(len(cfg.DeviceSerial))
	out[3] = uint8(len(cfg.HardwareVersion))
	binary.LittleEndian.PutUint16(out[4:6], cfg.ApplicationPID)
	copy(out[6:], cfg.DeviceSerial)
	copy(out[6+len(cfg.DeviceSerial):], cfg.HardwareVersion)
	return out
}

// DecodeProductConfig 解码 PRODUCT_CONFIG_GET / SET 响应体。
func DecodeProductConfig(body []byte) (ProductConfig, error) {
	if len(body) < 6 {
		return ProductConfig{}, fmt.Errorf("%w: product config body < 6 bytes", ErrInvalidLength)
	}
	if body[0] != ProductConfigFormatVersion || (body[1]&^uint8(1)) != 0 {
		return ProductConfig{}, fmt.Errorf("%w: unsupported product config format", ErrInvalidPayload)
	}
	serialLen := int(body[2])
	hwVerLen := int(body[3])
	if serialLen > DeviceSerialMaxLen || hwVerLen > HardwareVersionMaxLen || len(body) != 6+serialLen+hwVerLen {
		return ProductConfig{}, fmt.Errorf("%w: product config length mismatch", ErrInvalidLength)
	}
	provisioned := (body[1] & 1) != 0
	serial := string(body[6 : 6+serialLen])
	hwVer := string(body[6+serialLen:])
	if provisioned && (!ValidDeviceSerial(serial) || !ValidHardwareVersion(hwVer)) {
		return ProductConfig{}, fmt.Errorf("%w: provisioned product config contains invalid strings", ErrInvalidPayload)
	}
	return ProductConfig{
		Provisioned:     provisioned,
		ApplicationPID:  binary.LittleEndian.Uint16(body[4:6]),
		DeviceSerial:    serial,
		HardwareVersion: hwVer,
	}, nil
}

// BeginRequest 表示 BEGIN 请求载荷（28 字节）。
type BeginRequest struct {
	ImageSize     uint32
	ImageCRC32    uint32
	HardwareID    uint32
	BoardID       uint32
	BoardRevision uint16
	Version       Version
}

// Encode 编码 BEGIN 请求载荷。
func (b BeginRequest) Encode() []byte {
	out := make([]byte, 28)
	binary.LittleEndian.PutUint32(out[0:4], b.ImageSize)
	binary.LittleEndian.PutUint32(out[4:8], b.ImageCRC32)
	binary.LittleEndian.PutUint32(out[8:12], b.HardwareID)
	binary.LittleEndian.PutUint32(out[12:16], b.BoardID)
	binary.LittleEndian.PutUint16(out[16:18], b.BoardRevision)
	binary.LittleEndian.PutUint16(out[18:20], 0)
	ver := EncodeVersion(b.Version)
	copy(out[20:28], ver[:])
	return out
}

// DecodeBeginRequest 解码 BEGIN 请求载荷。
func DecodeBeginRequest(payload []byte) (BeginRequest, error) {
	if len(payload) != 28 {
		return BeginRequest{}, fmt.Errorf("%w: BEGIN payload %d", ErrInvalidLength, len(payload))
	}
	if binary.LittleEndian.Uint16(payload[18:20]) != 0 {
		return BeginRequest{}, ErrReservedField
	}
	ver, err := DecodeVersion(payload[20:28])
	if err != nil {
		return BeginRequest{}, err
	}
	return BeginRequest{
		ImageSize:     binary.LittleEndian.Uint32(payload[0:4]),
		ImageCRC32:    binary.LittleEndian.Uint32(payload[4:8]),
		HardwareID:    binary.LittleEndian.Uint32(payload[8:12]),
		BoardID:       binary.LittleEndian.Uint32(payload[12:16]),
		BoardRevision: binary.LittleEndian.Uint16(payload[16:18]),
		Version:       ver,
	}, nil
}

// EncodeDataRequest 编码 DATA 请求载荷（4 字节 offset + 1..508 字节数据）。
func EncodeDataRequest(offset uint32, data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > MaxPayload-4 {
		return nil, fmt.Errorf("%w: DATA chunk len %d", ErrInvalidLength, len(data))
	}
	out := make([]byte, 4+len(data))
	binary.LittleEndian.PutUint32(out[0:4], offset)
	copy(out[4:], data)
	return out, nil
}

// DecodeDataResponse 解码 DATA 响应体（next_offset: u32）。
func DecodeDataResponse(body []byte) (uint32, error) {
	if len(body) != 4 {
		return 0, fmt.Errorf("%w: DATA body len %d", ErrInvalidLength, len(body))
	}
	return binary.LittleEndian.Uint32(body[0:4]), nil
}

// EndResponse 表示 END 响应体。
type EndResponse struct {
	VerifiedSize uint32
	ImageCRC32   uint32
}

// DecodeEndResponse 解码 END 响应体（8 字节）。
func DecodeEndResponse(body []byte) (EndResponse, error) {
	if len(body) != 8 {
		return EndResponse{}, fmt.Errorf("%w: END body len %d", ErrInvalidLength, len(body))
	}
	return EndResponse{
		VerifiedSize: binary.LittleEndian.Uint32(body[0:4]),
		ImageCRC32:   binary.LittleEndian.Uint32(body[4:8]),
	}, nil
}

// SlotRecord 表示 SLOT_INFO 中的单个槽记录（32 字节，maintenance_and_host_tool.md §3.3）。
type SlotRecord struct {
	State                uint8 // 0 空，1 有镜像
	ValidFlags           uint8 // bit0 头部有效，bit1 签名有效，bit2 兼容性 TLV 匹配
	SwapMagic            uint8 // 0 unset, 1 good, 2 bad
	ImageOK              uint8 // 0 unset, 1 set
	CopyDone             uint8 // 0 unset, 1 set
	Version              Version
	ImageSize            uint32
	HeaderAndProtTLVSize uint32
	ImageHashPrefix      [4]byte
}

// SlotInfoResponse 表示 SLOT_INFO 响应体（Primary + Secondary）。
type SlotInfoResponse struct {
	Primary   SlotRecord
	Secondary SlotRecord
}

func decodeSlotRecord(b []byte) (SlotRecord, error) {
	ver, err := DecodeVersion(b[8:16])
	if err != nil {
		return SlotRecord{}, err
	}
	var hashPrefix [4]byte
	copy(hashPrefix[:], b[24:28])
	return SlotRecord{
		State:                b[0],
		ValidFlags:           b[1],
		SwapMagic:            b[2],
		ImageOK:              b[3],
		CopyDone:             b[4],
		Version:              ver,
		ImageSize:            binary.LittleEndian.Uint32(b[16:20]),
		HeaderAndProtTLVSize: binary.LittleEndian.Uint32(b[20:24]),
		ImageHashPrefix:      hashPrefix,
	}, nil
}

// EncodeSlotRecord 编码单个槽记录（32 字节，用于测试与 fake 设备）。
func EncodeSlotRecord(r SlotRecord) []byte {
	out := make([]byte, SlotRecordSize)
	out[0] = r.State
	out[1] = r.ValidFlags
	out[2] = r.SwapMagic
	out[3] = r.ImageOK
	out[4] = r.CopyDone
	ver := EncodeVersion(r.Version)
	copy(out[8:16], ver[:])
	binary.LittleEndian.PutUint32(out[16:20], r.ImageSize)
	binary.LittleEndian.PutUint32(out[20:24], r.HeaderAndProtTLVSize)
	copy(out[24:28], r.ImageHashPrefix[:])
	return out
}

// EncodeSlotInfoResponse 编码 SLOT_INFO 响应体（64 字节）。
func EncodeSlotInfoResponse(s SlotInfoResponse) []byte {
	out := make([]byte, 2*SlotRecordSize)
	copy(out[0:SlotRecordSize], EncodeSlotRecord(s.Primary))
	copy(out[SlotRecordSize:2*SlotRecordSize], EncodeSlotRecord(s.Secondary))
	return out
}

// DecodeSlotInfoResponse 解码 SLOT_INFO 响应体（64 字节）。
func DecodeSlotInfoResponse(body []byte) (SlotInfoResponse, error) {
	if len(body) != 2*SlotRecordSize {
		return SlotInfoResponse{}, fmt.Errorf("%w: SLOT_INFO body len %d", ErrInvalidLength, len(body))
	}
	primary, err := decodeSlotRecord(body[0:SlotRecordSize])
	if err != nil {
		return SlotInfoResponse{}, err
	}
	secondary, err := decodeSlotRecord(body[SlotRecordSize : 2*SlotRecordSize])
	if err != nil {
		return SlotInfoResponse{}, err
	}
	return SlotInfoResponse{Primary: primary, Secondary: secondary}, nil
}
