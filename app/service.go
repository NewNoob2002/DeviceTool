// Package app 将 core 会话编排成桌面界面的操作与状态。
package app

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const changedEvent = "devicetool:changed"

func init() { application.RegisterEvent[bool](changedEvent) }

type Device struct {
	core.Device
	Key         string
	ProductName string
	Descriptor  product.Descriptor
	CanReboot   bool
	OTA         bool // 运行中的固件支持 OTA，正常升级不进入 ROM 下载模式
	Features    []product.Feature
	Available   []product.Feature
}

type State struct {
	Device               *Device
	Info                 *fwup.DeviceInfoResponse
	Config               *fwup.ProductConfig
	ProductIdentity      *product.ProductIdentity
	Firmware             *product.FirmwareStatus // 仅非 FWUP 产品；FWUP 产品使用 Info 与 Slots
	Slots                *SlotInfoSnapshot
	SlotsError           string
	InfoError            string
	ConfigError          string
	ProductIdentityError string
	FirmwareError        string
	Busy                 string
	CanCancel            bool
	ReceiveError         string
	LogStreaming         bool
	Admin                AdminState
	Debug                DebugState
	Telemetry            *TelemetrySnapshot
	Image                *ImagePreview
	Upgrade              UpgradeState
	Update               UpdateState
	DevicesRevision      int // 在线设备每次变化后递增，界面据此重新扫描
}

type Candidate struct {
	core.Candidate
	Key string
}

type Discovery struct {
	Devices []Candidate
	Warning string
}

type Service struct {
	client   *core.Client
	guardDir string

	mu              sync.Mutex
	english         bool
	ctx             context.Context
	stop            context.CancelFunc
	cancelUpgrade   context.CancelFunc
	closing         bool
	operations      sync.WaitGroup
	heartbeatDone   chan struct{}
	heartbeatProbe  chan struct{}
	watchDone       chan struct{}
	scanFailed      bool
	dirty           bool
	state           State
	candidates      []Candidate
	conn            *core.Connection
	update          *appUpdate // nil 表示不支持在线更新；EnableUpdates 之后不再改变
	reconnectFrom   *core.Device
	preferredBaud   int
	prepared        *firmware
	noPendingSerial string
	debugStreams    map[string]debugStreamSetting // Service 生命周期内按设备序列号保存。

	logs          []LogEntry
	logSequence   int
	sourceDropped int

	adminKey           *ecdsa.PrivateKey
	adminChallenge     [fwup.AdminChallengeSize]byte
	adminHasChallenge  bool
	unlockTimeoutSec   uint16
	rtcmRecFile        *os.File
	rtcmRecPath        string
	onBaudProbe        func(SerialBaudProbeEvent)
	chooseFirmwareFile func(title, filter string) (string, error)
	waitFn             func(context.Context, time.Duration) error
	upgradeStartedAt   time.Time
	upgradeStageSince  time.Time
	upgradeLastStage   session.InstallStage
}

func New() (*Service, error) {
	client, err := core.NewLocal()
	if err != nil {
		return nil, err
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return &Service{client: client, guardDir: filepath.Join(configDir, "DeviceTool", "upgrade")}, nil
}

func (s *Service) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.ctx, s.stop = context.WithCancel(ctx)
	s.startHeartbeat(heartbeatInterval)
	s.startWatch(watchInterval)
	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.mu.Lock()
				dirty := s.dirty
				s.dirty = false
				s.mu.Unlock()
				if dirty {
					application.Get().Event.Emit(changedEvent, true)
				}
			}
		}
	}()
	return nil
}

func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	s.closing = true
	s.adminKey = nil
	s.stop()
	s.mu.Unlock()
	s.operations.Wait()
	if s.heartbeatDone != nil {
		<-s.heartbeatDone
	}
	if s.watchDone != nil {
		<-s.watchDone
	}
	return errors.Join(s.closeRTCMRecording(), s.stopLogs(), s.detach())
}

// Products 返回所有已注册产品的描述，供界面展示连接入口。
func (s *Service) Products() []product.Descriptor {
	all := product.All()
	descriptors := make([]product.Descriptor, 0, len(all))
	for _, p := range all {
		descriptors = append(descriptors, p.Descriptor())
	}
	return descriptors
}

func (s *Service) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.state
	if s.conn != nil {
		tel := s.conn.TelemetryState()
		snap.Debug.FirmwareEventsDropped = tel.DebugEventsDropped
		snap.Debug.FirmwareEventsDroppedSinceConnect = tel.DebugEventsDroppedSinceConnect
		snap.Debug.HasFirmwareDropped = tel.HasDebugEventsDropped
	}
	if len(s.state.Upgrade.Logs) > 0 {
		snap.Upgrade.Logs = append([]UpgradeLogEntry(nil), s.state.Upgrade.Logs...)
	}
	return snap
}

