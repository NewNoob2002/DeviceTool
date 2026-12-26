package app

import (
	"errors"
	"testing"

	"devicetool/core"
)

type presenceBackend struct {
	upgradeBackend
	now string
	err error
}

func (b *presenceBackend) Presence() (string, error) { return b.now, b.err }

func TestDeviceWatchReportsSettledChanges(t *testing.T) {
	b := &presenceBackend{now: "a"}
	s := &Service{client: core.New(b, nil)}
	var w deviceWatch
	step := func(name, now string, want int) {
		t.Helper()
		b.now = now
		s.checkDevices(&w)
		if got := s.Snapshot().DevicesRevision; got != want {
			t.Fatalf("%s：DevicesRevision = %d，期望 %d", name, got, want)
		}
	}
	step("首次只记录基线", "a", 0)
	step("插入后先等稳定", "a b", 0)
	step("稳定后上报", "a b", 1)
	step("无变化不重复上报", "a b", 1)
	step("拔出", "", 1)
	step("重新枚举仍在变化", "c", 1)
	step("重新枚举完成", "c", 2)
	step("短暂抖动", "", 2)
	step("抖动恢复", "c", 2)

	b.err = errors.New("busy")
	step("枚举失败不当作拔出", "", 2)
	b.err = nil

	s.state.Busy = "upgrade"
	step("操作期间不上报", "d", 2)
	step("操作期间不上报", "d", 2)
	s.state.Busy = ""
	step("操作结束后等稳定", "d", 2)
	step("操作结束后补报", "d", 3)

	// 驱动或权限未就绪：在线设备不变，但扫描失败，应有限次重试。
	s.scanFailed = true
	for i := range watchScanRetries {
		step("扫描失败重试", "d", 4+i)
	}
	step("重试有上限", "d", 3+watchScanRetries)
}
