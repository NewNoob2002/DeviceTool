// Package transport 定义 DeviceTool 与下位机通信的传输层抽象与通用错误。
package transport

import (
	"context"
	"errors"
)

// Kind 标识传输通道类型。
type Kind string

const (
	KindFake   Kind = "fake"
	KindSerial Kind = "serial"
	KindUSB    Kind = "usb"
)

var (
	// ErrClosed 表示传输已关闭。
	ErrClosed = errors.New("transport: closed")
	// ErrNotFound 表示未找到匹配设备或接口。
	ErrNotFound = errors.New("transport: device not found")
	// ErrMultipleDevices 表示匹配到多个设备，需要通过序列号等条件精确指定。
	ErrMultipleDevices = errors.New("transport: multiple matching devices found")
)

// Info 描述当前打开传输通道的设备与链路属性。
type Info struct {
	Kind         Kind
	Name         string
	SerialNumber string
	VID          uint16
	PID          uint16
	Interface    int
	BaudRate     int // 仅串口传输有效，非串口为 0
}

// Transport 定义面向字节流/数据块的双向传输接口。
type Transport interface {
	Send(ctx context.Context, data []byte) error
	Recv(ctx context.Context, buf []byte) (int, error)
	Close() error
	Info() Info
}

// BaudController 为支持运行时切换波特率的传输（如串口）提供可选接口。
type BaudController interface {
	SetBaudRate(baud int) error
}

// ModemController 为可控制串口 DTR/RTS 的传输提供可选接口。
type ModemController interface {
	// SetModemLines 尽可能同时设置两根线。ESP32 自动下载电路要求切换间隔不超过几毫秒。
	SetModemLines(dtr, rts bool) error
}
