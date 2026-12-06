package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/hc32-proj/devicetool/core"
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

func (s *Service) enableLogs(conn *core.Connection) {
	d := conn.Device()
	if d.DBG1.Capabilities&dbg1.CapLogs == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Second)
	defer cancel()
	// STREAM_SET 的非零周期启用流，bit1 仅启用日志。
	err := setLogStream(ctx, conn, 1000, 1<<1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.LogStreaming = err == nil
	s.state.Debug.LogStreaming = err == nil
	if err == nil {
		s.state.Debug.StreamPeriodMs = 1000
	}
	s.dirty = true
	if err != nil {
		s.state.ReceiveError = "无法启用 DBG1 日志：" + err.Error()
		s.appendLog("WARN", "DeviceTool", s.state.ReceiveError)
	}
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
	return setLogStream(ctx, conn, 0, 0)
}

func setLogStream(ctx context.Context, conn *core.Connection, period uint16, mask uint32) error {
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
			s.appendLog("ERROR", source, "被动接收中断："+event.ReceiveError)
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
			s.state.Upgrade.Stage = p.Stage
			s.state.Upgrade.Sent, s.state.Upgrade.Total = p.SentBytes, p.TotalBytes
			if p.Stage == session.StageCommitting {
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
	desktop := application.Get()
	path, err := desktop.Dialog.SaveFile().AttachToWindow(desktop.Window.Current()).
		SetMessage("导出设备日志").SetFilename("DeviceTool-"+time.Now().Format("20060102-150405")+".log").
		AddFilter("日志", "*.log").PromptForSingleSelection()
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
	if err == nil && snap.Debug.HasFirmwareDropped && snap.Debug.FirmwareEventsDropped != 0 {
		_, err = fmt.Fprintf(writer, "[DeviceTool] 固件遥测报告事件/日志丢弃数（TLV 0x40）：%d\n", snap.Debug.FirmwareEventsDropped)
	}
	for _, e := range batch.Entries {
		if err != nil {
			break
		}
		if e.HasUptime {
			_, err = fmt.Fprintf(writer, "%s [+%dms] [%s] %s: %s\n", e.Time, e.UptimeMs, e.Level, e.Source, e.Text)
		} else {
			_, err = fmt.Fprintf(writer, "%s [%s] %s: %s\n", e.Time, e.Level, e.Source, e.Text)
		}
	}
	err = errors.Join(err, writer.Flush(), file.Close())
	return err == nil, err
}
