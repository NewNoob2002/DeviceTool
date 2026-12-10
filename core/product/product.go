// Package product 提供产品描述、传输和能力规则。
package product

import (
	"slices"

	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
)

type ID string

type Mode string

const (
	ModeUnknown Mode = ""
	ModeBoot    Mode = "boot"
	ModeApp     Mode = "app"
)

type ModeSource string

const (
	ModeFromUSBPID ModeSource = "usb_pid"
	ModeFromHELLO  ModeSource = "fwup_hello"
)

type IdentitySource string

const (
	IdentityFromUSB           IdentitySource = "usb_serial"
	IdentityFromProductConfig IdentitySource = "product_config"
)

type USBBridge struct {
	VID uint16 `json:"vid"`
	PID uint16 `json:"pid"`
}

type Transport struct {
	Kind       transport.Kind `json:"kind"`
	VID        uint16         `json:"vid,omitempty"`
	BootPID    uint16         `json:"boot_pid,omitempty"`
	AppPIDMin  uint16         `json:"app_pid_min,omitempty"`
	AppPIDMax  uint16         `json:"app_pid_max,omitempty"`
	AutoBaud   bool           `json:"auto_baud,omitempty"`
	BootBaud   int            `json:"boot_baud,omitempty"`
	USBBridges []USBBridge    `json:"usb_bridges,omitempty"`
	Protocols  []string       `json:"protocols,omitempty"`
}

func (t Transport) SupportsFWUP() bool {
	return len(t.Protocols) == 0 || slices.Contains(t.Protocols, "fwup")
}

func (t Transport) SupportsDBG1() bool {
	return len(t.Protocols) == 0 || slices.Contains(t.Protocols, "dbg1")
}

// ModeForPID 按 USB 产品描述的 PID 判定 Boot 或 App。
func (t Transport) ModeForPID(pid uint16) Mode {
	if t.BootPID != 0 && pid == t.BootPID {
		return ModeBoot
	}
	if t.AppPIDMin != 0 && pid >= t.AppPIDMin && pid <= t.AppPIDMax {
		return ModeApp
	}
	return ModeUnknown
}

// Feature 声明功能所属页面、运行模式与两个协议各自所需的能力位。
type Feature struct {
	Page string `json:"page"`
	ID   string `json:"id"`
	Mode Mode   `json:"mode,omitempty"`
	FWUP uint32 `json:"fwup,omitempty"`
	DBG1 uint32 `json:"dbg1,omitempty"`
}

type Descriptor struct {
	ID             ID             `json:"id"`
	Name           string         `json:"name"`
	Transport      Transport      `json:"transport"`
	ModeSource     ModeSource     `json:"mode_source"`
	IdentitySource IdentitySource `json:"identity_source"`
	// AppReconnectDelayMS 是重启到 App 后首次重连前的等待时间，0 表示立即重连。
	AppReconnectDelayMS int `json:"app_reconnect_delay_ms,omitempty"`
	// PostInstallReconnectDelayMS 包含固件交换耗时，0 时沿用普通 App 重连等待时间。
	PostInstallReconnectDelayMS int       `json:"post_install_reconnect_delay_ms,omitempty"`
	Features                    []Feature `json:"features"`
}

func (d Descriptor) SupportsFWUP() bool { return d.Transport.SupportsFWUP() }
func (d Descriptor) SupportsDBG1() bool { return d.Transport.SupportsDBG1() }

// SerialLink 表示两个维护协议共用串口传输。
func (d Descriptor) SerialLink() bool {
	return d.Transport.Kind == transport.KindSerial
}

// ModeFor 使用描述声明的状态来源；信息不足时返回 ModeUnknown。
func (d Descriptor) ModeFor(info transport.Info, hello fwup.HelloResponse) Mode {
	switch d.ModeSource {
	case ModeFromUSBPID:
		if info.VID == d.Transport.VID {
			return d.Transport.ModeForPID(info.PID)
		}
	case ModeFromHELLO:
		if hello.IsBootRecovery() {
			return ModeBoot
		}
		const appCaps = fwup.CapProductConfig | fwup.CapReboot
		if hello.Capabilities&fwup.CapBootInstallMask == 0 && hello.Capabilities&appCaps == appCaps {
			return ModeApp
		}
	}
	return ModeUnknown
}

// VisibleFeatures 只返回在当前模式且满足全部所需能力位的功能。
func (d Descriptor) VisibleFeatures(mode Mode, fwupCaps, dbg1Caps uint32) []Feature {
	var visible []Feature
	if mode == ModeUnknown {
		return visible
	}
	for _, f := range d.Features {
		if (f.Mode == ModeUnknown || f.Mode == mode) && fwupCaps&f.FWUP == f.FWUP && dbg1Caps&f.DBG1 == f.DBG1 {
			visible = append(visible, f)
		}
	}
	return visible
}
