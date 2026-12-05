// Package image 读取 MCUboot 镜像的版本和保护兼容性元数据。
package image

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/hc32-proj/devicetool/core/protocol/fwup"
)

const (
	mcubootMagic      uint32 = 0x96f3b83d
	mcubootHeaderSize        = 32
	tlvProtInfoMagic  uint16 = 0x6908
	compatTLVType     uint16 = 0x00a0
	compatPayloadSize        = 12
)

// Image 引用传给 Parse 的原始字节，并提供 FWUP BEGIN 所需的兼容元数据。
type Image struct {
	Bytes []byte
	Meta  fwup.BeginRequest
}

// Parse 解析 MCUboot 镜像中的保护兼容性 TLV (0x00A0) 和版本。
// 镜像签名由 Bootloader 校验。调用方须保持原始字节在使用期间不变。
func Parse(data []byte) (Image, error) {
	if len(data) < mcubootHeaderSize {
		return Image{}, errors.New("image smaller than MCUboot header")
	}
	if binary.LittleEndian.Uint32(data[0:4]) != mcubootMagic {
		return Image{}, errors.New("invalid MCUboot image magic")
	}
	hdrSize := int(binary.LittleEndian.Uint16(data[8:10]))
	protTLVSize := int(binary.LittleEndian.Uint16(data[10:12]))
	bodySize := binary.LittleEndian.Uint32(data[12:16])
	if hdrSize < mcubootHeaderSize || hdrSize > len(data) || uint64(bodySize) > uint64(len(data)-hdrSize) {
		return Image{}, errors.New("invalid MCUboot header/body size")
	}
	ver, err := fwup.DecodeVersion(data[20:28])
	if err != nil {
		return Image{}, err
	}

	protOff := hdrSize + int(bodySize)
	if protTLVSize < 4 || protTLVSize > len(data)-protOff {
		return Image{}, errors.New("missing or invalid protected TLV area")
	}
	if binary.LittleEndian.Uint16(data[protOff:protOff+2]) != tlvProtInfoMagic ||
		int(binary.LittleEndian.Uint16(data[protOff+2:protOff+4])) != protTLVSize {
		return Image{}, errors.New("invalid protected TLV header")
	}

	protEnd := protOff + protTLVSize
	var meta *fwup.BeginRequest
	for off := protOff + 4; off < protEnd; {
		if protEnd-off < 4 {
			return Image{}, errors.New("malformed protected TLV entry")
		}
		tlvType := binary.LittleEndian.Uint16(data[off : off+2])
		tlvLen := int(binary.LittleEndian.Uint16(data[off+2 : off+4]))
		valOff := off + 4
		if valOff+tlvLen > protEnd {
			return Image{}, errors.New("truncated protected TLV value")
		}
		if tlvType == compatTLVType {
			if meta != nil {
				return Image{}, errors.New("duplicate compatibility TLV")
			}
			if tlvLen != compatPayloadSize {
				return Image{}, fmt.Errorf("invalid compatibility TLV length %d", tlvLen)
			}
			val := data[valOff : valOff+tlvLen]
			if val[0] != 1 || val[1] != 0 {
				return Image{}, errors.New("unsupported compatibility TLV format")
			}
			meta = &fwup.BeginRequest{
				BoardRevision: binary.LittleEndian.Uint16(val[2:4]),
				HardwareID:    binary.LittleEndian.Uint32(val[4:8]),
				BoardID:       binary.LittleEndian.Uint32(val[8:12]),
				Version:       ver,
			}
		}
		off = valOff + tlvLen
	}
	if meta == nil {
		return Image{}, errors.New("missing protected compatibility TLV (0x00A0)")
	}
	return Image{Bytes: data, Meta: *meta}, nil
}
