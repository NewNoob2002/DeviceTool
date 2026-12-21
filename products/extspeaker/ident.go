package extspeaker

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

const (
	// CmdProductConfigGet 读取 fctry 分区中的产品信息（SN/PN/硬件版本）。
	CmdProductConfigGet dbg1.Command = 0x57
	// CmdProductConfigSet 一次性写入 fctry 分区中的产品信息。
	CmdProductConfigSet dbg1.Command = 0x58

	// CapProductConfig 产品段能力位（避开 core bit0..bit8）。
	CapProductConfig uint32 = 1 << 16

	// ProductConfigFormat ExtSpeaker 产品信息载荷格式版本（区别于 FWUP v3）。
	ProductConfigFormat          uint8 = 0x83
	ProductConfigFlagProvisioned uint8 = 1 << 0
	ProductConfigFlagUnavailable uint8 = 1 << 1

	SerialMaxLen          = 16
	HardwareVersionMaxLen = 16
	PartNumberMaxLen      = 16
)

// ProductConfig 描述 ExtSpeaker DBG1 0x57/0x58 与遥测 TLV 0x76 的产品信息载荷。
type ProductConfig struct {
	Provisioned     bool
	Unavailable     bool
	DeviceSerial    string
	HardwareVersion string
	PartNumber      string
}

func validField(s string, maxLen int, allowDot, allowDash bool) bool {
	if len(s) == 0 || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlnum := (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !isAlnum && !(allowDot && c == '.') && !(allowDash && c == '-') {
			return false
		}
	}
	return true
}

// ValidSerial 校验 SN（1..16 位 ASCII 字母或数字）。
func ValidSerial(s string) bool { return validField(s, SerialMaxLen, false, false) }

// ValidHardwareVersion 校验硬件版本（1..16 位 ASCII 字母、数字或 '.'）。
func ValidHardwareVersion(s string) bool { return validField(s, HardwareVersionMaxLen, true, false) }

// ValidPartNumber 校验 PN（1..16 位 ASCII 字母、数字、'.' 或 '-'）。
func ValidPartNumber(s string) bool { return validField(s, PartNumberMaxLen, true, true) }

// EncodeProductConfigSetRequest 编码 0x58 SET 请求载荷（flags 置 0）。
func EncodeProductConfigSetRequest(cfg ProductConfig) ([]byte, error) {
	if !ValidSerial(cfg.DeviceSerial) {
		return nil, fmt.Errorf("%w: invalid device serial", dbg1.ErrInvalidPayload)
	}
	if !ValidHardwareVersion(cfg.HardwareVersion) {
		return nil, fmt.Errorf("%w: invalid hardware version", dbg1.ErrInvalidPayload)
	}
	if !ValidPartNumber(cfg.PartNumber) {
		return nil, fmt.Errorf("%w: invalid part number", dbg1.ErrInvalidPayload)
	}
	out := make([]byte, 0, 7+len(cfg.DeviceSerial)+len(cfg.HardwareVersion)+len(cfg.PartNumber))
	out = append(out, ProductConfigFormat, 0, byte(len(cfg.DeviceSerial)), byte(len(cfg.HardwareVersion)), 0, 0)
	out = append(out, cfg.DeviceSerial...)
	out = append(out, cfg.HardwareVersion...)
	out = append(out, byte(len(cfg.PartNumber)))
	out = append(out, cfg.PartNumber...)
	return out, nil
}

// EncodeProductConfigResponse 编码 0x57/0x58 响应体（供测试使用）。
func EncodeProductConfigResponse(cfg ProductConfig) []byte {
	var flags uint8
	sn, hw, pn := cfg.DeviceSerial, cfg.HardwareVersion, cfg.PartNumber
	if cfg.Unavailable {
		flags |= ProductConfigFlagUnavailable
		sn, hw, pn = "", "", ""
	} else if cfg.Provisioned {
		flags |= ProductConfigFlagProvisioned
	} else {
		sn, hw, pn = "", "", ""
	}
	out := make([]byte, 0, 7+len(sn)+len(hw)+len(pn))
	out = append(out, ProductConfigFormat, flags, byte(len(sn)), byte(len(hw)), 0, 0)
	out = append(out, sn...)
	out = append(out, hw...)
	out = append(out, byte(len(pn)))
	out = append(out, pn...)
	return out
}

