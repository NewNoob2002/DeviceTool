package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"devicetool/core"
	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/internal/esptest"
	"devicetool/products/extspeaker"
)

func TestBlankFlash(t *testing.T) {
	appImage := esptest.App("2.5.0", "external_speak", nil)
	merged := esptest.Merged(appImage, esptest.SpeakerPartitions())
	hello, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{
		Major: dbg1.VersionMajor, Minor: dbg1.VersionMinor, MaxPayload: dbg1.MaxPayload,
		Capabilities: extspeaker.CapFirmwareSlots, ProductID: string(extspeaker.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		image    []byte
		appOnly  bool
		wantErr  string
		wantData []uint32
	}{
		{"merged image", merged, false, "", []uint32{0}},
		{"app image refused", appImage, false, "blankNeedsBootloader", nil},
		{"app image confirmed", appImage, true, "", []uint32{0xD000, 0x10000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "speaker.bin")
			if err := os.WriteFile(path, tc.image, 0600); err != nil {
				t.Fatal(err)
			}
			// 转接器同时匹配多个产品，枚举时无法确定型号。
			candidate := core.Candidate{Port: "fake-serial", Transport: transport.KindSerial}
			var ops []byte
			written := map[uint32][]byte{}
			opened := 0
			b := directUpgradeBackend{candidate: candidate, open: func(c core.Candidate, kind framing.Kind, baud int) (transport.Transport, error) {
				if c.Port != candidate.Port || c.Product != extspeaker.ID || kind != framing.KindDBG1 || baud != 115200 {
					t.Fatalf("opened %+v kind=%v baud=%d", c, kind, baud)
				}
				opened++
				tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: baud})
				if opened == 1 { // 首次打开就应是 ROM 烧录，没有应用握手
					tr.SetResponder(romResponder(&ops, written))
					return tr, nil
				}
				tr.SetResponder(func(raw []byte) []fake.Step {
					req, err := dbg1.DecodeFrame(raw)
					if err != nil {
						return []fake.Step{{Err: err}}
					}
					body := hello
					if req.Command == extspeaker.CmdFirmwareSlotsGet {
						body = append([]byte{1, 0, 2, 1, 5}, "2.5.0\x00\x00"...)
					}
					return makeDBG1Reply(t, req, dbg1.StatusOK, body)
				})
				return tr, nil
			}}
			s := &Service{client: core.New(b, nil), ctx: t.Context(), guardDir: dir,
				chooseFirmwareFile: func(_, _ string) (string, error) { return path, nil },
				waitFn:             func(context.Context, time.Duration) error { return nil },
			}
			t.Cleanup(func() { _ = s.detach() })
			key := s.Scan().Devices[0].Key

			if err := s.FlashBlank(key, extspeaker.ID, true); err == nil {
				t.Fatal("flashed without an image")
			}
			if err := s.ChooseBlankFirmware(key, extspeaker.ID); err != nil {
				t.Fatal(err)
			}
			image := s.Snapshot().Image
			if image == nil || image.BlankFor != extspeaker.ID || image.Bootable != bytes.Equal(tc.image, merged) {
				t.Fatalf("image = %+v", image)
			}
			err := s.FlashBlank(key, extspeaker.ID, tc.appOnly)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || opened != 0 {
					t.Fatalf("err = %v, opened = %d", err, opened)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var offsets []uint32
			for offset := range written {
				offsets = append(offsets, offset)
			}
			slices.Sort(offsets)
			snap := s.Snapshot()
			if !slices.Equal(offsets, tc.wantData) || snap.Upgrade.Status != verified || snap.Upgrade.Observed != "2.5.0" ||
				snap.Device == nil || snap.Image != nil {
				t.Fatalf("offsets = %x, upgrade = %+v", offsets, snap.Upgrade)
			}
			// 已连接的设备应走普通升级。
			if err := s.FlashBlank(key, extspeaker.ID, true); err == nil {
				t.Fatal("blank flash accepted while connected")
			}
		})
	}
}

func TestBlankFlashTargets(t *testing.T) {
	opened := errors.New("port opened")
	b := directUpgradeBackend{candidate: core.Candidate{Port: "fake-serial", Transport: transport.KindSerial},
		open: func(core.Candidate, framing.Kind, int) (transport.Transport, error) { return nil, opened }}
	s := &Service{client: core.New(b, nil), ctx: t.Context(), guardDir: t.TempDir()}
	key := s.Scan().Devices[0].Key
	for _, tc := range []struct {
		name, key string
		id        product.ID
		status    string
		want      string
	}{
		{"product without ROM flashing", key, "usbhost", "", "blankUnsupported"},
		{"unknown product", key, "nope", "", "blankUnsupported"},
		{"unknown port", "serial:other", extspeaker.ID, "", "candidateMissing"},
		{"unverified upgrade", key, extspeaker.ID, pending, "verifyPrevious"},
	} {
		s.state.Upgrade.Status = tc.status
		if err := s.ChooseBlankFirmware(tc.key, tc.id); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v", tc.name, err)
		}
	}
	s.state.Upgrade.Status = ""

	// 烧录失败后保留镜像，可直接重试；空片镜像不得用于普通升级。
	image := &firmware{bytes: []byte{1}, preview: ImagePreview{Bootable: true, BlankFor: extspeaker.ID}}
	s.setPrepared(image)
	for range 2 {
		if err := s.FlashBlank(key, extspeaker.ID, false); !errors.Is(err, opened) {
			t.Fatalf("err = %v", err)
		}
	}
	if s.prepared != image || s.Snapshot().Upgrade.Status != failed {
		t.Fatalf("prepared = %v, upgrade = %+v", s.prepared, s.Snapshot().Upgrade)
	}
}
