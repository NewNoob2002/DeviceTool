package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"devicetool/core"
	"devicetool/core/framing"
	"devicetool/core/image"
	"devicetool/core/product"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
	"devicetool/core/updater"
	"devicetool/core/updater/esprom"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	installing = "installing"
	unknown    = "unknown"
	submitted  = "submitted"
	verified   = "verified"
	retryable  = "retryable"
	failed     = "failed"
	pending    = "pending"
)

type ImagePreview struct {
	Name          string
	Size          int
	Version       string
	HardwareID    uint32
	BoardID       uint32
	BoardRevision uint16
	Format        string
	ProjectName   string
	FlashOffset   uint32
	// Bootable 表示镜像自带引导程序和分区表，可用于空片。
	Bootable bool
	// ErasedData 列出写入时会丢失内容的数据分区。
	ErasedData []string
	// BlankFor 不为空时，镜像只能用于该产品的空片烧录。
	BlankFor product.ID
	// OTA 表示通过运行中的应用升级，只替换应用，不改动其他分区。
	OTA bool
}

// 直接烧录的镜像由产品按 Flash 容量检查，这里只限制读入内存的大小。
const maxInspectedImage = 16 << 20

type firmware struct {
	preview ImagePreview
	bytes   []byte
}

// UpgradeStep 描述 8 步升级流水线阶段（对齐 docs/ui_design.md §4.1）。
type UpgradeStep string

const (
	StepPrepareApp    UpgradeStep = "prepare_app"
	StepEnterRecovery UpgradeStep = "enter_recovery"
	StepConnectBoot   UpgradeStep = "connect_boot"
	StepVerifyBoot    UpgradeStep = "verify_boot"
	StepBegin         UpgradeStep = "begin"
	StepTransfer      UpgradeStep = "transfer"
	StepVerifyCommit  UpgradeStep = "verify_commit"
	StepReconnectApp  UpgradeStep = "reconnect_app"
)

const maxUpgradeLogs = 200

// UpgradeLogEntry 记录固件升级过程中的关键协议帧与阶段耗时明细。
type UpgradeLogEntry struct {
	Time      string
	Step      UpgradeStep
	Level     string
	Message   string
	ElapsedMs int64
}

type UpgradeState struct {
	Status       string
	Stage        session.InstallStage
	Step         UpgradeStep
	StartedInApp bool
	DirectFlash  bool
	OTA          bool
	Product      product.ID
	Message      string
	Serial       string
	Before       string
	Target       string
	Observed     string
	Sent         int
	Total        int
	StartedAtMs  int64
	Logs         []UpgradeLogEntry
}

type upgradeGuard struct {
	Before    string
	Target    string
	Confirmed bool
}

func (s *Service) ChooseFirmware() error {
	end, err := s.begin(i18nMessage("backend.busy.chooseFirmware"))
	if err != nil {
		return err
	}
	defer end()
	state := s.Snapshot()
	var inspector product.FirmwareInspector
	if s.conn != nil && !s.conn.Descriptor().SupportsFWUP() {
		inspector, _ = s.conn.Product().(product.FirmwareInspector)
	}
	capacity := int64(maxInspectedImage)
	if inspector == nil {
		if state.Info == nil || state.Info.ImageCapacity == 0 {
			return i18nError("backend.upgrade.capacityRequired")
		}
		capacity = int64(state.Info.ImageCapacity)
	}
	if blocksInstall(state.Upgrade.Status) {
		return i18nError("backend.upgrade.verifyPrevious")
	}
	selected, err := s.pickFirmware(inspector, capacity)
	if selected == nil || err != nil {
		return err
	}
	if s.otaUpdater() != nil {
		selected.preview.OTA, selected.preview.ErasedData = true, nil
	}
	s.setPrepared(selected)
	return nil
}

// otaUpdater 在当前设备的固件支持 OTA 时返回产品的升级实现，否则返回 nil。
func (s *Service) otaUpdater() product.FirmwareUpdater {
	if s.conn == nil || s.conn.Descriptor().SupportsFWUP() {
		return nil
	}
	updater, ok := s.conn.Product().(product.FirmwareUpdater)
	if !ok || s.conn.Device().DBG1.Capabilities&updater.OTACapability() == 0 {
		return nil
	}
	return updater
}

