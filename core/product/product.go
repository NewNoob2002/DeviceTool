// Package product 提供界面使用的内置产品、传输和能力规则。
package product

import (
	_ "embed"
	"encoding/json"

	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/transport"
)

type ID string

const (
	SLAM    ID = "slam"
	USBHost ID = "usbhost"
)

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

type Transport struct {
	Kind      transport.Kind `json:"kind"`
	VID       uint16         `json:"vid,omitempty"`
	BootPID   uint16         `json:"boot_pid,omitempty"`
	AppPIDMin uint16         `json:"app_pid_min,omitempty"`
	AppPIDMax uint16         `json:"app_pid_max,omitempty"`
	AutoBaud  bool           `json:"auto_baud,omitempty"`
	BootBaud  int            `json:"boot_baud,omitempty"`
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
	Features       []Feature      `json:"features"`
}

//go:embed catalog.json
var catalogJSON []byte

// Builtins 返回内置产品描述的独立副本。
func Builtins() []Descriptor {
	var descriptors []Descriptor
	if err := json.Unmarshal(catalogJSON, &descriptors); err != nil {
		panic(err)
	}
	return descriptors
}

func Lookup(id ID) (Descriptor, bool) {
	for _, d := range Builtins() {
		if d.ID == id {
			return d, true
		}
	}
	return Descriptor{}, false
}

// ModeFor 使用描述声明的状态来源；信息不足时返回 ModeUnknown。
func (d Descriptor) ModeFor(info transport.Info, hello fwup.HelloResponse) Mode {
	switch d.ModeSource {
	case ModeFromUSBPID:
		if info.VID == d.Transport.VID {
			if info.PID == d.Transport.BootPID {
				return ModeBoot
			}
			if info.PID >= d.Transport.AppPIDMin && info.PID <= d.Transport.AppPIDMax {
				return ModeApp
			}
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
