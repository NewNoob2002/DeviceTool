// Package slam 注册 SLAM 产品及其协议扩展。
package slam

import (
	_ "embed"
	"encoding/json"
	"slices"

	"devicetool/core/product"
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

func init() {
	var d product.Descriptor
	if err := json.Unmarshal(descriptorJSON, &d); err != nil {
		panic(err)
	}
	product.Register(profile{descriptor: d})
	registerTags()
}
