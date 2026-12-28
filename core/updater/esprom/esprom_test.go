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
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater"
	"devicetool/internal/esptest"
)

func TestSLIP(t *testing.T) {
	payload := []byte{0xc0, 0xdb, 0x55}
	want := []byte{0xc0, 0xdb, 0xdc, 0xdb, 0xdd, 0x55, 0xc0}
	if got := EncodeSLIP(payload); !bytes.Equal(got, want) {
		t.Fatalf("encoded = %x", got)
	}
	var decoder SLIPDecoder
	var frames [][]byte
	for _, b := range append([]byte{0x10, 0xc0, 0xdb, 0x04}, want...) {
		frames = append(frames, decoder.Feed([]byte{b})...)
	}
	if len(frames) != 1 || !bytes.Equal(frames[0], payload) {
		t.Fatalf("frames = %x", frames)
	}
}

func testApp() []byte { return esptest.App("1.2.3", "test-project", nil) }

func TestParseImage(t *testing.T) {
	app := testApp()
	table := esptest.SpeakerPartitions()
	merged := esptest.Merged(app, table)
	padded := append(slices.Clone(merged), bytes.Repeat([]byte{0xff}, 8<<20-len(merged))...)
	change := func(data []byte, at int, value byte) []byte {
		data = slices.Clone(data)
		data[at] = value
		return data
	}
	// 引导程序按 4 MB 构建，分区表却是 8 MB 布局：能写入，但引导程序会拒绝分区表。
	stale := slices.Clone(merged)
	reheader := slices.Clone(merged[0x1000 : 0x1000+24+8+12])
	reheader[3] = 0x20
	copy(stale[0x1000:], esptest.Seal(reheader))
	small := slices.Clone(table)
	small[3].Size = 0x100
	moved := slices.Clone(table)
	moved[3].Offset = 0x20000

	for _, tc := range []struct {
		name    string
		data    []byte
		offset  uint32
		format  string
		erased  []string
		wantErr string
	}{
		{"app", app, 0x10000, FormatApp, nil, ""},
		{"app with padding", append(slices.Clone(app), 0xff, 0xff), 0x10000, FormatApp, nil, ""},
		{"full", merged, 0, FormatMerged, []string{"nvs"}, ""},
		{"trimmed", merged[0x1000:], 0x1000, FormatMerged, []string{"nvs"}, ""},
		{"padded to flash size", padded, 0, FormatMerged, []string{"nvs"}, ""},
		{"truncated app", app[:len(app)-1], 0, "", nil, "truncated"},
		{"damaged app", change(app, 0x100, 0x55), 0, "", nil, "checksum"},
		{"damaged header", change(app, 4, 0x55), 0, "", nil, "SHA-256"},
		{"truncated merged", merged[:len(merged)-1], 0, "", nil, "truncated"},
		{"damaged bootloader", change(merged, 0x1000+34, 0x55), 0, "", nil, "bootloader"},
		{"damaged partition table", change(merged, 0x8000+5, 0x55), 0, "", nil, "MD5"},
		{"bootloader built for 4 MB", stale, 0, "", nil, "4 MB"},
		{"app larger than partition", esptest.Merged(app, small), 0, "", nil, "larger"},
		{"app not at its partition", esptest.Merged(app, moved), 0, "", nil, "no app partition"},
		{"other chip", change(app, 12, 9), 0, "", nil, "unsupported"},
		{"garbage", []byte("garbage"), 0, "", nil, "unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, err := ParseImage(tc.data)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || info.Format != tc.format || info.FlashOffset != tc.offset || !slices.Equal(info.ErasedData, tc.erased) ||
				info.ProjectName != "test-project" || info.Version != "1.2.3" || info.Size != len(tc.data) {
				t.Fatalf("info = %+v, err = %v", info, err)
			}
		})
	}
	trimmed := TrimErased(padded)
	if len(trimmed)%4096 != 0 || len(trimmed) < len(merged) || len(trimmed)-len(merged) >= 4096 || !bytes.Equal(trimmed[:len(merged)], merged) {
		t.Fatalf("trimmed length = %d, merged = %d", len(trimmed), len(merged))
	}
}

func noWait(ctx context.Context, _ time.Duration) error { return ctx.Err() }

// 进入下载模式时，释放 EN（RTS）与拉低 GPIO0（DTR）必须是同一次设置。
var classic = []fake.ModemChange{{RTS: true}, {DTR: true}, {}}
var hard = []fake.ModemChange{{RTS: true}, {}}

