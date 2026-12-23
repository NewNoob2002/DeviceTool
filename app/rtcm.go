package app

import (
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// RTCMTypeRow 描述单个 RTCM3 消息类型的实时速率与最近一帧预览。
type RTCMTypeRow struct {
	Type         uint16
	Count        uint64
	Bytes        uint64
	Hz           float64
	BytesPerSec  float64
	LastBytes    int
	AgeMs        int64
	LastFrameHex string
}

// RTCMSnapshot 描述 RTCM 监视页的完整实时汇总与分流/录制状态。
type RTCMSnapshot struct {
	Connected         bool
	Enabled           bool
	WindowSeconds     int
	TotalFrames       uint64
	TotalBytes        uint64
	CRCErrorCount     uint64
	NonRTCMBytes      uint64
	MaintenanceFrames uint64
	FramingErrors     uint64
	TotalHz           float64
	TotalBytesPerSec  float64
	Recording         bool
	RecordingPath     string
	RecordingBytes    uint64
	RecordingSec      float64
	RecordingError    string
	Types             []RTCMTypeRow
}

// RTCMRecordingResult 为停止原始流录制后的最终汇总。
type RTCMRecordingResult struct {
	Path         string
	BytesWritten uint64
	DurationSec  float64
	Error        string
}

// GetRTCMSnapshot 拉取当前连接的 RTCM 统计、分流健康指标与原始流录制状态。
func (s *Service) GetRTCMSnapshot(windowSeconds int) RTCMSnapshot {
	s.mu.Lock()
	conn := s.conn
	recPath := s.rtcmRecPath
	s.mu.Unlock()
	if conn == nil {
		return RTCMSnapshot{WindowSeconds: normalizeRTCMWindow(windowSeconds)}
	}
	summary := conn.RTCMSummary(normalizeRTCMWindow(windowSeconds))
	sess := conn.SessionStats()
	rec := conn.RTCMRecordingStats()
	now := time.Now()
	rows := make([]RTCMTypeRow, 0, len(summary.Types))
	for _, item := range summary.Types {
		var ageMs int64
		if !item.LastSeenAt.IsZero() {
			ageMs = max(now.Sub(item.LastSeenAt).Milliseconds(), 0)
		}
		preview := item.LastFrame
		if len(preview) > 64 {
			preview = preview[:64]
		}
		rows = append(rows, RTCMTypeRow{
			Type:         item.Type,
			Count:        item.Count,
			Bytes:        item.Bytes,
			Hz:           item.Hz,
			BytesPerSec:  item.BytesPerSec,
			LastBytes:    item.LastBytes,
			AgeMs:        ageMs,
			LastFrameHex: formatHexSpaced(preview),
		})
	}
	var recSec float64
	if !rec.StartedAt.IsZero() && rec.Active {
		recSec = max(now.Sub(rec.StartedAt).Seconds(), 0)
	}
	return RTCMSnapshot{
		Connected:         true,
		Enabled:           summary.Enabled,
		WindowSeconds:     summary.WindowSeconds,
		TotalFrames:       summary.TotalFrames,
		TotalBytes:        summary.TotalBytes,
		CRCErrorCount:     summary.CRCErrorCount,
		NonRTCMBytes:      summary.NonRTCMBytes,
		MaintenanceFrames: sess.MaintenanceFrames,
		FramingErrors:     sess.FramingErrors,
		TotalHz:           summary.TotalHz,
		TotalBytesPerSec:  summary.TotalBytesSec,
		Recording:         rec.Active,
		RecordingPath:     recPath,
		RecordingBytes:    rec.BytesWritten,
		RecordingSec:      recSec,
		RecordingError:    rec.Error,
		Types:             rows,
	}
}

func normalizeRTCMWindow(w int) int {
	switch w {
	case 1, 5, 10:
		return w
	default:
		return 5
	}
}

func formatHexSpaced(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	s := strings.ToUpper(hex.EncodeToString(b))
	var out strings.Builder
	out.Grow(len(s) + len(b) - 1)
	for i := 0; i < len(s); i += 2 {
		if i > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(s[i : i+2])
	}
	return out.String()
}

// SetRTCMMonitorEnabled 启停 RTCM 旁路解析监视。
func (s *Service) SetRTCMMonitorEnabled(enabled bool) error {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return i18nError("backend.connection.required")
	}
	if conn.Device().Mode != product.ModeApp {
		return i18nError("backend.rtcm.monitorAppRequired")
	}
	conn.SetRTCMEnabled(enabled)
	s.mu.Lock()
	s.dirty = true
	s.mu.Unlock()
	return nil
}

