// Package framing 实现 FWUP 与 DBG1 协议的流式分帧与旁路分流。
//
// 当串口或 USB 字节流中混杂噪声字节、RTCM3/NMEA 数据、截断帧或 CRC 错误帧时，
// Parser 会基于魔数（FWUP/DBG1）、包头结构合法性及 CRC-32/ISO-HDLC 校验自动重新对齐，
// 并将帧外字节交给旁路回调处理。
package framing

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	// HeaderSize 为 FWUP 与 DBG1 共用的固定帧头长度（字节）。
	HeaderSize = 16
	// CRCSize 为帧尾 CRC-32 校验字段长度（字节）。
	CRCSize = 4

	// MaxPayloadFWUP 为 Protocol V1 最大载荷长度。
	MaxPayloadFWUP = 512
	// MaxPayloadDBG1 为 Debug Link V1 最大载荷长度。
	MaxPayloadDBG1 = 256
)

// Kind 标识帧所属的协议类型。
type Kind uint8

const (
	// KindFWUP 表示固件更新协议（魔数 "FWUP"）。
	KindFWUP Kind = iota + 1
	// KindDBG1 表示调试链路协议（魔数 "DBG1"）。
	KindDBG1
)

// String 返回协议名称。
func (k Kind) String() string {
	switch k {
	case KindFWUP:
		return "FWUP"
	case KindDBG1:
		return "DBG1"
	default:
		return "UNKNOWN"
	}
}

var (
	magicFWUP = [4]byte{'F', 'W', 'U', 'P'}
	magicDBG1 = [4]byte{'D', 'B', 'G', '1'}

	// ErrBadHeader 表示帧头字段（长度、保留位或标志位）不合法，Parser 将触发重新对齐。
	ErrBadHeader = errors.New("framing: invalid frame header")
	// ErrBadCRC 表示帧尾 CRC-32 校验失败，Parser 将丢弃候选帧头并重新对齐。
	ErrBadCRC = errors.New("framing: crc32 mismatch")
)

// Frame 表示一个已通过包头与 CRC-32 校验的原始协议帧。
type Frame struct {
	Kind     Kind
	Major    uint8
	Minor    uint8
	Command  uint8
	Flags    uint8
	Sequence uint32
	Payload  []byte
}

// Options 配置流式分帧器的协议过滤与事件回调。
type Options struct {
	// EnableFWUP 允许识别 FWUP 帧；当 EnableFWUP 与 EnableDBG1 均为 false 时默认同时启用。
	EnableFWUP bool
	// EnableDBG1 允许识别 DBG1 帧。
	EnableDBG1 bool
	// OnBypass 接收所有帧外字节（噪声、RTCM/NMEA、或校验失败被跳过的残余字节）。
	// 回调内不可长期持有切片引用，如需保留请自行拷贝。
	OnBypass func([]byte)
	// OnError 在检测到非法包头或 CRC 错误并重新对齐时触发，可用于统计与诊断。
	OnError func(error)
}

// Parser 为单协程/串行使用的有状态流式分帧器。
type Parser struct {
	enableFWUP bool
	enableDBG1 bool
	onBypass   func([]byte)
	onError    func(error)
	buf        []byte
}

// NewParser 创建流式分帧器实例。
func NewParser(opts Options) *Parser {
	enableFWUP := opts.EnableFWUP
	enableDBG1 := opts.EnableDBG1
	if !enableFWUP && !enableDBG1 {
		enableFWUP = true
		enableDBG1 = true
	}
	return &Parser{
		enableFWUP: enableFWUP,
		enableDBG1: enableDBG1,
		onBypass:   opts.OnBypass,
		onError:    opts.OnError,
		buf:        make([]byte, 0, HeaderSize+MaxPayloadFWUP+CRCSize),
	}
}

// CRC32 计算协议规定的 CRC-32/ISO-HDLC（多项式 0xEDB88320，初值与异或终值均为 0xFFFFFFFF）。
func CRC32(data []byte) uint32 {
	return crc32.ChecksumIEEE(data)
}

// Reset 清空内部缓冲，丢弃尚未完成的残留字节。
func (p *Parser) Reset() {
	p.buf = p.buf[:0]
}

// BufferedLen 返回当前尚未消费的内部缓冲字节数。
func (p *Parser) BufferedLen() int {
	return len(p.buf)
}

// Feed 输入任意长度的字节切片，返回本次解析出的所有完整合法帧。
// 帧外字节会按出现顺序通过 OnBypass 回调输出。
func (p *Parser) Feed(data []byte) []Frame {
	if len(data) == 0 {
		return nil
	}
	p.buf = append(p.buf, data...)
	return p.process()
}

// Flush 在流结束或超时后调用，用于处理缓冲中未成帧的残留数据：
// 若残留数据起始为一个尚未收全的候选帧头，会尝试从后续偏移重新对齐以挽救隐藏在后面的完整帧；
// 其余无法成帧的字节将全部交给 OnBypass 回调并清空缓冲。
func (p *Parser) Flush() []Frame {
	var recovered []Frame
	for len(p.buf) > 0 {
		// 先排出前缀非魔数字节，并尝试解析当前缓冲里的完整帧。
		frames := p.process()
		if len(frames) > 0 {
			recovered = append(recovered, frames...)
			continue
		}
		if len(p.buf) == 0 {
			break
		}
		// 走到这里说明 p.buf[0:] 以完整魔数或部分魔数前缀开头，但当前字节不足以组成完整帧。
		// 跳过第 0 个字节并输出到旁路，然后继续尝试后续重新对齐。
		p.skipAndBypass(1)
	}
	return recovered
}

