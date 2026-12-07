package app

import (
	"context"
	"errors"
	"time"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/session"
)

// USBHost 在 boot_go 之后监听 300 ms。为镜像检查和监听窗口留出时间，避免主动 HELLO 把正常启动留在 Recovery。
const usbhostAppReconnectDelay = time.Second

func (s *Service) SwitchMode(mode product.Mode) error {
	end, err := s.begin(i18nMessage("backend.busy.switchMode"))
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
		return i18nError("backend.connection.required")
	}
	if mode != product.ModeBoot && mode != product.ModeApp {
		return i18nError("backend.reconnect.unsupportedMode")
	}
	d := s.conn.Device()
	if d.Mode == mode {
		return nil
	}
	if d.SerialNumber == "" {
		return i18nError("backend.reconnect.serialRequired")
	}
	if !d.FWUP.HasCapability(fwup.CapReboot) {
		return i18nError("backend.reconnect.capabilityRequired")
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
	s.setBusy(i18nMessage("backend.busy.waitMode", messageArgs{"mode": mode}))
	if err := s.reconnect(ctx, d, mode); err != nil {
		return joinI18nErrors(rebootErr, err)
	}
	return nil
}

func (s *Service) reconnect(ctx context.Context, old core.Device, target product.Mode) error {
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	if old.SerialNumber == "" && (old.Candidate.Product != product.USBHost || target != product.ModeUnknown) {
		return i18nError("backend.reconnect.noSerial")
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
					// 为首档快速 HELLO、全档被动监听和全档主动探测预留时间。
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
				lastErr = i18nError("backend.reconnect.stillInMode", messageArgs{"mode": conn.Device().Mode})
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
			return wrapI18nError("backend.reconnect.sameDeviceTimeout", joinI18nErrors(ctx.Err(), lastErr))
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