// ResetRTCMStats 清零当前 RTCM 监视统计。
func (s *Service) ResetRTCMStats() error {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return i18nError("backend.connection.required")
	}
	conn.ResetRTCMStats()
	s.mu.Lock()
	s.dirty = true
	s.mu.Unlock()
	return nil
}

// StartRTCMRecording 选择保存路径并开始录制剥离维护帧后的原始 .rtcm3 流。
func (s *Service) StartRTCMRecording() (bool, error) {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return false, i18nError("backend.connection.required")
	}
	if conn.Device().Mode != product.ModeApp {
		return false, i18nError("backend.rtcm.recordAppRequired")
	}
	name := conn.Descriptor().Name
	if name == "" {
		name = "DeviceTool"
	}
	title, filter := s.dialogLabels("录制原始 RTCM3 字节流", "RTCM3 原始流", "Record the raw RTCM3 byte stream", "Raw RTCM3 stream")
	desktop := application.Get()
	path, err := desktop.Dialog.SaveFile().AttachToWindow(desktop.Window.Current()).
		SetMessage(title).
		SetFilename(name+"-"+time.Now().Format("20060102-150405")+".rtcm3").
		AddFilter(filter, "*.rtcm3").
		PromptForSingleSelection()
	if path == "" || err != nil {
		return false, err
	}
	if err := s.startRTCMRecordingToPath(conn, path); err != nil {
		return false, err
	}
	return true, nil
}

// startRTCMRecordingToPath 只在打开对话框时的连接上录制；选择路径期间设备可能已断开或重连到其他模式。
func (s *Service) startRTCMRecordingToPath(conn *core.Connection, path string) error {
	s.mu.Lock()
	if conn == nil || s.conn != conn {
		s.mu.Unlock()
		return i18nError("backend.upgrade.reconnectOriginal")
	}
	if s.rtcmRecFile != nil {
		s.mu.Unlock()
		return i18nError("backend.rtcm.recordingActive")
	}
	s.mu.Unlock()

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if err := conn.StartRTCMRecording(file); err != nil {
		_ = file.Close()
		return err
	}
	s.mu.Lock()
	s.rtcmRecFile = file
	s.rtcmRecPath = path
	s.dirty = true
	s.mu.Unlock()
	s.note("INFO", i18nMessage("backend.rtcm.recordingStarted", messageArgs{"path": path}))
	return nil
}

// StopRTCMRecording 停止原始 .rtcm3 录制并关闭输出文件。
func (s *Service) StopRTCMRecording() (RTCMRecordingResult, error) {
	s.mu.Lock()
	conn := s.conn
	file := s.rtcmRecFile
	path := s.rtcmRecPath
	s.rtcmRecFile = nil
	s.rtcmRecPath = ""
	s.dirty = true
	s.mu.Unlock()

	if file == nil && conn == nil {
		return RTCMRecordingResult{}, i18nError("backend.rtcm.recordingInactive")
	}
	var result RTCMRecordingResult
	result.Path = path
	var recErr error
	if conn != nil {
		stats, err := conn.StopRTCMRecording()
		if err != nil {
			recErr = err
		}
		result.BytesWritten = stats.BytesWritten
		if !stats.StartedAt.IsZero() {
			result.DurationSec = max(time.Since(stats.StartedAt).Seconds(), 0)
		}
		result.Error = stats.Error
	}
	var closeErr error
	if file != nil {
		closeErr = errors.Join(file.Sync(), file.Close())
	}
	finalErr := errors.Join(recErr, closeErr)
	if finalErr != nil && result.Error == "" {
		result.Error = finalErr.Error()
	}
	s.note("INFO", i18nMessage("backend.rtcm.recordingStopped", messageArgs{"path": path, "bytes": result.BytesWritten}))
	return result, finalErr
}

func (s *Service) closeRTCMRecording() error {
	s.mu.Lock()
	conn := s.conn
	file := s.rtcmRecFile
	s.rtcmRecFile = nil
	s.rtcmRecPath = ""
	s.mu.Unlock()
	if file == nil {
		return nil
	}
	var recErr error
	if conn != nil {
		_, err := conn.StopRTCMRecording()
		if err != nil {
			recErr = err
		}
	}
	return errors.Join(recErr, file.Close())
}
