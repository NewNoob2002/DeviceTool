package app

import "time"

const (
	watchInterval = time.Second
	// 刚插入的设备可能还在安装驱动或设置权限，扫描失败后按监视周期重试。
	watchScanRetries = 5
)

// deviceWatch 记录插拔监视的进度，只在监视 goroutine 中使用。
type deviceWatch struct {
	ready         bool
	seen, pending string
	settling      bool
	retries       int
}

// startWatch 周期检查设备插拔。libusb 在 Windows 上不支持热插拔事件，因此两个平台统一轮询。
func (s *Service) startWatch(interval time.Duration) {
	done := make(chan struct{})
	s.watchDone = done
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var watch deviceWatch
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.checkDevices(&watch)
			}
		}
	}()
}

// checkDevices 发现在线设备变化后递增 DevicesRevision，由界面重新扫描。
// 操作期间不检查，避免升级时访问总线；期间发生的变化在操作结束后补报。
func (s *Service) checkDevices(w *deviceWatch) {
	s.mu.Lock()
	skip := s.closing || s.state.Busy != ""
	scanFailed := s.scanFailed
	s.mu.Unlock()
	if skip {
		return
	}
	now, err := s.client.Presence()
	if err != nil {
		return // 瞬时枚举失败，下个周期再查
	}
	switch {
	case !w.ready:
		w.ready, w.seen = true, now
		return
	case now == w.seen:
		w.settling = false
		if !scanFailed || w.retries == 0 {
			return
		}
		w.retries--
	case !w.settling || now != w.pending:
		// 连续两次一致才上报，避开设备重新枚举的中间状态。
		w.settling, w.pending = true, now
		return
	default:
		w.settling, w.seen, w.retries = false, now, watchScanRetries
	}
	s.mu.Lock()
	s.state.DevicesRevision++
	s.dirty = true
	s.mu.Unlock()
}
