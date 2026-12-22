package extspeaker

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

const (
	CmdBTScanStart   dbg1.Command = 0x50
	CmdBTScanStop    dbg1.Command = 0x51
	CmdBTScanResults dbg1.Command = 0x52
	CmdBTPair        dbg1.Command = 0x53
	CmdBTUnpair      dbg1.Command = 0x54
	CmdTestTone      dbg1.Command = 0x55
	CmdPowerOff      dbg1.Command = 0x56

	volumeKey            = 1
	maxVolume            = 100
	chargerRegisterCount = 0x0c
)

type ScannedDevice struct {
	MAC  string
	RSSI int
	Name string
}

type ScanResults struct {
	Scanning bool
	Devices  []ScannedDevice
}

func (profile) DebugActionInfo(action string) (product.ActionInfo, bool) {
	switch action {
	case "bt_scan_start", "bt_scan_stop", "bt_scan_results", "bt_pair", "bt_unpair", "test_tone", "power_off":
		return product.ActionInfo{RequiredDBG1: dbg1.CapTelemetry}, true
	case "set_volume":
		return product.ActionInfo{RequiredDBG1: dbg1.CapConfig}, true
	case "product_config_get", "product_config_set":
		return product.ActionInfo{RequiredDBG1: CapProductConfig}, true
	default:
		return product.ActionInfo{}, false
	}
}

func (profile) EncodeDebugConfigSet(key uint16, value int32) ([]byte, error) {
	if key == volumeKey && (value < 0 || value > maxVolume) {
		return nil, actionError("backend.debug.actionRange", map[string]any{"arg": "audio.volume", "min": 0, "max": maxVolume})
	}
	return dbg1.EncodeConfigSet(key, value), nil
}

func (profile) EncodeDebugRegisterRead(device, start, length uint8) ([]byte, error) {
	if device != 0 || length == 0 || int(start)+int(length) > chargerRegisterCount {
		return nil, actionError("backend.speaker.chargerRegisterRange", nil)
	}
	return dbg1.EncodeRegRead(device, start, length)
}

// DebugDeviceErrorMessage 补充 ExtSpeaker 的 DEVICE_ERROR (7) 命令语义。
func (profile) DebugDeviceErrorMessage(cmd dbg1.Command) string {
	switch cmd {
	case dbg1.CmdConfigSet, dbg1.CmdConfigReset, CmdBTScanStop, CmdBTPair, CmdBTUnpair:
		return "backend.speaker.normalModeRequired"
	case CmdTestTone:
		return "backend.speaker.testToneRejected"
	case CmdBTScanStart:
		return "backend.speaker.scanStartRejected"
	case dbg1.CmdRegRead:
		return "backend.speaker.chargerReadFailed"
	case CmdProductConfigSet:
		return "backend.speaker.productConfigRejected"
	default:
		return ""
	}
}

