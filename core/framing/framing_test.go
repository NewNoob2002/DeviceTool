package framing

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// buildTestFrame 构造带合法 CRC 的测试帧。
func buildTestFrame(magic string, major, minor, cmd, flags uint8, seq uint32, payload []byte) []byte {
	out := make([]byte, HeaderSize+len(payload)+CRCSize)
	copy(out[0:4], magic)
	out[4] = major
	out[5] = minor
	out[6] = cmd
	out[7] = flags
	binary.LittleEndian.PutUint32(out[8:12], seq)
	binary.LittleEndian.PutUint16(out[12:14], uint16(len(payload)))
	binary.LittleEndian.PutUint16(out[14:16], 0)
	copy(out[16:], payload)
	crc := CRC32(out[:len(out)-CRCSize])
	binary.LittleEndian.PutUint32(out[len(out)-CRCSize:], crc)
	return out
}

func TestCRC32CheckValue(t *testing.T) {
	got := CRC32([]byte("123456789"))
	const want = uint32(0xCBF43926)
	if got != want {
		t.Fatalf("CRC32(123456789) = 0x%08x, want 0x%08x", got, want)
	}
}

func TestParserSplitsCoalescedAndBypassBytes(t *testing.T) {
	var bypass []byte
	p := NewParser(Options{
		EnableFWUP: true,
		EnableDBG1: true,
		OnBypass: func(b []byte) {
			bypass = append(bypass, b...)
		},
	})

	f1 := buildTestFrame("FWUP", 1, 0, 0x01, 0x01, 0, []byte{0, 0, 0, 2, 7, 0, 0, 0, 0x88, 0x13, 0, 0})
	f2 := buildTestFrame("DBG1", 1, 0, 0x81, 0x04, 7, []byte{3, 1, 0, 0, 0, 2, 'h', 'i'})

	// 混合前导 RTCM/噪声、帧间噪声和尾部前缀。
	noise1 := []byte{0xD3, 0x00, 0x03, 'F', 'W', 0x99}
	noise2 := []byte("$GPGGA,1234*00\r\n")
	var stream []byte
	stream = append(stream, noise1...)
	stream = append(stream, f1...)
	stream = append(stream, noise2...)
	stream = append(stream, f2...)

	// 逐字节喂入，验证任意边界拆分都能正确解析。
	var got []Frame
	for i := range stream {
		got = append(got, p.Feed(stream[i:i+1])...)
	}
	if tail := p.Flush(); len(tail) != 0 {
		t.Fatalf("unexpected flushed frames: %v", tail)
	}

	if len(got) != 2 {
		t.Fatalf("got %d frames, want 2", len(got))
	}
	if got[0].Kind != KindFWUP || got[0].Command != 0x01 || got[0].Sequence != 0 {
		t.Fatalf("unexpected frame 0: %+v", got[0])
	}
	if got[1].Kind != KindDBG1 || got[1].Command != 0x81 || got[1].Flags != 0x04 || got[1].Sequence != 7 {
		t.Fatalf("unexpected frame 1: %+v", got[1])
	}
	wantBypass := append(append([]byte{}, noise1...), noise2...)
	if !bytes.Equal(bypass, wantBypass) {
		t.Fatalf("bypass = %x, want %x", bypass, wantBypass)
	}
}

