package app

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"devicetool/core"
	"devicetool/core/framing"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/internal/esptest"
	"devicetool/products/extspeaker"
)

// 固件支持 OTA 时，正常升级不得进入 ROM 下载模式，也不得发送引导程序和用户数据。
func TestInstallUsesOTAWhenSupported(t *testing.T) {
	appImage := esptest.App("2.5.0", "external_speak", nil)
	path := filepath.Join(t.TempDir(), "speaker_merged.bin")
	if err := os.WriteFile(path, esptest.Merged(appImage, esptest.SpeakerPartitions()), 0600); err != nil {
		t.Fatal(err)
	}
	hello, err := dbg1.EncodeHelloInfo(dbg1.HelloInfo{
		Major: dbg1.VersionMajor, Minor: dbg1.VersionMinor, MaxPayload: dbg1.MaxPayload,
		Capabilities: extspeaker.CapFirmwareSlots | extspeaker.CapOTA, ProductID: string(extspeaker.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	candidate := core.Candidate{Product: extspeaker.ID, Port: "fake-serial", Transport: transport.KindSerial, SerialNumber: "SPK1"}
	var opened []*fake.Transport
	var beginSize uint32
	b := directUpgradeBackend{candidate: candidate, open: func(core.Candidate, framing.Kind, int) (transport.Transport, error) {
		tr := fake.New(transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
		opened = append(opened, tr)
		tr.SetResponder(func(raw []byte) []fake.Step {
			req, err := dbg1.DecodeFrame(raw)
			if err != nil {
				return []fake.Step{{Err: err}}
			}
			switch req.Command {
			case extspeaker.CmdFirmwareSlotsGet:
				return makeDBG1Reply(t, req, dbg1.StatusOK, append([]byte{1, 0, 2, 1, 5}, "2.4.0\x00\x00"...))
			case extspeaker.CmdOTABegin:
				beginSize = binary.LittleEndian.Uint32(req.Payload[4:])
				return makeDBG1Reply(t, req, dbg1.StatusStorageError, nil)
			}
			return makeDBG1Reply(t, req, dbg1.StatusOK, hello)
		})
		return tr, nil
	}}
	s := &Service{client: core.New(b, nil), ctx: t.Context(), guardDir: t.TempDir(),
		chooseFirmwareFile: func(_, _ string) (string, error) { return path, nil }}
	t.Cleanup(func() { _ = s.detach() })
	if err := s.Connect(s.Scan().Devices[0].Key, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := s.ChooseFirmware(); err != nil {
		t.Fatal(err)
	}
	snap := s.Snapshot()
	if !snap.Device.OTA || !snap.Image.OTA || len(snap.Image.ErasedData) != 0 {
		t.Fatalf("device OTA = %v, image = %+v", snap.Device.OTA, snap.Image)
	}
	if err := s.Install(); err == nil {
		t.Fatal("device rejection was ignored")
	}
	u := s.Snapshot().Upgrade
	if beginSize != uint32(len(appImage)) || !u.OTA || u.Status != failed || !strings.Contains(u.Message, "backend.upgrade.otaFailed") {
		t.Fatalf("OTA size = %d, want %d; upgrade = %+v", beginSize, len(appImage), u)
	}
	if last := opened[len(opened)-1]; len(last.ModemChanges()) != 0 {
		t.Fatal("OTA reset the device through DTR/RTS")
	}
}