func (p *Parser) process() []Frame {
	var frames []Frame
	for len(p.buf) > 0 {
		kind, maxPayload, validFlags, matched := p.alignToMagic()
		if !matched {
			break
		}
		if len(p.buf) < HeaderSize {
			break
		}

		flags := p.buf[7]
		payloadLen := binary.LittleEndian.Uint16(p.buf[12:14])
		reserved := binary.LittleEndian.Uint16(p.buf[14:16])

		if int(payloadLen) > maxPayload || reserved != 0 || !validFlags(flags) {
			if p.onError != nil {
				p.onError(ErrBadHeader)
			}
			// 候选帧头非法：丢弃当前魔数首字节并向后寻找下一个魔数。
			p.skipAndBypass(1)
			continue
		}

		totalLen := HeaderSize + int(payloadLen) + CRCSize
		if len(p.buf) < totalLen {
			break
		}

		expectedCRC := binary.LittleEndian.Uint32(p.buf[totalLen-CRCSize : totalLen])
		actualCRC := CRC32(p.buf[:totalLen-CRCSize])
		if actualCRC != expectedCRC {
			if p.onError != nil {
				p.onError(ErrBadCRC)
			}
			// CRC 校验失败：可能为传输损坏或旁路噪声中偶发魔数，跳过首字节重新对齐。
			p.skipAndBypass(1)
			continue
		}

		payload := make([]byte, int(payloadLen))
		copy(payload, p.buf[HeaderSize:HeaderSize+int(payloadLen)])
		frames = append(frames, Frame{
			Kind:     kind,
			Major:    p.buf[4],
			Minor:    p.buf[5],
			Command:  p.buf[6],
			Flags:    flags,
			Sequence: binary.LittleEndian.Uint32(p.buf[8:12]),
			Payload:  payload,
		})
		p.consume(totalLen)
	}
	return frames
}

// alignToMagic 将缓冲对齐到首个可能有效的魔数位置，并将之前的帧外字节交给旁路回调。
func (p *Parser) alignToMagic() (kind Kind, maxPayload int, validFlags func(uint8) bool, matched bool) {
	for i := 0; i < len(p.buf); i++ {
		rem := len(p.buf) - i
		if rem >= 4 {
			if k, maxP, vf, ok := p.matchFullMagic(p.buf[i : i+4]); ok {
				if i > 0 {
					p.emitBypass(p.buf[:i])
					p.consume(i)
				}
				return k, maxP, vf, true
			}
		} else if p.hasMagicPrefix(p.buf[i:]) {
			// 保留末尾可能构成魔数前缀的 1..3 个字节等待后续输入。
			if i > 0 {
				p.emitBypass(p.buf[:i])
				p.consume(i)
			}
			return 0, 0, nil, false
		}
	}
	// 整个缓冲都不含魔数或魔数前缀，全部交由旁路处理。
	p.emitBypass(p.buf)
	p.buf = p.buf[:0]
	return 0, 0, nil, false
}

// skipAndBypass 跳过前 n 个字节并合并跳过到下一个潜在魔数之间的所有帧外字节，减少回调碎片。
func (p *Parser) skipAndBypass(n int) {
	if n <= 0 || n > len(p.buf) {
		return
	}
	cut := len(p.buf)
	for i := n; i < len(p.buf); i++ {
		rem := len(p.buf) - i
		if rem >= 4 {
			if _, _, _, ok := p.matchFullMagic(p.buf[i : i+4]); ok {
				cut = i
				break
			}
		} else if p.hasMagicPrefix(p.buf[i:]) {
			cut = i
			break
		}
	}
	p.emitBypass(p.buf[:cut])
	p.consume(cut)
}

func (p *Parser) matchFullMagic(b []byte) (Kind, int, func(uint8) bool, bool) {
	if p.enableFWUP && b[0] == magicFWUP[0] && b[1] == magicFWUP[1] && b[2] == magicFWUP[2] && b[3] == magicFWUP[3] {
		return KindFWUP, MaxPayloadFWUP, isValidFWUPFlags, true
	}
	if p.enableDBG1 && b[0] == magicDBG1[0] && b[1] == magicDBG1[1] && b[2] == magicDBG1[2] && b[3] == magicDBG1[3] {
		return KindDBG1, MaxPayloadDBG1, isValidDBG1Flags, true
	}
	return 0, 0, nil, false
}

func (p *Parser) hasMagicPrefix(tail []byte) bool {
	if p.enableFWUP && bytesEqual(tail, magicFWUP[:len(tail)]) {
		return true
	}
	if p.enableDBG1 && bytesEqual(tail, magicDBG1[:len(tail)]) {
		return true
	}
	return false
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isValidFWUPFlags(flags uint8) bool {
	return flags == 0x00 || flags == 0x01 || flags == 0x03
}

func isValidDBG1Flags(flags uint8) bool {
	return flags == 0x00 || flags == 0x01 || flags == 0x03 || flags == 0x04
}

func (p *Parser) emitBypass(b []byte) {
	if p.onBypass != nil && len(b) > 0 {
		p.onBypass(b)
	}
}

func (p *Parser) consume(n int) {
	if n >= len(p.buf) {
		p.buf = p.buf[:0]
		return
	}
	copy(p.buf, p.buf[n:])
	p.buf = p.buf[:len(p.buf)-n]
}
