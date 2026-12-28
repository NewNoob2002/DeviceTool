package serial

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// 依赖库改动内部字段时，此测试会失败，避免悄悄退回间隔过长的逐线设置。
func TestNativeHandle(t *testing.T) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer master.Close()
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := Open(Config{PortName: fmt.Sprintf("/dev/pts/%d", n)})
	if err != nil {
		t.Skip(err)
	}
	defer tr.Close()
	handle, ok := nativeHandle(tr.port)
	if !ok {
		t.Fatal("native serial handle not found")
	}
	if _, err := unix.FcntlInt(handle, unix.F_GETFD, 0); err != nil {
		t.Fatalf("handle %d: %v", handle, err)
	}
	if _, ok := nativeHandle(&mockPort{}); ok {
		t.Fatal("mock port must use the per-line fallback")
	}
}