func TestReset(t *testing.T) {
	tr := fake.New(transport.Info{})
	var delays []time.Duration
	wait := func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil }
	ctx := context.Background()
	if err := reset(ctx, tr, bootHolds[0], wait); err != nil {
		t.Fatal(err)
	}
	if err := reset(ctx, tr, 0, wait); err != nil {
		t.Fatal(err)
	}
	if got := tr.ModemChanges(); !slices.Equal(got, slices.Concat(classic, hard)) {
		t.Fatalf("modem = %+v", got)
	}
	if !slices.Equal(delays, []time.Duration{100 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond}) {
		t.Fatalf("delays = %v", delays)
	}
}

func TestFlashReportsAppBoot(t *testing.T) {
	const app, download = "boot:0x13 (SPI_FAST_FLASH_BOOT)\r\n", "boot:0x3 (DOWNLOAD_BOOT(UART0/UART1/SDIO_REI_REO_V2))\r\n"
	for _, tc := range []struct {
		name, log string
		appBooted bool
		syncs     int
	}{
		{"app", app, true, len(bootHolds)},
		{"stale app log before download", app + download, false, len(bootHolds) * syncTriesPerBoot},
		{"silent", "", false, len(bootHolds) * syncTriesPerBoot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr, syncs := fake.New(transport.Info{BaudRate: BootBaud}), 0
				tr.SetResponder(func(frame []byte) []fake.Step {
					if frame[2] != OpSync {
						t.Errorf("unexpected command 0x%02x", frame[2])
					}
					syncs++
					if tc.log == "" {
						return nil
					}
					return []fake.Step{{Data: []byte(tc.log)}}
				})
				err := flash(t.Context(), tr, []byte{1}, updater.FlashOptions{}, noWait)
				if err == nil || errors.Is(err, ErrAppBooted) != tc.appBooted || syncs != tc.syncs {
					t.Fatalf("err = %v, syncs = %d", err, syncs)
				}
			})
		})
	}
}

func romResponse(op byte, body []byte, status ...byte) []byte {
	p := binary.LittleEndian.AppendUint16([]byte{1, op}, uint16(len(body)+len(status)))
	p = append(p, 0, 0, 0, 0)
	return EncodeSLIP(append(append(p, body...), status...))
}

// romReply 在 romResponse 的基础上为 READ_REG 填入寄存器读数。
func romReply(op byte, request, body []byte, status ...byte) []byte {
	reply := romResponse(op, body, status...)
	if op != OpReadReg {
		return reply
	}
	var d SLIPDecoder
	packet := d.Feed(reply)[0]
	binary.LittleEndian.PutUint32(packet[4:], esptest.Register(binary.LittleEndian.Uint32(request)))
	return EncodeSLIP(packet)
}

