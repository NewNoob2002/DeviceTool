package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/hc32-proj/devicetool/core"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/session"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const logCapacity = 1000

type LogEntry struct {
	Sequence  int
	Time      string
	UptimeMs  uint32
	HasUptime bool
	Level     string
	Source    string
	Text      string
}

type LogBatch struct {
	Entries []LogEntry
	Dropped int
}

func (s *Service) restoreDebugStream(conn *core.Connection) {
	d := conn.Device()
	if d.Mode != product.ModeApp || d.DebugError != "" {
		return
	}
	s.mu.Lock()
	setting, saved := s.debugStreams[d.SerialNumber]
	s.mu.Unlock()
	if !saved {
		setting = debugStreamSetting{periodMs: 1000, mask: dbg1.CapLogs}
	}
	setting.mask &= d.DBG1.Capabilities
	if setting.mask == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	if err := setDebugStream(ctx, conn, setting.periodMs, setting.mask); err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.state.ReceiveError = i18nMessage("backend.debug.streamRestoreFailed", messageArgs{"error": err.Error()})
		s.appendLog("WARN", "DeviceTool", s.state.ReceiveError)
		return
	}
	s.mu.Lock()
	s.setDebugStreamStateLocked(setting)
	s.mu.Unlock()
}

func (s *Service) stopLogs() error {
	s.mu.Lock()
	conn := s.conn
	streaming := s.state.LogStreaming || s.state.Debug.TelemetryStreaming
	s.mu.Unlock()
	if conn == nil || !streaming {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return setDebugStream(ctx, conn, 0, 0)
}

func setDebugStream(ctx context.Context, conn *core.Connection, period uint16, mask uint32) error {
	payload, err := dbg1.EncodeStreamSet(period, mask)
	if err != nil {
		return err
	}
	_, err = conn.RequestDBG1(ctx, dbg1.CmdStreamSet, payload)
	return err
}

func (s *Service) appendLog(level, source, text string) {
	s.appendLogEntry(LogEntry{
		Time: time.Now().Format("15:04:05.000"), Level: level, Source: source, Text: text,
	})
}

func (s *Service) appendDeviceLog(level, source, text string, uptimeMs uint32) {
	s.appendLogEntry(LogEntry{
		Time: time.Now().Format("15:04:05.000"), UptimeMs: uptimeMs, HasUptime: true, Level: level, Source: source, Text: text,
	})
}

func (s *Service) appendLogEntry(entry LogEntry) {
	s.logSequence++
	if len(s.logs) == logCapacity {
		copy(s.logs, s.logs[100:])
		s.logs = s.logs[:logCapacity-100]
	}
	entry.Sequence = s.logSequence
	s.logs = append(s.logs, entry)
	s.dirty = true
}

// ClearLogs 清空主机侧日志缓存视图。
func (s *Service) ClearLogs() {
	s.mu.Lock()
	s.logs = nil
	s.sourceDropped = 0
	s.dirty = true
	s.mu.Unlock()
}

func (s *Service) note(level, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appendLog(level, "DeviceTool", text)
}

func (s *Service) consume(conn *core.Connection, sub *core.Subscription) {
	levels := [...]string{"ASSERT", "ERROR", "WARN", "INFO", "DEBUG", "VERBOSE"}
	d := conn.Device()
	source := d.SerialNumber
	if source == "" {
		source = d.Candidate.Name
	}
	var reported uint64
	for event := range sub.Events {
		s.mu.Lock()
		if s.conn != conn {
			s.mu.Unlock()
			return
		}
		if dropped := sub.Dropped(); dropped != reported {
			s.sourceDropped += int(dropped - reported)
			reported = dropped
			s.dirty = true
		}
		if event.ReceiveError != "" {
			s.state.ReceiveError = event.ReceiveError
			s.appendLog("ERROR", source, i18nMessage("backend.connection.passiveInterrupted", messageArgs{"error": event.ReceiveError}))
		}
		if e := event.Debug; e != nil {
			switch e.Kind {
			case dbg1.EventLog:
				level := fmt.Sprintf("L%d", e.Level)
				if int(e.Level) < len(levels) {
					level = levels[e.Level]
				}
				s.state.Debug.DeviceUptimeMs = e.UptimeMs
				s.state.Debug.HasDeviceUptime = true
				s.appendDeviceLog(level, source, e.Text, e.UptimeMs)
			case dbg1.EventTelemetry:
				s.applyTelemetryLocked(e.Fields, time.Now())
			}
		}
		if p := event.Upgrade; p != nil && s.state.Upgrade.Status == installing {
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
		s.mu.Unlock()
	}
}

func (s *Service) ReadLogs(after int) LogBatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.logs) == 0 {
		return LogBatch{}
	}
	first := s.logs[0].Sequence
	start := min(max(after-first+1, 0), len(s.logs))
	return LogBatch{Entries: append([]LogEntry(nil), s.logs[start:]...), Dropped: s.sourceDropped + first - 1}
}

func (s *Service) ExportLogs() (bool, error) {
	title, filter := s.dialogLabels("导出设备日志", "日志", "Export device logs", "Logs")
	desktop := application.Get()
	path, err := desktop.Dialog.SaveFile().AttachToWindow(desktop.Window.Current()).
		SetMessage(title).SetFilename("DeviceTool-"+time.Now().Format("20060102-150405")+".log").
		AddFilter(filter, "*.log").PromptForSingleSelection()
	if path == "" || err != nil {
		return false, err
	}
	batch := s.ReadLogs(0)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return false, err
	}
	writer := bufio.NewWriter(file)
	if batch.Dropped != 0 {
		_, err = fmt.Fprintf(writer, "[DeviceTool] 未保留 %d 条事件或日志\n", batch.Dropped)
	}
	snap := s.Snapshot()
	if err == nil && snap.Debug.HasFirmwareDropped {
		_, err = fmt.Fprintf(writer, "[DeviceTool] 本次连接丢弃 %d（开机累计 %d，TLV 0x40）\n",
			snap.Debug.FirmwareEventsDroppedSinceConnect, snap.Debug.FirmwareEventsDropped)
	}
	for _, e := range batch.Entries {
		if err != nil {
			break
		}
		if e.HasUptime {
			_, err = fmt.Fprintf(writer, "%s [+%dms] [%s] %s: %s\n", e.Time, e.UptimeMs, e.Level, e.Source, e.Text)
		} else {
			_, err = fmt.Fprintf(writer, "%s [%s] %s: %s\n", e.Time, e.Level, e.Source, plainMessage(e.Text))
		}
	}
	err = errors.Join(err, writer.Flush(), file.Close())
	return err == nil, err
}