func (s *Service) setPrepared(selected *firmware) {
	s.prepared = selected
	s.mu.Lock()
	s.state.Image = nil
	if selected != nil {
		s.state.Image = &selected.preview
	}
	s.dirty = true
	s.mu.Unlock()
}

// pickFirmware 让用户选择镜像并完成检查。用户取消时返回 nil。
func (s *Service) pickFirmware(inspector product.FirmwareInspector, capacity int64) (*firmware, error) {
	title, filter := s.dialogLabels("选择已签名的 MCUboot 镜像", "MCUboot 镜像", "Choose a signed MCUboot image", "MCUboot image")
	if inspector != nil {
		title, filter = s.dialogLabels("选择固件镜像", "固件镜像", "Choose firmware image", "Firmware image")
	}
	choose := s.chooseFirmwareFile
	if choose == nil {
		choose = chooseFirmwareDialog
	}
	path, err := choose(title, filter)
	if path == "" || err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, capacity+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > capacity {
		return nil, i18nError("backend.upgrade.capacityExceeded")
	}
	preview := ImagePreview{Name: filepath.Base(path), Size: len(data)}
	if inspector != nil {
		parsed, err := inspector.InspectFirmware(data)
		if err != nil {
			return nil, wrapI18nError("backend.upgrade.inspectFailed", err)
		}
		preview.Format, preview.Version, preview.ProjectName = parsed.Format, parsed.Version, parsed.ProjectName
		preview.FlashOffset = parsed.FlashOffset
		preview.Bootable, preview.ErasedData = parsed.Format == esprom.FormatMerged, parsed.ErasedData
		preview.HardwareID, preview.BoardID, preview.BoardRevision = parsed.HardwareID, parsed.BoardID, parsed.BoardRevision
	} else {
		parsed, err := image.Parse(data)
		if err != nil {
			return nil, err
		}
		m := parsed.Meta
		preview.Version, preview.HardwareID, preview.BoardID, preview.BoardRevision = m.Version.String(), m.HardwareID, m.BoardID, m.BoardRevision
	}
	return &firmware{bytes: data, preview: preview}, nil
}

func chooseFirmwareDialog(title, filter string) (string, error) {
	desktop := application.Get()
	return desktop.Dialog.OpenFile().AttachToWindow(desktop.Window.Current()).
		SetTitle(title).AddFilter(filter, "*.bin").PromptForSingleSelection()
}

