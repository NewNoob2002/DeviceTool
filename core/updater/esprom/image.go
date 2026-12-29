package esprom

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"devicetool/core/updater"
)

const (
	bootloaderAddress     = 0x1000
	partitionTableAddress = 0x8000
	partitionTableSize    = 0xc00
	appAddress            = 0x10000

	imageMagic       = 0xe9
	imageHeaderSize  = 24
	maxImageSegments = 16
	appDescMagic     = 0xabcd5432
	appDescStart     = 0x20

	partitionTypeApp  = 0x00
	partitionTypeData = 0x01
	partitionDataOTA  = 0x00
	partitionDataPHY  = 0x01

	FormatApp    = "esp32-app"
	FormatMerged = "esp32-merged"
)

type partition struct {
	kind, subtype byte
	offset, size  uint32
	name          string
}

// ParseImage 识别纯应用镜像或合并镜像，并在擦除前校验内容，避免把残缺文件写入设备。
func ParseImage(data []byte) (updater.ImageInfo, error) {
	info := updater.ImageInfo{Size: len(data)}
	switch {
	case isMerged(data, 0):
		info.Format = FormatMerged
	case isMerged(data, bootloaderAddress):
		info.Format, info.FlashOffset = FormatMerged, bootloaderAddress
	case len(data) >= 0x120 && isESP32(data) && readAppDesc(data, &info):
		info.Format, info.FlashOffset = FormatApp, appAddress
		if _, err := imageLength(data); err != nil {
			return updater.ImageInfo{}, fmt.Errorf("esprom: app image: %w", err)
		}
		return info, nil
	default:
		return updater.ImageInfo{}, errors.New("esprom: unsupported or truncated ESP32 firmware image")
	}
	if err := checkMerged(data, &info); err != nil {
		return updater.ImageInfo{}, err
	}
	return info, nil
}

// ExtractApp 返回镜像中的应用部分，不含尾部填充。
func ExtractApp(data []byte) ([]byte, error) {
	info, err := ParseImage(data)
	if err != nil {
		return nil, err
	}
	if info.Format == FormatMerged {
		data = data[appAddress-info.FlashOffset:]
	}
	size, err := imageLength(data)
	if err != nil {
		return nil, err
	}
	return data[:size], nil
}

func isMerged(data []byte, offset int) bool {
	return len(data) >= 0x10100-offset &&
		isESP32(data[bootloaderAddress-offset:]) && isESP32(data[appAddress-offset:]) &&
		bytes.Equal(data[partitionTableAddress-offset:partitionTableAddress+2-offset], []byte{0xaa, 0x50})
}

