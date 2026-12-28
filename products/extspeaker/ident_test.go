package extspeaker

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater"
	"devicetool/core/updater/esprom"
	"devicetool/internal/esptest"
)

func TestProductConfigValidation(t *testing.T) {
	if !ValidSerial("A") || !ValidSerial("0123456789abcdef") {
		t.Fatal("valid serial rejected")
	}
	for _, bad := range []string{"", "0123456789abcdefg", "SPK-1", "SPK.1", "SPK 1"} {
		if ValidSerial(bad) {
			t.Fatalf("invalid serial accepted: %q", bad)
		}
	}
	if !ValidPartNumber("P2-BUZ.1") || !ValidPartNumber("P2-SPK.01-RevA12") {
		t.Fatal("valid part number rejected")
	}
	for _, bad := range []string{"", "P2-SPK.01-RevA123", "P2_BUZ", "P2 BUZ"} {
		if ValidPartNumber(bad) {
			t.Fatalf("invalid part number accepted: %q", bad)
		}
	}
	if !ValidHardwareVersion("V1.0") || !ValidHardwareVersion("V1.2.3.4.5.6.7.8") {
		t.Fatal("valid hw rejected")
	}
	for _, bad := range []string{"", "V1-0", "V1.2.3.4.5.6.7.89"} {
		if ValidHardwareVersion(bad) {
			t.Fatalf("invalid hw accepted: %q", bad)
		}
	}
}

func TestProductConfigCodecAndTelemetry(t *testing.T) {
	full := ProductConfig{
		Provisioned:     true,
		DeviceSerial:    "0123456789ABCDEF",
		HardwareVersion: "V1.2.3.4.5.6.7.8",
		PartNumber:      "P2-BUZ.1234-ABCD",
	}
	req, err := EncodeProductConfigSetRequest(full)
	if err != nil {
		t.Fatal(err)
	}
	if len(req) != 55 || req[0] != 0x83 || req[1] != 0 || req[2] != 16 || req[3] != 16 || req[4] != 0 || req[5] != 0 || req[38] != 16 {
		t.Fatalf("encoded req = %x", req)
	}
	resp := EncodeProductConfigResponse(full)
	if resp[1] != ProductConfigFlagProvisioned {
		t.Fatalf("resp flags = 0x%02x", resp[1])
	}
	got, err := DecodeProductConfig(resp)
	if err != nil || got != full {
		t.Fatalf("decoded = %+v, err = %v", got, err)
	}
	unavail := EncodeProductConfigResponse(ProductConfig{Unavailable: true})
	gotUnavail, err := DecodeProductConfig(unavail)
	if err != nil || !gotUnavail.Unavailable || gotUnavail.Provisioned {
		t.Fatalf("unavail = %+v, err = %v", gotUnavail, err)
	}
	for _, bad := range [][]byte{
		{0x83, 0, 0},
		{0x03, 0, 0, 0, 0, 0, 0},
		{0x83, 0x04, 0, 0, 0, 0, 0},
		{0x83, 0x03, 0, 0, 0, 0, 0},
		{0x83, 0, 0, 0, 1, 0, 0},
	} {
		if _, err := DecodeProductConfig(bad); !errors.Is(err, dbg1.ErrInvalidPayload) {
			t.Fatalf("accepted bad payload %x: %v", bad, err)
		}
	}

	// Telemetry TLV 0x76
	raw := append([]byte{TagProductIdentity, byte(len(resp))}, resp...)
	p := profile{}
	fields, err := p.TelemetryTags().DecodeTLVs(raw)
	if err != nil {
		t.Fatal(err)
	}
	view, extra := p.BuildTelemetrySnapshot(fields)
	tv := view.(*TelemetryView)
	if len(extra) != 0 || tv.ProductConfig == nil || *tv.ProductConfig != full {
		t.Fatalf("telemetry view = %#v, extra = %+v", tv, extra)
	}
}

