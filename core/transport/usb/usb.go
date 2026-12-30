// Package usb 基于 libusb-1.0 实现 Bulk USB 传输。
package usb

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"devicetool/core/transport"
	"github.com/google/gousb"
)

const (
	// DefaultVID 为旧版调用方的默认 USB Vendor ID。
	DefaultVID uint16 = 0xCAFE
	// BootPID 为 Boot Recovery 模式 USB Product ID。
	BootPID uint16 = 0x0001
	// AppPIDMin 与 AppPIDMax 为允许的 Application 模式 PID 范围。
	AppPIDMin uint16 = 0x0002
	AppPIDMax uint16 = 0x00FF

	// InterfaceFWUP 为固件更新协议（Protocol V1）Bulk 接口号。
	InterfaceFWUP = 0
	// InterfaceDBG1 为调试链路协议（Debug Link V1）Bulk 接口号。
	InterfaceDBG1 = 1

	// 默认 Bulk 端点地址。
	defaultFWUPOutEP = 0x02
	defaultFWUPInEP  = 0x81
	defaultDBG1OutEP = 0x04
	defaultDBG1InEP  = 0x83
)

var (
	// FWUPInterfaceStrings 为接口 0 可接受的接口字符串描述符（兼容新旧固件）。
	FWUPInterfaceStrings = []string{
		"Vendor Bulk Firmware Update",
	}
	// DBG1InterfaceStrings 为接口 1 可接受的接口字符串描述符。
	DBG1InterfaceStrings = []string{
		"Vendor Bulk Debug",
	}
)

// Mode 标识设备运行模式过滤条件。
type Mode uint8

const (
	ModeAny Mode = iota
	ModeBoot
	ModeApp
)

func (m Mode) String() string {
	switch m {
	case ModeBoot:
		return "boot-recovery"
	case ModeApp:
		return "application"
	default:
		return "any"
	}
}

// DeviceDesc 描述枚举到的兼容 USB 设备，不依赖真实句柄即可用于过滤与选择。
type DeviceDesc struct {
	VID          uint16
	PID          uint16
	Bus          int
	Address      int
	SerialNumber string
	Product      string
	Manufacturer string
	Mode         Mode
}

// Location 标识当前枚举周期中的一个 USB 实例。
type Location struct {
	Bus     int
	Address int
}

// OpenConfig 指定打开 USB 传输的过滤与接口选择条件。
type OpenConfig struct {
	Location       *Location                 // 可选，本次 USB 枚举的总线与地址
	VID            uint16                    // 默认 0xCAFE
	PID            uint16                    // 非零时精确匹配 PID；为 0 时按 Mode 匹配
	MatchPID       func(uint16) (Mode, bool) // 可选产品 PID 规则；nil 使用默认规则
	Mode           Mode                      // ModeAny / ModeBoot / ModeApp
	SerialNumber   string                    // 可选 USB 序列号；多设备时必须指定
	Interface      int                       // InterfaceFWUP (0) 或 InterfaceDBG1 (1)
	InterfaceNames []string                  // 产品额外认可的接口名称
}

// ModeForPID 根据 PID 判定设备处于 Boot Recovery 还是 Application 模式。
func ModeForPID(pid uint16) (Mode, bool) {
	if pid == BootPID {
		return ModeBoot, true
	}
	if pid >= AppPIDMin && pid <= AppPIDMax {
		return ModeApp, true
	}
	return ModeAny, false
}

// InterfaceStringMatches 校验接口字符串描述符。
// Windows 下单接口 WinUSB 设备可能无法读出接口字符串，仅在非空时比对。
func InterfaceStringMatches(intfNum int, ifaceStr string, hasStr bool, additional ...string) bool {
	if !hasStr {
		return runtime.GOOS == "windows" && intfNum == InterfaceFWUP
	}
	var allowed []string
	switch intfNum {
	case InterfaceFWUP:
		allowed = FWUPInterfaceStrings
	case InterfaceDBG1:
		allowed = DBG1InterfaceStrings
	default:
		return false
	}
	for _, s := range additional {
		if ifaceStr == s {
			return true
		}
	}
	for _, s := range allowed {
		if ifaceStr == s {
			return true
		}
	}
	return false
}

