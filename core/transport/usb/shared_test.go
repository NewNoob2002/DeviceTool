package usb

import "testing"

func fakeDevice(closed *int, alive *bool) *sharedDevice {
	return &sharedDevice{
		desc:  DeviceDesc{VID: DefaultVID, PID: 2, Bus: 2, Address: 12},
		alive: func() bool { return *alive },
		close: func() error { *closed++; return nil },
	}
}

// 两个接口必须复用一个句柄：Windows 拒绝第二次打开（LIBUSB_ERROR_ACCESS）。
func TestPoolSharesOneHandlePerDevice(t *testing.T) {
	p := pool{devices: map[Location]*sharedDevice{}}
	closed, alive := 0, true
	loc := Location{Bus: 2, Address: 12}
	d := fakeDevice(&closed, &alive)
	p.retain(d) // FWUP
	if p.lookup(DefaultVID, 2, loc) != d {
		t.Fatal("open device was not reused")
	}
	if p.lookup(DefaultVID, BootPID, loc) != nil || p.lookup(DefaultVID, 2, Location{Bus: 2, Address: 13}) != nil {
		t.Fatal("reused a handle of another device")
	}
	_ = p.closeUnused(d) // 连接期间刷新设备列表
	p.retain(d)          // DBG1
	_ = p.release(d)
	if closed != 0 || p.lookup(DefaultVID, 2, loc) != d {
		t.Fatal("closing one interface closed the shared device")
	}
	_ = p.release(d)
	if closed != 1 || len(p.devices) != 0 {
		t.Fatalf("closed %d times, %d devices left", closed, len(p.devices))
	}
}

func TestPoolReplacesStaleHandle(t *testing.T) {
	p := pool{devices: map[Location]*sharedDevice{}}
	oldClosed, newClosed, oldAlive, newAlive := 0, 0, true, true
	loc := Location{Bus: 2, Address: 12}
	old := fakeDevice(&oldClosed, &oldAlive)
	p.retain(old)
	oldAlive = false // 设备重新枚举，地址不变
	if p.lookup(DefaultVID, 2, loc) != nil {
		t.Fatal("reused a stale handle")
	}
	fresh := fakeDevice(&newClosed, &newAlive)
	p.retain(fresh)
	_ = p.release(old)
	if oldClosed != 1 || newClosed != 0 || p.lookup(DefaultVID, 2, loc) != fresh {
		t.Fatal("closing the stale handle affected the new one")
	}
}