func TestParserRealignsAfterTruncatedAndBadCRCFrames(t *testing.T) {
	var bypass []byte
	var errs []error
	p := NewParser(Options{
		EnableFWUP: true,
		EnableDBG1: true,
		OnBypass: func(b []byte) {
			bypass = append(bypass, b...)
		},
		OnError: func(err error) {
			errs = append(errs, err)
		},
	})

	// 1. 截断帧（只发了 10 字节），紧跟合法 FWUP 帧。
	truncated := buildTestFrame("FWUP", 1, 0, 0x02, 0x00, 1, nil)[:10]
	valid1 := buildTestFrame("FWUP", 1, 0, 0x01, 0x00, 0, nil)

	// 2. CRC 损坏帧，紧跟合法 DBG1 帧。
	badCRC := buildTestFrame("DBG1", 1, 0, 0x01, 0x00, 1, nil)
	badCRC[8] ^= 0xff
	valid2 := buildTestFrame("DBG1", 1, 0, 0x41, 0x01, 2, []byte{0, 0})

	// 3. 非法载荷长度的伪造帧头，紧跟合法 FWUP 帧。
	badHdr := make([]byte, 16)
	copy(badHdr[0:4], "FWUP")
	badHdr[4] = 1
	binary.LittleEndian.PutUint16(badHdr[12:14], 600) // > 512
	valid3 := buildTestFrame("FWUP", 1, 0, 0x02, 0x00, 1, nil)

	var stream []byte
	stream = append(stream, truncated...)
	stream = append(stream, valid1...)
	stream = append(stream, badCRC...)
	stream = append(stream, valid2...)
	stream = append(stream, badHdr...)
	stream = append(stream, valid3...)

	got := p.Feed(stream)
	got = append(got, p.Flush()...)

	if len(got) != 3 {
		t.Fatalf("got %d frames, want 3 (errs=%v)", len(got), errs)
	}
	if got[0].Kind != KindFWUP || got[0].Command != 0x01 {
		t.Fatalf("got[0] = %+v, want FWUP HELLO", got[0])
	}
	if got[1].Kind != KindDBG1 || got[1].Command != 0x41 || got[1].Sequence != 2 {
		t.Fatalf("got[1] = %+v, want DBG1 STATS", got[1])
	}
	if got[2].Kind != KindFWUP || got[2].Command != 0x02 || got[2].Sequence != 1 {
		t.Fatalf("got[2] = %+v, want FWUP DEVICE_INFO", got[2])
	}

	var wantBypass []byte
	wantBypass = append(wantBypass, truncated...)
	wantBypass = append(wantBypass, badCRC...)
	wantBypass = append(wantBypass, badHdr...)
	if !bytes.Equal(bypass, wantBypass) {
		t.Fatalf("bypass mismatch:\ngot  %x\nwant %x", bypass, wantBypass)
	}
	if len(errs) == 0 {
		t.Fatalf("expected framing errors to be reported")
	}
	hasCRC := false
	hasHdr := false
	for _, e := range errs {
		if errors.Is(e, ErrBadCRC) {
			hasCRC = true
		}
		if errors.Is(e, ErrBadHeader) {
			hasHdr = true
		}
	}
	if !hasCRC || !hasHdr {
		t.Fatalf("expected both ErrBadCRC and ErrBadHeader, got %v", errs)
	}
}

func TestParserFlushRecoversBehindLongIncompleteHeader(t *testing.T) {
	var bypass []byte
	p := NewParser(Options{
		EnableFWUP: true,
		OnBypass: func(b []byte) {
			bypass = append(bypass, b...)
		},
	})

	// 伪造一个声明 payload=500 的不完整帧头，紧跟一个完整 FWUP 帧。
	longHdr := make([]byte, 16)
	copy(longHdr[0:4], "FWUP")
	longHdr[4] = 1
	binary.LittleEndian.PutUint16(longHdr[12:14], 500)
	valid := buildTestFrame("FWUP", 1, 0, 0x01, 0x00, 0, nil)

	if got := p.Feed(append(append([]byte{}, longHdr...), valid...)); len(got) != 0 {
		t.Fatalf("expected 0 frames before Flush, got %d", len(got))
	}
	flushed := p.Flush()
	if len(flushed) != 1 || flushed[0].Command != 0x01 {
		t.Fatalf("Flush() = %+v, want 1 HELLO frame", flushed)
	}
	if !bytes.Equal(bypass, longHdr) {
		t.Fatalf("bypass = %x, want %x", bypass, longHdr)
	}
}

func TestParserProtocolFilter(t *testing.T) {
	var bypass []byte
	p := NewParser(Options{
		EnableFWUP: true,
		EnableDBG1: false,
		OnBypass: func(b []byte) {
			bypass = append(bypass, b...)
		},
	})
	dbgFrame := buildTestFrame("DBG1", 1, 0, 0x01, 0x00, 1, nil)
	fwupFrame := buildTestFrame("FWUP", 1, 0, 0x01, 0x00, 0, nil)

	got := p.Feed(append(append([]byte{}, dbgFrame...), fwupFrame...))
	if len(got) != 1 || got[0].Kind != KindFWUP {
		t.Fatalf("got %+v, want only FWUP frame", got)
	}
	if !bytes.Equal(bypass, dbgFrame) {
		t.Fatalf("disabled protocol frame should go to bypass")
	}
}
