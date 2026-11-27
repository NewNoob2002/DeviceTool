package main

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

type parsedImage struct {
	Bytes []byte
	Meta  fwup.BeginRequest
}

// parseMCUbootImage 解析带保护兼容性 TLV (0x00A0) 的已签名 MCUboot 镜像。
func parseMCUbootImage(data []byte) (parsedImage, error) {
	if len(data) < mcubootHeaderSize {
		return parsedImage{}, errors.New("image smaller than MCUboot header")
	}
	if binary.LittleEndian.Uint32(data[0:4]) != mcubootMagic {
		return parsedImage{}, errors.New("invalid MCUboot image magic")
	}
	hdrSize := int(binary.LittleEndian.Uint16(data[8:10]))
	protTLVSize := int(binary.LittleEndian.Uint16(data[10:12]))
	bodySize := int(binary.LittleEndian.Uint32(data[12:16]))
	if hdrSize < mcubootHeaderSize || hdrSize > len(data) || bodySize > len(data)-hdrSize {
		return parsedImage{}, errors.New("invalid MCUboot header/body size")
	}
	ver, err := fwup.DecodeVersion(data[20:28])
	if err != nil {
		return parsedImage{}, err
	}

	protOff := hdrSize + bodySize
	if protTLVSize < 4 || protOff+protTLVSize > len(data) {
		return parsedImage{}, errors.New("missing or invalid protected TLV area")
	}
	if binary.LittleEndian.Uint16(data[protOff:protOff+2]) != tlvProtInfoMagic ||
		int(binary.LittleEndian.Uint16(data[protOff+2:protOff+4])) != protTLVSize {
		return parsedImage{}, errors.New("invalid protected TLV header")
	}

	protEnd := protOff + protTLVSize
	var meta *fwup.BeginRequest
	for off := protOff + 4; off < protEnd; {
		if protEnd-off < 4 {
			return parsedImage{}, errors.New("malformed protected TLV entry")
		}
		tlvType := binary.LittleEndian.Uint16(data[off : off+2])
		tlvLen := int(binary.LittleEndian.Uint16(data[off+2 : off+4]))
		valOff := off + 4
		if valOff+tlvLen > protEnd {
			return parsedImage{}, errors.New("truncated protected TLV value")
		}
		if tlvType == compatTLVType {
			if meta != nil {
				return parsedImage{}, errors.New("duplicate compatibility TLV")
			}
			if tlvLen != compatPayloadSize {
				return parsedImage{}, fmt.Errorf("invalid compatibility TLV length %d", tlvLen)
			}
			val := data[valOff : valOff+tlvLen]
			if val[0] != 1 || val[1] != 0 {
				return parsedImage{}, errors.New("unsupported compatibility TLV format")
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
		return parsedImage{}, errors.New("missing protected compatibility TLV (0x00A0)")
	}
	return parsedImage{Bytes: data, Meta: *meta}, nil
}

// buildSyntheticTestImage 生成一个带有效 MCUboot 头与 0x00A0 兼容性 TLV 的测试镜像（仅用于 fake 演示/测试）。
func buildSyntheticTestImage(hwID, boardID uint32, boardRev uint16, ver fwup.Version) []byte {
	const bodySize = 1024
	const protTLVSize = 4 + 4 + compatPayloadSize
	total := mcubootHeaderSize + bodySize + protTLVSize
	img := make([]byte, total)

	binary.LittleEndian.PutUint32(img[0:4], mcubootMagic)
	binary.LittleEndian.PutUint16(img[8:10], mcubootHeaderSize)
	binary.LittleEndian.PutUint16(img[10:12], protTLVSize)
	binary.LittleEndian.PutUint32(img[12:16], bodySize)
	v := fwup.EncodeVersion(ver)
	copy(img[20:28], v[:])

	for i := 0; i < bodySize; i++ {
		img[mcubootHeaderSize+i] = byte(i ^ 0xA5)
	}

	protOff := mcubootHeaderSize + bodySize
	binary.LittleEndian.PutUint16(img[protOff:protOff+2], tlvProtInfoMagic)
	binary.LittleEndian.PutUint16(img[protOff+2:protOff+4], protTLVSize)
	binary.LittleEndian.PutUint16(img[protOff+4:protOff+6], compatTLVType)
	binary.LittleEndian.PutUint16(img[protOff+6:protOff+8], compatPayloadSize)
	val := img[protOff+8:]
	val[0] = 1
	val[1] = 0
	binary.LittleEndian.PutUint16(val[2:4], boardRev)
	binary.LittleEndian.PutUint32(val[4:8], hwID)
	binary.LittleEndian.PutUint32(val[8:12], boardID)
	return img
}
