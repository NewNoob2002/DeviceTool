package fwup

import (
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hc32-proj/devicetool/core/framing"
)

// TestGoldenVectors 验证编码与解码完全匹配 SLAM 权威测试向量：
// 来源：HC32F460xE_MCUBoot_SLAM/Tests/Protocol/golden_vectors.csv
func TestGoldenVectors(t *testing.T) {
	path := filepath.Join("testdata", "golden_vectors.csv")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()

	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("read csv: %v", err)
	}
	if len(rows) < 2 {
		t.Fatalf("expected header and vectors, got %d rows", len(rows))
	}

	for i, row := range rows[1:] {
		if len(row) != 8 {
			t.Fatalf("row %d: expected 8 columns, got %d", i+1, len(row))
		}
		name := row[0]
		major := mustParseUint8(t, name, row[1], 10)
		minor := mustParseUint8(t, name, row[2], 10)
		cmd := Command(mustParseUint8(t, name, row[3], 0))
		flags := mustParseUint8(t, name, row[4], 0)
		seq64, err := strconv.ParseUint(row[5], 10, 32)
		if err != nil {
			t.Fatalf("%s sequence: %v", name, err)
		}
		seq := uint32(seq64)
		payload, err := hex.DecodeString(row[6])
		if err != nil {
			t.Fatalf("%s payload hex: %v", name, err)
		}
		wantFrame, err := hex.DecodeString(row[7])
		if err != nil {
			t.Fatalf("%s frame hex: %v", name, err)
		}

		// 1. 解码 golden frame 并比对所有字段。
		decoded, err := DecodeFrame(wantFrame)
		if err != nil {
			t.Fatalf("%s DecodeFrame: %v", name, err)
		}
		if decoded.Major != major || decoded.Minor != minor || decoded.Command != cmd ||
			decoded.Flags != flags || decoded.Sequence != seq || !bytes.Equal(decoded.Payload, payload) {
			t.Fatalf("%s decoded mismatch: got %+v", name, decoded)
		}

		// 2. 编码回字节流并与 golden_vectors.csv 完全一致。
		encoded, err := decoded.Encode()
		if err != nil {
			t.Fatalf("%s Encode: %v", name, err)
		}
		if !bytes.Equal(encoded, wantFrame) {
			t.Fatalf("%s Encode mismatch:\ngot  %x\nwant %x", name, encoded, wantFrame)
		}

		// 3. 验证通过流式 framing.Parser 也能无损还原。
		p := framing.NewParser(framing.Options{EnableFWUP: true})
		parsed := p.Feed(wantFrame)
		if len(parsed) != 1 {
			t.Fatalf("%s framing returned %d frames", name, len(parsed))
		}
		converted, err := FromFraming(parsed[0])
		if err != nil {
			t.Fatalf("%s FromFraming: %v", name, err)
		}
		if converted.Major != major || converted.Minor != minor || converted.Command != cmd ||
			converted.Flags != flags || converted.Sequence != seq || !bytes.Equal(converted.Payload, payload) {
			t.Fatalf("%s FromFraming mismatch: %+v", name, converted)
		}
	}
}