func TestFlash(t *testing.T) {
	for _, tc := range []struct {
		name           string
		statusBytes    int
		md5StatusBytes int
		rejectBaud     bool
		badMD5         bool
		failData       bool
		failMD5ROM     bool
	}{
		{"rom", 4, 4, false, false, false, false},
		{"rom-2byte-md5-status", 4, 2, false, false, false, false},
		{"two-byte", 2, 2, false, false, false, false},
		{"fallback", 4, 4, true, false, false, false},
		{"wrong MD5", 4, 4, false, true, false, false},
		{"MD5 ROM error", 4, 4, false, false, false, true},
		{"ROM error", 4, 4, false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := make([]byte, 4099)
			rand.NewChaCha8([32]byte{42}).Read(raw)
			tr := fake.New(transport.Info{BaudRate: BootBaud})
			var compressed []byte
			var received []byte
			var stages []string
			var blocks uint32
			var lastSent int
			tr.SetResponder(func(frame []byte) []fake.Step {
				d := SLIPDecoder{}
				p := d.Feed(frame)[0]
				op, data := p[1], p[8:]
				received = append(received, op)
				if p[0] != 0 || int(binary.LittleEndian.Uint16(p[2:])) != len(data) {
					t.Fatalf("invalid request %x", p)
				}
				status := make([]byte, tc.statusBytes)
				var body []byte
				switch op {
				case OpSync:
					want := append([]byte{7, 7, 0x12, 0x20}, bytes.Repeat([]byte{0x55}, 32)...)
					if !bytes.Equal(data, want) {
						t.Fatalf("sync = %x", data)
					}
					replies := bytes.Repeat(romResponse(op, nil, status...), 8)
					return []fake.Step{{Data: replies[:13]}, {Data: replies[13:]}}
				case OpSPIAttach:
					if !bytes.Equal(data, words(0, 0)) {
						t.Fatalf("attach = %x", data)
					}
				case OpSPISetParams:
					if !bytes.Equal(data, words(0, 4194304, 65536, 4096, 256, 0xffff)) {
						t.Fatalf("params = %x", data)
					}
				case OpChangeBaud:
					if !bytes.Equal(data, words(460800, 0)) {
						t.Fatalf("baud = %x", data)
					}
					if tc.rejectBaud {
						status[0], status[1] = 1, 5
					}
				case OpReadReg, OpWriteReg:
				case OpFlashDeflBegin:
					compressed = nil
					blocks = binary.LittleEndian.Uint32(data[4:])
					if !bytes.Equal(data, words(5120, 5, 1024, 0x10000)) {
						t.Fatalf("begin = %x", data)
					}
				case OpFlashDeflData:
					seq := len(compressed) / 1024
					chunk := data[16:]
					checksum := byte(0xef)
					for _, b := range chunk {
						checksum ^= b
					}
					if !bytes.Equal(data[:16], words(uint32(len(chunk)), uint32(seq), 0, 0)) ||
						len(chunk) > 1024 || binary.LittleEndian.Uint32(p[4:]) != uint32(checksum) {
						t.Fatalf("data block %d malformed", seq)
					}
					compressed = append(compressed, chunk...)
					if tc.failData {
						status[0], status[1] = 1, 8
					}
				case OpFlashDeflEnd:
					if !bytes.Equal(data, words(1)) {
						t.Fatalf("end = %x", data)
					}
				case OpSPIFlashMD5:
					if !bytes.Equal(data, words(0x10000, uint32(len(raw)), 0, 0)) ||
						uint32((len(compressed)+1023)/1024) != blocks {
						t.Fatalf("md5 = %x, compressed size = %d", data, len(compressed))
					}
					if tc.failMD5ROM {
						status[0], status[1] = 1, 7
						break
					}
					z, err := zlib.NewReader(bytes.NewReader(compressed))
					if err != nil {
						t.Fatal(err)
					}
					inflated, err := io.ReadAll(z)
					if err != nil || !bytes.Equal(raw, inflated) {
						t.Fatal("unexpected inflated data", err)
					}
					if err := z.Close(); err != nil {
						t.Fatal(err)
					}
					body = fmt.Appendf(nil, "%x", md5.Sum(inflated))
					if tc.badMD5 {
						body = bytes.Repeat([]byte("0"), 32)
					}
					status = make([]byte, tc.md5StatusBytes)
				default:
					t.Fatalf("unexpected opcode %x", op)
				}
				return []fake.Step{{Data: romReply(op, data, body, status...)}}
			})
			err := flash(context.Background(), tr, raw, updater.FlashOptions{
				BaudRate: 460800, Offset: 0x10000,
				OnProgress: func(p updater.Progress) {
					if p.SentBytes == 0 {
						lastSent = 0 // 失败后整次重写
					}
					if p.SentBytes < lastSent || p.SentBytes > len(raw) || p.TotalBytes != len(raw) {
						t.Fatalf("invalid progress %+v", p)
					}
					lastSent = p.SentBytes
					if len(stages) == 0 || p.Stage != stages[len(stages)-1] {
						stages = append(stages, p.Stage)
					}
				},
			}, noWait)
			switch {
			case tc.badMD5:
				if err == nil || !strings.Contains(err.Error(), "MD5 mismatch") {
					t.Fatalf("error = %v", err)
				}
			case tc.failMD5ROM:
				var failure *romError
				if !errors.As(err, &failure) || failure.op != OpSPIFlashMD5 || failure.code != 7 {
					t.Fatalf("error = %v", err)
				}
			case tc.failData:
				var failure *romError
				if !errors.As(err, &failure) || failure.code != 8 {
					t.Fatalf("error = %v", err)
				}
			default:
				want := []string{"reset", "sync", "erase", "transferring", "verifying", "rebooting"}
				if err != nil || !slices.Equal(stages, want) || lastSent != len(raw) ||
					!slices.Equal(tr.ModemChanges(), slices.Concat(classic, hard)) {
					t.Fatalf("flash = %v, stages = %v, modem = %v", err, stages, tr.ModemChanges())
				}
				baud := 460800
				if tc.rejectBaud {
					baud = BootBaud
				}
				if tr.Info().BaudRate != baud {
					t.Fatalf("baud = %d", tr.Info().BaudRate)
				}
				if slices.Contains(received, OpFlashDeflEnd) != (tc.statusBytes == 2) {
					t.Fatalf("commands = %x", received)
				}
			}
		})
	}
}