func (s *Service) Install() error {
	end, err := s.begin(i18nMessage("backend.busy.install"))
	if err != nil {
		return err
	}
	defer end()
	state := s.Snapshot()
	if blocksInstall(state.Upgrade.Status) {
		return i18nError("backend.upgrade.verifyPrevious")
	}
	if s.conn == nil || s.prepared == nil || s.prepared.preview.BlankFor != "" {
		return i18nError("backend.upgrade.imageRequired")
	}
	selected := s.prepared
	d := s.conn.Device()
	if flasher, ok := s.conn.Product().(product.FirmwareFlasher); ok && !s.conn.Descriptor().SupportsFWUP() {
		ota := s.otaUpdater()
		if (ota != nil) != selected.preview.OTA {
			return i18nError("backend.upgrade.imageRequired")
		}
		if ota != nil {
			return s.installDirect(d, selected, ota.UpdateFirmware)
		}
		return s.installDirect(d, selected, flasher.FlashFirmware)
	}
	if d.SerialNumber == "" {
		return i18nError("backend.upgrade.serialRequired")
	}
	if err := checkPreflight(state, selected.preview); err != nil {
		return err
	}
	before := state.Info.ApplicationVersion.String()
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	startedInApp := d.Mode == product.ModeApp
	now := time.Now()
	initialStep := StepVerifyBoot
	if startedInApp {
		initialStep = StepPrepareApp
	}
	s.mu.Lock()
	s.cancelUpgrade = cancel
	s.state.CanCancel = true
	s.upgradeStartedAt = now
	s.upgradeStageSince = now
	s.upgradeLastStage = ""
	s.state.Upgrade = UpgradeState{
		Status:       installing,
		Step:         initialStep,
		StartedInApp: startedInApp,
		Product:      d.Candidate.Product,
		Serial:       d.SerialNumber,
		Before:       before,
		Target:       selected.preview.Version,
		Total:        selected.preview.Size,
		StartedAtMs:  now.UnixMilli(),
	}
	if startedInApp {
		linkDesc := "USB Bulk"
		if d.BaudRate > 0 {
			linkDesc = i18nMessage("backend.upgrade.serialLink", messageArgs{"baud": d.BaudRate})
		}
		s.appendUpgradeLogLocked(StepPrepareApp, "INFO",
			i18nMessage("backend.upgrade.baseline", messageArgs{"link": linkDesc, "serial": d.SerialNumber, "before": before, "target": selected.preview.Version, "bytes": selected.preview.Size}))
	} else {
		s.appendUpgradeLogLocked(StepVerifyBoot, "INFO",
			i18nMessage("backend.upgrade.bootBaseline", messageArgs{"serial": d.SerialNumber, "target": selected.preview.Version, "bytes": selected.preview.Size}))
	}
	s.dirty = true
	s.mu.Unlock()
	s.note("INFO", i18nMessage("backend.upgrade.started", messageArgs{"before": before, "target": selected.preview.Version}))

	if startedInApp {
		s.advanceUpgradeStep(StepEnterRecovery, "INFO", i18nMessage("backend.upgrade.enterRecovery"))
		connectMsg := i18nMessage("backend.upgrade.waitBootUsb")
		if s.conn.Descriptor().SerialLink() {
			connectMsg = i18nMessage("backend.upgrade.waitBootSerial")
		}
		if err := s.switchModeWithHook(ctx, product.ModeBoot, func() {
			s.advanceUpgradeStep(StepConnectBoot, "INFO", connectMsg)
		}); err != nil {
			return s.failInstall(err)
		}
		bootDev := s.conn.Device()
		s.recordUpgradeLog(StepConnectBoot, "INFO",
			i18nMessage("backend.upgrade.bootHandshake", messageArgs{"capabilities": fmt.Sprintf("0x%02X", bootDev.FWUP.Capabilities), "serial": bootDev.SerialNumber}))
	}
	if s.conn.Device().Mode != product.ModeBoot || !s.conn.Device().FWUP.IsBootRecovery() {
		return s.failInstall(i18nError("backend.upgrade.installCapabilityRequired"))
	}
	bootSnap := s.Snapshot()
	if err := checkPreflight(bootSnap, selected.preview); err != nil {
		return s.failInstall(err)
	}
	s.advanceUpgradeStep(StepVerifyBoot, "INFO",
		i18nMessage("backend.upgrade.bootIdentityVerified", messageArgs{"serial": s.conn.Device().SerialNumber, "bytes": selected.preview.Size, "capacity": bootSnap.Info.ImageCapacity}))
	guard := upgradeGuard{Before: before, Target: selected.preview.Version}
	path := s.guardPath(d)
	// 进程在 COMMIT 应答处理前退出时，下次启动仍须核对该设备。
	if err := writeGuard(path, guard); err != nil {
		return s.failInstall(wrapI18nError("backend.upgrade.guardSaveFailed", err))
	}
	s.noPendingSerial = ""
	_, installErr := s.conn.InstallWithProgress(ctx, selected.bytes, s.applyUpgradeProgress)
	if installErr != nil && !errors.Is(installErr, session.ErrCommitOutcomeUnknown) {
		if err := removeGuard(path); err != nil {
			s.mutateUpgrade(func(u *UpgradeState) {
				u.Status = unknown
				u.Message = i18nMessage("backend.upgrade.guardCleanupFailed", messageArgs{"error": err.Error()})
				s.appendUpgradeLogLocked(u.Step, "ERROR", u.Message)
			})
			return errors.Join(installErr, err)
		}
		return s.failInstall(installErr)
	}

	s.mu.Lock()
	s.state.CanCancel = false
	s.mu.Unlock()
	if installErr != nil {
		msg := i18nMessage("backend.upgrade.commitUnknown")
		s.mutateUpgrade(func(u *UpgradeState) {
			u.Stage = session.StageCommitting
			u.Step = StepVerifyCommit
			u.Sent = u.Total
			u.Status = unknown
			u.Message = msg
			s.appendUpgradeLogLocked(StepVerifyCommit, "WARN", i18nMessage("backend.upgrade.commitReplyLost", messageArgs{"error": installErr.Error()}))
		})
		s.note("WARN", i18nMessage("backend.upgrade.commitUnknownDetail", messageArgs{"summary": msg, "error": installErr.Error()}))
		if err := s.detach(); err != nil {
			s.note("WARN", i18nMessage("backend.upgrade.commitDisconnectFailed", messageArgs{"error": err.Error()}))
		}
		return nil
	}

	guard.Confirmed = true
	submittedMsg := i18nMessage("backend.upgrade.commitConfirmed")
	s.mutateUpgrade(func(u *UpgradeState) {
		u.Stage = session.StageCommitting
		u.Step = StepReconnectApp
		u.Sent = u.Total
		u.Status = submitted
		u.Message = submittedMsg
		s.appendUpgradeLogLocked(StepReconnectApp, "INFO", i18nMessage("backend.upgrade.waitSwap"))
	})
	s.note("INFO", submittedMsg)
	if err := writeGuard(path, guard); err != nil {
		s.note("ERROR", i18nMessage("backend.upgrade.commitSaveFailed", messageArgs{"error": err.Error()}))
	}
	if err := s.detach(); err != nil {
		s.note("WARN", err.Error())
	}
	s.setBusy(i18nMessage("backend.busy.waitApp"))
	if err := s.reconnectWithWait(ctx, *s.reconnectFrom, product.ModeApp, true); err != nil {
		s.mutateUpgrade(func(u *UpgradeState) {
			u.Message = i18nMessage("backend.upgrade.commitReconnectionRequired", messageArgs{"error": err.Error()})
			s.appendUpgradeLogLocked(StepReconnectApp, "WARN", i18nMessage("backend.upgrade.appReconnectFailed", messageArgs{"error": err.Error()}))
		})
		return nil
	}
	reconnected := s.conn.Device()
	s.recordUpgradeLog(StepReconnectApp, "INFO",
		i18nMessage("backend.upgrade.appReconnected", messageArgs{"mode": reconnected.Mode, "serial": reconnected.SerialNumber}))
	return s.verify(ctx)
}

