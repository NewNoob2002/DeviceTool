package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/session"
)

// USBHost 在 boot_go 之后监听 300 ms。为镜像检查和监听窗口留出时间，避免主动 HELLO 把正常启动留在 Recovery。
const usbhostAppReconnectDelay = time.Second

func (s *Service) SwitchMode(mode product.Mode) error {
	end, err := s.begin("正在切换设备模式")
	if err != nil {
		return err
	}
	defer end()
	return s.switchMode(s.ctx, mode)
}

func (s *Service) setBusy(message string) {
	s.mu.Lock()
	s.state.Busy = message
	s.dirty = true
	s.mu.Unlock()
}

func (s *Service) switchMode(ctx context.Context, mode product.Mode) error {
	return s.switchModeWithHook(ctx, mode, nil)
}

func (s *Service) switchModeWithHook(ctx context.Context, mode product.Mode, onReconnecting func()) error {
	if s.conn == nil {
		return errors.New("请先连接设备")
	}
	if mode != product.ModeBoot && mode != product.ModeApp {
		return errors.New("不支持的目标模式")
	}
	d := s.conn.Device()
	if d.Mode == mode {
		return nil
	}
	if d.SerialNumber == "" {
		return errors.New("设备序列号缺失，无法在复位后确认身份")
	}
	if !d.FWUP.HasCapability(fwup.CapReboot) {
		return errors.New("当前固件未声明 REBOOT 能力")
	}
	target := fwup.RebootApplication
	if mode == product.ModeBoot {
		target = fwup.RebootRecovery
	}
	request, cancel := context.WithTimeout(ctx, 3*time.Second)
	rebootErr := s.conn.Reboot(request, target)
	cancel()
	var deviceErr *fwup.DeviceError
	if errors.As(rebootErr, &deviceErr) || errors.Is(rebootErr, session.ErrCapability) {
		return rebootErr
	}
	if err := s.detach(); err != nil {
		s.note("WARN", err.Error())
	}
	if onReconnecting != nil {
		onReconnecting()
	}
	s.setBusy("正在等待 " + string(mode) + " 重连")
	if err := s.reconnect(ctx, d, mode); err != nil {
		return errors.Join(rebootErr, err)
	}
	return nil
}

func (s *Service) reconnect(ctx context.Context, old core.Device, target product.Mode) error {
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	if old.SerialNumber == "" && (old.Candidate.Product != product.USBHost || target != product.ModeUnknown) {
		return errors.New("设备没有可核对的序列号")
	}
	if old.Candidate.Product == product.USBHost && target == product.ModeApp {
		wait := time.NewTimer(usbhostAppReconnectDelay)
		defer wait.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wait.C:
		}
	}
	var lastErr error
	for attempt := 0; ; attempt++ {
		candidates, err := s.client.Discover(ctx)
		if err != nil {
			lastErr = err
		}
		for _, c := range candidates {
			if !reconnectCandidate(old.Candidate, c, target) {
				continue
			}
			options := core.ConnectOptions{ExpectedDeviceSerial: old.SerialNumber}
			if c.Product == product.USBHost {
				switch {
				case target == product.ModeBoot:
					options.CatchBootWindow = true
				case attempt == 0 && target == product.ModeApp:
					options.BaudRate = s.preferredBaud
				case attempt == 0 && target == product.ModeUnknown:
					options.BaudRate = old.BaudRate
				}
			}
			probeTimeout := 4 * time.Second
			var tracker *baudProbeTracker
			if c.Product == product.USBHost && (options.CatchBootWindow || options.BaudRate == 0) {
				tracker = s.newBaudProbeTracker(key(c), c.Port)
				if options.CatchBootWindow {
					tracker.startBootWindow()
				} else {
					// 自动匹配先监听所有候选波特率，再主动发 HELLO。
					probeTimeout = 12 * time.Second
					options.OnBaudProbe = tracker.onProbe
				}
			}
			probe, finish := context.WithTimeout(ctx, probeTimeout)
			conn, err := s.client.Connect(probe, c, options)
			finish()
			if tracker != nil {
				tracker.finish(conn, err)
			}
			if err != nil {
				lastErr = err
				continue
			}
			if target != product.ModeUnknown && conn.Device().Mode != target {
				_ = conn.Close()
				lastErr = fmt.Errorf("设备仍处于 %s 模式", conn.Device().Mode)
				continue
			}
			s.attach(conn)
			s.refreshInfo(ctx, conn)
			return nil
		}
		wait := time.NewTimer(300 * time.Millisecond)
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("同一设备未重连：%w", errors.Join(ctx.Err(), lastErr))
		case <-wait.C:
		}
	}
}

func reconnectCandidate(old, candidate core.Candidate, target product.Mode) bool {
	if old.Product != candidate.Product {
		return false
	}
	if old.Product == product.USBHost {
		return candidate.Port == old.Port && (old.SerialNumber == "" || old.SerialNumber == candidate.SerialNumber)
	}
	return old.SerialNumber != "" && old.SerialNumber == candidate.SerialNumber &&
		(target == product.ModeUnknown || candidate.Mode == target)
}
