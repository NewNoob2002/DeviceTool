package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/products/slam"    // TODO(P3): 产品遥测视图随前端页面注册表一起迁到 products/slam。
	"devicetool/products/usbhost" // TODO(P3): 产品遥测视图随前端页面注册表一起迁到 products/usbhost。
)

// DebugState 描述当前 App 的 DBG1 流开关、维护解锁状态与核心运行摘要。
type DebugState struct {
	TelemetryStreaming                bool
	LogStreaming                      bool
	StreamPeriodMs                    uint16
	Unlocked                          bool
	UnlockExpiresAtUnixMs             int64
	DeviceUptimeMs                    uint32
	HasDeviceUptime                   bool
	FirmwareEventsDropped             uint32
	FirmwareEventsDroppedSinceConnect uint32
	HasFirmwareDropped                bool
}

// USBPortView 为 USBHost 遥测 TLV 0x60 的可读结构。
type USBPortView struct {
	VID             uint16
	PID             uint16
	DeviceVersion   uint16
	ChipVersion     uint16
	BulkInMaxPacket uint16
	HubPort         uint8
	DriverIndex     uint8
	DriverName      string
	Manufacturer    string
	Product         string
	Serial          string
}

// BaudProbeCandidateView 为 USBHost TLV 0x61 的单个候选波特率结果。
type BaudProbeCandidateView struct {
	Baud   uint32
	Result uint8
}

// BaudProbeView 为 USBHost 遥测 TLV 0x61 的 USB 侧波特率探测状态。
type BaudProbeView struct {
	Mode       uint8
	State      uint8
	Baud       uint32
	Candidates []BaudProbeCandidateView
}

// UnknownTLVView 保留未识别遥测 tag 的十六进制内容。
type UnknownTLVView struct {
	Tag uint8
	Hex string
}

// TelemetrySnapshot 为同时适配 USBHost 与 SLAM 的完整遥测快照。
type TelemetrySnapshot struct {
	UpdatedAtUnixMs int64
	// 公共字段
	UptimeMs              uint32
	HasUptime             bool
	LoopCount             uint32
	HasLoopCount          bool
	DebugEventsDropped    uint32
	HasDebugEventsDropped bool
	LastResetCause        uint32
	HasLastResetCause     bool

	// USBHost 字段
	USBPort         *USBPortView
	BaudProbe       *BaudProbeView
	RxToRingBytes   uint32
	TxSentBytes     uint32
	DropBytes       uint32
	OverflowCount   uint32
	USBErrors       uint32
	HasForwardStats bool

	// SLAM 字段
	PowerProbeMask     uint8
	HasPowerProbeMask  bool
	BqIdentity         *slam.BqIdentity
	Charger            *slam.ChargerStatus
	ChargerConfig      *slam.ChargerConfig
	ChargeControl      *slam.ChargeControl
	PdStatus           *slam.PdStatus
	ChargerPG          uint8
	HasChargerPG       bool
	ChargerInt         uint8
	HasChargerInt      bool
	ChargerChangeCount uint32
	HasChargerChanges  bool
	UpdateManagerState uint8
	HasUpdateState     bool
	USBUpdateErrors    uint32
	HasUSBUpdateErrors bool
	I2CRecoveries      uint32
	HasI2CRecoveries   bool
	// I2CFaultTrigger：SLAM 0x43，bit31..24/23..16 为触发总线故障的 START 失败地址与 int8 错误码，bit15..0 为其前一次失败。
	I2CFaultTrigger    uint32
	HasI2CFaultTrigger bool
	Battery0B          *slam.BatteryStatus
	Battery0C          *slam.BatteryStatus

	UnknownTLVs []UnknownTLVView
}

// ConfigWriteResult 描述 DBG1 CONFIG_SET 响应（含 USBHost 波特率超限警告 TLV 0x67）。
type ConfigWriteResult struct {
	Key                       uint16
	StoredValue               int32
	BaudWarningUSBExceedsUART bool
}

// UnlockResult 描述 DBG1 UNLOCK 响应。
type UnlockResult struct {
	TimeoutSec    uint16
	ExpiresUnixMs int64
}

