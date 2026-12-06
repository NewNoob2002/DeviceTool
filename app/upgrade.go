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

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/image"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/session"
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
}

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
	end, err := s.begin("正在选择固件")
	if err != nil {
		return err
	}
	defer end()
	state := s.Snapshot()
	if state.Info == nil || state.Info.ImageCapacity == 0 {
		return errors.New("请先连接设备并读取镜像容量")
	}
	if blocksInstall(state.Upgrade.Status) {
		return errors.New("请先核对前一次升级结果")
	}
	desktop := application.Get()
	path, err := desktop.Dialog.OpenFile().AttachToWindow(desktop.Window.Current()).
		SetTitle("选择已签名的 MCUboot 镜像").AddFilter("MCUboot 镜像", "*.bin").PromptForSingleSelection()
	if path == "" || err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(state.Info.ImageCapacity)+1))
	if err != nil {
		return err
	}
	if uint64(len(data)) > uint64(state.Info.ImageCapacity) {
		return errors.New("镜像超出设备槽容量")
	}
	parsed, err := image.Parse(data)
	if err != nil {
		return err
	}
	m := parsed.Meta
	s.prepared = &firmware{bytes: data, preview: ImagePreview{
		Name: filepath.Base(path), Size: len(data), Version: m.Version.String(),
		HardwareID: m.HardwareID, BoardID: m.BoardID, BoardRevision: m.BoardRevision,
	}}
	s.mu.Lock()
	s.state.Image = &s.prepared.preview
	s.dirty = true
	s.mu.Unlock()
	return nil
}

