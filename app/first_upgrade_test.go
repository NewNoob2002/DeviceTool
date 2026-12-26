package app

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"testing"

	"devicetool/core"
	"devicetool/core/framing"
	"devicetool/core/image"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
)

// 空白 SLAM 写号前以芯片 UID 枚举，写号后要到复位才改用产品序列号。
// 首次升级必须按产品序列号等待设备重连，否则会一直找旧 UID 直到超时。
func TestFirstUpgradeAfterProvisionReconnects(t *testing.T) {
	encoded, err := os.ReadFile("../core/image/testdata/compatible.hex")
	if err != nil {
		t.Fatal(err)
	}
	data, err := hex.DecodeString(string(bytes.TrimSpace(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := image.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	meta := parsed.Meta
	const uid, serial = "HC32F460-0011", "SLAM0001"

	for _, reopen := range []bool{false, true} {
		name := "same connection"
		if reopen {
			name = "reopened before reset" // 写号后重启上位机，设备未复位
		}
		t.Run(name, func(t *testing.T) {
			var config fwup.ProductConfig
			var version fwup.Version
			var backend *upgradeBackend
			backend = &upgradeBackend{
				candidate: core.Candidate{Product: testUSBProductID, Mode: product.ModeBoot, SerialNumber: uid, VID: 0xcafe, PID: 1},
				open: func() transport.Transport {
					c := backend.candidate
					tr := fake.New(transport.Info{Kind: transport.KindUSB, VID: c.VID, PID: c.PID, SerialNumber: c.SerialNumber})
					tr.SetResponder(func(raw []byte) []fake.Step {
						if req, err := dbg1.DecodeFrame(raw); err == nil {
							return makeDBG1Reply(t, req, dbg1.StatusUnknownCommand, nil)
						}
						req, err := fwup.DecodeFrame(raw)
						if err != nil {
							return []fake.Step{{Err: err}}
						}
						var body []byte
						switch req.Command {
						case fwup.CmdHello:
							caps := fwup.CapProductConfig | fwup.CapReboot
							if c.Mode == product.ModeBoot {
								caps |= fwup.CapBootInstallMask
							}
							body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload, Capabilities: caps})
						case fwup.CmdProductConfigSet:
							config = fwup.ProductConfig{Provisioned: true, DeviceSerial: serial, HardwareVersion: "1.0", ApplicationPID: 2}
							body = fwup.EncodeProductConfigResponse(config)
						case fwup.CmdProductConfigGet:
							body = fwup.EncodeProductConfigResponse(config)
						case fwup.CmdDeviceInfo:
							body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
								HardwareID: meta.HardwareID, BoardID: meta.BoardID, BoardRevision: meta.BoardRevision,
								ImageCapacity: 196608, ApplicationVersion: version,
							})
						case fwup.CmdData:
							body = binary.LittleEndian.AppendUint32(nil, binary.LittleEndian.Uint32(req.Payload)+uint32(len(req.Payload)-4))
						case fwup.CmdEnd:
							body = binary.LittleEndian.AppendUint32(nil, uint32(len(data)))
							body = binary.LittleEndian.AppendUint32(body, framing.CRC32(data))
						case fwup.CmdCommit:
							version = meta.Version
							backend.candidate.Mode, backend.candidate.PID = product.ModeApp, 2
							backend.candidate.SerialNumber = config.DeviceSerial
						}
						response, err := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusOK, body)
						if err != nil {
							return []fake.Step{{Err: err}}
						}
						wire, err := response.Encode()
						return []fake.Step{{Data: wire, Err: err}}
					})
					return tr
				},
			}
			s := &Service{client: core.New(backend, nil), ctx: t.Context(), guardDir: t.TempDir()}
			t.Cleanup(func() { _ = s.detach() })
			connect := func() {
				if err := s.Connect(s.Scan().Devices[0].Key, 0, false); err != nil {
					t.Fatal(err)
				}
			}
			connect()
			if got := s.conn.Device().SerialNumber; got != uid {
				t.Fatalf("写号前序列号 = %q，期望 %q", got, uid)
			}
			if _, err := s.Provision(serial, "1.0", 2); err != nil {
				t.Fatal(err)
			}
			if reopen {
				if err := s.Disconnect(); err != nil {
					t.Fatal(err)
				}
				connect()
			}
			if got := s.Snapshot().Device.SerialNumber; got != serial {
				t.Fatalf("写号后序列号 = %q，期望 %q", got, serial)
			}
			s.prepared = &firmware{bytes: data, preview: ImagePreview{Size: len(data), Version: meta.Version.String(),
				HardwareID: meta.HardwareID, BoardID: meta.BoardID, BoardRevision: meta.BoardRevision}}
			if err := s.Install(); err != nil {
				t.Fatal(err)
			}
			got := s.Snapshot()
			if got.Upgrade.Status != verified || got.Device == nil || got.Device.Mode != product.ModeApp {
				t.Fatalf("升级后 status=%s device=%+v message=%s", got.Upgrade.Status, got.Device, plainMessage(got.Upgrade.Message))
			}
		})
	}
}
