// Package extspeaker 注册 ExtSpeaker 和产品专用 DBG1 扩展。
package extspeaker

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"

	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/updater"
	"devicetool/core/updater/esprom"
)

const ID product.ID = "extspeaker"

//go:embed descriptor.json
var descriptorJSON []byte

type profile struct {
	descriptor product.Descriptor
}

func (p profile) Descriptor() product.Descriptor {
	d := p.descriptor
	d.Features = slices.Clone(d.Features)
	d.Transport.Protocols = slices.Clone(d.Transport.Protocols)
	d.Transport.USBBridges = slices.Clone(d.Transport.USBBridges)
	return d
}

func (profile) TelemetryTags() *dbg1.TagTable { return telemetryTags }

func (profile) InspectFirmware(data []byte) (updater.ImageInfo, error) {
	info, err := esprom.ParseImage(data)
	if err != nil {
		return updater.ImageInfo{}, err
	}
	if uint64(info.FlashOffset)+uint64(info.Size) > esprom.FlashSize {
		return updater.ImageInfo{}, fmt.Errorf("firmware image exceeds flash capacity at 0x%x", info.FlashOffset)
	}
	return info, nil
}

func (p profile) FlashFirmware(ctx context.Context, tr transport.Transport, data []byte, opts updater.FlashOptions) error {
	info, err := p.InspectFirmware(data)
	if err != nil {
		return err
	}
	opts.Offset = info.FlashOffset
	if opts.BaudRate == 0 {
		opts.BaudRate = 460800
	}
	opts.VerifyMD5 = true
	return esprom.Flash(ctx, tr, data, opts)
}

func init() {
	var d product.Descriptor
	if err := json.Unmarshal(descriptorJSON, &d); err != nil {
		panic(err)
	}
	product.Register(profile{descriptor: d})
}