func TestTypedPayloadCodecs(t *testing.T) {
	helloBody := EncodeHelloResponse(HelloResponse{
		MaxPayload:       512,
		Capabilities:     CapBootInstallMask | CapProductConfig | CapReboot | CapSlotInfo,
		SessionTimeoutMs: 5000,
	})
	hello, err := DecodeHelloResponse(helloBody)
	if err != nil {
		t.Fatalf("DecodeHelloResponse: %v", err)
	}
	if !hello.IsBootRecovery() || !hello.HasCapability(CapSlotInfo) || hello.SessionTimeoutMs != 5000 {
		t.Fatalf("unexpected hello: %+v", hello)
	}

	devBody := EncodeDeviceInfoResponse(DeviceInfoResponse{
		BoardRevision:      2,
		HardwareID:         0x4600,
		BoardID:            1,
		ImageCapacity:      0x32000,
		WriteAlignment:     4,
		EraseAlignment:     0x2000,
		ApplicationVersion: Version{Major: 1, Minor: 2, Revision: 3, Build: 45},
		BootloaderVersion:  Version{Major: 1, Minor: 0, Revision: 0, Build: 1},
	})
	dev, err := DecodeDeviceInfoResponse(devBody)
	if err != nil {
		t.Fatalf("DecodeDeviceInfoResponse: %v", err)
	}
	if dev.ApplicationVersion.String() != "1.2.3+45" || dev.ImageCapacity != 0x32000 {
		t.Fatalf("unexpected device info: %+v", dev)
	}

	cfgReq, err := EncodeProductConfigSetRequest(ProductConfig{
		ApplicationPID:  0x0002,
		DeviceSerial:    "HC32F460SN001",
		HardwareVersion: "1.0.2",
	})
	if err != nil {
		t.Fatalf("EncodeProductConfigSetRequest: %v", err)
	}
	if len(cfgReq) != 6+len("HC32F460SN001")+len("1.0.2") {
		t.Fatalf("unexpected cfgReq len: %d", len(cfgReq))
	}

	cfgRespBytes := EncodeProductConfigResponse(ProductConfig{
		Provisioned:     true,
		ApplicationPID:  0x0002,
		DeviceSerial:    "HC32F460SN001",
		HardwareVersion: "1.0.2",
	})
	cfg, err := DecodeProductConfig(cfgRespBytes)
	if err != nil {
		t.Fatalf("DecodeProductConfig: %v", err)
	}
	if !cfg.Provisioned || cfg.DeviceSerial != "HC32F460SN001" || cfg.ApplicationPID != 0x0002 {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}

	beginReq := BeginRequest{
		ImageSize:     0x2d57,
		ImageCRC32:    0x89abcdef,
		HardwareID:    0x4600,
		BoardID:       1,
		BoardRevision: 2,
		Version:       Version{Major: 2, Minor: 1, Revision: 1},
	}
	decBegin, err := DecodeBeginRequest(beginReq.Encode())
	if err != nil {
		t.Fatalf("DecodeBeginRequest: %v", err)
	}
	if decBegin != beginReq {
		t.Fatalf("begin mismatch: got %+v, want %+v", decBegin, beginReq)
	}

	slotBody := EncodeSlotInfoResponse(SlotInfoResponse{
		Primary: SlotRecord{
			State:                1,
			ValidFlags:           0x07,
			SwapMagic:            1,
			ImageOK:              1,
			CopyDone:             1,
			Version:              Version{Major: 1, Minor: 2, Revision: 0},
			ImageSize:            0x8000,
			HeaderAndProtTLVSize: 0x220,
			ImageHashPrefix:      [4]byte{0x11, 0x22, 0x33, 0x44},
		},
	})
	slotInfo, err := DecodeSlotInfoResponse(slotBody)
	if err != nil {
		t.Fatalf("DecodeSlotInfoResponse: %v", err)
	}
	if slotInfo.Primary.State != 1 || slotInfo.Primary.ValidFlags != 0x07 || slotInfo.Primary.Version.String() != "1.2.0" ||
		slotInfo.Primary.ImageHashPrefix != [4]byte{0x11, 0x22, 0x33, 0x44} || slotInfo.Secondary.State != 0 {
		t.Fatalf("unexpected slotInfo: %+v", slotInfo)
	}
}

func TestDecodeResponseErrors(t *testing.T) {
	errResp, err := NewResponse(CmdBegin, 2, StatusImageTooLarge, nil)
	if err != nil {
		t.Fatalf("NewResponse: %v", err)
	}
	status, body, err := DecodeResponse(errResp)
	if err != nil {
		t.Fatalf("DecodeResponse: %v", err)
	}
	if status != StatusImageTooLarge || len(body) != 0 {
		t.Fatalf("unexpected status=%s body=%x", status, body)
	}
	if StatusBadSequence.AdvancesSequence() || StatusBadFrame.AdvancesSequence() ||
		StatusIncompatibleVersion.AdvancesSequence() || StatusInvalidState.AdvancesSequence() {
		t.Fatalf("protocol/sequence errors must not advance sequence")
	}
	if !StatusImageTooLarge.AdvancesSequence() || !StatusOK.AdvancesSequence() {
		t.Fatalf("semantic/OK statuses must advance sequence")
	}
}

func mustParseUint8(t *testing.T, name, s string, base int) uint8 {
	t.Helper()
	s = strings.TrimSpace(s)
	v, err := strconv.ParseUint(s, base, 8)
	if err != nil {
		t.Fatalf("%s parse uint8 %q: %v", name, s, err)
	}
	return uint8(v)
}
