// Package core 提供 CLI 与 GUI 可共享的设备操作接口。
package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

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
	ErrProductUnknown   = errors.New("core: unknown product")
	ErrProductAmbiguous = errors.New("core: ambiguous product")
	ErrProductMismatch  = errors.New("core: product mismatch")
)

// Candidate 标识一个可打开的 USB 设备或待用户选择的串口。
type Candidate struct {
	Product          product.ID
	Transport        transport.Kind
	PossibleProducts []product.ID
	Name             string
	Mode             product.Mode // 串口在连接前未知
	SerialNumber     string       // USB 设备或串口转接器的 USB 序列号
	Port             string
	VID              uint16
	PID              uint16
	Bus              int
	Address          int
}

// Descriptor 返回候选产品描述。未注册的产品无法连接。
func (c Candidate) Descriptor() (product.Descriptor, error) {
	p, ok := product.Lookup(c.Product)
	if !ok {
		return product.Descriptor{}, fmt.Errorf("%w: %q", ErrProductUnknown, c.Product)
	}
	return p.Descriptor(), nil
}

// TransportKind 返回候选链路，兼容未显式设置链路的调用方。
func (c Candidate) TransportKind() transport.Kind {
	if c.Transport != "" {
		return c.Transport
	}
	if c.Port != "" {
		return transport.KindSerial
	}
	if d, err := c.Descriptor(); err == nil {
		return d.Transport.Kind
	}
	return ""
}

func (c Candidate) portInfo() product.PortInfo {
	return product.PortInfo{
		Kind: c.TransportKind(), Port: c.Port, Name: c.Name,
		SerialNumber: c.SerialNumber, VID: c.VID, PID: c.PID,
	}
}

// Backend 为系统和测试提供同一组枚举和打开入口。
// 串口上的协议共用同一传输。
type Backend interface {
	Discover(context.Context) ([]Candidate, error)
	Open(context.Context, Candidate, framing.Kind, int) (transport.Transport, error)
}

type Client struct {
	backend  Backend
	store    baud.Store
	registry *product.Registry
}

// New 接受可注入的传输和本地波特率记录。backend 为 nil 时使用系统传输，store 为 nil 时禁用记录。
func New(backend Backend, store baud.Store) *Client {
	return NewWithRegistry(backend, store, product.DefaultRegistry())
}