// RegisterReadResult 描述 SLAM REG_READ 只读寄存器结果。
type RegisterReadResult struct {
	Device   uint8
	StartReg uint8
	Bytes    []int
}

func decodeTelemetrySnapshot(fields []dbg1.TLV, at time.Time) TelemetrySnapshot {
	snap := TelemetrySnapshot{UpdatedAtUnixMs: at.UnixMilli()}
	for _, f := range fields {
		switch f.Tag {
		case 0x01:
			if v, ok := f.Value.(uint32); ok {
				snap.UptimeMs, snap.HasUptime = v, true
			}
		case 0x02:
			if v, ok := f.Value.(uint32); ok {
				snap.LoopCount, snap.HasLoopCount = v, true
			}
		case slam.TagPowerProbeMask:
			if v, ok := f.Value.(uint8); ok {
				snap.PowerProbeMask, snap.HasPowerProbeMask = v, true
			}
		case slam.TagBqIdentity:
			if v, ok := f.Value.(slam.BqIdentity); ok {
				cp := v
				snap.BqIdentity = &cp
			}
		case slam.TagCharger:
			if v, ok := f.Value.(slam.ChargerStatus); ok {
				cp := v
				snap.Charger = &cp
			}
		case slam.TagChargerConfig:
			if v, ok := f.Value.(slam.ChargerConfig); ok {
				cp := v
				snap.ChargerConfig = &cp
			}
		case slam.TagChargeControl:
			if v, ok := f.Value.(slam.ChargeControl); ok {
				cp := v
				snap.ChargeControl = &cp
			}
		case slam.TagPdSource:
			if v, ok := f.Value.(slam.PdStatus); ok {
				cp := v
				snap.PdStatus = &cp
			}
		case slam.TagChargerPG:
			if v, ok := f.Value.(uint8); ok {
				snap.ChargerPG, snap.HasChargerPG = v, true
			}
		case slam.TagChargerInt:
			if v, ok := f.Value.(uint8); ok {
				snap.ChargerInt, snap.HasChargerInt = v, true
			}
		case slam.TagChargerChangeCount:
			if v, ok := f.Value.(uint32); ok {
				snap.ChargerChangeCount, snap.HasChargerChanges = v, true
			}
		case 0x30:
			if v, ok := f.Value.(uint8); ok {
				snap.UpdateManagerState, snap.HasUpdateState = v, true
			}
		case 0x31:
			if v, ok := f.Value.(uint32); ok {
				snap.USBUpdateErrors, snap.HasUSBUpdateErrors = v, true
			}
		case 0x40:
			if v, ok := f.Value.(uint32); ok {
				snap.DebugEventsDropped, snap.HasDebugEventsDropped = v, true
			}
		case 0x41:
			if v, ok := f.Value.(uint32); ok {
				snap.LastResetCause, snap.HasLastResetCause = v, true
			}
		case 0x42:
			if v, ok := f.Value.(uint32); ok {
				snap.I2CRecoveries, snap.HasI2CRecoveries = v, true
			}
		case slam.TagI2CFaultTrigger:
			if v, ok := f.Value.(uint32); ok {
				snap.I2CFaultTrigger, snap.HasI2CFaultTrigger = v, true
			}
		case slam.TagBattery0B:
			if v, ok := f.Value.(slam.BatteryStatus); ok {
				cp := v
				snap.Battery0B = &cp
			}
		case slam.TagBattery0C:
			if v, ok := f.Value.(slam.BatteryStatus); ok {
				cp := v
				snap.Battery0C = &cp
			}
		case usbhost.TagUSBPort:
			if v, ok := f.Value.(usbhost.USBPort); ok {
				snap.USBPort = &USBPortView{
					VID:             v.VID,
					PID:             v.PID,
					DeviceVersion:   v.DeviceVersion,
					ChipVersion:     v.ChipVersion,
					BulkInMaxPacket: v.BulkInMaxPacket,
					HubPort:         v.HubPort,
					DriverIndex:     v.DriverIndex,
					DriverName:      usbhost.DriverName(v.DriverIndex),
					Manufacturer:    v.Manufacturer,
					Product:         v.Product,
					Serial:          v.Serial,
				}
			}
		case usbhost.TagBaudProbe:
			if v, ok := f.Value.(usbhost.BaudProbe); ok {
				cands := make([]BaudProbeCandidateView, len(v.Candidates))
				for i, c := range v.Candidates {
					cands[i] = BaudProbeCandidateView{Baud: c.Baud, Result: uint8(c.Result)}
				}
				snap.BaudProbe = &BaudProbeView{
					Mode:       uint8(v.Mode),
					State:      uint8(v.State),
					Baud:       v.Baud,
					Candidates: cands,
				}
			}
		case usbhost.TagRTCMRxBytes:
			if v, ok := f.Value.(uint32); ok {
				snap.RxToRingBytes, snap.HasForwardStats = v, true
			}
		case usbhost.TagRTCMTxBytes:
			if v, ok := f.Value.(uint32); ok {
				snap.TxSentBytes, snap.HasForwardStats = v, true
			}
		case usbhost.TagRTCMDropBytes:
			if v, ok := f.Value.(uint32); ok {
				snap.DropBytes, snap.HasForwardStats = v, true
			}
		case usbhost.TagRTCMOverflowCount:
			if v, ok := f.Value.(uint32); ok {
				snap.OverflowCount, snap.HasForwardStats = v, true
			}
		case usbhost.TagUSBErrors:
			if v, ok := f.Value.(uint32); ok {
				snap.USBErrors, snap.HasForwardStats = v, true
			}
		default:
			snap.UnknownTLVs = append(snap.UnknownTLVs, UnknownTLVView{
				Tag: f.Tag,
				Hex: strings.ToUpper(hex.EncodeToString(f.Raw)),
			})
		}
	}
	return snap
}