func (s *Service) Install() error {
	end, err := s.begin("正在升级固件")
	if err != nil {
		return err
	}
	defer end()
	state := s.Snapshot()
	if blocksInstall(state.Upgrade.Status) {
		return errors.New("请先核对前一次升级结果")
	}
	if s.conn == nil || s.prepared == nil {
		return errors.New("请先连接设备并选择固件")
	}
	selected := s.prepared
	d := s.conn.Device()
	if d.SerialNumber == "" {
		return errors.New("设备序列号缺失，无法核对复位前后的设备身份")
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
			linkDesc = fmt.Sprintf("串口 %d bps", d.BaudRate)
		}
		s.appendUpgradeLogLocked(StepPrepareApp, "INFO",
			fmt.Sprintf("已锁定基准设备（%s）：序列号 %s，当前 App %s → 目标 %s（%d B）",
				linkDesc, d.SerialNumber, before, selected.preview.Version, selected.preview.Size))
	} else {
		s.appendUpgradeLogLocked(StepVerifyBoot, "INFO",
			fmt.Sprintf("当前已处于 Boot Recovery，跳过步骤 1–3；序列号 %s，目标 %s（%d B）",
				d.SerialNumber, selected.preview.Version, selected.preview.Size))
	}
	s.dirty = true
	s.mu.Unlock()
	s.note("INFO", "开始升级："+before+" → "+selected.preview.Version)

	if startedInApp {
		s.advanceUpgradeStep(StepEnterRecovery, "INFO", "发送 FWUP REBOOT(1)，请求进入 Boot Recovery")
		connectMsg := "REBOOT(1) 已发出，等待 USB 重枚举为 Boot PID 0x0001 并核对序列号"
		if d.Candidate.Product == product.USBHost {
			connectMsg = "REBOOT(1) 已发出，串口切换至 Boot 固定 115200 bps 并轮询 HELLO(seq=0)"
		}
		if err := s.switchModeWithHook(ctx, product.ModeBoot, func() {
			s.advanceUpgradeStep(StepConnectBoot, "INFO", connectMsg)
		}); err != nil {
			return s.failInstall(err)
		}
		bootDev := s.conn.Device()
		s.recordUpgradeLog(StepConnectBoot, "INFO",
			fmt.Sprintf("Boot Recovery 握手成功（caps=0x%02X，序列号 %s）", bootDev.FWUP.Capabilities, bootDev.SerialNumber))
	}
	if s.conn.Device().Mode != product.ModeBoot || !s.conn.Device().FWUP.IsBootRecovery() {
		return s.failInstall(errors.New("Boot 未声明安装能力"))
	}
	bootSnap := s.Snapshot()
	if err := checkPreflight(bootSnap, selected.preview); err != nil {
		return s.failInstall(err)
	}
	s.advanceUpgradeStep(StepVerifyBoot, "INFO",
		fmt.Sprintf("Boot 身份与容量核对通过（序列号 %s，镜像 %d / 容量 %d B）",
			s.conn.Device().SerialNumber, selected.preview.Size, bootSnap.Info.ImageCapacity))
	guard := upgradeGuard{Before: before, Target: selected.preview.Version}
	path := s.guardPath(d)
	// 进程在 COMMIT 应答处理前退出时，下次启动仍须核对该设备。
	if err := writeGuard(path, guard); err != nil {
		return s.failInstall(fmt.Errorf("无法保存升级核对记录：%w", err))
	}
	s.noPendingSerial = ""
	_, installErr := s.conn.Install(ctx, selected.bytes)
	if installErr != nil && !errors.Is(installErr, session.ErrCommitOutcomeUnknown) {
		if err := removeGuard(path); err != nil {
			s.mutateUpgrade(func(u *UpgradeState) {
				u.Status = unknown
				u.Message = "升级未确认，核对记录无法清理：" + err.Error()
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
		msg := "COMMIT 结果未知，请核对。设备可能已提交并复位。"
		s.mutateUpgrade(func(u *UpgradeState) {
			u.Stage = session.StageCommitting
			u.Step = StepVerifyCommit
			u.Sent = u.Total
			u.Status = unknown
			u.Message = msg
			s.appendUpgradeLogLocked(StepVerifyCommit, "WARN", "COMMIT 应答丢失/超时，结果未知（严禁自动重发 COMMIT）："+installErr.Error())
		})
		s.note("WARN", msg+" "+installErr.Error())
		if err := s.detach(); err != nil {
			s.note("WARN", "COMMIT 结果未知，关闭旧连接失败："+err.Error())
		}
		return nil
	}

	guard.Confirmed = true
	submittedMsg := "COMMIT 已确认，等待同一设备重连并核对 App 版本。"
	s.mutateUpgrade(func(u *UpgradeState) {
		u.Stage = session.StageCommitting
		u.Step = StepReconnectApp
		u.Sent = u.Total
		u.Status = submitted
		u.Message = submittedMsg
		s.appendUpgradeLogLocked(StepReconnectApp, "INFO", "COMMIT 已确认，等待 Boot 执行 boot_go() 镜像交换并重连 App")
	})
	s.note("INFO", submittedMsg)
	if err := writeGuard(path, guard); err != nil {
		s.note("ERROR", "无法保存 COMMIT 确认："+err.Error())
	}
	if err := s.detach(); err != nil {
		s.note("WARN", err.Error())
	}
	s.setBusy("正在等待 App 重连")
	if err := s.reconnect(ctx, *s.reconnectFrom, product.ModeApp); err != nil {
		s.mutateUpgrade(func(u *UpgradeState) {
			u.Message = "COMMIT 已确认。请重连同一设备并核对 App 版本。" + err.Error()
			s.appendUpgradeLogLocked(StepReconnectApp, "WARN", "自动重连 App 超时/失败："+err.Error())
		})
		return nil
	}
	reconnected := s.conn.Device()
	s.recordUpgradeLog(StepReconnectApp, "INFO",
		fmt.Sprintf("已重连 %s 模式（序列号 %s），开始核对新版本", reconnected.Mode, reconnected.SerialNumber))
	return s.verify(ctx)
}

func checkPreflight(state State, img ImagePreview) error {
	if state.Info == nil {
		return errors.New("无法读取设备信息：" + state.InfoError)
	}
	if state.Config == nil || !state.Config.Provisioned {
		return errors.New("设备未完成产品配置或无法读取配置：" + state.ConfigError)
	}
	info := state.Info
	if info.HardwareID != img.HardwareID || info.BoardID != img.BoardID || info.BoardRevision != img.BoardRevision {
		return errors.New("镜像硬件 ID、板卡 ID 或板卡修订与设备不匹配")
	}
	if uint64(img.Size) > uint64(info.ImageCapacity) {
		return errors.New("镜像超出设备槽容量")
	}
	return nil
}

func (s *Service) failInstall(err error) error {
	msg := "尚未提交更新。" + err.Error()
	level := "ERROR"
	if errors.Is(err, context.Canceled) {
		msg = "已取消升级，尚未提交更新。"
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
	end, err := s.begin("正在核对升级结果")
	if err != nil {
		return err
	}
	defer end()
	if !blocksInstall(s.Snapshot().Upgrade.Status) {
		return errors.New("没有待核对的升级")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	defer cancel()
	if s.conn == nil {
		if s.reconnectFrom == nil {
			return errors.New("请先重连原设备")
		}
		if err := s.reconnect(ctx, *s.reconnectFrom, product.ModeUnknown); err != nil {
			return err
		}
	}
	return s.verify(ctx)
}

// ClearUpgradeGuard 由用户核对设备后手动解除阻断，清除记录不代表升级成功。
func (s *Service) ClearUpgradeGuard(serial string) error {
	end, err := s.begin("正在清除升级核对记录")
	if err != nil {
		return err
	}
	defer end()
	current := s.Snapshot().Upgrade
	if !blocksInstall(current.Status) {
		return errors.New("没有待核对的升级")
	}
	if s.conn == nil {
		return errors.New("请先重连原设备")
	}
	d := s.conn.Device()
	if serial == "" || serial != d.SerialNumber || serial != current.Serial {
		return errors.New("输入的序列号与已连接设备及核对记录不匹配")
	}
	if err := removeGuard(s.guardPath(d)); err != nil {
		return fmt.Errorf("无法清除升级核对记录：%w", err)
	}
	s.noPendingSerial = ""
	s.updateUpgrade(UpgradeState{})
	s.note("WARN", fmt.Sprintf("用户手动清除了 %s 设备 %s 的升级核对记录，升级结果未经确认。", d.Candidate.Product, serial))
	return nil
}

func (s UpgradeState) sameVersion() bool {
	return s.Before != "" && s.Target == s.Before
}

func (s *Service) verify(ctx context.Context) error {
	current := s.Snapshot().Upgrade
	d := s.conn.Device()
	if d.SerialNumber == "" || d.SerialNumber != current.Serial {
		return errors.New("序列号不匹配，请重连原设备")
	}
	path := s.guardPath(d)
	if d.Mode == product.ModeBoot {
		s.noPendingSerial = ""
		if !d.FWUP.HasCapability(fwup.CapSlotInfo) {
			current.Message = "此设备 Boot 未提供 SLOT_INFO。请启动 App 并核对目标版本。"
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
				current.Message = "Secondary 已标记待交换。等待镜像交换完成后，重连 App 核对版本。"
			} else if s.noPendingSerial == d.SerialNumber {
				current.Message = "Secondary 未标记待交换。请启动 App 核对当前版本。"
			} else {
				current.Message = "Secondary 状态需继续核对。请启动 App 核对当前版本。"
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
		return errors.New("设备运行模式未知，无法核对升级结果")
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
		current.Message = "已核对设备序列号与目标 App 版本。"
	} else if s.noPendingSerial == d.SerialNumber && current.Status != submitted && current.Before != "" && current.Observed == current.Before && !current.sameVersion() {
		current.Status = retryable
		current.Message = "已核对原设备仍运行旧版本，且 Secondary 未标记待交换。可重新发起升级。"
	} else if current.sameVersion() {
		current.Message = "升级前后版本号相同，当前 App 版本无法区分此次 COMMIT 是否生效。"
	} else {
		current.Message = "当前 App 版本不足以确认升级结果，请继续核对。"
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
			fmt.Sprintf("DEVICE_INFO 核对（App=%s）：%s", current.Observed, current.Message))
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
			current = UpgradeState{Status: unknown, Serial: d.SerialNumber, Message: "前一次升级结果未知，请核对。"}
			var guard upgradeGuard
			if err == nil {
				err = json.Unmarshal(data, &guard)
			}
			if err != nil || guard.Before == "" || guard.Target == "" {
				current.Message = "升级核对记录无法读取。请核对原设备，确认后可手动清除记录。"
			} else {
				current.Before, current.Target = guard.Before, guard.Target
				if guard.Confirmed {
					current.Status = submitted
					current.Message = "前一次 COMMIT 已确认，请核对 App 版本。"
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