func (profile) HandleAction(ctx context.Context, action string, args map[string]any, call product.DebugRequester) (any, error) {
	switch action {
	case "bt_scan_start":
		duration := byte(8)
		if v, ok := args["duration_s"]; ok {
			var err error
			duration, err = actionNumber(v, "duration_s", 2, 15)
			if err != nil {
				return nil, err
			}
		}
		return call(ctx, CmdBTScanStart, []byte{duration})
	case "bt_scan_stop":
		return call(ctx, CmdBTScanStop, nil)
	case "bt_scan_results":
		return scanResults(ctx, call)
	case "bt_pair":
		mac, _ := args["mac"].(string)
		data, err := parseMAC(mac)
		if err != nil {
			return nil, actionError("backend.debug.actionMAC", nil)
		}
		return call(ctx, CmdBTPair, data)
	case "bt_unpair":
		return call(ctx, CmdBTUnpair, nil)
	case "test_tone":
		tone, err := actionNumber(args["tone"], "tone", 0, 4)
		if err != nil {
			return nil, err
		}
		return call(ctx, CmdTestTone, []byte{tone})
	case "power_off":
		return call(ctx, CmdPowerOff, nil)
	case "set_volume":
		volume, err := actionNumber(args["volume"], "volume", 0, maxVolume)
		if err != nil {
			return nil, err
		}
		body, err := call(ctx, dbg1.CmdConfigSet, dbg1.EncodeConfigSet(volumeKey, int32(volume)))
		if err != nil {
			return nil, err
		}
		return dbg1.DecodeConfigSetValue(body)
	case "product_config_get":
		return (profile{}).GetIdentity(ctx, call)
	case "product_config_set":
		serial, _ := args["device_serial"].(string)
		hw, _ := args["hw_version"].(string)
		pn, _ := args["part_number"].(string)
		id := product.ProductIdentity{
			DeviceSerial:    strings.TrimSpace(serial),
			HardwareVersion: strings.TrimSpace(hw),
			PartNumber:      strings.TrimSpace(pn),
		}
		if err := (profile{}).ValidateIdentity(id); err != nil {
			return nil, err
		}
		return (profile{}).SetIdentity(ctx, id, call)
	default:
		return nil, actionError("backend.debug.actionUnsupported", map[string]any{"action": action})
	}
}

func actionError(key string, args map[string]any) error {
	payload, _ := json.Marshal([]any{key, args})
	return fmt.Errorf("i18n:%s", payload)
}

func actionNumber(v any, key string, minValue, maxValue byte) (byte, error) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		n = float64(x)
	default:
		n = math.NaN()
	}
	if !(n >= float64(minValue) && n <= float64(maxValue) && n == math.Trunc(n)) {
		return 0, actionError("backend.debug.actionRange", map[string]any{"arg": key, "min": minValue, "max": maxValue})
	}
	return byte(n), nil
}

func parseMAC(mac string) ([]byte, error) {
	parts := strings.Split(mac, ":")
	if len(parts) != 6 {
		return nil, dbg1.ErrInvalidPayload
	}
	for _, part := range parts {
		if len(part) != 2 {
			return nil, dbg1.ErrInvalidPayload
		}
	}
	data, err := hex.DecodeString(strings.Join(parts, ""))
	if err != nil || mac == "00:00:00:00:00:00" || strings.EqualFold(mac, "FF:FF:FF:FF:FF:FF") {
		return nil, dbg1.ErrInvalidPayload
	}
	return data, nil
}

func scanResults(ctx context.Context, call product.DebugRequester) (ScanResults, error) {
	result := ScanResults{Devices: []ScannedDevice{}}
	for start := 0; ; {
		page, err := call(ctx, CmdBTScanResults, []byte{byte(start)})
		if err != nil {
			return ScanResults{}, err
		}
		if len(page) < 3 {
			return ScanResults{}, fmt.Errorf("%w: truncated scan page", dbg1.ErrInvalidPayload)
		}
		total, count := int(page[1]), int(page[2])
		result.Scanning = page[0] != 0
		page = page[3:]
		if start > total || count > total-start || (count == 0 && start < total) {
			return ScanResults{}, fmt.Errorf("%w: invalid scan page count", dbg1.ErrInvalidPayload)
		}
		for range count {
			if len(page) < 8 || page[7] > 32 || len(page) < 8+int(page[7]) {
				return ScanResults{}, fmt.Errorf("%w: truncated scan entry", dbg1.ErrInvalidPayload)
			}
			end := 8 + int(page[7])
			if !utf8.Valid(page[8:end]) {
				return ScanResults{}, fmt.Errorf("%w: malformed scan device name", dbg1.ErrInvalidPayload)
			}
			result.Devices = append(result.Devices, ScannedDevice{
				MAC: formatMAC(page[:6]), RSSI: int(int8(page[6])), Name: string(page[8:end]),
			})
			page = page[end:]
		}
		if len(page) != 0 {
			return ScanResults{}, fmt.Errorf("%w: trailing scan data", dbg1.ErrInvalidPayload)
		}
		start += count
		if start == total {
			return result, nil
		}
	}
}
