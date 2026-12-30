package usb

import (
	"errors"
	"fmt"
	"sync"

	"github.com/google/gousb"
)

// sharedDevice 是一个已打开的设备，由其 FWUP 与 DBG1 传输共用。
// Windows 的 WinUSB 只允许设备被打开一次，而 libusb 打开设备时会打开全部接口，
// 因此为第二个接口再次打开同一设备会返回 LIBUSB_ERROR_ACCESS（-3）。
type sharedDevice struct {
	desc DeviceDesc // Mode 由每次调用的 PID 规则决定，此处不填
	dev  *gousb.Device
	cfg  *gousb.Config
	refs int

	alive func() bool  // 句柄仍对应同一台在线设备
	close func() error // 释放配置、设备与上下文
}

// pool 登记正在使用的设备句柄。以下方法均要求已持有 mu。
type pool struct {
	mu      sync.Mutex
	devices map[Location]*sharedDevice
}

var devicePool = pool{devices: map[Location]*sharedDevice{}}

func (d *sharedDevice) location() Location {
	return Location{Bus: d.desc.Bus, Address: d.desc.Address}
}

// lookup 返回可复用的句柄。设备重新枚举后可能沿用原地址，此时旧句柄已失效，不能复用。
func (p *pool) lookup(vid, pid uint16, loc Location) *sharedDevice {
	d := p.devices[loc]
	if d == nil || d.desc.VID != vid || d.desc.PID != pid || !d.alive() {
		return nil
	}
	return d
}

func (p *pool) retain(d *sharedDevice) {
	d.refs++
	p.devices[d.location()] = d
}

func (p *pool) release(d *sharedDevice) error {
	d.refs--
	return p.closeUnused(d)
}

func (p *pool) closeUnused(d *sharedDevice) error {
	if d.refs > 0 {
		return nil
	}
	if p.devices[d.location()] == d {
		delete(p.devices, d.location())
	}
	return d.close()
}

// matching 返回符合 VID、PID、位置和模式条件的设备，已打开的直接复用，其余新打开。
// 调用方用完后须对每一项调用 closeUnused。
func (p *pool) matching(cfg OpenConfig) ([]*sharedDevice, error) {
	ctx := gousb.NewContext()
	var found []*sharedDevice
	devs, err := ctx.OpenDevices(func(desc *gousb.DeviceDesc) bool {
		vid, pid := uint16(desc.Vendor), uint16(desc.Product)
		loc := Location{Bus: desc.Bus, Address: desc.Address}
		if vid != cfg.VID || (cfg.PID != 0 && pid != cfg.PID) || (cfg.Location != nil && *cfg.Location != loc) {
			return false
		}
		mode, ok := cfg.MatchPID(pid)
		if !ok || (cfg.Mode != ModeAny && mode != cfg.Mode) || (cfg.Interface == InterfaceDBG1 && mode != ModeApp) {
			return false
		}
		if d := p.lookup(vid, pid, loc); d != nil {
			found = append(found, d)
			return false
		}
		return true
	})
	if err != nil || len(devs) == 0 {
		// 即使部分设备打开失败，也清理已打开的句柄。
		for _, d := range devs {
			_ = d.Close()
		}
		closeErr := ctx.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
		return found, nil
	}
	// 本次新打开的设备共用一个上下文，最后一个关闭时释放。
	open := len(devs)
	for _, dev := range devs {
		found = append(found, newSharedDevice(dev, func() error {
			if open--; open > 0 {
				return nil
			}
			return ctx.Close()
		}))
	}
	return found, nil
}

func newSharedDevice(dev *gousb.Device, closeCtx func() error) *sharedDevice {
	sn, snErr := dev.SerialNumber()
	d := &sharedDevice{
		dev: dev,
		desc: DeviceDesc{
			VID: uint16(dev.Desc.Vendor), PID: uint16(dev.Desc.Product),
			Bus: dev.Desc.Bus, Address: dev.Desc.Address, SerialNumber: sn,
		},
	}
	d.alive = func() bool {
		now, err := dev.SerialNumber()
		return snErr == nil && err == nil && now == sn
	}
	d.close = func() error {
		var cfgErr error
		if d.cfg != nil {
			cfgErr = d.cfg.Close()
		}
		return errors.Join(cfgErr, dev.Close(), closeCtx())
	}
	return d
}

// configure 在首次使用时选择设备当前配置。
func (d *sharedDevice) configure() error {
	if d.cfg != nil {
		return nil
	}
	// Linux 下如内核绑定了驱动则自动分离；不支持自动分离的平台忽略该错误。
	_ = d.dev.SetAutoDetach(true)
	num, err := d.dev.ActiveConfigNum()
	if err != nil {
		num = 1
	}
	cfg, err := d.dev.Config(num)
	if err != nil {
		return fmt.Errorf("usb: claim config %d: %w", num, err)
	}
	d.cfg = cfg
	return nil
}