type flashFunc func(context.Context, transport.Transport, []byte, updater.FlashOptions) error

func (s *Service) installDirect(old core.Device, selected *firmware, flash flashFunc) error {
	descriptor, err := old.Descriptor()
	if err != nil {
		return err
	}
	baudRate := descriptor.Transport.BootBaud
	if baudRate == 0 {
		baudRate = session.BootUARTBaudRate
	}
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	now := time.Now()
	s.mu.Lock()
	before := ""
	if s.state.Firmware != nil {
		before = s.state.Firmware.Current
	}
	s.cancelUpgrade, s.state.CanCancel = cancel, true
	s.upgradeStartedAt = now
	s.state.Upgrade = UpgradeState{
		Status: installing, Step: StepBegin, StartedInApp: true, DirectFlash: true, OTA: selected.preview.OTA, Product: old.Candidate.Product,
		Serial: old.SerialNumber, Before: before, Target: selected.preview.Version, Total: selected.preview.Size,
		StartedAtMs: now.UnixMilli(),
	}
	s.dirty = true
	s.mu.Unlock()

	// OTA 与 ROM 烧录的步骤相同，但每一步做的事不同，日志分别说明。
	key := func(flash, ota string) string {
		if selected.preview.OTA {
			return ota
		}
		return flash
	}
	fail := func(err error) error {
		msg := i18nMessage(key("backend.upgrade.flashFailed", "backend.upgrade.otaFailed"), messageArgs{"error": err.Error()})
		if errors.Is(err, esprom.ErrAppBooted) {
			msg = i18nMessage("backend.upgrade.flashAppBooted")
		}
		s.mutateUpgrade(func(u *UpgradeState) {
			u.Status, u.Message = failed, msg
			s.appendUpgradeLogLocked(u.Step, "ERROR", msg)
		})
		return err
	}
	if err := s.detach(); err != nil {
		return fail(err)
	}
	tr, err := s.client.OpenRaw(ctx, old.Candidate, framing.KindDBG1, baudRate)
	if err != nil {
		return fail(err)
	}
	var previousStage string
	flashErr := flash(ctx, tr, selected.bytes, updater.FlashOptions{
		Offset: selected.preview.FlashOffset, VerifyMD5: true,
		OnProgress: func(p updater.Progress) {
			s.mutateUpgrade(func(u *UpgradeState) {
				u.Sent, u.Total = p.SentBytes, p.TotalBytes
				logKey := ""
				switch p.Stage {
				case updater.StageReset:
					u.Step, u.Stage, logKey = StepBegin, "", "backend.upgrade.flashReset"
				case updater.StageSync:
					u.Step, u.Stage, logKey = StepBegin, "", key("backend.upgrade.flashSync", "backend.upgrade.otaSync")
				case updater.StageErase:
					u.Step, u.Stage, logKey = StepBegin, session.StageErasing, key("backend.upgrade.flashErase", "backend.upgrade.otaErase")
				case updater.StageTransferring:
					u.Step, u.Stage, logKey = StepTransfer, session.StageTransferring, key("backend.upgrade.flashTransfer", "backend.upgrade.otaTransfer")
				case updater.StageVerifying:
					u.Step, u.Stage, logKey = StepVerifyCommit, session.StageVerifying, key("backend.upgrade.flashVerify", "backend.upgrade.otaVerify")
				case updater.StageRebooting:
					u.Step, u.Stage, logKey = StepReconnectApp, "", key("backend.upgrade.flashReboot", "backend.upgrade.otaReboot")
				}
				if logKey != "" && previousStage != p.Stage {
					s.appendUpgradeLogLocked(u.Step, "INFO", i18nMessage(logKey))
				}
				if p.Message != "" {
					s.appendUpgradeLogLocked(u.Step, "INFO", p.Message)
				}
				previousStage = p.Stage
			})
			if selected.preview.OTA && p.Stage == updater.StageVerifying {
				// 切换启动槽后不能中止：此时复位会让尚未确认的新固件回滚。
				s.mu.Lock()
				s.state.CanCancel = false
				s.mu.Unlock()
			}
		},
	})
	if err := errors.Join(flashErr, tr.Close()); err != nil {
		return fail(err)
	}
	s.mu.Lock()
	s.state.CanCancel = false
	s.mu.Unlock()
	s.setBusy(i18nMessage("backend.busy.waitApp"))
	s.advanceUpgradeStep(StepReconnectApp, "INFO", i18nMessage("backend.upgrade.flashReconnect"))
	if err := s.reconnectWithWait(ctx, old, product.ModeApp, true); err != nil {
		return fail(wrapI18nError(key("backend.upgrade.flashReconnectFailed", "backend.upgrade.otaReconnectFailed"), err))
	}
	observed := ""
	if firmware := s.Snapshot().Firmware; firmware != nil {
		observed = firmware.Current
	}
	s.mutateUpgrade(func(u *UpgradeState) { u.Observed = observed })
	// 读不到版本时不判失败：镜像已通过 MD5 校验，结果中不显示实际版本。
	if target := selected.preview.Version; observed != "" && target != "" && observed != target {
		return fail(i18nError("backend.upgrade.flashVersionMismatch", messageArgs{"observed": observed, "target": target}))
	}
	msg := i18nMessage(key("backend.upgrade.flashVerified", "backend.upgrade.otaVerified"))
	s.mutateUpgrade(func(u *UpgradeState) {
		u.Status, u.Message = verified, msg
		u.Sent = u.Total
		s.appendUpgradeLogLocked(StepReconnectApp, "INFO", msg)
	})
	return nil
}

