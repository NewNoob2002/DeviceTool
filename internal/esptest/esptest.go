// Package esptest 为测试生成结构有效的 ESP32 镜像，并模拟 ROM 下载模式的寄存器读写。
package esptest

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/binary"
)

// App 返回带应用描述、校验和与 SHA-256 的单段镜像。payload 附加在应用描述之后。
func App(version, project string, payload []byte) []byte {
	desc := make([]byte, 256)
	binary.LittleEndian.PutUint32(desc, 0xabcd5432)
	copy(desc[16:48], version)
	copy(desc[48:80], project)
	return Image(append(desc, payload...))
}

// Image 返回声明 8 MB Flash 的单段镜像。
func Image(segment []byte) []byte {
	segment = append(segment, make([]byte, (4-len(segment)%4)%4)...)
	img := make([]byte, 24, 24+8+len(segment)+48)
	img[0], img[1], img[2], img[3], img[23] = 0xe9, 1, 2, 0x30, 1
	img = binary.LittleEndian.AppendUint32(img, 0x3f400020)
	img = binary.LittleEndian.AppendUint32(img, uint32(len(segment)))
	img = append(img, segment...)
	return Seal(img)
}

// Seal 为头部与各段补上校验和与 SHA-256。
func Seal(img []byte) []byte {
	checksum := byte(0xef)
	for _, b := range img[32:] {
		checksum ^= b
	}
	img = append(img, make([]byte, 15-len(img)%16)...)
	img = append(img, checksum)
	sum := sha256.Sum256(img)
	return append(img, sum[:]...)
}

// Partition 对应分区表中的一项。
type Partition struct {
	Name          string
	Kind, Subtype byte
	Offset, Size  uint32
}

// SpeakerPartitions 是外置喇叭的 8 MB 双槽布局。
func SpeakerPartitions() []Partition {
	return []Partition{
		{"nvs", 1, 2, 0x9000, 0x4000},
		{"otadata", 1, 0, 0xd000, 0x2000},
		{"phy_init", 1, 1, 0xf000, 0x1000},
		{"ota_0", 0, 0x10, 0x10000, 0x300000},
		{"ota_1", 0, 0x11, 0x310000, 0x300000},
		{"fctry", 1, 2, 0x610000, 0x6000},
		{"coredump", 1, 3, 0x616000, 0x10000},
	}
}

// Merged 返回从 0x0 开始的合并镜像，空隙以 0xFF 填充。
func Merged(app []byte, partitions []Partition) []byte {
	img := bytes.Repeat([]byte{0xff}, 0x10000+len(app))
	copy(img[0x1000:], Image([]byte("bootloader")))
	var table []byte
	for _, p := range partitions {
		entry := binary.LittleEndian.AppendUint32([]byte{0xaa, 0x50, p.Kind, p.Subtype}, p.Offset)
		entry = binary.LittleEndian.AppendUint32(entry, p.Size)
		entry = append(entry, make([]byte, 20)...)
		copy(entry[12:28], p.Name)
		table = append(table, entry...)
	}
	sum := md5.Sum(table)
	table = append(append(append(table, 0xeb, 0xeb), bytes.Repeat([]byte{0xff}, 14)...), sum[:]...)
	copy(img[0x8000:], table)
	copy(img[0x10000:], app)
	return img
}

// Register 返回正常的 ESP32（8 MB Flash，未启用安全功能）在 READ_REG 时的读数。
func Register(address uint32) uint32 {
	switch address {
	case 0x40001000: // 芯片型号标识
		return 0x00f01d83
	case 0x3ff42080: // SPI_W0，此处为 Flash 的 JEDEC ID
		return 0x1740c8
	}
	return 0
}
