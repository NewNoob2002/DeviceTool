// Package core 提供 CLI 与 GUI 可共享的设备操作接口。
package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"devicetool/core/baud"
	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
)

var (
	ErrBusy             = errors.New("core: device operation in progress")
	ErrIdentityMismatch = errors.New("core: device serial number mismatch")
)

// Candidate 标识一个可打开的 USB 设备或待用户选择的串口。
type Candidate struct {
	Product      product.ID
	Name         string
	Mode         product.Mode // 串口在连接前未知
	SerialNumber string       // USB 设备或串口转接器的 USB 序列号
	Port         string
	VID          uint16
	PID          uint16
	Bus          int
	Address      int
}

// Descriptor 返回候选产品描述。未注册的产品无法连接。
func (c Candidate) Descriptor() (product.Descriptor, error) {
	p, ok := product.Lookup(c.Product)
	if !ok {
		return product.Descriptor{}, fmt.Errorf("core: unknown product %q", c.Product)
	}
	return p.Descriptor(), nil
}

// Backend 为系统和测试提供同一组枚举和打开入口。
// 串口以 FWUP 请求打开，随后两个协议共用该传输。
type Backend interface {
	Discover(context.Context) ([]Candidate, error)
	Open(context.Context, Candidate, framing.Kind, int) (transport.Transport, error)
}

type Client struct {
	backend Backend
	store   baud.Store
}

// New 接受可注入的传输和本地波特率记录。backend 为 nil 时使用系统传输，store 为 nil 时禁用记录。
func New(backend Backend, store baud.Store) *Client {
	if backend == nil {
		backend = systemBackend{}
	}
	return &Client{backend: backend, store: store}
}

// NewLocal 创建使用系统传输和用户配置目录的客户端。
func NewLocal() (*Client, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return New(nil, &baud.FileStore{Path: filepath.Join(dir, "DeviceTool", "rs232-baud.json")}), nil
}

// Discover 返回本机 USB 设备和可供用户选择的串口。一个后端失败时可能有部分结果。
func (c *Client) Discover(ctx context.Context) ([]Candidate, error) {
	return c.backend.Discover(ctx)
}

type ConnectOptions struct {
	// BaudRate 为串口手动波特率，0 表示自动匹配。
	BaudRate int
	// CatchBootWindow 以 115200 重复发送 HELLO，直至捕获 Boot 或 ctx 结束。
	CatchBootWindow bool
	// SkipDBG1 仅建立 FWUP 会话，供只需读取设备身份和版本的调用方使用。
	SkipDBG1 bool
	// ExpectedDeviceSerial 用于跨复位连接时核对同一设备。
	ExpectedDeviceSerial string
	// OnBaudProbe 为可选的 RS232 自动波特率逐候选探测回调。
	OnBaudProbe func(baud.ProbeEvent)
}

// Device 为连接时协商得到的产品快照。模式或身份变化后重新连接刷新。
type Device struct {
	Candidate      Candidate
	Mode           product.Mode
	SerialNumber   string
	BaudRate       int
	BaudEvidence   baud.Evidence
	BaudCacheError string
	FWUP           fwup.HelloResponse
	DBG1           dbg1.HelloInfo
	DebugError     string
}

// VisibleFeatures 根据连接时协商的两套能力计算界面功能。
func (d Device) VisibleFeatures() []product.Feature {
	descriptor, err := d.Candidate.Descriptor()
	if err != nil {
		return nil
	}
	return descriptor.VisibleFeatures(d.Mode, d.FWUP.Capabilities, d.DBG1.Capabilities)
}

