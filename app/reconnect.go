package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
)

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
	return s.reconnectWithWait(ctx, old, target, false)
}

func (s *Service) reconnectWithWait(ctx context.Context, old core.Device, target product.Mode, postInstall bool) error {
	descriptor, err := old.Descriptor()
	if err != nil {
		return err
	}
	serialLink := descriptor.SerialLink()
	if old.SerialNumber == "" && (!serialLink || descriptor.SupportsFWUP()) &&
		(descriptor.IdentitySource != product.IdentityFromProductConfig || target != product.ModeUnknown) {
		return i18nError("backend.reconnect.noSerial")
	}
	var delay time.Duration
	if target == product.ModeApp {
		ms := descriptor.AppReconnectDelayMS
		if postInstall && descriptor.PostInstallReconnectDelayMS > 0 {
			ms = descriptor.PostInstallReconnectDelayMS
		}
		delay = time.Duration(max(ms, 0)) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, delay+16*time.Second)
	defer cancel()
	if delay > 0 {
		wait := s.waitFn
		if wait == nil {
			wait = waitReconnectDelay
		}
		if err := wait(ctx, delay); err != nil {
			return err
		}
	}
	// 候选记录的是连接时枚举到的序列号。首次写号后，设备复位会改用产品序列号枚举，须按更新后的身份匹配。
	expected := old.Candidate
	if !serialLink && descriptor.IdentitySource == product.IdentityFromUSB {
		expected.SerialNumber = old.SerialNumber
	}
	var lastErr error
	for attempt := 0; ; attempt++ {
		candidates, err := s.client.Discover(ctx)
		if err != nil {
			lastErr = err
		}
		for _, c := range candidates {
			if !reconnectCandidate(expected, c, target, serialLink) {
				continue
			}
			c.Product = old.Candidate.Product
			options := core.ConnectOptions{ExpectedDeviceSerial: old.SerialNumber}
			if serialLink {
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
			if serialLink && (options.CatchBootWindow || options.BaudRate == 0) {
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

func waitReconnectDelay(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func reconnectCandidate(old, candidate core.Candidate, target product.Mode, serialLink bool) bool {
	if candidate.Product != "" && candidate.Product != old.Product {
		return false
	}
	if serialLink {
		return candidate.Port == old.Port && (old.SerialNumber == "" || old.SerialNumber == candidate.SerialNumber)
	}
	return (candidate.Product != "" || slices.Contains(candidate.PossibleProducts, old.Product)) &&
		old.SerialNumber != "" && old.SerialNumber == candidate.SerialNumber &&
		(target == product.ModeUnknown || candidate.Mode == target)
}