func TestFlashCancellation(t *testing.T) {
	tr := fake.New(transport.Info{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr.SetResponder(func([]byte) []fake.Step {
		cancel()
		return nil
	})
	err := flash(ctx, tr, testApp(), updater.FlashOptions{}, noWait)
	if !errors.Is(err, context.Canceled) || len(tr.Sent()) != 1 {
		t.Fatalf("flash = %v, commands = %d", err, len(tr.Sent()))
	}
}

func TestFlash8MBAndExtraRegions(t *testing.T) {
	// 8 MB 越界检查：默认 4 MB 拒绝 0x400000；显式 8 MB 允许 0x600000、拒绝 0x800000。
	tr := fake.New(transport.Info{BaudRate: BootBaud})
	if err := flash(context.Background(), tr, testApp(), updater.FlashOptions{Offset: 0x400000}, noWait); err == nil {
		t.Fatal("default 4 MB accepted offset at 4 MB")
	}
	if err := flash(context.Background(), tr, testApp(), updater.FlashOptions{Offset: 0x800000, FlashSize: 8 * 1024 * 1024}, noWait); err == nil {
		t.Fatal("8 MB accepted offset at 8 MB")
	}
	if err := flash(context.Background(), tr, testApp(), updater.FlashOptions{
		Offset: 0x10000, FlashSize: 8 * 1024 * 1024,
		ExtraWrites: []updater.WriteRegion{{Offset: 0x800000, Data: bytes.Repeat([]byte{0xFF}, 0x2000)}},
	}, noWait); err == nil {
		t.Fatal("8 MB accepted extra region beyond flash size")
	}

	// 按 NOR 语义模拟 Flash（写入只能清零），并复现真机 ROM 的行为：压缩写入收尾时
	// 会写出整个 32 KiB 解压窗口。喇叭曾因此在校验通过后被清 otadata 的操作改坏应用。
	const window = 32 * 1024
	raw := make([]byte, 2*window+0x1350)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(raw)
	raw[0] = 0xE9
	otadata := bytes.Repeat([]byte{0xFF}, 0x2000)
	phy := bytes.Repeat([]byte{0x5A}, 0x1000)
	rom := make([]byte, 1<<20) // 初始为全 0，漏擦除会被发现
	copy(rom[0xF000:], phy)
	var spiFlashSize, base uint32
	var compressed, dict []byte
	var lastWrite, lastMD5 int
	var step int
	erase := func(data []byte) {
		base = binary.LittleEndian.Uint32(data[12:16])
		size := (binary.LittleEndian.Uint32(data) + 4095) / 4096 * 4096
		copy(rom[base:base+size], bytes.Repeat([]byte{0xFF}, int(size)))
	}
	program := func(offset uint32, data []byte) {
		for i, b := range data {
			rom[int(offset)+i] &= b
		}
	}
	dict = make([]byte, window)
	tr.SetResponder(func(frame []byte) []fake.Step {
		d := SLIPDecoder{}
		p := d.Feed(frame)[0]
		op, data := p[1], p[8:]
		var body []byte
		step++
		switch op {
		case OpSPISetParams:
			spiFlashSize = binary.LittleEndian.Uint32(data[4:8])
		case OpFlashBegin:
			erase(data)
		case OpFlashData:
			if len(data) != 16+blockSize {
				t.Errorf("raw block length = %d", len(data)-16)
			}
			program(base+binary.LittleEndian.Uint32(data[4:8])*blockSize, data[16:])
			lastWrite = step
		case OpFlashDeflBegin:
			erase(data)
			compressed = nil
		case OpFlashDeflData:
			compressed = append(compressed, data[16:]...)
			lastWrite = step
			z, err := zlib.NewReader(bytes.NewReader(compressed))
			if err != nil {
				break
			}
			inflated, err := io.ReadAll(z)
			if err != nil {
				break // 数据流尚未结束
			}
			for start := 0; start < len(inflated); start += window {
				copy(dict, inflated[start:])
				program(base+uint32(start), dict)
			}
		case OpSPIFlashMD5:
			off, size := binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[4:])
			body = fmt.Appendf(nil, "%x", md5.Sum(rom[off:off+size]))
			lastMD5 = step
		}
		return []fake.Step{{Data: romReply(op, data, body, 0, 0, 0, 0)}}
	})
	err := flash(context.Background(), tr, raw, updater.FlashOptions{
		Offset:      0x10000,
		FlashSize:   8 * 1024 * 1024,
		ExtraWrites: []updater.WriteRegion{{Offset: 0xD000, Data: otadata}},
		VerifyMD5:   true,
	}, noWait)
	if err != nil {
		t.Fatalf("flash 8MB = %v", err)
	}
	if spiFlashSize != 8*1024*1024 {
		t.Fatalf("SPI_SET_PARAMS flash size = %d", spiFlashSize)
	}
	if !bytes.Equal(rom[0xD000:0xF000], otadata) || !bytes.Equal(rom[0xF000:0x10000], phy) ||
		!bytes.Equal(rom[0x10000:0x10000+len(raw)], raw) {
		t.Fatal("flash contents differ after writing the extra region")
	}
	if lastMD5 < lastWrite {
		t.Fatal("flash was written after the last MD5 check")
	}
}
