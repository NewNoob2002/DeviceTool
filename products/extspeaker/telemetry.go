package extspeaker

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"unicode/utf8"

	"devicetool/core/protocol/dbg1"
)

const (
	TagSpeakerState    = 0x70
	TagPowerStatus     = 0x71
	TagBTIdentity      = 0x72
	TagBTLink          = 0x73
	TagFirmwareVersion = 0x74
	TagScanState       = 0x75
	TagProductIdentity = 0x76
)

type SpeakerState struct {
	Mode, Tone, TestTone, Volume uint8
	AudioReady                   bool
}

type PowerStatus struct {
	OnMv, BatteryMv      int32
	BatteryPct           uint8
	USBPresent, Charging bool
}

type BTIdentity struct {
	LocalMAC, Name string
}

type BTLinkStatus struct {
	SPPConnected                   bool
	ReconnectState                 uint8
	HasTarget, SeenStatus          bool
	TargetMAC                      string
	Attempts, SDPQueries, Failures uint32
	Connects, Disconnects          uint32
	NextAttemptMs, LastStatusAgeMs uint32
	ControlDrops                   uint32
}

type ScanState struct {
	Scanning    bool
	ResultCount uint8
}

type TelemetryView struct {
	Speaker         *SpeakerState
	Power           *PowerStatus
	Identity        *BTIdentity
	Link            *BTLinkStatus
	FirmwareVersion string
	Scan            *ScanState
	ProductConfig   *ProductConfig
}

var telemetryTags = newTelemetryTags()

func newTelemetryTags() *dbg1.TagTable {
	tags := dbg1.NewTagTable()
	tags.Register(TagSpeakerState, "speaker_state", func(v []byte) (any, error) {
		if len(v) != 5 {
			return nil, tagError(TagSpeakerState, len(v))
		}
		return &SpeakerState{Mode: v[0], Tone: v[1], TestTone: v[2], Volume: v[3], AudioReady: v[4] != 0}, nil
	})
	tags.Register(TagPowerStatus, "power_status", func(v []byte) (any, error) {
		if len(v) != 10 {
			return nil, tagError(TagPowerStatus, len(v))
		}
		return &PowerStatus{
			OnMv: int32(binary.LittleEndian.Uint32(v)), BatteryMv: int32(binary.LittleEndian.Uint32(v[4:])),
			BatteryPct: v[8], USBPresent: v[9]&1 != 0, Charging: v[9]&2 != 0,
		}, nil
	})
	tags.Register(TagBTIdentity, "bt_identity", func(v []byte) (any, error) {
		if len(v) < 7 || len(v) != 7+int(v[6]) || !utf8.Valid(v[7:]) {
			return nil, tagError(TagBTIdentity, len(v))
		}
		return &BTIdentity{LocalMAC: formatMAC(v[:6]), Name: string(v[7:])}, nil
	})
	tags.Register(TagBTLink, "bt_link", func(v []byte) (any, error) {
		if len(v) != 44 {
			return nil, tagError(TagBTLink, len(v))
		}
		u32 := binary.LittleEndian.Uint32
		return &BTLinkStatus{
			SPPConnected: v[0] != 0, ReconnectState: v[1], HasTarget: v[2] != 0, SeenStatus: v[3] != 0,
			TargetMAC: formatMAC(v[4:10]), Attempts: u32(v[12:]), SDPQueries: u32(v[16:]), Failures: u32(v[20:]),
			Connects: u32(v[24:]), Disconnects: u32(v[28:]), NextAttemptMs: u32(v[32:]),
			LastStatusAgeMs: u32(v[36:]), ControlDrops: u32(v[40:]),
		}, nil
	})
	tags.Register(TagFirmwareVersion, "firmware_version", func(v []byte) (any, error) {
		if len(v) == 0 || len(v) != 1+int(v[0]) {
			return nil, tagError(TagFirmwareVersion, len(v))
		}
		for _, b := range v[1:] {
			if b > 0x7f {
				return nil, fmt.Errorf("%w: invalid firmware version", dbg1.ErrInvalidPayload)
			}
		}
		return string(v[1:]), nil
	})
	tags.Register(TagScanState, "scan_state", func(v []byte) (any, error) {
		if len(v) != 2 {
			return nil, tagError(TagScanState, len(v))
		}
		return &ScanState{Scanning: v[0] != 0, ResultCount: v[1]}, nil
	})
	tags.Register(TagProductIdentity, "product_identity", func(v []byte) (any, error) {
		cfg, err := DecodeProductConfig(v)
		if err != nil {
			return nil, err
		}
		return &cfg, nil
	})
	return tags
}

func formatMAC(mac []byte) string { return strings.ToUpper(net.HardwareAddr(mac).String()) }

func tagError(tag uint8, size int) error {
	return fmt.Errorf("%w: tag 0x%02x len %d", dbg1.ErrInvalidPayload, tag, size)
}

func (profile) BuildTelemetrySnapshot(fields []dbg1.TLV) (any, []dbg1.TLV) {
	var view TelemetryView
	var remaining []dbg1.TLV
	for _, f := range fields {
		switch v := f.Value.(type) {
		case *SpeakerState:
			view.Speaker = v
		case *PowerStatus:
			view.Power = v
		case *BTIdentity:
			view.Identity = v
		case *BTLinkStatus:
			view.Link = v
		case *ScanState:
			view.Scan = v
		case *ProductConfig:
			view.ProductConfig = v
		case string:
			if f.Tag == TagFirmwareVersion {
				view.FirmwareVersion = v
			} else {
				remaining = append(remaining, f)
			}
		default:
			remaining = append(remaining, f)
		}
	}
	return &view, remaining
}

func (profile) TelemetryIdentity(fields []dbg1.TLV) string {
	for _, f := range fields {
		if v, ok := f.Value.(*BTIdentity); ok {
			if _, err := parseMAC(v.LocalMAC); err == nil {
				return v.LocalMAC
			}
		}
	}
	return ""
}
