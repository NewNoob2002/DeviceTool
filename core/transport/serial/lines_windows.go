package serial

import "golang.org/x/sys/windows"

// Windows 没有同时设置两根线的接口。连续两次 EscapeCommFunction 只发送线控请求，
// 间隔远小于两次 SetCommState，也是 pyserial/esptool 采用的方式。
func setNativeModemLines(handle uintptr, dtr, rts bool) error {
	h := windows.Handle(handle)
	dtrFunc, rtsFunc := uint32(windows.CLRDTR), uint32(windows.CLRRTS)
	if dtr {
		dtrFunc = windows.SETDTR
	}
	if rts {
		rtsFunc = windows.SETRTS
	}
	if err := windows.EscapeCommFunction(h, dtrFunc); err != nil {
		return err
	}
	if err := windows.EscapeCommFunction(h, rtsFunc); err != nil {
		return err
	}
	// EscapeCommFunction 不更新 DCB。此处同步，避免之后切换波特率时把旧线态写回，使芯片意外复位。
	const (
		dtrMask = 0x00000030
		rtsMask = 0x00003000
	)
	var params windows.DCB
	if err := windows.GetCommState(h, &params); err != nil {
		return err
	}
	params.Flags &^= dtrMask | rtsMask
	if dtr {
		params.Flags |= windows.DTR_CONTROL_ENABLE
	}
	if rts {
		params.Flags |= windows.RTS_CONTROL_ENABLE
	}
	return windows.SetCommState(h, &params)
}