func (s *Service) applyUpgradeProgress(p session.InstallProgress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	prevStage := s.upgradeLastStage
	s.state.Upgrade.Stage = p.Stage
	s.state.Upgrade.Sent, s.state.Upgrade.Total = p.SentBytes, p.TotalBytes
	if p.Stage != prevStage {
		stageElapsedMs := int64(0)
		if !s.upgradeStageSince.IsZero() {
			stageElapsedMs = max(now.Sub(s.upgradeStageSince).Milliseconds(), 0)
		}
		switch p.Stage {
		case session.StageDeviceInfo:
			s.state.Upgrade.Step = StepVerifyBoot
			s.appendUpgradeLogLocked(StepVerifyBoot, "INFO", i18nMessage("backend.upgrade.protocolInfoVerified"))
		case session.StageErasing:
			s.state.Upgrade.Step = StepBegin
			if prevStage == session.StageTransferring || prevStage == session.StageVerifying {
				s.appendUpgradeLogLocked(StepBegin, "WARN", i18nMessage("backend.upgrade.frameSyncRetry"))
			} else {
				s.appendUpgradeLogLocked(StepBegin, "INFO", i18nMessage("backend.upgrade.secondaryErasing"))
			}
		case session.StageTransferring:
			s.state.Upgrade.Step = StepTransfer
			s.appendUpgradeLogLocked(StepTransfer, "INFO",
				i18nMessage("backend.upgrade.eraseCompleted", messageArgs{"elapsedMs": stageElapsedMs, "bytes": p.TotalBytes}))
		case session.StageVerifying:
			s.state.Upgrade.Step = StepVerifyCommit
			if stageElapsedMs > 0 && p.TotalBytes > 0 {
				kbps := float64(p.TotalBytes) / float64(stageElapsedMs) // B/ms ≈ kB/s (1000 B/s)
				s.appendUpgradeLogLocked(StepVerifyCommit, "INFO",
					i18nMessage("backend.upgrade.transferCompletedMeasured", messageArgs{"bytes": p.TotalBytes, "elapsedMs": stageElapsedMs, "rate": fmt.Sprintf("%.1f", kbps*1000.0/1024.0)}))
			} else {
				s.appendUpgradeLogLocked(StepVerifyCommit, "INFO",
					i18nMessage("backend.upgrade.transferCompleted", messageArgs{"bytes": p.TotalBytes}))
			}
		case session.StageCommitting:
			s.state.Upgrade.Step = StepVerifyCommit
			s.state.CanCancel = false
			s.appendUpgradeLogLocked(StepVerifyCommit, "INFO",
				i18nMessage("backend.upgrade.commitSending", messageArgs{"elapsedMs": stageElapsedMs}))
		}
		s.upgradeLastStage = p.Stage
		s.upgradeStageSince = now
	} else if p.Stage == session.StageCommitting {
		s.state.CanCancel = false
	}
	s.dirty = true
}

