package app

import (
	"os"
	"path/filepath"
	"testing"

	"devicetool/core"
)

// 选择录制路径期间设备重连后，不得在新连接上录制，也不得创建文件。
func TestRTCMRecordingRejectsReplacedConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.rtcm3")
	s := &Service{conn: &core.Connection{}}
	if err := s.startRTCMRecordingToPath(&core.Connection{}, path); err == nil {
		t.Fatal("连接已更换，应拒绝录制")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("不应创建录制文件：%v", err)
	}
}
