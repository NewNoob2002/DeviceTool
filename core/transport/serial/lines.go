package serial

import (
	"reflect"

	goserial "go.bug.st/serial"
)

// nativeHandle 取出 go.bug.st/serial 端口的系统句柄。该库不提供同时设置 DTR/RTS 的接口，
// 而逐线设置在 Windows 上每次都要读写整套 DCB，间隔过长会使 ESP32 错过下载模式。
func nativeHandle(port goserial.Port) (uintptr, bool) {
	v := reflect.ValueOf(port)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return 0, false
	}
	field := v.Elem().FieldByName("handle")
	switch {
	case !field.IsValid():
		return 0, false
	case field.CanInt():
		return uintptr(field.Int()), true
	case field.CanUint():
		return uintptr(field.Uint()), true
	}
	return 0, false
}

func setModemLines(port goserial.Port, dtr, rts bool) error {
	if handle, ok := nativeHandle(port); ok {
		return setNativeModemLines(handle, dtr, rts)
	}
	if err := port.SetDTR(dtr); err != nil {
		return err
	}
	return port.SetRTS(rts)
}