// Connect 协商 FWUP、核对身份并尝试协商 App DBG1；返回的 Connection 由调用方关闭。
func (c *Client) Connect(ctx context.Context, candidate Candidate, opts ConnectOptions) (*Connection, error) {
	descriptor, err := candidate.Descriptor()
	if err != nil {
		return nil, err
	}
	serialLink := descriptor.SerialLink()
	if opts.BaudRate < 0 || (!serialLink && (opts.BaudRate != 0 || opts.CatchBootWindow)) ||
		(opts.BaudRate != 0 && opts.CatchBootWindow) {
		return nil, errors.New("core: invalid baud or recovery options")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	d := Device{Candidate: candidate}
	cacheKey := baud.Key{USBSerial: candidate.SerialNumber, DeviceSerial: opts.ExpectedDeviceSerial}
	auto := serialLink && !opts.CatchBootWindow && opts.BaudRate == 0
	initial := opts.BaudRate
	last := 0
	if auto && c.store != nil {
		var err error
		last, err = c.store.Last(cacheKey)
		if err != nil {
			d.BaudCacheError = err.Error()
		}
	}
	if serialLink && initial == 0 {
		initial = descriptor.Transport.BootBaud
		if auto {
			initial = baud.Candidates(last)[0]
		}
	}
	tr, err := c.backend.Open(ctx, candidate, framing.KindFWUP, initial)
	if err != nil {
		return nil, err
	}
	conn := newConnection()
	conn.descriptor = descriptor
	p, _ := product.Lookup(descriptor.ID)
	conn.tags = product.TagTableFor(p)
	success := false
	defer func() {
		if !success {
			if conn.fw == nil {
				_ = tr.Close()
			} else {
				_ = conn.close(false)
			}
		}
	}()

	if auto {
		match, err := baud.Match(ctx, tr, baud.Options{LastBaud: last, OnProbe: opts.OnBaudProbe})
		if err != nil {
			return nil, err
		}
		d.BaudEvidence = match.Evidence
	}

	conn.fw = session.New(tr, conn.sessionOptions())
	if opts.CatchBootWindow {
		d.FWUP, err = conn.fw.CatchBootWindow(ctx, 0)
	} else {
		d.FWUP, err = conn.fw.Hello(ctx)
	}
	if err != nil {
		return nil, err
	}
	info := tr.Info()
	d.Mode = descriptor.ModeFor(info, d.FWUP)
	d.BaudRate = info.BaudRate
	switch descriptor.IdentitySource {
	case product.IdentityFromUSB:
		d.SerialNumber = info.SerialNumber
	case product.IdentityFromProductConfig:
		if d.FWUP.HasCapability(fwup.CapProductConfig) {
			cfg, err := conn.fw.ProductConfigGet(ctx)
			if err != nil {
				return nil, err
			}
			d.SerialNumber = cfg.DeviceSerial
		}
	}
	if opts.ExpectedDeviceSerial != "" && opts.ExpectedDeviceSerial != d.SerialNumber {
		return nil, fmt.Errorf("%w: expected %q, got %q", ErrIdentityMismatch, opts.ExpectedDeviceSerial, d.SerialNumber)
	}
	if d.Mode == product.ModeApp && !opts.SkipDBG1 {
		d.DBG1, err = conn.openDebug(ctx, c.backend, candidate, serialLink)
		if err != nil {
			d.DebugError = err.Error()
		}
		if serialLink {
			if err := conn.fw.SetPassiveReceive(ctx, true); err != nil {
				return nil, err
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if auto && d.Mode == product.ModeApp && c.store != nil {
		cacheKey.DeviceSerial = d.SerialNumber
		if err := c.store.Remember(cacheKey, d.BaudRate); err != nil {
			d.BaudCacheError = err.Error()
		}
	}
	conn.device = d
	success = true
	return conn, nil
}

func (c *Connection) openDebug(ctx context.Context, backend Backend, d Candidate, serialLink bool) (dbg1.HelloInfo, error) {
	debug := c.fw
	if !serialLink {
		tr, err := backend.Open(ctx, d, framing.KindDBG1, 0)
		if err != nil {
			return dbg1.HelloInfo{}, err
		}
		debug = session.New(tr, c.sessionOptions())
	}
	body, err := debug.RequestDBG1(ctx, dbg1.CmdHello, nil)
	var info dbg1.HelloInfo
	if err == nil {
		info, err = dbg1.DecodeHelloInfo(body)
	}
	if err == nil && !serialLink {
		err = debug.SetPassiveReceive(ctx, true)
	}
	if err != nil {
		if !serialLink {
			_ = debug.Close()
		}
		return dbg1.HelloInfo{}, err
	}
	c.debug = debug
	return info, nil
}
