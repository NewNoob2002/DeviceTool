// Package slam 注册 SLAM 产品及其协议扩展。
package slam

import (
	_ "embed"
	"encoding/json"
	"slices"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
)

const ID product.ID = "slam"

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

func (p profile) MatchPort(info product.PortInfo) bool {
	t := p.descriptor.Transport
	return info.Kind == transport.KindUSB && info.VID == t.VID && t.ModeForPID(info.PID) != product.ModeUnknown
}

func (p profile) MatchProbe(res product.ProbeResult) bool {
	if res.HasDevice && res.DeviceInfo.HardwareID != 0 {
		return res.DeviceInfo.HardwareID == 0x00004600 && res.DeviceInfo.BoardID == 1
	}
	return res.HasFWUP && p.descriptor.ModeFor(res.Transport, res.FWUP) != product.ModeUnknown
}

func (profile) USBInterfaceNames() ([]string, []string) {
	return []string{"Slam-ChargerManager Firmware Update"}, []string{"Slam-ChargerManager Debug Monitor"}
}

func init() {
	var d product.Descriptor
	if err := json.Unmarshal(descriptorJSON, &d); err != nil {
		panic(err)
	}
	product.Register(profile{descriptor: d})
}
