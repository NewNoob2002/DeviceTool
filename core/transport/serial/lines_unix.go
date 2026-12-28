//go:build !windows

package serial

import "golang.org/x/sys/unix"

func setNativeModemLines(handle uintptr, dtr, rts bool) error {
	bits, err := unix.IoctlGetInt(int(handle), unix.TIOCMGET)
	if err != nil {
		return err
	}
	bits &^= unix.TIOCM_DTR | unix.TIOCM_RTS
	if dtr {
		bits |= unix.TIOCM_DTR
	}
	if rts {
		bits |= unix.TIOCM_RTS
	}
	return unix.IoctlSetPointerInt(int(handle), unix.TIOCMSET, bits)
}