func isESP32(data []byte) bool {
	return len(data) >= imageHeaderSize && data[0] == imageMagic && binary.LittleEndian.Uint16(data[12:14]) == 0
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

// imageLength 按 ESP-IDF 镜像格式核对各段、校验和及附带的 SHA-256，返回镜像的实际长度。
// 镜像之后允许有填充数据。
func imageLength(data []byte) (int, error) {
	if !isESP32(data) {
		return 0, errors.New("invalid image header")
	}
	segments := int(data[1])
	if segments == 0 || segments > maxImageSegments {
		return 0, fmt.Errorf("invalid segment count %d", segments)
	}
	truncated := errors.New("image is truncated")
	pos, checksum := imageHeaderSize, byte(0xef)
	for range segments {
		if len(data)-pos < 8 {
			return 0, truncated
		}
		size := uint64(binary.LittleEndian.Uint32(data[pos+4:]))
		pos += 8
		if size > uint64(len(data)-pos) {
			return 0, truncated
		}
		for _, b := range data[pos : pos+int(size)] {
			checksum ^= b
		}
		pos += int(size)
	}
	// 校验和位于 16 字节对齐块的最后一个字节。
	pos = pos/16*16 + 16
	if pos > len(data) {
		return 0, truncated
	}
	if data[pos-1] != checksum {
		return 0, errors.New("image checksum mismatch")
	}
	if data[23] == 1 {
		if len(data)-pos < sha256.Size {
			return 0, truncated
		}
		if sum := sha256.Sum256(data[:pos]); !bytes.Equal(sum[:], data[pos:pos+sha256.Size]) {
			return 0, errors.New("image SHA-256 mismatch")
		}
		pos += sha256.Size
	}
	return pos, nil
}

func parsePartitions(table []byte) ([]partition, error) {
	var partitions []partition
	for pos := 0; pos+32 <= len(table); pos += 32 {
		entry := table[pos : pos+32]
		switch {
		case entry[0] == 0xaa && entry[1] == 0x50:
			name, _, _ := bytes.Cut(entry[12:28], []byte{0})
			partitions = append(partitions, partition{
				kind: entry[2], subtype: entry[3], name: string(name),
				offset: binary.LittleEndian.Uint32(entry[4:]), size: binary.LittleEndian.Uint32(entry[8:]),
			})
		case entry[0] == 0xeb && entry[1] == 0xeb:
			if sum := md5.Sum(table[:pos]); !bytes.Equal(sum[:], entry[16:]) {
				return nil, errors.New("partition table MD5 mismatch")
			}
		case bytes.Count(entry, []byte{0xff}) == len(entry):
			return partitions, nil
		default:
			return nil, errors.New("invalid partition table entry")
		}
	}
	return partitions, nil
}

// checkMerged 核对引导程序、分区表和应用彼此一致。任何一项不符，空片烧录后都无法启动。
func checkMerged(data []byte, info *updater.ImageInfo) error {
	at := func(address uint32) []byte { return data[address-info.FlashOffset:] }
	bootloader := at(bootloaderAddress)[:partitionTableAddress-bootloaderAddress]
	if _, err := imageLength(bootloader); err != nil {
		return fmt.Errorf("esprom: bootloader: %w", err)
	}
	// 镜像可能在分区表区之后立即结束，但 isMerged 已保证数据覆盖到应用头。
	partitions, err := parsePartitions(at(partitionTableAddress)[:partitionTableSize])
	if err != nil {
		return fmt.Errorf("esprom: %w", err)
	}
	app := at(appAddress)
	appSize, err := imageLength(app)
	if err != nil {
		return fmt.Errorf("esprom: app image: %w", err)
	}
	readAppDesc(app, info)

	// 引导程序以自身镜像头中的容量为准，分区超出时拒绝整张分区表并反复重启。
	declared := uint64(1<<20) << (bootloader[3] >> 4)
	imageEnd := uint64(info.FlashOffset) + uint64(len(TrimErased(data)))
	appFits := false
	for _, p := range partitions {
		end := uint64(p.offset) + uint64(p.size)
		if end > declared {
			return fmt.Errorf("esprom: partition %q ends at 0x%x but the bootloader is built for %d MB flash; rebuild with the matching flash size",
				p.name, end, declared>>20)
		}
		if p.kind == partitionTypeApp && p.offset == appAddress {
			if uint64(appSize) > uint64(p.size) {
				return fmt.Errorf("esprom: app image is larger than partition %q", p.name)
			}
			appFits = true
		}
		covered := uint64(p.offset) < imageEnd && end > uint64(info.FlashOffset)
		// otadata 与 phy_init 由固件生成，重写不丢失用户数据。
		generated := p.subtype == partitionDataOTA || p.subtype == partitionDataPHY
		if p.kind == partitionTypeData && covered && !generated {
			info.ErasedData = append(info.ErasedData, p.name)
		}
	}
	if !appFits {
		return errors.New("esprom: partition table has no app partition at 0x10000")
	}
	return nil
}

// TrimErased 去掉末尾的 0xFF 填充并按扇区对齐。整片填充的合并镜像因此不会擦除
// 应用之后的分区，也不必传输空白区域。
func TrimErased(data []byte) []byte {
	used := len(bytes.TrimRight(data, "\xff"))
	return data[:min((used+4095)/4096*4096, len(data))]
}
