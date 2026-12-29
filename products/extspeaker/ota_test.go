package extspeaker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core/framing"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater"
	"devicetool/internal/esptest"
)

// otaDevice 按固件 ExternalSpeak/main/OtaSession.c 的规则应答。
type otaDevice struct {
	t        *testing.T
	tr       *fake.Transport
	parser   *framing.Parser
	drop     func(frame int) bool // 丢弃第 n 个数据帧
	rollback bool
	fail     map[dbg1.Command]dbg1.Status

	begin       []byte
	size        int
	flash       []byte
	active      bool
	slot        byte
	pendingPoll int // 新固件启动后仍待确认的查询次数
	frames      int
	aborted     bool
}

func newOTADevice(t *testing.T) *otaDevice {
	d := &otaDevice{t: t, tr: fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200}),
		parser: framing.NewParser(framing.Options{EnableDBG1: true}), fail: map[dbg1.Command]dbg1.Status{}}
	d.tr.SetResponder(d.respond)
	return d
}

func (d *otaDevice) respond(raw []byte) []fake.Step {
	var steps []fake.Step
	for _, ff := range d.parser.Feed(raw) {
		req, err := dbg1.FromFraming(ff)
		if err != nil {
			d.t.Error(err)
			continue
		}
		status, body, silent := d.handle(req)
		if silent {
			continue
		}
		if forced, ok := d.fail[req.Command]; ok {
			status = forced
		}
		flags := dbg1.FlagResponse
		if status != dbg1.StatusOK {
			flags, body = dbg1.FlagErrorResponse, nil
		}
		payload := append(binary.LittleEndian.AppendUint16(nil, uint16(status)), body...)
		out, err := dbg1.Frame{Command: req.Command, Flags: flags, Sequence: req.Sequence, Payload: payload}.Encode()
		if err != nil {
			d.t.Error(err)
		}
		steps = append(steps, fake.Step{Data: append([]byte("log noise\n"), out...)})
	}
	return steps
}

func (d *otaDevice) handle(req dbg1.Frame) (dbg1.Status, []byte, bool) {
	switch req.Command {
	case dbg1.CmdHello:
		body, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{Major: 1, MaxPayload: dbg1.MaxPayload, Capabilities: CapOTA | CapFirmwareSlots, ProductID: string(ID)})
		if err != nil {
			d.t.Error(err)
		}
		return dbg1.StatusOK, body, false
	case CmdFirmwareSlotsGet:
		flags := []byte{1, 1}
		if d.pendingPoll > 0 {
			d.pendingPoll--
			flags[d.slot] |= 2
		}
		return dbg1.StatusOK, []byte{1, d.slot, 2, flags[0], 1, 'a', flags[1], 1, 'b'}, false
	case CmdOTABegin:
		d.begin = bytes.Clone(req.Payload)
		d.size = int(binary.LittleEndian.Uint32(req.Payload[4:]))
		d.active, d.flash = true, nil
		return dbg1.StatusOK, []byte{1, 1 - d.slot, 248, 0, 0, 0x10, 0x10, 0x27}, false
	case CmdOTAData:
		if !d.active {
			return dbg1.StatusDeviceError, nil, false
		}
		offset, data := int(binary.LittleEndian.Uint32(req.Payload)), req.Payload[4:]
		if len(data) > 0 {
			d.frames++
			if d.drop != nil && d.drop(d.frames) {
				return 0, nil, true
			}
			if offset > len(d.flash) {
				return dbg1.StatusOutOfRange, nil, false
			}
			if offset/4096 != (offset+len(data)-1)/4096 {
				d.t.Errorf("frame at %d crosses a block boundary", offset)
			}
			if offset == len(d.flash) {
				d.flash = append(d.flash, data...)
			}
		}
		return dbg1.StatusOK, binary.LittleEndian.AppendUint32(nil, uint32(len(d.flash))), false
	case CmdOTAEnd:
		if len(d.flash) != d.size {
			return dbg1.StatusOutOfRange, nil, false
		}
		d.active = false
		if !d.rollback {
			d.slot = 1 - d.slot
			d.pendingPoll = 2
		}
		return dbg1.StatusOK, binary.LittleEndian.AppendUint32(nil, uint32(d.size)), false
	case CmdOTAAbort:
		d.aborted, d.active = true, false
		return dbg1.StatusOK, nil, false
	}
	return dbg1.StatusUnknownCommand, nil, false
}

// baudTransport 模拟只在指定波特率下可用的链路。
type baudTransport struct {
	*fake.Transport
	broken int
	bauds  []int
}

func (b *baudTransport) SetBaudRate(baud int) error {
	b.bauds = append(b.bauds, baud)
	return b.Transport.SetBaudRate(baud)
}

func (b *baudTransport) Send(ctx context.Context, data []byte) error {
	if b.Info().BaudRate == b.broken {
		return ctx.Err()
	}
	return b.Transport.Send(ctx, data)
}