func key(c core.Candidate) string {
	if c.TransportKind() == transport.KindSerial {
		return "serial:" + c.Port
	}
	if c.SerialNumber != "" {
		return "usb:" + c.SerialNumber
	}
	return fmt.Sprintf("usb:%d:%d", c.Bus, c.Address)
}

// Scan 只枚举候选项，串口只在用户选择连接后打开。
func (s *Service) Scan() Discovery {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	candidates, err := s.client.Discover(ctx)
	result := Discovery{Devices: make([]Candidate, 0, len(candidates)), Warning: message(err)}
	for _, c := range candidates {
		result.Devices = append(result.Devices, Candidate{Candidate: c, Key: key(c)})
	}
	s.mu.Lock()
	s.candidates = result.Devices
	s.scanFailed = err != nil
	s.mu.Unlock()
	return result
}

func (s *Service) begin(action string) (func(), error) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return nil, i18nError("backend.service.closing")
	}
	if s.state.Busy != "" {
		s.mu.Unlock()
		return nil, core.ErrBusy
	}
	end := s.startOperationLocked(action)
	probe := s.heartbeatProbe
	s.mu.Unlock()
	if probe != nil {
		// 先占用操作入口，让当前探测收尾，避免下一次心跳抢占用户操作。
		<-probe
	}
	return end, nil
}

func (s *Service) startOperationLocked(action string) func() {
	s.operations.Add(1)
	s.state.Busy = action
	s.dirty = true
	return func() {
		s.mu.Lock()
		s.state.Busy = ""
		s.state.CanCancel = false
		s.cancelUpgrade = nil
		s.dirty = true
		s.mu.Unlock()
		s.operations.Done()
	}
}

