package esprom

import (
	"bytes"
	"encoding/binary"
	"errors"

	"devicetool/core/updater"
)

const (
	appAddress   = 0x10000
	imageMagic   = 0xe9
	appDescMagic = 0xabcd5432
	appDescStart = 0x20
)

func ParseImage(data []byte) (updater.ImageInfo, error) {
	info := updater.ImageInfo{Size: len(data)}
	switch {
	case isMerged(data, 0):
		info.Format = "esp32-merged"
		readAppDesc(data[appAddress:], &info)
	case isMerged(data, 0x1000):
		info.Format, info.FlashOffset = "esp32-merged", 0x1000
		readAppDesc(data[0xf000:], &info)
	case len(data) >= 0x120 && isESP32(data) && readAppDesc(data, &info):
		info.Format, info.FlashOffset = "esp32-app", appAddress
	default:
		return updater.ImageInfo{}, errors.New("esprom: unsupported or truncated ESP32 firmware image")
	}
	return info, nil
}

func isMerged(data []byte, offset int) bool {
	return len(data) >= 0x10100-offset &&
		isESP32(data[0x1000-offset:]) && isESP32(data[appAddress-offset:]) &&
		bytes.Equal(data[0x8000-offset:0x8002-offset], []byte{0xaa, 0x50})
}

func isESP32(data []byte) bool {
	return len(data) >= 24 && data[0] == imageMagic && binary.LittleEndian.Uint16(data[12:14]) == 0
}

func readAppDesc(data []byte, info *updater.ImageInfo) bool {
	if len(data) < appDescStart+144 {
		return false
	}
	desc := data[appDescStart:]
	if binary.LittleEndian.Uint32(desc) != appDescMagic {
		return false
	}
	version, _, _ := bytes.Cut(desc[16:48], []byte{0})
	project, _, _ := bytes.Cut(desc[48:80], []byte{0})
	info.Version, info.ProjectName = string(version), string(project)
	return true
}