func TestIdentityActionsAndDescriptor(t *testing.T) {
	regProd, ok := product.Lookup(ID)
	if !ok {
		t.Fatal("product not registered")
	}
	p := regProd.(profile)
	d := p.Descriptor()
	appNoCap := d.VisibleFeatures(product.ModeApp, 0, 0)
	for _, f := range appNoCap {
		if f.Page == "production" {
			t.Fatalf("production visible without cap bit 16: %+v", appNoCap)
		}
	}
	appWithCap := d.VisibleFeatures(product.ModeApp, 0, CapProductConfig)
	var ids []string
	for _, f := range appWithCap {
		if f.Page == "production" {
			ids = append(ids, f.ID)
		}
	}
	if !slices.Equal(ids, []string{"identity", "provision"}) {
		t.Fatalf("production features = %v", ids)
	}
	if info, ok := p.DebugActionInfo("product_config_set"); !ok || info.RequiredDBG1 != CapProductConfig {
		t.Fatalf("action info = %+v, ok=%v", info, ok)
	}
	res, err := p.HandleAction(t.Context(), "product_config_set", map[string]any{
		"device_serial": "SPK0001", "hw_version": "V1.0", "part_number": "P2-BUZ-1",
	}, func(_ context.Context, cmd dbg1.Command, payload []byte) ([]byte, error) {
		if cmd != CmdProductConfigSet {
			t.Fatalf("cmd = 0x%02x", cmd)
		}
		cfg, err := DecodeProductConfig(payload)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Provisioned = true
		return EncodeProductConfigResponse(cfg), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := res.(product.ProductIdentity)
	if !got.Provisioned || got.DeviceSerial != "SPK0001" || got.PartNumber != "P2-BUZ-1" || got.HardwareVersion != "V1.0" {
		t.Fatalf("identity = %+v", got)
	}
	if _, err := p.HandleAction(t.Context(), "product_config_set", map[string]any{
		"device_serial": "BAD-SN", "hw_version": "V1.0", "part_number": "P2-BUZ-1",
	}, func(context.Context, dbg1.Command, []byte) ([]byte, error) {
		t.Fatal("should not send invalid request")
		return nil, nil
	}); err == nil || !strings.Contains(err.Error(), "speakerSerialFormat") {
		t.Fatalf("err = %v", err)
	}
}

func TestFlashFirmware8MBAndOtadata(t *testing.T) {
	makeApp := func(size int) []byte { return esptest.App("1.0.0", "external_speak", make([]byte, size)) }
	p := profile{}
	// 5 MB app 在 8 MB flash 下允许，9 MB 拒绝
	if _, err := p.InspectFirmware(makeApp(5 * 1024 * 1024)); err != nil {
		t.Fatalf("5 MB app rejected: %v", err)
	}
	if _, err := p.InspectFirmware(makeApp(int(FlashSize))); err == nil {
		t.Fatal("oversized app at 0x10000 accepted")
	}

	runFlash := func(img []byte) (flashSize uint32, offsets []uint32, regions map[uint32][]byte) {
		tr := fake.New(transport.Info{BaudRate: esprom.BootBaud})
		regions = map[uint32][]byte{}
		var base uint32
		tr.SetResponder(func(frame []byte) []fake.Step {
			d := esprom.SLIPDecoder{}
			pkt := d.Feed(frame)[0]
			op, data := pkt[1], pkt[8:]
			var body []byte
			switch op {
			case esprom.OpSPISetParams:
				flashSize = binary.LittleEndian.Uint32(data[4:8])
			case esprom.OpFlashBegin, esprom.OpFlashDeflBegin:
				base = binary.LittleEndian.Uint32(data[12:16])
				offsets = append(offsets, base)
			case esprom.OpFlashData, esprom.OpFlashDeflData:
				regions[base] = append(regions[base], data[16:]...)
			case esprom.OpSPIFlashMD5:
				region := regions[binary.LittleEndian.Uint32(data)]
				if z, err := zlib.NewReader(bytes.NewReader(region)); err == nil {
					if region, err = io.ReadAll(z); err != nil {
						t.Fatal(err)
					}
				}
				body = fmt.Appendf(nil, "%x", md5.Sum(region))
			}
			var value uint32
			if op == esprom.OpReadReg {
				value = esptest.Register(binary.LittleEndian.Uint32(data))
			}
			resp := binary.LittleEndian.AppendUint16([]byte{1, op}, uint16(len(body)+4))
			resp = binary.LittleEndian.AppendUint32(resp, value)
			resp = append(resp, body...)
			resp = append(resp, 0, 0, 0, 0)
			return []fake.Step{{Data: esprom.EncodeSLIP(resp)}}
		})
		if err := p.FlashFirmware(t.Context(), tr, img, updater.FlashOptions{BaudRate: esprom.BootBaud}); err != nil {
			t.Fatal(err)
		}
		return flashSize, offsets, regions
	}

	// 纯 app 镜像：8 MB + 清空 otadata (0xD000, 0x2000 字节全 0xFF)
	app := makeApp(0x1000)
	fs, offsets, regions := runFlash(app)
	if fs != 8*1024*1024 || !slices.Equal(offsets, []uint32{0xD000, 0x10000}) {
		t.Fatalf("app flash size=%d offsets=%x", fs, offsets)
	}
	if len(regions) != 2 || !bytes.Equal(regions[0xD000], bytes.Repeat([]byte{0xFF}, 0x2000)) {
		t.Fatalf("otadata clear mismatch")
	}

	// 合并镜像：8 MB + 原样写，不清 otadata；整片填充的部分不写，fctry 等分区得以保留
	merged := esptest.Merged(makeApp(0x120), esptest.SpeakerPartitions())
	padded := append(slices.Clone(merged), bytes.Repeat([]byte{0xFF}, int(FlashSize)-len(merged))...)
	fs, offsets, regions = runFlash(padded)
	if fs != 8*1024*1024 || !slices.Equal(offsets, []uint32{0}) {
		t.Fatalf("merged flash size=%d offsets=%x", fs, offsets)
	}
	z, err := zlib.NewReader(bytes.NewReader(regions[0]))
	if err != nil {
		t.Fatal(err)
	}
	if written, err := io.ReadAll(z); err != nil || !bytes.Equal(written, esprom.TrimErased(padded)) || len(written) >= 0x20000 {
		t.Fatalf("merged write length = %d, err = %v", len(written), err)
	}
}
