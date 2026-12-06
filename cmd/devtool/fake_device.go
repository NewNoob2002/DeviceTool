package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"sync"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/fake"
)

type fakeBootBackend struct{}

func (fakeBootBackend) Discover(context.Context) ([]core.Candidate, error) {
	return []core.Candidate{{Product: product.SLAM, Mode: product.ModeBoot}}, nil
}

func (fakeBootBackend) Open(context.Context, core.Candidate, framing.Kind, int) (transport.Transport, error) {
	return newFakeBootTransport(), nil
}

// newFakeBootTransport 构建内建的模拟 Boot Recovery 传输，供 CLI `--transport fake` 联调与单测使用。
func newFakeBootTransport() *fake.Transport {
	state := &fakeDeviceState{
		hardwareID:  0x00004600,
		boardID:     1,
		boardRev:    2,
		capacity:    0x32000,
		appVersion:  fwup.Version{Major: 1, Minor: 0, Revision: 0},
		bootVersion: fwup.Version{Major: 1, Minor: 0, Revision: 1},
		cfg: fwup.ProductConfig{
			Provisioned:     true,
			ApplicationPID:  0x0002,
			DeviceSerial:    "HC32F460FAKE001",
			HardwareVersion: "1.0",
		},
		slots: fwup.SlotInfoResponse{
			Primary: fwup.SlotRecord{
				State:                1,
				ValidFlags:           0x07,
				SwapMagic:            1,
				ImageOK:              1,
				CopyDone:             1,
				Version:              fwup.Version{Major: 1, Minor: 0, Revision: 0},
				ImageSize:            0x8000,
				HeaderAndProtTLVSize: 0x220,
				ImageHashPrefix:      [4]byte{0xDE, 0xAD, 0xBE, 0xEF},
			},
			Secondary: fwup.SlotRecord{
				State: 0,
			},
		},
	}
	tr := fake.New(transport.Info{
		Kind:         transport.KindFake,
		Name:         "fake-boot",
		SerialNumber: state.cfg.DeviceSerial,
		VID:          0xCAFE,
		PID:          0x0001,
	})
	tr.SetResponder(func(tx []byte) []fake.Step {
		resp := state.handle(tx)
		if len(resp) == 0 {
			return nil
		}
		return []fake.Step{{Data: resp}}
	})
	return tr
}

type fakeDeviceState struct {
	mu          sync.Mutex
	hardwareID  uint32
	boardID     uint32
	boardRev    uint16
	capacity    uint32
	appVersion  fwup.Version
	bootVersion fwup.Version
	cfg         fwup.ProductConfig
	slots       fwup.SlotInfoResponse

	expectedSeq uint32
	sessionOpen bool
	imageSize   uint32
	imageCRC    uint32
	received    []byte
	verified    bool
	lastReq     []byte
	lastResp    []byte
}

func (d *fakeDeviceState) handle(tx []byte) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.lastReq) > 0 && bytes.Equal(tx, d.lastReq) {
		return append([]byte(nil), d.lastResp...)
	}
	req, err := fwup.DecodeFrame(tx)
	if err != nil {
		return nil
	}
	if !d.sessionOpen && req.Command != fwup.CmdHello {
		resp, _ := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusInvalidState, nil)
		b, _ := resp.Encode()
		return b
	}
	if (req.Command == fwup.CmdHello && d.sessionOpen) || req.Sequence != d.expectedSeq {
		resp, _ := fwup.NewResponse(req.Command, req.Sequence, fwup.StatusBadSequence, nil)
		b, _ := resp.Encode()
		return b
	}

	var status fwup.Status
	var body []byte

	switch req.Command {
	case fwup.CmdHello:
		d.sessionOpen = true
		body = fwup.EncodeHelloResponse(fwup.HelloResponse{
			MaxPayload:       fwup.MaxPayload,
			Capabilities:     fwup.CapBootInstallMask | fwup.CapProductConfig | fwup.CapReboot | fwup.CapSlotInfo,
			SessionTimeoutMs: 5000,
		})
	case fwup.CmdDeviceInfo:
		body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{
			BoardRevision:      d.boardRev,
			HardwareID:         d.hardwareID,
			BoardID:            d.boardID,
			ImageCapacity:      d.capacity,
			WriteAlignment:     4,
			EraseAlignment:     0x2000,
			ApplicationVersion: d.appVersion,
			BootloaderVersion:  d.bootVersion,
		})
	case fwup.CmdProductConfigGet:
		body = fwup.EncodeProductConfigResponse(d.cfg)
	case fwup.CmdProductConfigSet:
		// 与 SLAM manager.c handle_product_config_set 一致：已配置即锁定，只能写一次。
		if d.cfg.Provisioned {
			status = fwup.StatusInvalidState
			break
		}
		p := req.Payload
		if len(p) < 6 || p[0] != fwup.ProductConfigFormatVersion || p[1] != 0 || len(p) != 6+int(p[2])+int(p[3]) {
			status = fwup.StatusInvalidArgument
			break
		}
		cfg := fwup.ProductConfig{
			Provisioned:     true,
			ApplicationPID:  binary.LittleEndian.Uint16(p[4:6]),
			DeviceSerial:    string(p[6 : 6+int(p[2])]),
			HardwareVersion: string(p[6+int(p[2]):]),
		}
		if !fwup.ValidDeviceSerial(cfg.DeviceSerial) || !fwup.ValidHardwareVersion(cfg.HardwareVersion) {
			status = fwup.StatusInvalidArgument
			break
		}
		d.cfg = cfg
		body = fwup.EncodeProductConfigResponse(d.cfg)
	case fwup.CmdSlotInfo:
		body = fwup.EncodeSlotInfoResponse(d.slots)
	case fwup.CmdBegin:
		meta, err := fwup.DecodeBeginRequest(req.Payload)
		if err != nil {
			status = fwup.StatusBadFrame
		} else {
			d.imageSize = meta.ImageSize
			d.imageCRC = meta.ImageCRC32
			d.received = d.received[:0]
			d.verified = false
		}
	case fwup.CmdData:
		off := binary.LittleEndian.Uint32(req.Payload[0:4])
		if int(off) != len(d.received) {
			status = fwup.StatusOffsetMismatch
		} else {
			d.received = append(d.received, req.Payload[4:]...)
			body = make([]byte, 4)
			binary.LittleEndian.PutUint32(body, uint32(len(d.received)))
		}
	case fwup.CmdEnd:
		crc := framing.CRC32(d.received)
		if uint32(len(d.received)) != d.imageSize || crc != d.imageCRC {
			status = fwup.StatusVerifyError
		} else {
			d.verified = true
			body = make([]byte, 8)
			binary.LittleEndian.PutUint32(body[0:4], d.imageSize)
			binary.LittleEndian.PutUint32(body[4:8], crc)
		}
	case fwup.CmdCommit:
		if !d.verified {
			status = fwup.StatusInvalidState
		} else {
			d.sessionOpen = false
			d.expectedSeq = 0
		}
	case fwup.CmdAbort:
		d.sessionOpen = false
		d.expectedSeq = 0
	default:
		status = fwup.StatusUnsupportedCommand
	}

	respFrame, _ := fwup.NewResponse(req.Command, req.Sequence, status, body)
	encoded, _ := respFrame.Encode()
	if d.sessionOpen && (status.AdvancesSequence() || status == fwup.StatusInvalidState) {
		d.expectedSeq++
	}
	d.lastReq = append([]byte(nil), tx...)
	d.lastResp = append([]byte(nil), encoded...)
	return encoded
}