func checkPreflight(state State, img ImagePreview) error {
	if state.Info == nil {
		return i18nError("backend.upgrade.infoUnavailable", messageArgs{"error": state.InfoError})
	}
	if state.Config == nil || !state.Config.Provisioned {
		return i18nError("backend.upgrade.configUnavailable", messageArgs{"error": state.ConfigError})
	}
	info := state.Info
	if info.HardwareID != img.HardwareID || info.BoardID != img.BoardID || info.BoardRevision != img.BoardRevision {
		return i18nError("backend.upgrade.hardwareMismatch")
	}
	if uint64(img.Size) > uint64(info.ImageCapacity) {
		return i18nError("backend.upgrade.capacityExceeded")
	}
	return nil
}

func (s *Service) failInstall(err error) error {
	msg := i18nMessage("backend.upgrade.notSubmitted", messageArgs{"error": err.Error()})
	level := "ERROR"
	if errors.Is(err, context.Canceled) {
		msg = i18nMessage("backend.upgrade.cancelled")
		level = "WARN"
	}
	s.mutateUpgrade(func(u *UpgradeState) {
		u.Status = failed
		u.Message = msg
		s.appendUpgradeLogLocked(u.Step, level, msg)
	})
	s.note("WARN", msg)
	return nil
}

func (s *Service) CancelUpgrade() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.CanCancel && s.cancelUpgrade != nil {
		s.state.CanCancel = false
		s.cancelUpgrade()
		s.dirty = true
	}
}

