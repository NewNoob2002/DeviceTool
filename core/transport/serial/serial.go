// Package serial 基于 go.bug.st/serial 实现串口传输层。
package serial

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"devicetool/core/transport"
	goserial "go.bug.st/serial"
)

const (
	// DefaultBaudRate 为默认串口波特率。
	DefaultBaudRate = 115200
	// DefaultReadSlice 为单次串口读超时切片，用于及时响应上下文取消与超时。
	DefaultReadSlice = 50 * time.Millisecond
)

// Config 定义串口打开参数。
type Config struct {
	PortName  string
	BaudRate  int
	DataBits  int
	Parity    goserial.Parity
	StopBits  goserial.StopBits
	ReadSlice time.Duration
}

// Transport 封装 go.bug.st/serial.Port，实现 transport.Transport 与 transport.BaudController。
type Transport struct {
	mu        sync.Mutex
	port      goserial.Port
	mode      goserial.Mode
	info      transport.Info
	readSlice time.Duration
	closed    bool
}

// ListPorts 枚举当前系统可用的串口设备路径。
func ListPorts() ([]string, error) {
	return goserial.GetPortsList()
}

// Open 打开指定串口并配置模式。
func Open(cfg Config) (*Transport, error) {
	return open(cfg, goserial.Open)
}

func open(cfg Config, openPort func(string, *goserial.Mode) (goserial.Port, error)) (*Transport, error) {
	if cfg.PortName == "" {
		return nil, errors.New("serial: port name is required")
	}
	baud := cfg.BaudRate
	if baud <= 0 {
		baud = DefaultBaudRate
	}
	dataBits := cfg.DataBits
	if dataBits == 0 {
		dataBits = 8
	}
	mode := goserial.Mode{
		BaudRate: baud,
		DataBits: dataBits,
		Parity:   cfg.Parity,
		StopBits: cfg.StopBits,
	}
	port, err := openPort(cfg.PortName, &mode)
	if err != nil {
		return nil, fmt.Errorf("serial: open %s: %w", cfg.PortName, err)
	}
	if err := port.ResetInputBuffer(); err != nil {
		return nil, errors.Join(fmt.Errorf("serial: clear input on open %s: %w", cfg.PortName, err), port.Close())
	}
	return NewWithPort(cfg.PortName, port, mode, cfg.ReadSlice), nil
}

// NewWithPort 使用已打开的 serial.Port 构造传输实例（便于测试注入）。
func NewWithPort(name string, port goserial.Port, mode goserial.Mode, readSlice time.Duration) *Transport {
	if readSlice <= 0 {
		readSlice = DefaultReadSlice
	}
	return &Transport{
		port:      port,
		mode:      mode,
		readSlice: readSlice,
		info: transport.Info{
			Kind:     transport.KindSerial,
			Name:     name,
			BaudRate: mode.BaudRate,
		},
	}
}

// Info 返回当前串口连接信息（含当前波特率）。
func (t *Transport) Info() transport.Info {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info
}

// SetBaudRate 在运行时切换串口波特率（例如从 App 波特率切换至 Boot 115200）。
func (t *Transport) SetBaudRate(baud int) error {
	if baud <= 0 {
		return fmt.Errorf("serial: invalid baud rate %d", baud)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return transport.ErrClosed
	}
	newMode := t.mode
	newMode.BaudRate = baud
	if err := t.port.SetMode(&newMode); err != nil {
		return fmt.Errorf("serial: set baud %d: %w", baud, err)
	}
	t.mode = newMode
	t.info.BaudRate = baud
	// 前一档波特率下缓存的字节不能用来验证当前档位。
	if err := t.port.ResetInputBuffer(); err != nil {
		return fmt.Errorf("serial: clear input after changing baud: %w", err)
	}
	return nil
}

// SetDTR 设置串口 DTR 输出。
func (t *Transport) SetDTR(dtr bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return transport.ErrClosed
	}
	return t.port.SetDTR(dtr)
}

// SetRTS 设置串口 RTS 输出。
func (t *Transport) SetRTS(rts bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return transport.ErrClosed
	}
	return t.port.SetRTS(rts)
}

// Send 将完整字节切片写入串口。
func (t *Transport) Send(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return transport.ErrClosed
	}
	port := t.port
	t.mu.Unlock()

	written := 0
	for written < len(data) {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := port.Write(data[written:])
		written += n
		if err != nil {
			return fmt.Errorf("serial: write: %w", err)
		}
		if n == 0 {
			return errors.New("serial: write made zero progress")
		}
	}
	return nil
}

// Recv 从串口读取可用字节；若未到数据则在上下文有效期内按时间片轮询读取。
func (t *Transport) Recv(ctx context.Context, buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		t.mu.Lock()
		if t.closed {
			t.mu.Unlock()
			return 0, transport.ErrClosed
		}
		port := t.port
		slice := t.readSlice
		t.mu.Unlock()

		if deadline, ok := ctx.Deadline(); ok {
			rem := time.Until(deadline)
			if rem <= 0 {
				return 0, context.DeadlineExceeded
			}
			if rem < slice {
				slice = rem
			}
		}

		if err := port.SetReadTimeout(slice); err != nil {
			return 0, fmt.Errorf("serial: set read timeout: %w", err)
		}
		n, err := port.Read(buf)
		if n > 0 {
			return n, nil
		}
		if err != nil {
			t.mu.Lock()
			closed := t.closed
			t.mu.Unlock()
			if closed {
				return 0, transport.ErrClosed
			}
			return 0, fmt.Errorf("serial: read: %w", err)
		}
		// n == 0 && err == nil 表示本次读时间片超时无数据，继续检查 ctx 并重试。
	}
}

// Close 关闭底层串口。
func (t *Transport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	port := t.port
	t.mu.Unlock()
	return port.Close()
}