// SelectDevice 从候选列表中按 OpenConfig 筛选唯一匹配设备。
func SelectDevice(candidates []DeviceDesc, cfg OpenConfig) (DeviceDesc, error) {
	vid := cfg.VID
	if vid == 0 {
		vid = DefaultVID
	}
	var matches []DeviceDesc
	for _, d := range candidates {
		if d.VID != vid || (cfg.Location != nil && *cfg.Location != (Location{d.Bus, d.Address})) {
			continue
		}
		if cfg.PID != 0 && d.PID != cfg.PID {
			continue
		}
		if cfg.Mode != ModeAny && d.Mode != cfg.Mode {
			continue
		}
		if cfg.Interface == InterfaceDBG1 && d.Mode != ModeApp {
			continue
		}
		if cfg.SerialNumber != "" && d.SerialNumber != cfg.SerialNumber {
			continue
		}
		matches = append(matches, d)
	}
	switch len(matches) {
	case 0:
		return DeviceDesc{}, transport.ErrNotFound
	case 1:
		return matches[0], nil
	default:
		return DeviceDesc{}, fmt.Errorf("%w: %d devices matched", transport.ErrMultipleDevices, len(matches))
	}
}

// Transport 封装 gousb Bulk 接口，实现 transport.Transport。
type Transport struct {
	mu           sync.Mutex
	shared       *sharedDevice
	intf         *gousb.Interface
	outEP        *gousb.OutEndpoint
	inEP         *gousb.InEndpoint
	outMaxPacket int
	inMaxPacket  int
	readStaging  []byte
	info         transport.Info
	closed       bool
}

// Enumerate 按默认 VID/PID 与接口特征枚举 USB 设备。
func Enumerate(vid uint16) ([]DeviceDesc, error) {
	if vid == 0 {
		vid = DefaultVID
	}
	return EnumerateMatching(vid, ModeForPID)
}

// EnumerateMatching 按 VID 和产品 PID 规则枚举具有 FWUP 接口的 USB 设备。
func EnumerateMatching(vid uint16, matchPID func(uint16) (Mode, bool)) ([]DeviceDesc, error) {
	return EnumerateInterface(OpenConfig{VID: vid, MatchPID: matchPID, Interface: InterfaceFWUP})
}

// Present 列出指定 VID 的在线设备，每项包含总线、地址和 VID:PID。
// 只读取系统已有的描述符，不打开设备，因此可在设备使用期间周期调用。
func Present(match func(vid uint16) bool) ([]string, error) {
	ctx := gousb.NewContext()
	defer ctx.Close()
	var found []string
	_, err := ctx.OpenDevices(func(desc *gousb.DeviceDesc) bool {
		if match(uint16(desc.Vendor)) {
			found = append(found, fmt.Sprintf("usb:%d:%d:%s:%s", desc.Bus, desc.Address, desc.Vendor, desc.Product))
		}
		return false
	})
	if err != nil {
		return nil, fmt.Errorf("usb: list: %w", err)
	}
	return found, nil
}

// EnumerateInterface 枚举匹配 VID、PID 和维护接口的 USB 设备。
func EnumerateInterface(cfg OpenConfig) ([]DeviceDesc, error) {
	if cfg.MatchPID == nil {
		cfg.MatchPID = ModeForPID
		if cfg.VID == 0 {
			cfg.VID = DefaultVID
		}
	}
	devicePool.mu.Lock()
	defer devicePool.mu.Unlock()
	devices, err := devicePool.matching(cfg)
	if err != nil {
		return nil, fmt.Errorf("usb: enumerate: %w", err)
	}

	var result []DeviceDesc
	for _, d := range devices {
		if hasExpectedInterface(d.dev, cfg.Interface, cfg.InterfaceNames) {
			desc := d.desc
			desc.Mode, _ = cfg.MatchPID(desc.PID)
			desc.Product, _ = d.dev.Product()
			desc.Manufacturer, _ = d.dev.Manufacturer()
			result = append(result, desc)
		}
		_ = devicePool.closeUnused(d)
	}
	return result, nil
}

