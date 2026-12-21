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
	"time"

	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater"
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

func testApp() []byte {
	app := make([]byte, 0x120)
	app[0] = 0xe9
	binary.LittleEndian.PutUint32(app[0x20:], 0xabcd5432)
	copy(app[0x30:], "1.2.3")
	copy(app[0x50:], "test-project")
	return app
}

func TestParseImage(t *testing.T) {
	app := testApp()
	merged := make([]byte, 0x10000+len(app))
	merged[0x1000], merged[0x8000], merged[0x8001] = 0xe9, 0xaa, 0x50
	copy(merged[0x10000:], app)
	for _, tc := range []struct {
		name   string
		data   []byte
		offset uint32
		format string
	}{
		{"app", app, 0x10000, "esp32-app"},
		{"full", merged, 0, "esp32-merged"},
		{"trimmed", merged[0x1000:], 0x1000, "esp32-merged"},
		{"truncated app", app[:len(app)-1], 0, ""},
		{"truncated merged", merged[:0x100ff], 0, ""},
		{"garbage", []byte("garbage"), 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, err := ParseImage(tc.data)
			if tc.format == "" {
				if err == nil {
					t.Fatal("accepted invalid image")
				}
			} else if err != nil || info.Format != tc.format || info.FlashOffset != tc.offset ||
				info.ProjectName != "test-project" || info.Version != "1.2.3" || info.Size != len(tc.data) {
				t.Fatalf("info = %+v, err = %v", info, err)
			}
		})
	}
	app[12] = 9
	if _, err := ParseImage(app); err == nil {
		t.Fatal("accepted a different chip ID")
	}
}

func noWait(ctx context.Context, _ time.Duration) error { return ctx.Err() }

var classic = []fake.ModemChange{
	{Line: "DTR", Enabled: false}, {Line: "RTS", Enabled: true},
	{Line: "DTR", Enabled: true}, {Line: "RTS", Enabled: false}, {Line: "DTR", Enabled: false},
}
var hard = []fake.ModemChange{{Line: "DTR", Enabled: false}, {Line: "RTS", Enabled: true}, {Line: "RTS", Enabled: false}}

func TestReset(t *testing.T) {
	tr := fake.New(transport.Info{})
	var delays []time.Duration
	wait := func(_ context.Context, d time.Duration) error { delays = append(delays, d); return nil }
	ctx := context.Background()
	if err := reset(ctx, tr, true, wait); err != nil {
		t.Fatal(err)
	}
	if err := reset(ctx, tr, false, wait); err != nil {
		t.Fatal(err)
	}
	if got := tr.ModemChanges(); !slices.Equal(got, slices.Concat(classic, hard)) {
		t.Fatalf("modem = %+v", got)
	}
	if !slices.Equal(delays, []time.Duration{100 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond}) {
		t.Fatalf("delays = %v", delays)
	}
}

func romResponse(op byte, body []byte, status ...byte) []byte {
	p := binary.LittleEndian.AppendUint16([]byte{1, op}, uint16(len(body)+len(status)))
	p = append(p, 0, 0, 0, 0)
	return EncodeSLIP(append(append(p, body...), status...))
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
				case OpFlashDeflBegin:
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
				return []fake.Step{{Data: romResponse(op, body, status...)}}
			})
			err := flash(context.Background(), tr, raw, updater.FlashOptions{
				BaudRate: 460800, Offset: 0x10000,
				OnProgress: func(p updater.Progress) {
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

	// 验证 SPI_SET_PARAMS 携带 8 MB 且 ExtraWrites（模拟 otadata 0xD000/0x2000）被写入并校验 MD5。
	raw := make([]byte, 0x1000)
	raw[0] = 0xE9
	otadata := bytes.Repeat([]byte{0xFF}, 0x2000)
	var spiFlashSize uint32
	type writeRec struct {
		offset uint32
		raw    []byte
	}
	var begins []uint32
	var md5Checks []uint32
	var curBuf []byte
	var writes []writeRec
	tr.SetResponder(func(frame []byte) []fake.Step {
		d := SLIPDecoder{}
		p := d.Feed(frame)[0]
		op, data := p[1], p[8:]
		var body []byte
		switch op {
		case OpSync:
			return []fake.Step{{Data: romResponse(op, nil, 0, 0, 0, 0)}}
		case OpSPIAttach:
		case OpSPISetParams:
			spiFlashSize = binary.LittleEndian.Uint32(data[4:8])
		case OpFlashDeflBegin:
			off := binary.LittleEndian.Uint32(data[12:16])
			begins = append(begins, off)
			curBuf = nil
		case OpFlashDeflData:
			curBuf = append(curBuf, data[16:]...)
		case OpSPIFlashMD5:
			off := binary.LittleEndian.Uint32(data[0:4])
			md5Checks = append(md5Checks, off)
			z, err := zlib.NewReader(bytes.NewReader(curBuf))
			if err != nil {
				t.Fatal(err)
			}
			inflated, err := io.ReadAll(z)
			if err != nil {
				t.Fatal(err)
			}
			_ = z.Close()
			writes = append(writes, writeRec{offset: off, raw: inflated})
			body = fmt.Appendf(nil, "%x", md5.Sum(inflated))
		}
		return []fake.Step{{Data: romResponse(op, body, 0, 0, 0, 0)}}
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
	if !slices.Equal(begins, []uint32{0x10000, 0xD000}) || !slices.Equal(md5Checks, []uint32{0x10000, 0xD000}) {
		t.Fatalf("begins = %x, md5 = %x", begins, md5Checks)
	}
	if len(writes) != 2 || !bytes.Equal(writes[0].raw, raw) || !bytes.Equal(writes[1].raw, otadata) {
		t.Fatalf("writes mismatch: len=%d", len(writes))
	}
}
