package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"devicetool/core"
	"github.com/wailsapp/wails/v3/pkg/updater"
)

type UpdateStatus string

const (
	UpdateIdle        UpdateStatus = ""
	UpdateChecking    UpdateStatus = "checking"
	UpdateLatest      UpdateStatus = "latest"
	UpdateAvailable   UpdateStatus = "available"
	UpdateDownloading UpdateStatus = "downloading"
	UpdateReady       UpdateStatus = "ready"
	UpdateRestarting  UpdateStatus = "restarting"
)

const (
	updateCheckTimeout     = time.Minute
	updateDownloadTimeout  = time.Hour // 只防连接停滞；慢速网络由用户取消
	updateProgressInterval = 150 * time.Millisecond
)

// UpdateState 描述程序自身的在线更新，与设备固件升级无关。
type UpdateState struct {
	Supported bool // 只有 Windows 和 Linux 发布版支持；开发构建不支持
	Current   string
	Status    UpdateStatus
	Version   string
	URL       string // 发布说明页
	Error     string
	Written   int64
	Total     int64
}

type appUpdate struct {
	updater    *updater.Updater
	source     *updateSource
	cancel     context.CancelFunc
	executable func() (string, error)
	restart    func(context.Context) error
	reportedAt time.Time
}

// EnableUpdates 接入程序更新，并清理上次更新留下的旧程序。supported 为 false 或版本号不是发布格式时只记录当前版本。
func EnableUpdates(s *Service, u *updater.Updater, version string, supported bool) error {
	if err := enableUpdates(s, u, version, supported, updater.Config{}, updateBaseURL); err != nil || s.update == nil {
		return err
	}
	if path, err := s.update.executable(); err == nil {
		go cleanReplacedPrograms(context.Background(), path, replacedCleanupInterval)
	}
	return nil
}

func enableUpdates(s *Service, u *updater.Updater, version string, supported bool, cfg updater.Config, base string) error {
	s.mu.Lock()
	s.state.Update = UpdateState{Current: version}
	s.mu.Unlock()
	if _, ok := parseVersion(version); !ok || !supported {
		return nil
	}
	source, err := newUpdateSource(base, s.updateProgress)
	if err != nil {
		return err
	}
	cfg.CurrentVersion, cfg.Providers = version, []updater.Provider{source}
	if err := u.Init(cfg); err != nil {
		return err
	}
	s.mu.Lock()
	s.update = &appUpdate{updater: u, source: source, executable: os.Executable, restart: u.Restart}
	s.state.Update.Supported = true
	s.mu.Unlock()
	return nil
}

// beginUpdate 切换到 next；已有更新操作时返回错误。更新操作不占用设备操作入口，下载时仍可维护设备。
func (s *Service) beginUpdate(next UpdateStatus, timeout time.Duration, allowed ...UpdateStatus) (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return nil, nil, i18nError("backend.service.closing")
	}
	if s.update == nil {
		return nil, nil, i18nError("backend.update.unsupported")
	}
	ok := false
	for _, status := range allowed {
		ok = ok || s.state.Update.Status == status
	}
	if !ok {
		return nil, nil, i18nError("backend.update.inProgress")
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	s.operations.Add(1)
	s.update.cancel = cancel
	s.state.Update.Status, s.state.Update.Error = next, ""
	s.dirty = true
	return ctx, func() { cancel(); s.operations.Done() }, nil
}

func (s *Service) finishUpdate(change func(*UpdateState)) {
	s.mu.Lock()
	change(&s.state.Update)
	s.dirty = true
	s.mu.Unlock()
}

// CheckUpdate 查询新版本；prereleases 为 true 时包含测试版。
func (s *Service) CheckUpdate(prereleases bool) error {
	ctx, end, err := s.beginUpdate(UpdateChecking, updateCheckTimeout, UpdateIdle, UpdateLatest, UpdateAvailable)
	if err != nil {
		return err
	}
	defer end()
	s.update.source.prereleases.Store(prereleases)
	release, err := s.update.updater.Check(ctx)
	if err != nil {
		err = wrapI18nError("backend.update.checkFailed", err)
	}
	s.finishUpdate(func(u *UpdateState) {
		*u = UpdateState{Supported: true, Current: u.Current, Status: UpdateLatest, Error: message(err)}
		if err != nil {
			u.Status = UpdateIdle
		} else if release != nil {
			u.Status, u.Version = UpdateAvailable, release.Version
			u.URL = updateBaseURL + "/releases/tag/v" + release.Version
		}
	})
	return err
}

// DownloadUpdate 下载、校验并暂存更新；重启前不改动正在运行的程序。
func (s *Service) DownloadUpdate() error {
	ctx, end, err := s.beginUpdate(UpdateDownloading, updateDownloadTimeout, UpdateAvailable)
	if err != nil {
		return err
	}
	defer end()
	// 替换发生在程序退出之后，届时失败用户看不到原因，所以先确认目录可写。
	if err = s.checkUpdateTarget(); err != nil {
		err = wrapI18nError("backend.update.directoryReadOnly", err)
	} else if err = s.update.updater.DownloadAndInstall(ctx); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
		err = wrapI18nError("backend.update.downloadFailed", err)
	}
	cancelled := err != nil && errors.Is(ctx.Err(), context.Canceled)
	if cancelled {
		err = nil
	}
	s.finishUpdate(func(u *UpdateState) {
		u.Status, u.Error = UpdateReady, message(err)
		if err != nil || cancelled {
			u.Status, u.Written = UpdateAvailable, 0
		}
	})
	return err
}

func (s *Service) checkUpdateTarget() error {
	path, err := s.update.executable()
	if err != nil {
		return err
	}
	probe, err := os.CreateTemp(filepath.Dir(path), ".devicetool-update-*")
	if err != nil {
		return err
	}
	return errors.Join(probe.Close(), os.Remove(probe.Name()))
}

func (s *Service) CancelUpdate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.update != nil && s.state.Update.Status == UpdateDownloading {
		s.update.cancel()
	}
}

// RestartToUpdate 退出程序，由更新助手替换可执行文件后重新启动。设备操作进行中时拒绝。
//
// 不能计入 s.operations：Restart 会同步执行 ServiceShutdown，而后者等待所有操作结束，会死锁。
// 改为直接占用 Busy，阻止在退出前开始新的设备操作。
func (s *Service) RestartToUpdate() error {
	s.mu.Lock()
	var err error
	switch {
	case s.closing:
		err = i18nError("backend.service.closing")
	case s.update == nil || s.state.Update.Status != UpdateReady:
		err = i18nError("backend.update.inProgress")
	case s.state.Busy != "":
		err = core.ErrBusy
	}
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.state.Busy = i18nMessage("backend.busy.restartUpdate")
	s.state.Update.Status, s.state.Update.Error = UpdateRestarting, ""
	s.dirty = true
	s.mu.Unlock()

	if err := s.update.restart(context.Background()); err != nil {
		err = wrapI18nError("backend.update.restartFailed", err)
		s.finishUpdate(func(u *UpdateState) { u.Status, u.Error = UpdateReady, message(err) })
		s.mu.Lock()
		s.state.Busy = ""
		s.mu.Unlock()
		return err
	}
	return nil
}

func (s *Service) updateProgress(written, total int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if written != total && now.Sub(s.update.reportedAt) < updateProgressInterval {
		return
	}
	s.update.reportedAt = now
	s.state.Update.Written, s.state.Update.Total = written, total
	s.dirty = true
}
