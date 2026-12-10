// Package usbhost 注册 USBHost 产品及其协议扩展。
package usbhost

import (
	_ "embed"
	"encoding/json"
	"slices"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
)

const ID product.ID = "usbhost"

// descriptor.json 的 app_reconnect_delay_ms=1000：boot_go 后仍有 300 ms 的监听窗口，
// 重连 App 前等待镜像检查和窗口结束，避免 HELLO 把正常启动留在 Recovery。
// post_install_reconnect_delay_ms 另外预留 MCUboot 的镜像交换时间。
//
//go:embed descriptor.json
var descriptorJSON []byte

type profile struct {
	descriptor product.Descriptor
}

func (p profile) Descriptor() product.Descriptor {
	d := p.descriptor
	d.Features = slices.Clone(d.Features)
	return d
}

func (profile) TelemetryTags() *dbg1.TagTable { return telemetryTags }

func (profile) MatchPort(info product.PortInfo) bool {
	return info.Kind == transport.KindSerial
}

func (p profile) MatchProbe(res product.ProbeResult) bool {
	if !res.HasFWUP || p.descriptor.ModeFor(res.Transport, res.FWUP) == product.ModeUnknown {
		return false
	}
	return !res.HasDevice || res.DeviceInfo.HardwareID == 0 ||
		(res.DeviceInfo.HardwareID == 0x00004601 && res.DeviceInfo.BoardID == 2)
}

func init() {
	var d product.Descriptor
	if err := json.Unmarshal(descriptorJSON, &d); err != nil {
		panic(err)
	}
	product.Register(profile{descriptor: d})
}
