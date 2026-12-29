package esprom

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater"
	"devicetool/internal/esptest"
)

// romDevice 模拟 ROM 的命令流程。hook 可改写某条命令的应答，返回 false 时按正常流程处理。
type romDevice struct {
	*fake.Transport
	ops       []byte
	registers map[uint32]uint32
	hook      func(op byte, data []byte) ([]fake.Step, bool)
	stream    []byte
	written   []byte
}

func newROMDevice() *romDevice {
	d := &romDevice{Transport: fake.New(transport.Info{BaudRate: BootBaud}), registers: map[uint32]uint32{}}
	d.SetResponder(func(frame []byte) []fake.Step {
		var decoder SLIPDecoder
		p := decoder.Feed(frame)[0]
		op, data := p[1], p[8:]
		d.ops = append(d.ops, op)
		if d.hook != nil {
			if steps, handled := d.hook(op, data); handled {
				return steps
			}
		}
		var body []byte
		switch op {
		case OpReadReg:
			address := binary.LittleEndian.Uint32(data)
			value, ok := d.registers[address]
			if !ok {
				value = esptest.Register(address)
			}
			packet := decoder.Feed(romResponse(op, nil, 0, 0, 0, 0))[0]
			binary.LittleEndian.PutUint32(packet[4:], value)
			return []fake.Step{{Data: EncodeSLIP(packet)}}
		case OpFlashDeflBegin:
			d.stream = nil
		case OpFlashDeflData:
			d.stream = append(d.stream, data[16:]...)
		case OpSPIFlashMD5:
			if z, err := zlib.NewReader(bytes.NewReader(d.stream)); err == nil {
				d.written, _ = io.ReadAll(z)
			}
			body = fmt.Appendf(nil, "%x", md5.Sum(d.written))
		}
		return []fake.Step{{Data: romResponse(op, body, 0, 0, 0, 0)}}
	})
	return d
}

func (d *romDevice) erased() bool { return slices.Contains(d.ops, OpFlashDeflBegin) }

func randomBytes(size int) []byte {
	raw := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{7}).Read(raw)
	return raw
}

func TestFlashRefusesUnsuitableDevice(t *testing.T) {
	const flashID8MB, flashID4MB = 0x1740c8, 0x1640c8
	for _, tc := range []struct {
		name      string
		registers map[uint32]uint32
		offset    uint32
		ok        bool
	}{
		{"matching device", nil, 0, true},
		{"other chip", map[uint32]uint32{regChipMagic: 9}, 0, false},
		{"flash encryption", map[uint32]uint32{regEfuseData0: 1 << 20}, 0, false},
		{"flash encryption disabled again", map[uint32]uint32{regEfuseData0: 3 << 20}, 0, true},
		{"secure boot v1 bootloader", map[uint32]uint32{regEfuseData6: efuseSecureBootV1}, 0x1000, false},
		{"secure boot v1 app", map[uint32]uint32{regEfuseData6: efuseSecureBootV1}, 0x10000, true},
		{"4 MB flash", map[uint32]uint32{regSPIData0: flashID4MB}, 0, false},
		{"8 MB flash", map[uint32]uint32{regSPIData0: flashID8MB}, 0, true},
		{"unknown capacity code", map[uint32]uint32{regSPIData0: 0x8740c8}, 0, true},
		{"missing flash", map[uint32]uint32{regSPIData0: 0xffffff}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newROMDevice()
			d.registers = tc.registers
			err := flash(t.Context(), d, randomBytes(3000), updater.FlashOptions{Offset: tc.offset, FlashSize: 8 << 20, BaudRate: 460800}, noWait)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			// 尚未擦写，设备须复位回原有应用。
			if !errors.Is(err, ErrUnsupportedDevice) || d.erased() || !slices.Equal(d.ModemChanges(), slices.Concat(classic, hard)) {
				t.Fatalf("err = %v, erased = %t, modem = %v", err, d.erased(), d.ModemChanges())
			}
		})
	}
}

// 转接器在高波特率下不通时，须在擦除前退回 115200。
func TestFlashFallsBackWhenFastBaudIsSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, raw := newROMDevice(), randomBytes(5000)
		d.hook = func(byte, []byte) ([]fake.Step, bool) {
			if d.Info().BaudRate != BootBaud {
				if d.erased() {
					t.Error("erased before the new baud rate was confirmed")
				}
				return nil, true
			}
			return nil, false
		}
		if err := flash(t.Context(), d, raw, updater.FlashOptions{BaudRate: 460800}, noWait); err != nil {
			t.Fatal(err)
		}
		if d.Info().BaudRate != BootBaud || !bytes.Equal(d.written, raw) {
			t.Fatalf("baud = %d, written = %d", d.Info().BaudRate, len(d.written))
		}
	})
}

