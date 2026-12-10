// Package usbhost 注册 USBHost 产品及其协议扩展。
package usbhost

import (
	_ "embed"
	"encoding/json"
	"slices"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
)

const ID product.ID = "usbhost"

// descriptor.json 的 app_reconnect_delay_ms=1000：boot_go 后仍有 300 ms 的监听窗口，
// 重连 App 前等待镜像检查和窗口结束，避免 HELLO 把正常启动留在 Recovery。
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

func init() {
	var d product.Descriptor
	if err := json.Unmarshal(descriptorJSON, &d); err != nil {
		panic(err)
	}
	product.Register(profile{descriptor: d})
}