// DecodeProductConfig 解码格式 0x83 产品信息载荷。
func DecodeProductConfig(body []byte) (ProductConfig, error) {
	if len(body) < 7 {
		return ProductConfig{}, fmt.Errorf("%w: product config body < 7 bytes", dbg1.ErrInvalidPayload)
	}
	if body[0] != ProductConfigFormat || (body[1]&^uint8(ProductConfigFlagProvisioned|ProductConfigFlagUnavailable)) != 0 {
		return ProductConfig{}, fmt.Errorf("%w: unsupported product config format or flags", dbg1.ErrInvalidPayload)
	}
	if binary.LittleEndian.Uint16(body[4:6]) != 0 {
		return ProductConfig{}, fmt.Errorf("%w: nonzero reserved field", dbg1.ErrInvalidPayload)
	}
	snLen := int(body[2])
	hwLen := int(body[3])
	if snLen > SerialMaxLen || hwLen > HardwareVersionMaxLen || 6+snLen+hwLen+1 > len(body) {
		return ProductConfig{}, fmt.Errorf("%w: invalid product config field lengths", dbg1.ErrInvalidPayload)
	}
	pnLenOfs := 6 + snLen + hwLen
	pnLen := int(body[pnLenOfs])
	if pnLen > PartNumberMaxLen || len(body) != pnLenOfs+1+pnLen {
		return ProductConfig{}, fmt.Errorf("%w: product config length mismatch", dbg1.ErrInvalidPayload)
	}
	provisioned := body[1]&ProductConfigFlagProvisioned != 0
	unavailable := body[1]&ProductConfigFlagUnavailable != 0
	sn := string(body[6 : 6+snLen])
	hw := string(body[6+snLen : pnLenOfs])
	pn := string(body[pnLenOfs+1:])
	if unavailable && provisioned {
		return ProductConfig{}, fmt.Errorf("%w: unavailable config cannot be provisioned", dbg1.ErrInvalidPayload)
	}
	if provisioned && (!ValidSerial(sn) || !ValidHardwareVersion(hw) || !ValidPartNumber(pn)) {
		return ProductConfig{}, fmt.Errorf("%w: provisioned product config contains invalid strings", dbg1.ErrInvalidPayload)
	}
	return ProductConfig{
		Provisioned:     provisioned,
		Unavailable:     unavailable,
		DeviceSerial:    sn,
		HardwareVersion: hw,
		PartNumber:      pn,
	}, nil
}

func (profile) IdentityCapability() uint32 { return CapProductConfig }

func (profile) ValidateIdentity(id product.ProductIdentity) error {
	if !ValidSerial(strings.TrimSpace(id.DeviceSerial)) {
		return actionError("backend.provision.speakerSerialFormat", nil)
	}
	if !ValidHardwareVersion(strings.TrimSpace(id.HardwareVersion)) {
		return actionError("backend.provision.hardwareVersionFormat", nil)
	}
	if !ValidPartNumber(strings.TrimSpace(id.PartNumber)) {
		return actionError("backend.provision.partNumberFormat", nil)
	}
	return nil
}

func toIdentity(cfg ProductConfig) product.ProductIdentity {
	return product.ProductIdentity{
		Provisioned:     cfg.Provisioned,
		Unavailable:     cfg.Unavailable,
		DeviceSerial:    cfg.DeviceSerial,
		HardwareVersion: cfg.HardwareVersion,
		PartNumber:      cfg.PartNumber,
	}
}

func (profile) GetIdentity(ctx context.Context, call product.DebugRequester) (product.ProductIdentity, error) {
	body, err := call(ctx, CmdProductConfigGet, nil)
	if err != nil {
		return product.ProductIdentity{}, err
	}
	cfg, err := DecodeProductConfig(body)
	if err != nil {
		return product.ProductIdentity{}, err
	}
	return toIdentity(cfg), nil
}

func (profile) SetIdentity(ctx context.Context, id product.ProductIdentity, call product.DebugRequester) (product.ProductIdentity, error) {
	payload, err := EncodeProductConfigSetRequest(ProductConfig{
		DeviceSerial:    id.DeviceSerial,
		HardwareVersion: id.HardwareVersion,
		PartNumber:      id.PartNumber,
	})
	if err != nil {
		return product.ProductIdentity{}, err
	}
	body, err := call(ctx, CmdProductConfigSet, payload)
	if err != nil {
		return product.ProductIdentity{}, err
	}
	cfg, err := DecodeProductConfig(body)
	if err != nil {
		return product.ProductIdentity{}, err
	}
	return toIdentity(cfg), nil
}