func TestOTAUpdate(t *testing.T) {
	app := esptest.App("2.0.0", "external_speak", bytes.Repeat([]byte("firmware"), 1300))
	merged := esptest.Merged(app, esptest.SpeakerPartitions())
	for _, tc := range []struct {
		name   string
		image  []byte
		opts   updater.FlashOptions
		broken int
		drop   func(int) bool
		bauds  []int
	}{
		{name: "app", image: app, bauds: []int{921600, 115200}},
		{name: "app with padding", image: append(bytes.Clone(app), bytes.Repeat([]byte{0xff}, 5000)...), bauds: []int{921600, 115200}},
		{name: "merged sends only the app", image: merged, bauds: []int{921600, 115200}},
		{name: "115200", image: app, opts: updater.FlashOptions{BaudRate: 115200}, bauds: []int{115200}},
		{name: "fast baud unusable", image: app, broken: 921600, bauds: []int{921600, 115200, 115200}},
		{name: "lost frames", image: app, drop: func(n int) bool { return n%31 == 5 }, bauds: []int{921600, 115200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newOTADevice(t)
				d.drop = tc.drop
				tr := &baudTransport{Transport: d.tr, broken: tc.broken}
				last := updater.Progress{}
				tc.opts.OnProgress = func(p updater.Progress) {
					if p.SentBytes < last.SentBytes {
						t.Errorf("progress went back from %d to %d", last.SentBytes, p.SentBytes)
					}
					last = p
				}
				if err := (profile{}).UpdateFirmware(t.Context(), tr, tc.image, tc.opts); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(d.flash, app) || d.aborted || d.slot != 1 || d.pendingPoll != 0 {
					t.Fatalf("device received %d of %d bytes, slot %d, aborted %v", len(d.flash), len(app), d.slot, d.aborted)
				}
				if !slices.Equal(tr.bauds, tc.bauds) || last.Stage != updater.StageRebooting || last.SentBytes != len(app) {
					t.Fatalf("bauds = %v, last progress = %+v", tr.bauds, last)
				}
				if len(d.tr.ModemChanges()) != 0 {
					t.Fatal("OTA must not touch DTR/RTS")
				}
			})
		})
	}
}

func TestOTAFailures(t *testing.T) {
	app := esptest.App("2.0.0", "external_speak", bytes.Repeat([]byte("firmware"), 1300))
	other := esptest.App("2.0.0", "rtk_main", nil)
	storage := func(err error) bool {
		status, ok := deviceStatus(err)
		return ok && status == dbg1.StatusStorageError
	}
	for _, tc := range []struct {
		name        string
		image       []byte
		setup       func(*otaDevice)
		want        func(error) bool
		wantAborted bool
	}{
		{"other project", other, nil, func(err error) bool { return err != nil }, false},
		{"rolled back", app, func(d *otaDevice) { d.rollback = true }, func(err error) bool { return errors.Is(err, ErrOTARolledBack) }, false},
		{"flash write error", app, func(d *otaDevice) { d.fail[CmdOTAData] = dbg1.StatusStorageError }, storage, true},
		{"image rejected", app, func(d *otaDevice) { d.fail[CmdOTAEnd] = dbg1.StatusDeviceError }, func(err error) bool {
			status, _ := deviceStatus(err)
			return status == dbg1.StatusDeviceError
		}, true},
		{"line dead", app, func(d *otaDevice) { d.drop = func(int) bool { return true } }, func(err error) bool { return err != nil }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newOTADevice(t)
				if tc.setup != nil {
					tc.setup(d)
				}
				err := (profile{}).UpdateFirmware(t.Context(), d.tr, tc.image, updater.FlashOptions{})
				if !tc.want(err) || d.aborted != tc.wantAborted {
					t.Fatalf("err = %v, aborted = %v", err, d.aborted)
				}
			})
		})
	}
}

func TestOTACancelAborts(t *testing.T) {
	d := newOTADevice(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	app := esptest.App("2.0.0", "external_speak", bytes.Repeat([]byte("firmware"), 3000))
	err := (profile{}).UpdateFirmware(ctx, d.tr, app, updater.FlashOptions{OnProgress: func(p updater.Progress) {
		if p.SentBytes > 0 {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) || !d.aborted || d.slot != 0 {
		t.Fatalf("err = %v, aborted = %v, slot = %d", err, d.aborted, d.slot)
	}
}

// 与固件 ExternalSpeak/test/host/OtaSessionTest.c 共用的黄金向量。
func TestOTABeginGolden(t *testing.T) {
	d := newOTADevice(t)
	c := otaClient{tr: d.tr, parser: framing.NewParser(framing.Options{EnableDBG1: true}), image: make([]byte, 1000000)}
	if err := c.begin(t.Context(), otaBaudFast); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(d.begin); got != "0100000040420f0000100e00" || c.maxData != 248 || c.block != 4096 {
		t.Fatalf("request = %s, maxData = %d, block = %d", got, c.maxData, c.block)
	}
}

func TestOTARequiresCapability(t *testing.T) {
	tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
	tr.SetResponder(func(raw []byte) []fake.Step {
		req, err := dbg1.DecodeFrame(raw)
		if err != nil {
			return []fake.Step{{Err: err}}
		}
		body, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{Major: 1, MaxPayload: dbg1.MaxPayload, Capabilities: CapFirmwareSlots, ProductID: string(ID)})
		out, encodeErr := dbg1.Frame{Command: req.Command, Flags: dbg1.FlagResponse, Sequence: req.Sequence, Payload: append([]byte{0, 0}, body...)}.Encode()
		return []fake.Step{{Data: out, Err: errors.Join(err, encodeErr)}}
	})
	app := esptest.App("2.0.0", "external_speak", nil)
	if err := (profile{}).UpdateFirmware(t.Context(), tr, app, updater.FlashOptions{}); !errors.Is(err, ErrOTAUnsupported) {
		t.Fatal(err)
	}
}
