package app

import (
	"context"
	"errors"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

const (
	// 固件 FWUP 空闲 5 s 后释放会话。每 2.5 s 发只读请求，给串口应答留出余量。
	heartbeatInterval = 2500 * time.Millisecond
	heartbeatTimeout  = 1500 * time.Millisecond
	heartbeatMisses   = 3
)

type heartbeatState struct {
	conn   *core.Connection
	misses int
}

func (s *Service) startHeartbeat(interval time.Duration) {
	done := make(chan struct{})
	s.heartbeatDone = done
	go func() {
		defer close(done)
		s.runHeartbeat(interval)
	}()
}

func (s *Service) runHeartbeat(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var state heartbeatState
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.checkHeartbeat(&state)
		}
	}
}

func (s *Service) checkHeartbeat(state *heartbeatState) {
	s.mu.Lock()
	conn := s.conn
	if state.conn != conn {
		*state = heartbeatState{conn: conn}
	}
	if conn == nil || s.closing || s.ctx.Err() != nil || s.state.Busy != "" {
		s.mu.Unlock()
		return
	}
	probe := make(chan struct{})
	s.heartbeatProbe = probe
	s.mu.Unlock()

	old := conn.Device()
	ctx, cancel := context.WithTimeout(s.ctx, heartbeatTimeout)
	observed := old
	var err error
	if conn.Descriptor().SupportsFWUP() {
		observed, err = conn.ProbeDevice(ctx)
	} else {
		_, err = conn.RequestDBG1(ctx, dbg1.CmdHello, nil)
	}
	cancel()

	s.mu.Lock()
	s.heartbeatProbe = nil
	close(probe)
	if s.closing || s.ctx.Err() != nil || errors.Is(err, core.ErrBusy) {
		s.mu.Unlock()
		return
	}
	if err != nil {
		state.misses++
	} else {
		state.misses = 0
	}
	changed := err == nil && (observed.Mode != old.Mode || observed.SerialNumber != old.SerialNumber)
	if s.state.Busy != "" || (!changed && state.misses < heartbeatMisses) {
		s.mu.Unlock()
		return
	}
	end := s.startOperationLocked(i18nMessage("backend.busy.waitDevice"))
	s.mu.Unlock()
	defer end()

	if changed {
		s.note("INFO", i18nMessage("backend.heartbeat.deviceChanged", messageArgs{"oldMode": old.Mode, "oldSerial": old.SerialNumber, "mode": observed.Mode, "serial": observed.SerialNumber}))
	} else {
		s.note("WARN", i18nMessage("backend.heartbeat.deviceOffline", messageArgs{"count": state.misses, "error": message(err)}))
	}
	if err := s.detach(); err != nil {
		s.note("WARN", err.Error())
	}
	if changed {
		old.SerialNumber = observed.SerialNumber
	}
	if err := s.reconnect(s.ctx, old, product.ModeUnknown); err != nil {
		if s.ctx.Err() == nil {
			s.note("WARN", i18nMessage("backend.heartbeat.reconnectFailed", messageArgs{"error": err.Error()}))
		}
		return
	}
	if changed {
		s.prepared = nil
		s.noPendingSerial = ""
		s.loadUpgradeGuard(s.conn.Device())
	}
}