func (s *Service) VerifyUpgrade() error {
	end, err := s.begin(i18nMessage("backend.busy.verifyUpgrade"))
	if err != nil {
		return err
	}
	defer end()
	if !blocksInstall(s.Snapshot().Upgrade.Status) {
		return i18nError("backend.upgrade.noneToVerify")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	defer cancel()
	if s.conn == nil {
		if s.reconnectFrom == nil {
			return i18nError("backend.upgrade.reconnectOriginal")
		}
		if err := s.reconnect(ctx, *s.reconnectFrom, product.ModeUnknown); err != nil {
			return err
		}
	}
	return s.verify(ctx)
}

// ClearUpgradeGuard 由用户核对设备后手动解除阻断，清除记录不代表升级成功。
func (s *Service) ClearUpgradeGuard(serial string) error {
	end, err := s.begin(i18nMessage("backend.busy.clearUpgradeGuard"))
	if err != nil {
		return err
	}
	defer end()
	current := s.Snapshot().Upgrade
	if !blocksInstall(current.Status) {
		return i18nError("backend.upgrade.noneToVerify")
	}
	if s.conn == nil {
		return i18nError("backend.upgrade.reconnectOriginal")
	}
	d := s.conn.Device()
	if serial == "" || serial != d.SerialNumber || serial != current.Serial {
		return i18nError("backend.upgrade.confirmSerialMismatch")
	}
	if err := removeGuard(s.guardPath(d)); err != nil {
		return wrapI18nError("backend.upgrade.guardClearFailed", err)
	}
	s.noPendingSerial = ""
	s.updateUpgrade(UpgradeState{})
	s.note("WARN", i18nMessage("backend.upgrade.guardCleared", messageArgs{"product": d.Candidate.Product, "serial": serial}))
	return nil
}

func (s UpgradeState) sameVersion() bool {
	return s.Before != "" && s.Target == s.Before
}

func (s *Service) verify(ctx context.Context) error {
	current := s.Snapshot().Upgrade
	d := s.conn.Device()
	if d.SerialNumber == "" || d.SerialNumber != current.Serial {
		return i18nError("backend.upgrade.serialMismatch")
	}
	path := s.guardPath(d)
	if d.Mode == product.ModeBoot {
		s.noPendingSerial = ""
		if !d.FWUP.HasCapability(fwup.CapSlotInfo) {
			current.Message = i18nMessage("backend.upgrade.slotInfoUnavailable")
		} else {
			slots, err := s.conn.SlotInfo(ctx)
			if err != nil {
				return err
			}
			if slots.Secondary.SwapMagic == 0 && slots.Secondary.ImageOK == 0 {
				s.noPendingSerial = d.SerialNumber
			}
			if slots.Secondary.SwapMagic == 1 && slots.Secondary.ImageOK == 0 {
				if current.Status != submitted {
					current.Status = pending
				}
				current.Message = i18nMessage("backend.upgrade.secondaryPending")
			} else if s.noPendingSerial == d.SerialNumber {
				current.Message = i18nMessage("backend.upgrade.secondaryNotPending")
			} else {
				current.Message = i18nMessage("backend.upgrade.secondaryUnclear")
			}
		}
		s.mutateUpgrade(func(u *UpgradeState) {
			u.Status = current.Status
			u.Message = current.Message
			u.Step = StepReconnectApp
			s.appendUpgradeLogLocked(StepReconnectApp, "INFO", current.Message)
		})
		return nil
	}
	if d.Mode != product.ModeApp {
		return i18nError("backend.upgrade.modeUnknown")
	}
	info, err := s.conn.DeviceInfo(ctx)
	if err != nil {
		return err
	}
	current.Observed = info.ApplicationVersion.String()
	s.mu.Lock()
	s.state.Info, s.state.InfoError = &info, ""
	s.mu.Unlock()
	if current.Target != "" && current.Observed == current.Target && (current.Status == submitted || !current.sameVersion()) {
		current.Status = verified
		current.Message = i18nMessage("backend.upgrade.targetVerified")
	} else if s.noPendingSerial == d.SerialNumber && current.Status != submitted && current.Before != "" && current.Observed == current.Before && !current.sameVersion() {
		current.Status = retryable
		current.Message = i18nMessage("backend.upgrade.retryable")
	} else if current.sameVersion() {
		current.Message = i18nMessage("backend.upgrade.sameVersion")
	} else {
		current.Message = i18nMessage("backend.upgrade.resultUnclear")
	}
	if !blocksInstall(current.Status) {
		if err := removeGuard(path); err != nil {
			return err
		}
	}
	s.mutateUpgrade(func(u *UpgradeState) {
		u.Status = current.Status
		u.Observed = current.Observed
		u.Message = current.Message
		u.Step = StepReconnectApp
		level := "INFO"
		if blocksInstall(current.Status) {
			level = "WARN"
		}
		s.appendUpgradeLogLocked(StepReconnectApp, level,
			i18nMessage("backend.upgrade.appVersionChecked", messageArgs{"version": current.Observed, "result": current.Message}))
	})
	s.note("INFO", current.Message)
	return nil
}

func blocksInstall(status string) bool {
	return status == unknown || status == pending || status == submitted
}

func (s *Service) updateUpgrade(current UpgradeState) {
	s.mu.Lock()
	s.state.Upgrade = current
	s.dirty = true
	s.mu.Unlock()
}

func (s *Service) mutateUpgrade(fn func(*UpgradeState)) {
	s.mu.Lock()
	fn(&s.state.Upgrade)
	s.dirty = true
	s.mu.Unlock()
}

func (s *Service) advanceUpgradeStep(step UpgradeStep, level, msg string) {
	s.mu.Lock()
	s.state.Upgrade.Step = step
	s.upgradeStageSince = time.Now()
	s.appendUpgradeLogLocked(step, level, msg)
	s.dirty = true
	s.mu.Unlock()
}

func (s *Service) recordUpgradeLog(step UpgradeStep, level, msg string) {
	s.mu.Lock()
	s.appendUpgradeLogLocked(step, level, msg)
	s.dirty = true
	s.mu.Unlock()
}

func (s *Service) appendUpgradeLogLocked(step UpgradeStep, level, msg string) {
	now := time.Now()
	var elapsed int64
	if !s.upgradeStartedAt.IsZero() {
		elapsed = now.Sub(s.upgradeStartedAt).Milliseconds()
		if elapsed < 0 {
			elapsed = 0
		}
	}
	if len(s.state.Upgrade.Logs) >= maxUpgradeLogs {
		s.state.Upgrade.Logs = append([]UpgradeLogEntry(nil), s.state.Upgrade.Logs[1:]...)
	}
	s.state.Upgrade.Logs = append(s.state.Upgrade.Logs, UpgradeLogEntry{
		Time:      now.Format("15:04:05.000"),
		Step:      step,
		Level:     level,
		Message:   msg,
		ElapsedMs: elapsed,
	})
}

func (s *Service) guardPath(d core.Device) string {
	identity := sha256.Sum256([]byte(string(d.Candidate.Product) + "\x00" + d.SerialNumber))
	return filepath.Join(s.guardDir, fmt.Sprintf("%x.json", identity))
}

func (s *Service) loadUpgradeGuard(d core.Device) {
	current := UpgradeState{}
	if d.SerialNumber != "" {
		data, err := os.ReadFile(s.guardPath(d))
		if !errors.Is(err, os.ErrNotExist) {
			current = UpgradeState{Status: unknown, Serial: d.SerialNumber, Message: i18nMessage("backend.upgrade.previousUnknown")}
			var guard upgradeGuard
			if err == nil {
				err = json.Unmarshal(data, &guard)
			}
			if err != nil || guard.Before == "" || guard.Target == "" {
				current.Message = i18nMessage("backend.upgrade.guardUnreadable")
			} else {
				current.Before, current.Target = guard.Before, guard.Target
				if guard.Confirmed {
					current.Status = submitted
					current.Message = i18nMessage("backend.upgrade.previousConfirmed")
				}
			}
		}
	}
	s.mu.Lock()
	s.state.Upgrade, s.state.Image = current, nil
	s.dirty = true
	s.mu.Unlock()
}

func writeGuard(path string, guard upgradeGuard) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".upgrade-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(guard)
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return syncGuardDir(dir)
}

func removeGuard(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// 上次删除可能成功但同步失败，文件已不存在时也重试同步。
	err := syncGuardDir(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func syncGuardDir(path string) error {
	// Windows 的 os.File.Sync 无法同步目录句柄。
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