func (s *Service) applyTelemetryLocked(fields []dbg1.TLV, at time.Time) TelemetrySnapshot {
	snap := decodeTelemetrySnapshot(fields, at)
	s.state.Telemetry = &snap
	if snap.HasUptime {
		s.state.Debug.DeviceUptimeMs = snap.UptimeMs
		s.state.Debug.HasDeviceUptime = true
	}
	s.dirty = true
	return snap
}

func (s *Service) requireDebugApp(capBit uint32) error {
	if s.conn == nil {
		return i18nError("backend.connection.required")
	}
	d := s.conn.Device()
	if d.Mode != product.ModeApp {
		return i18nError("backend.debug.appRequired")
	}
	if d.DebugError != "" {
		return i18nError("backend.debug.unavailable", messageArgs{"error": d.DebugError})
	}
	if capBit != 0 && d.DBG1.Capabilities&capBit == 0 {
		return i18nError("backend.debug.capabilityRequired", messageArgs{"capability": fmt.Sprintf("0x%08X", capBit)})
	}
	return nil
}

func (s *Service) callDBG1(ctx context.Context, cmd dbg1.Command, payload []byte) ([]byte, error) {
	body, err := s.conn.RequestDBG1(ctx, cmd, payload)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		// 固件在每次合法 DBG1 请求后刷新 60 s 解锁超时。
		if s.state.Debug.Unlocked && s.unlockTimeoutSec > 0 {
			s.state.Debug.UnlockExpiresAtUnixMs = time.Now().Add(time.Duration(s.unlockTimeoutSec) * time.Second).UnixMilli()
			s.dirty = true
		}
		return body, nil
	}
	var devErr *dbg1.DeviceError
	if errors.As(err, &devErr) && devErr.Status == dbg1.StatusLocked {
		s.state.Debug.Unlocked = false
		s.state.Debug.UnlockExpiresAtUnixMs = 0
		s.dirty = true
	}
	return nil, err
}

type debugStreamSetting struct {
	periodMs uint16
	mask     uint32
}