// 传输中任意一次失败都应以 115200 完整重写；用户取消时不得重试。
func TestFlashRewritesAfterTransferFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   byte
		step []fake.Step
	}{
		{"lost block reply", OpFlashDeflData, nil},
		{"flash write error", OpFlashDeflData, []fake.Step{{Data: romResponse(OpFlashDeflData, nil, 1, 8, 0, 0)}}},
		{"MD5 mismatch", OpSPIFlashMD5, []fake.Step{{Data: romResponse(OpSPIFlashMD5, bytes.Repeat([]byte("0"), 32), 0, 0, 0, 0)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, raw, broken := newROMDevice(), randomBytes(5000), false
				d.hook = func(op byte, _ []byte) ([]fake.Step, bool) {
					if op == tc.op && !broken {
						broken = true
						return tc.step, true
					}
					return nil, false
				}
				if err := flash(t.Context(), d, raw, updater.FlashOptions{BaudRate: 460800}, noWait); err != nil {
					t.Fatal(err)
				}
				if d.Info().BaudRate != BootBaud || !bytes.Equal(d.written, raw) ||
					!slices.Equal(d.ModemChanges(), slices.Concat(classic, classic, hard)) {
					t.Fatalf("baud = %d, modem = %v", d.Info().BaudRate, d.ModemChanges())
				}
			})
		})
	}
	t.Run("cancelled", func(t *testing.T) {
		d := newROMDevice()
		ctx, cancel := context.WithCancel(t.Context())
		d.hook = func(op byte, _ []byte) ([]fake.Step, bool) {
			if op == OpFlashDeflData {
				cancel()
			}
			return nil, op == OpFlashDeflData
		}
		if err := flash(ctx, d, randomBytes(5000), updater.FlashOptions{}, noWait); !errors.Is(err, context.Canceled) ||
			!slices.Equal(d.ModemChanges(), classic) {
			t.Fatalf("err = %v, modem = %v", err, d.ModemChanges())
		}
	})
}

func TestFlashResendsBlockOnChecksumError(t *testing.T) {
	d, raw, rejected := newROMDevice(), randomBytes(5000), 0
	d.hook = func(op byte, _ []byte) ([]fake.Step, bool) {
		if op == OpFlashDeflData && rejected < blockAttempts-1 {
			rejected++
			return []fake.Step{{Data: romResponse(op, nil, 1, romErrChecksum, 0, 0)}}, true
		}
		return nil, false
	}
	if err := flash(t.Context(), d, raw, updater.FlashOptions{}, noWait); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(d.written, raw) || !slices.Equal(d.ModemChanges(), slices.Concat(classic, hard)) {
		t.Fatalf("written = %d, modem = %v", len(d.written), d.ModemChanges())
	}
}

// 大段空白压缩后，单块可展开到约 1 MB，擦除、写入和校验的等待时间必须随数据量增长。
func TestFlashTimeoutsScaleWithSize(t *testing.T) {
	raw := append(bytes.Repeat([]byte{0xff}, 6<<20), randomBytes(5000)...)
	compressed, err := compressRegion(raw)
	if err != nil {
		t.Fatal(err)
	}
	sizes, err := inflatedBlockSizes(compressed)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, n := range sizes {
		total += n
	}
	if total != len(raw) || slices.Max(sizes) < 512<<10 {
		t.Fatalf("total = %d, sizes = %v", total, sizes)
	}
	synctest.Test(t, func(t *testing.T) {
		d := newROMDevice()
		slow := map[byte]time.Duration{OpFlashDeflBegin: 100 * time.Second, OpFlashDeflData: 0, OpSPIFlashMD5: 40 * time.Second}
		first := true
		d.hook = func(op byte, data []byte) ([]fake.Step, bool) {
			if op == OpFlashDeflBegin {
				return []fake.Step{{Delay: slow[op], Data: romResponse(op, nil, 0, 0, 0, 0)}}, true
			}
			if op == OpFlashDeflData && first {
				first = false
				d.stream = append(d.stream, data[16:]...)
				return []fake.Step{{Delay: 20 * time.Second, Data: romResponse(op, nil, 0, 0, 0, 0)}}, true
			}
			if op == OpSPIFlashMD5 {
				body := fmt.Appendf(nil, "%x", md5.Sum(raw))
				return []fake.Step{{Delay: slow[op], Data: romResponse(op, body, 0, 0, 0, 0)}}, true
			}
			return nil, false
		}
		if err := flash(t.Context(), d, raw, updater.FlashOptions{FlashSize: 8 << 20}, noWait); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(d.ModemChanges(), slices.Concat(classic, hard)) {
			t.Fatalf("retried: %v", d.ModemChanges())
		}
	})
}