// Open 按过滤条件打开指定接口（0=FWUP，1=DBG1）的 USB Bulk 传输。
// 同一设备的两个接口共用一个设备句柄，见 sharedDevice。
func Open(cfg OpenConfig) (*Transport, error) {
	if cfg.Interface != InterfaceFWUP && cfg.Interface != InterfaceDBG1 {
		return nil, fmt.Errorf("usb: unsupported interface %d (want 0 or 1)", cfg.Interface)
	}
	if cfg.MatchPID == nil {
		cfg.MatchPID = ModeForPID
		if cfg.VID == 0 {
			cfg.VID = DefaultVID
		}
	}

	devicePool.mu.Lock()
	defer devicePool.mu.Unlock()
	devices, err := devicePool.matching(cfg)
	if err != nil {
		return nil, fmt.Errorf("usb: open devices: %w", err)
	}
	// 未被任何传输引用的句柄（未选中或后续步骤失败）在返回前关闭。
	defer func() {
		for _, d := range devices {
			_ = devicePool.closeUnused(d)
		}
	}()

	var matched []*sharedDevice
	for _, d := range devices {
		if cfg.SerialNumber != "" && d.desc.SerialNumber != cfg.SerialNumber {
			continue
		}
		if hasExpectedInterface(d.dev, cfg.Interface, cfg.InterfaceNames) {
			matched = append(matched, d)
		}
	}
	if len(matched) == 0 {
		return nil, transport.ErrNotFound
	}
	if len(matched) > 1 {
		return nil, fmt.Errorf("%w: %d USB devices matched", transport.ErrMultipleDevices, len(matched))
	}

	shared := matched[0]
	desc := shared.desc
	if err := shared.configure(); err != nil {
		return nil, err
	}
	intf, err := shared.cfg.Interface(cfg.Interface, 0)
	if err != nil {
		return nil, fmt.Errorf("usb: claim interface %d: %w", cfg.Interface, err)
	}
	cleanupIntf := true
	defer func() {
		if cleanupIntf {
			intf.Close()
		}
	}()

	outEP, inEP, err := resolveBulkEndpoints(intf, cfg.Interface)
	if err != nil {
		return nil, err
	}

	outMax := outEP.Desc.MaxPacketSize
	if outMax <= 0 {
		outMax = 64
	}
	inMax := inEP.Desc.MaxPacketSize
	if inMax <= 0 {
		inMax = 64
	}

	cleanupIntf = false
	devicePool.retain(shared)

	return &Transport{
		shared:       shared,
		intf:         intf,
		outEP:        outEP,
		inEP:         inEP,
		outMaxPacket: outMax,
		inMaxPacket:  inMax,
		info: transport.Info{
			Kind:         transport.KindUSB,
			Name:         fmt.Sprintf("usb:%04x:%04x:if%d", desc.VID, desc.PID, cfg.Interface),
			SerialNumber: desc.SerialNumber,
			VID:          desc.VID,
			PID:          desc.PID,
			Interface:    cfg.Interface,
		},
	}, nil
}

func hasExpectedInterface(dev *gousb.Device, intfNum int, additional []string) bool {
	if dev.Desc == nil {
		return false
	}
	cfgNum, err := dev.ActiveConfigNum()
	if err != nil {
		cfgNum = 1
	}
	cfgDesc, ok := dev.Desc.Configs[cfgNum]
	if !ok {
		for _, c := range dev.Desc.Configs {
			cfgDesc = c
			ok = true
			break
		}
	}
	if !ok {
		return false
	}
	for _, id := range cfgDesc.Interfaces {
		if id.Number != intfNum {
			continue
		}
		for _, alt := range id.AltSettings {
			if alt.Alternate != 0 {
				continue
			}
			if alt.Class != 0xff || alt.SubClass != 0 || alt.Protocol != 0 {
				continue
			}
			str, err := dev.InterfaceDescription(cfgDesc.Number, intfNum, 0)
			if InterfaceStringMatches(intfNum, str, err == nil && str != "", additional...) {
				return true
			}
		}
	}
	return false
}