func (s *Service) setDebugStreamStateLocked(setting debugStreamSetting) {
	s.state.Debug.TelemetryStreaming = setting.mask&dbg1.CapTelemetry != 0
	s.state.Debug.LogStreaming = setting.mask&dbg1.CapLogs != 0
	s.state.LogStreaming = s.state.Debug.LogStreaming
	s.state.Debug.StreamPeriodMs = setting.periodMs
	s.dirty = true
}

// SetDebugStream 设置 DBG1 遥测流（bit0）与日志流（bit1）开关及推送周期（100..5000 ms）。
func (s *Service) SetDebugStream(periodMs uint16, telemetry bool, logs bool) error {
	end, err := s.begin(i18nMessage("backend.busy.debugStream"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireDebugApp(0); err != nil {
		return err
	}
	var mask uint32
	if telemetry {
		mask |= dbg1.CapTelemetry
	}
	if logs {
		mask |= dbg1.CapLogs
	}
	d := s.conn.Device()
	if mask&^d.DBG1.Capabilities != 0 {
		return i18nError("backend.debug.streamCapabilityRequired")
	}
	effectivePeriod := periodMs
	if mask == 0 {
		effectivePeriod = 0
	} else if effectivePeriod < 100 || effectivePeriod > 5000 {
		return i18nError("backend.debug.telemetryPeriod")
	}
	payload, err := dbg1.EncodeStreamSet(effectivePeriod, mask)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	if _, err := s.callDBG1(ctx, dbg1.CmdStreamSet, payload); err != nil {
		return err
	}
	s.mu.Lock()
	if periodMs < 100 || periodMs > 5000 {
		periodMs = s.state.Debug.StreamPeriodMs
	}
	setting := debugStreamSetting{periodMs: periodMs, mask: mask}
	if d.SerialNumber != "" {
		if s.debugStreams == nil {
			s.debugStreams = make(map[string]debugStreamSetting)
		}
		s.debugStreams[d.SerialNumber] = setting
	}
	s.setDebugStreamStateLocked(setting)
	s.mu.Unlock()
	return nil
}

// FetchTelemetry 单次拉取 DBG1 TELEMETRY_GET 并更新状态快照（包含 TLV 0x01 uptime 与 0x40 丢弃计数）。
func (s *Service) FetchTelemetry() (TelemetrySnapshot, error) {
	end, err := s.begin(i18nMessage("backend.busy.telemetry"))
	if err != nil {
		return TelemetrySnapshot{}, err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapTelemetry); err != nil {
		return TelemetrySnapshot{}, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 4*time.Second)
	defer cancel()
	body, err := s.callDBG1(ctx, dbg1.CmdTelemetryGet, nil)
	if err != nil {
		return TelemetrySnapshot{}, err
	}
	fields, err := s.conn.DecodeTLVs(body)
	if err != nil {
		return TelemetrySnapshot{}, err
	}
	s.mu.Lock()
	snap := s.applyTelemetryLocked(fields, time.Now())
	s.mu.Unlock()
	return snap, nil
}

// UnlockDebug 发送 DBG1 UNLOCK（需提供已产测序列号），解锁配置修改与控制命令（60 s 无操作自动回锁）。
func (s *Service) UnlockDebug(serial string) (UnlockResult, error) {
	end, err := s.begin(i18nMessage("backend.busy.debugUnlock"))
	if err != nil {
		return UnlockResult{}, err
	}
	defer end()
	if err := s.requireDebugApp(0); err != nil {
		return UnlockResult{}, err
	}
	serial = strings.TrimSpace(serial)
	if serial == "" {
		serial = s.conn.Device().SerialNumber
	}
	if serial == "" {
		return UnlockResult{}, i18nError("backend.debug.provisionRequired")
	}
	payload, err := dbg1.EncodeUnlock(serial)
	if err != nil {
		return UnlockResult{}, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	body, err := s.callDBG1(ctx, dbg1.CmdUnlock, payload)
	if err != nil {
		return UnlockResult{}, err
	}
	timeoutSec, err := dbg1.DecodeUnlockResponse(body)
	if err != nil {
		return UnlockResult{}, err
	}
	if timeoutSec == 0 {
		timeoutSec = 60
	}
	expires := time.Now().Add(time.Duration(timeoutSec) * time.Second).UnixMilli()
	s.mu.Lock()
	s.unlockTimeoutSec = timeoutSec
	s.state.Debug.Unlocked = true
	s.state.Debug.UnlockExpiresAtUnixMs = expires
	s.dirty = true
	s.mu.Unlock()
	s.note("INFO", i18nMessage("backend.debug.unlocked", messageArgs{"seconds": timeoutSec}))
	return UnlockResult{TimeoutSec: timeoutSec, ExpiresUnixMs: expires}, nil
}

// ListDebugConfig 分页读取设备全部 DBG1 运行时配置项。
func (s *Service) ListDebugConfig() ([]dbg1.ConfigEntry, error) {
	end, err := s.begin(i18nMessage("backend.busy.debugReadConfig"))
	if err != nil {
		return nil, err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapConfig); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()
	var entries []dbg1.ConfigEntry
	for start := uint8(0); ; {
		body, err := s.callDBG1(ctx, dbg1.CmdConfigList, []byte{start})
		if err != nil {
			return nil, err
		}
		page, err := dbg1.DecodeConfigPage(body, start)
		if err != nil {
			return nil, err
		}
		entries = append(entries, page.Entries...)
		start += uint8(len(page.Entries))
		if start >= page.Total {
			break
		}
	}
	return entries, nil
}

// SetDebugConfig 写入单条 DBG1 配置项（非幂等，不自动重发），并返回存储值及 USBHost 吞吐告警（TLV 0x67）。
func (s *Service) SetDebugConfig(key uint16, value int32) (ConfigWriteResult, error) {
	end, err := s.begin(i18nMessage("backend.busy.debugWriteConfig"))
	if err != nil {
		return ConfigWriteResult{}, err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapConfig); err != nil {
		return ConfigWriteResult{}, err
	}
	id := s.conn.Device().Candidate.Product
	p, ok := product.Lookup(id)
	if !ok {
		return ConfigWriteResult{}, fmt.Errorf("core: unknown product %q", id)
	}
	var payload []byte
	if encoder, ok := p.(product.DebugConfigEncoder); ok {
		payload, err = encoder.EncodeDebugConfigSet(key, value)
		if err != nil {
			return ConfigWriteResult{}, err
		}
	} else {
		payload = dbg1.EncodeConfigSet(key, value)
	}
	ctx, cancel := context.WithTimeout(s.ctx, 4*time.Second)
	defer cancel()
	body, err := s.callDBG1(ctx, dbg1.CmdConfigSet, payload)
	if err != nil {
		return ConfigWriteResult{}, err
	}
	res, err := usbhost.DecodeConfigSetResult(body)
	if err != nil {
		return ConfigWriteResult{}, err
	}
	warnBaud := false
	for _, w := range res.Warnings {
		if w.Tag == usbhost.TagBaudWarning && w.Value == usbhost.BaudWarningUSBExceedsUART {
			warnBaud = true
		}
	}
	if warnBaud {
		s.note("WARN", i18nMessage("backend.debug.configSavedWithWarning", messageArgs{"key": key, "value": res.StoredValue}))
	} else {
		s.note("INFO", i18nMessage("backend.debug.configSaved", messageArgs{"key": key, "value": res.StoredValue}))
	}
	return ConfigWriteResult{
		Key:                       key,
		StoredValue:               res.StoredValue,
		BaudWarningUSBExceedsUART: warnBaud,
	}, nil
}

// ResetDebugConfig 恢复 DBG1 运行时配置为默认值（非幂等，需解锁；USBHost 保留已学习的波特率表）。
func (s *Service) ResetDebugConfig() error {
	end, err := s.begin(i18nMessage("backend.busy.debugResetConfig"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapConfig); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 4*time.Second)
	defer cancel()
	if _, err := s.callDBG1(ctx, dbg1.CmdConfigReset, nil); err != nil {
		return err
	}
	s.note("INFO", i18nMessage("backend.debug.defaultsRestored"))
	return nil
}

// GetDriverList 读取 USBHost 固件编入的下游 USB 串口驱动列表（DBG1 0x43，需 bit 6）。
func (s *Service) GetDriverList() ([]usbhost.DriverInfo, error) {
	end, err := s.begin(i18nMessage("backend.busy.debugReadDrivers"))
	if err != nil {
		return nil, err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapDriverList); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()
	var list []usbhost.DriverInfo
	for index := uint8(0); ; index++ {
		body, err := s.callDBG1(ctx, dbg1.CmdDriverList, usbhost.EncodeDriverList(index))
		if err != nil {
			return nil, err
		}
		info, err := usbhost.DecodeDriverInfo(body)
		if err != nil {
			return nil, err
		}
		list = append(list, info)
		if index+1 >= info.Total {
			break
		}
	}
	return list, nil
}

// ClearDebugStats 清零 USBHost 转发计数、USB 错误与日志溢出计数（DBG1 0x42，非幂等，需 bit 7 且已解锁）。
func (s *Service) ClearDebugStats() error {
	end, err := s.begin(i18nMessage("backend.busy.debugResetStats"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapClearStats); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	if _, err := s.callDBG1(ctx, dbg1.CmdClearStats, nil); err != nil {
		return err
	}
	s.note("INFO", i18nMessage("backend.debug.countersReset"))
	return nil
}

// TriggerUSBReprobe 触发 USBHost 下游串口波特率重新探测（DBG1 0x44，非幂等，需 bit 8 且已解锁）。
func (s *Service) TriggerUSBReprobe() error {
	end, err := s.begin(i18nMessage("backend.busy.debugReprobe"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapReprobe); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	if _, err := s.callDBG1(ctx, dbg1.CmdReprobe, nil); err != nil {
		return err
	}
	s.note("INFO", i18nMessage("backend.debug.reprobeStarted"))
	return nil
}

// ReadDebugRegisters 读取 SLAM 白名单电源芯片寄存器（DBG1 0x30，只读，需 bit 3）。
func (s *Service) ReadDebugRegisters(device, startReg, length uint8) (RegisterReadResult, error) {
	end, err := s.begin(i18nMessage("backend.busy.debugReadRegister"))
	if err != nil {
		return RegisterReadResult{}, err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapRegRead); err != nil {
		return RegisterReadResult{}, err
	}
	payload, err := dbg1.EncodeRegRead(device, startReg, length)
	if err != nil {
		return RegisterReadResult{}, err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	body, err := s.callDBG1(ctx, dbg1.CmdRegRead, payload)
	if err != nil {
		return RegisterReadResult{}, err
	}
	if len(body) != int(length) {
		return RegisterReadResult{}, i18nError("backend.debug.registerLength", messageArgs{"actual": len(body), "expected": length})
	}
	values := make([]int, len(body))
	for i, b := range body {
		values[i] = int(b)
	}
	return RegisterReadResult{Device: device, StartReg: startReg, Bytes: values}, nil
}

// DebugReboot 发送 DBG1 REBOOT(0) 正常重启（需解锁与 bit 4），随后尝试按同一序列号重连 App。
func (s *Service) DebugReboot() error {
	end, err := s.begin(i18nMessage("backend.busy.debugReboot"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireDebugApp(dbg1.CapReboot); err != nil {
		return err
	}
	old := s.conn.Device()
	payload, err := dbg1.EncodeReboot(0)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	_, rebootErr := s.callDBG1(ctx, dbg1.CmdReboot, payload)
	cancel()
	var devErr *dbg1.DeviceError
	if errors.As(rebootErr, &devErr) {
		return rebootErr
	}
	s.note("INFO", i18nMessage("backend.debug.rebootSent"))
	if err := s.detach(); err != nil {
		s.note("WARN", err.Error())
	}
	if old.SerialNumber == "" {
		return rebootErr
	}
	s.setBusy(i18nMessage("backend.busy.waitApp"))
	if err := s.reconnect(s.ctx, old, product.ModeApp); err != nil {
		return joinI18nErrors(rebootErr, err)
	}
	return nil
}