func (s *Service) Connect(candidateKey string, baud int, catchBoot bool) error {
	end, err := s.begin(i18nMessage("backend.busy.connect"))
	if err != nil {
		return err
	}
	defer end()
	s.mu.Lock()
	var candidate core.Candidate
	found := false
	for _, item := range s.candidates {
		if item.Key == candidateKey {
			candidate, found = item.Candidate, true
			break
		}
	}
	s.mu.Unlock()
	if !found {
		return i18nError("backend.connection.candidateMissing")
	}
	if s.conn != nil {
		return i18nError("backend.connection.disconnectFirst")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	opts := core.ConnectOptions{BaudRate: baud, CatchBootWindow: catchBoot}
	var tracker *baudProbeTracker
	if candidate.TransportKind() == transport.KindSerial && (catchBoot || baud == 0) {
		tracker = s.newBaudProbeTracker(candidateKey, candidate.Port)
		if catchBoot {
			tracker.startBootWindow()
		} else {
			opts.OnBaudProbe = tracker.onProbe
		}
	}
	conn, err := s.client.Connect(ctx, candidate, opts)
	if tracker != nil {
		tracker.finish(conn, err)
	}
	if err != nil {
		s.note("ERROR", i18nMessage("backend.connection.failed", messageArgs{"error": err.Error()}))
		return err
	}
	s.preferredBaud = baud
	s.setPrepared(nil)
	s.noPendingSerial = ""
	s.attach(conn)
	s.loadUpgradeGuard(conn.Device())
	s.refreshInfo(ctx, conn)
	return nil
}

func (s *Service) Disconnect() error {
	end, err := s.begin(i18nMessage("backend.busy.disconnect"))
	if err != nil {
		return err
	}
	defer end()
	return errors.Join(s.stopLogs(), s.detach())
}

func (s *Service) RefreshInfo() error {
	end, err := s.begin(i18nMessage("backend.busy.readInfo"))
	if err != nil {
		return err
	}
	defer end()
	if s.conn == nil {
		return i18nError("backend.connection.required")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
	defer cancel()
	s.refreshInfo(ctx, s.conn)
	return nil
}

func (s *Service) ResumeReceive() error {
	end, err := s.begin(i18nMessage("backend.busy.resumeReceive"))
	if err != nil {
		return err
	}
	defer end()
	if s.conn == nil {
		return i18nError("backend.connection.required")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
	defer cancel()
	if err := s.conn.SetPassiveReceive(ctx, true); err != nil {
		return err
	}
	s.mu.Lock()
	s.state.ReceiveError = ""
	s.dirty = true
	s.mu.Unlock()
	s.restoreDebugStream(s.conn)
	return nil
}

func (s *Service) attach(conn *core.Connection) {
	d := conn.Device()
	descriptor := conn.Descriptor()
	sub := conn.Subscribe(s.ctx, 256)
	s.mu.Lock()
	s.conn = conn
	s.reconnectFrom = &d
	s.state.Device = &Device{Device: d, Key: key(d.Candidate), CanReboot: d.FWUP.HasCapability(fwup.CapReboot),
		ProductName: descriptor.Name, Descriptor: descriptor, Features: descriptor.Features, Available: d.VisibleFeatures(), OTA: s.otaUpdater() != nil}
	s.state.ReceiveError = ""
	s.state.LogStreaming = false
	s.state.Slots = nil
	s.state.SlotsError = ""
	s.state.Telemetry = nil
	s.state.Debug = DebugState{StreamPeriodMs: 1000}
	if setting, ok := s.debugStreams[d.SerialNumber]; ok {
		s.state.Debug.StreamPeriodMs = setting.periodMs
	}
	s.unlockTimeoutSec = 0
	s.adminHasChallenge = false
	s.adminChallenge = [fwup.AdminChallengeSize]byte{}
	s.state.Admin.ChallengeHex = ""
	s.state.Admin.Authenticated = false
	s.appendLog("INFO", "DeviceTool", i18nMessage("backend.connection.connected", messageArgs{"name": descriptor.Name, "mode": d.Mode, "serial": d.SerialNumber}))
	if d.DebugError != "" {
		s.appendLog("WARN", "DeviceTool", i18nMessage("backend.debug.unavailable", messageArgs{"error": d.DebugError}))
	}
	if d.BaudCacheError != "" {
		s.appendLog("WARN", "DeviceTool", i18nMessage("backend.connection.baudCache", messageArgs{"error": d.BaudCacheError}))
	}
	s.mu.Unlock()
	go s.consume(conn, sub)
	s.restoreDebugStream(conn)
	if d.DBG1.Capabilities&dbg1.CapTelemetry != 0 && d.DebugError == "" {
		ctx, cancel := context.WithTimeout(s.ctx, time.Second)
		defer cancel()
		fields, err := conn.Telemetry(ctx)
		if err == nil {
			s.mu.Lock()
			if s.state.Telemetry == nil {
				s.applyTelemetryLocked(fields, time.Now())
			}
			s.mu.Unlock()
		}
	}
}

func (s *Service) detach() error {
	recErr := s.closeRTCMRecording()
	s.mu.Lock()
	conn := s.conn
	s.conn = nil
	s.state.Device, s.state.Info, s.state.Config, s.state.ProductIdentity = nil, nil, nil, nil
	s.state.Slots, s.state.SlotsError, s.state.Telemetry = nil, "", nil
	s.state.Firmware, s.state.FirmwareError = nil, ""
	s.state.InfoError, s.state.ConfigError, s.state.ProductIdentityError, s.state.ReceiveError = "", "", "", ""
	s.state.LogStreaming = false
	s.state.Debug = DebugState{}
	s.unlockTimeoutSec = 0
	s.adminHasChallenge = false
	s.adminChallenge = [fwup.AdminChallengeSize]byte{}
	s.state.Admin.ChallengeHex = ""
	s.state.Admin.Authenticated = false
	s.dirty = true
	s.mu.Unlock()
	if conn == nil {
		return recErr
	}
	err := errors.Join(recErr, conn.Close())
	s.note("INFO", i18nMessage("backend.connection.disconnected"))
	return err
}

func (s *Service) refreshInfo(ctx context.Context, conn *core.Connection) {
	var info *fwup.DeviceInfoResponse
	var config *fwup.ProductConfig
	var ident *product.ProductIdentity
	var firmware *product.FirmwareStatus
	var infoErr, configErr, identErr, firmwareErr error
	if conn.Descriptor().SupportsFWUP() {
		value, err := conn.DeviceInfo(ctx)
		infoErr = err
		if err == nil {
			info = &value
		}
		if conn.Device().FWUP.HasCapability(fwup.CapProductConfig) {
			value, err := conn.ProductConfig(ctx)
			configErr = err
			if err == nil {
				config = &value
			}
		}
	} else if prov, ok := conn.Product().(product.IdentityProvisioner); ok {
		if conn.Device().DBG1.Capabilities&prov.IdentityCapability() != 0 {
			value, err := prov.GetIdentity(ctx, conn.RequestDBG1)
			identErr = err
			if err == nil {
				ident = &value
			}
		}
	}
	if reader, ok := conn.Product().(product.FirmwareReader); ok {
		value, err := reader.ReadFirmware(ctx, conn.Device().DBG1.Capabilities, conn.RequestDBG1)
		firmware, firmwareErr = &value, err
	}
	s.mu.Lock()
	s.state.Info = info
	s.state.Config = config
	s.state.ProductIdentity = ident
	s.state.Firmware, s.state.FirmwareError = firmware, message(firmwareErr)
	s.state.InfoError, s.state.ConfigError, s.state.ProductIdentityError = message(infoErr), message(configErr), message(identErr)
	s.dirty = true
	s.mu.Unlock()
}

func message(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