func NewWithRegistry(backend Backend, store baud.Store, registry *product.Registry) *Client {
	if registry == nil {
		registry = product.DefaultRegistry()
	}
	if backend == nil {
		backend = systemBackend{registry: registry}
	}
	return &Client{backend: backend, store: store, registry: registry}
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

// Presence 返回在线设备摘要，用于低成本地发现插拔。后端不支持时返回 errors.ErrUnsupported。
func (c *Client) Presence() (string, error) {
	if p, ok := c.backend.(interface{ Presence() (string, error) }); ok {
		return p.Presence()
	}
	return "", errors.ErrUnsupported
}

// OpenRaw 打开独占传输，无协议协商。调用方负责关闭。
func (c *Client) OpenRaw(ctx context.Context, candidate Candidate, protocol framing.Kind, baudRate int) (transport.Transport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.backend.Open(ctx, candidate, protocol, baudRate)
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
	descriptor     product.Descriptor
}

// VisibleFeatures 根据连接时协商的两套能力计算界面功能。
func (d Device) VisibleFeatures() []product.Feature {
	descriptor, err := d.Descriptor()
	if err != nil {
		return nil
	}
	return descriptor.VisibleFeatures(d.Mode, d.FWUP.Capabilities, d.DBG1.Capabilities)
}

// Descriptor 返回连接识别的产品描述，兼容调用方手动构造的设备快照。
func (d Device) Descriptor() (product.Descriptor, error) {
	if d.descriptor.ID != "" {
		return cloneDescriptor(d.descriptor), nil
	}
	return d.Candidate.Descriptor()
}

func eligibleProducts(registry *product.Registry, candidate Candidate) []product.Product {
	if candidate.Product != "" {
		if p, ok := registry.Lookup(candidate.Product); ok {
			return []product.Product{p}
		}
		return nil
	}
	var eligible []product.Product
	if len(candidate.PossibleProducts) > 0 {
		seen := make(map[product.ID]bool)
		for _, id := range candidate.PossibleProducts {
			if p, ok := registry.Lookup(id); ok && !seen[id] {
				eligible = append(eligible, p)
				seen[id] = true
			}
		}
		return eligible
	}
	info := candidate.portInfo()
	for _, p := range registry.All() {
		if product.MatchPort(p, info) {
			eligible = append(eligible, p)
		}
	}
	return eligible
}

// Connect 协商设备协议、识别产品并核对身份；返回的 Connection 由调用方关闭。
func (c *Client) Connect(ctx context.Context, candidate Candidate, opts ConnectOptions) (*Connection, error) {
	eligible := eligibleProducts(c.registry, candidate)
	if len(eligible) == 0 {
		return nil, fmt.Errorf("%w: candidate %q (%q)", ErrProductUnknown, candidate.Name, candidate.Product)
	}
	kind := candidate.Transport
	if kind == "" {
		if candidate.Port != "" {
			kind = transport.KindSerial
		} else {
			kind = eligible[0].Descriptor().Transport.Kind
		}
	}
	serialLink := kind == transport.KindSerial
	var tryFWUP, tryDBG1, hasDBG1Only, anyAutoBaud bool
	var bootBaud int
	var fwupErr error
	for _, p := range eligible {
		d := p.Descriptor()
		tryFWUP = tryFWUP || d.SupportsFWUP()
		tryDBG1 = tryDBG1 || d.SupportsDBG1()
		hasDBG1Only = hasDBG1Only || (!d.SupportsFWUP() && d.SupportsDBG1())
		anyAutoBaud = anyAutoBaud || d.Transport.AutoBaud
		if bootBaud == 0 && d.Transport.BootBaud > 0 {
			bootBaud = d.Transport.BootBaud
		}
	}
	if opts.BaudRate < 0 || (!serialLink && opts.BaudRate != 0) ||
		(opts.CatchBootWindow && (!serialLink || !tryFWUP || opts.BaudRate != 0)) {
		return nil, errors.New("core: invalid baud or recovery options")
	}
	if !tryFWUP && !tryDBG1 {
		return nil, session.ErrCapability
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	d := Device{Candidate: candidate}
	cacheKey := baud.Key{USBSerial: candidate.SerialNumber, DeviceSerial: opts.ExpectedDeviceSerial}
	auto := serialLink && anyAutoBaud && !opts.CatchBootWindow && opts.BaudRate == 0
	initial := opts.BaudRate
	last := 0
	if auto && c.store != nil {
		var err error
		last, err = c.store.Last(cacheKey)
		if err != nil {
			d.BaudCacheError = err.Error()
		}
	}
	if auto {
		initial = baud.Candidates(last)[0]
	} else if serialLink && initial == 0 {
		initial = bootBaud
		if initial == 0 {
			initial = session.BootUARTBaudRate
		}
	}
	protocol := framing.KindFWUP
	if !tryFWUP {
		protocol = framing.KindDBG1
	}
	tr, err := c.backend.Open(ctx, candidate, protocol, initial)
	if err != nil {
		return nil, err
	}
	conn := newConnection()
	success := false
	defer func() {
		if !success {
			if conn.fw == nil && conn.debug == nil {
				_ = tr.Close()
			} else {
				_ = conn.close(false)
			}
		}
	}()

	if auto {
		match, err := baud.Match(ctx, tr, baud.Options{
			LastBaud: last, EnableFWUP: tryFWUP, EnableDBG1: hasDBG1Only, OnProbe: opts.OnBaudProbe,
		})
		if err != nil {
			return nil, err
		}
		d.BaudEvidence = match.Evidence
	}

	link := session.New(tr, conn.sessionOptions())
	conn.fw = link
	probe := product.ProbeResult{Transport: tr.Info()}
	switch {
	case opts.CatchBootWindow:
		probe.FWUP, fwupErr = link.CatchBootWindow(ctx, 0)
	case tryFWUP:
		probe.FWUP, fwupErr = link.Hello(ctx)
	}
	if tryFWUP {
		if fwupErr != nil && (opts.CatchBootWindow || !hasDBG1Only || ctx.Err() != nil) {
			return nil, fwupErr
		}
		probe.HasFWUP = fwupErr == nil
	}
	if !probe.HasFWUP {
		probe.DBG1, err = debugHello(ctx, link)
		if err != nil {
			return nil, err
		}
		probe.HasDBG1 = true
		conn.debug = link
	} else if !opts.SkipDBG1 && tryDBG1 && probeApp(eligible, probe, serialLink) {
		probe.DBG1, err = conn.openDebug(ctx, c.backend, candidate, serialLink)
		probe.HasDBG1 = err == nil
		if err != nil {
			d.DebugError = err.Error()
		}
	}

	resolved, err := c.resolveProduct(ctx, candidate, eligible, conn, probe)
	if err != nil {
		return nil, err
	}
	descriptor := cloneDescriptor(resolved.Descriptor())
	if descriptor.SupportsFWUP() && !probe.HasFWUP {
		return nil, fmt.Errorf("%w: %q requires FWUP: %w", ErrProductMismatch, descriptor.ID, fwupErr)
	}
	if !descriptor.SupportsFWUP() && conn.debug == nil {
		return nil, fmt.Errorf("%w: %q requires DBG1", ErrProductMismatch, descriptor.ID)
	}
	conn.profile = resolved
	conn.descriptor = descriptor
	conn.tags = product.TagTableFor(resolved)
	link.SetTagTable(conn.tags)
	if conn.debug != nil && conn.debug != link {
		conn.debug.SetTagTable(conn.tags)
	}
	d.descriptor = descriptor
	d.Candidate.Product = descriptor.ID
	d.Candidate.Transport = descriptor.Transport.Kind
	d.Candidate.PossibleProducts = slices.Clone(candidate.PossibleProducts)
	d.FWUP, d.DBG1 = probe.FWUP, probe.DBG1
	d.BaudRate = probe.Transport.BaudRate

	if descriptor.SupportsFWUP() {
		d.Mode = descriptor.ModeFor(probe.Transport, d.FWUP)
	} else {
		if conn.debug != link {
			if err := link.Close(); err != nil {
				return nil, err
			}
		}
		conn.fw = nil
		d.Mode = product.ModeApp
	}
	switch descriptor.IdentitySource {
	case product.IdentityFromUSB:
		d.SerialNumber = probe.Transport.SerialNumber
		if serialLink && d.SerialNumber == "" {
			d.SerialNumber = candidate.SerialNumber
		}
		// 写号后到复位前，Boot 仍以芯片 UID 枚举，复位后才改用产品序列号。
		// 以产品配置为准，跨复位才能认出同一设备。读取失败时保留 USB 序列号。
		if !serialLink && conn.fw != nil && d.Mode == product.ModeBoot && d.FWUP.HasCapability(fwup.CapProductConfig) {
			if cfg, err := conn.fw.ProductConfigGet(ctx); err == nil && cfg.Provisioned && cfg.DeviceSerial != "" {
				d.SerialNumber = cfg.DeviceSerial
			}
		}
	case product.IdentityFromProductConfig:
		if conn.fw != nil && d.FWUP.HasCapability(fwup.CapProductConfig) {
			cfg, err := conn.fw.ProductConfigGet(ctx)
			if err != nil {
				return nil, err
			}
			d.SerialNumber = cfg.DeviceSerial
		}
	}
	if identity, ok := resolved.(product.TelemetryIdentityProvider); ok &&
		d.SerialNumber == "" && conn.debug != nil && d.DBG1.Capabilities&dbg1.CapTelemetry != 0 {
		readCtx, cancel := context.WithTimeout(ctx, time.Second)
		body, err := conn.debug.RequestDBG1(readCtx, dbg1.CmdTelemetryGet, nil)
		cancel()
		if err == nil {
			if fields, err := conn.DecodeTLVs(body); err == nil {
				d.SerialNumber = identity.TelemetryIdentity(fields)
			}
		}
	}
	if opts.ExpectedDeviceSerial != "" && opts.ExpectedDeviceSerial != d.SerialNumber {
		return nil, fmt.Errorf("%w: expected %q, got %q", ErrIdentityMismatch, opts.ExpectedDeviceSerial, d.SerialNumber)
	}

	passive := conn.debug
	if serialLink && conn.fw != nil && d.Mode == product.ModeApp && !opts.SkipDBG1 {
		passive = conn.fw
	}
	if passive != nil {
		if err := passive.SetPassiveReceive(ctx, true); err != nil {
			return nil, err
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

func probeApp(eligible []product.Product, probe product.ProbeResult, serialLink bool) bool {
	if serialLink {
		return !probe.FWUP.IsBootRecovery()
	}
	return slices.ContainsFunc(eligible, func(p product.Product) bool {
		d := p.Descriptor()
		return d.SupportsFWUP() && d.ModeFor(probe.Transport, probe.FWUP) == product.ModeApp
	})
}

func (c *Client) resolveProduct(ctx context.Context, candidate Candidate, eligible []product.Product, conn *Connection, probe product.ProbeResult) (product.Product, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if probe.HasDBG1 && probe.DBG1.ProductID != "" {
		id := product.ID(probe.DBG1.ProductID)
		p, ok := c.registry.Lookup(id)
		if !ok {
			return nil, fmt.Errorf("%w: DBG1 HELLO reported %q", ErrProductUnknown, id)
		}
		if !slices.ContainsFunc(eligible, func(p product.Product) bool { return p.Descriptor().ID == id }) {
			return nil, fmt.Errorf("%w: DBG1 HELLO reported %q for candidate %q", ErrProductMismatch, id, candidate.Product)
		}
		return p, nil
	}

	matches := slices.DeleteFunc(slices.Clone(eligible), func(p product.Product) bool { return !product.MatchProbe(p, probe) })
	if len(matches) > 1 && probe.HasFWUP && !probe.HasDevice {
		info, err := conn.fw.DeviceInfo(ctx)
		if err != nil {
			return nil, fmt.Errorf("core: identify product with DEVICE_INFO: %w", err)
		}
		probe.HasDevice, probe.DeviceInfo = true, info
		matches = slices.DeleteFunc(matches, func(p product.Product) bool { return !product.MatchProbe(p, probe) })
	}
	switch len(matches) {
	case 0:
		if candidate.Product != "" {
			return nil, fmt.Errorf("%w: %q", ErrProductMismatch, candidate.Product)
		}
		return nil, fmt.Errorf("%w: candidate %q", ErrProductUnknown, candidate.Name)
	case 1:
		return matches[0], nil
	default:
		ids := make([]product.ID, 0, len(matches))
		for _, p := range matches {
			ids = append(ids, p.Descriptor().ID)
		}
		return nil, fmt.Errorf("%w: %v", ErrProductAmbiguous, ids)
	}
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
	info, err := debugHello(ctx, debug)
	if err != nil {
		if !serialLink {
			_ = debug.Close()
		}
		return dbg1.HelloInfo{}, err
	}
	c.debug = debug
	return info, nil
}

func debugHello(ctx context.Context, link *session.Session) (dbg1.HelloInfo, error) {
	body, err := link.RequestDBG1(ctx, dbg1.CmdHello, nil)
	if err != nil {
		return dbg1.HelloInfo{}, err
	}
	return dbg1.DecodeHelloInfo(body)
}