func resolveBulkEndpoints(intf *gousb.Interface, intfNum int) (*gousb.OutEndpoint, *gousb.InEndpoint, error) {
	var outNum, inNum int
	for _, ep := range intf.Setting.Endpoints {
		if ep.TransferType != gousb.TransferTypeBulk {
			continue
		}
		if ep.Direction == gousb.EndpointDirectionOut && outNum == 0 {
			outNum = ep.Number
		}
		if ep.Direction == gousb.EndpointDirectionIn && inNum == 0 {
			inNum = ep.Number
		}
	}
	if outNum == 0 {
		if intfNum == InterfaceDBG1 {
			outNum = defaultDBG1OutEP & 0x0f
		} else {
			outNum = defaultFWUPOutEP & 0x0f
		}
	}
	if inNum == 0 {
		if intfNum == InterfaceDBG1 {
			inNum = defaultDBG1InEP & 0x0f
		} else {
			inNum = defaultFWUPInEP & 0x0f
		}
	}

	outEP, err := intf.OutEndpoint(outNum)
	if err != nil {
		return nil, nil, fmt.Errorf("usb: open OUT ep %d: %w", outNum, err)
	}
	inEP, err := intf.InEndpoint(inNum)
	if err != nil {
		return nil, nil, fmt.Errorf("usb: open IN ep %d: %w", inNum, err)
	}
	return outEP, inEP, nil
}

// Info 返回当前打开的 USB 设备信息。
func (t *Transport) Info() transport.Info {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info
}

// Send 通过 Bulk OUT 发送请求；若长度为端点 MaxPacketSize 整数倍则补发 ZLP。
func (t *Transport) Send(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return transport.ErrClosed
	}
	outEP := t.outEP
	maxPkt := t.outMaxPacket
	t.mu.Unlock()

	if len(data) == 0 {
		return nil
	}
	n, err := outEP.WriteContext(ctx, data)
	if err != nil {
		return fmt.Errorf("usb: bulk write: %w", err)
	}
	if n != len(data) {
		return fmt.Errorf("usb: short bulk write %d/%d", n, len(data))
	}
	if maxPkt > 0 && len(data)%maxPkt == 0 {
		if _, err := outEP.WriteContext(ctx, []byte{}); err != nil {
			return fmt.Errorf("usb: bulk write ZLP: %w", err)
		}
	}
	return nil
}

// Recv 从 Bulk IN 读取数据块，自动跳过帧间 ZLP，并使用端点包长对齐的缓冲防止 libusb 溢出。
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
		if len(t.readStaging) > 0 {
			n := copy(buf, t.readStaging)
			t.readStaging = t.readStaging[n:]
			t.mu.Unlock()
			return n, nil
		}
		inEP := t.inEP
		maxPkt := t.inMaxPacket
		t.mu.Unlock()

		// 使用 maxPacket 整数倍的临时接收缓冲（>= 576 B，可容纳最大 532 B FWUP 帧）避免 libusb overflow。
		pktSize := maxPkt
		if pktSize <= 0 {
			pktSize = 64
		}
		readLen := ((576 + pktSize - 1) / pktSize) * pktSize
		tmp := make([]byte, readLen)
		n, err := inEP.ReadContext(ctx, tmp)
		if n > 0 {
			copied := copy(buf, tmp[:n])
			if copied < n {
				t.mu.Lock()
				t.readStaging = append(t.readStaging, tmp[copied:n]...)
				t.mu.Unlock()
			}
			return copied, nil
		}
		if err != nil {
			if errors.Is(err, gousb.TransferCancelled) && ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, fmt.Errorf("usb: bulk read: %w", err)
		}
		// n == 0 && err == nil 为 USB ZLP，继续读取下一包。
	}
}

// Close 释放接口；同一设备的最后一个传输关闭时，再按配置 -> 设备 -> 上下文顺序释放 libusb 资源。
func (t *Transport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.mu.Unlock()

	devicePool.mu.Lock()
	defer devicePool.mu.Unlock()
	t.intf.Close()
	return devicePool.release(t.shared)
}
