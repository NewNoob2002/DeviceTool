package core

import (
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
)

const (
	testUSBProductID    product.ID = "usb-fixture"
	testSerialProductID product.ID = "serial-fixture"
)

type fixtureProduct struct {
	descriptor product.Descriptor
	tags       *dbg1.TagTable
}

func (p fixtureProduct) Descriptor() product.Descriptor { return p.descriptor }
func (p fixtureProduct) TelemetryTags() *dbg1.TagTable  { return p.tags }

func init() {
	product.Register(fixtureProduct{descriptor: product.Descriptor{
		ID: testUSBProductID, ModeSource: product.ModeFromUSBPID, IdentitySource: product.IdentityFromUSB,
		Transport: product.Transport{Kind: transport.KindUSB, VID: 0xcafe, BootPID: 1, AppPIDMin: 2, AppPIDMax: 255},
	}})
	tags := dbg1.NewTagTable()
	tags.RegisterUint32(0x62, "fixture_count")
	product.Register(fixtureProduct{tags: tags, descriptor: product.Descriptor{
		ID: testSerialProductID, ModeSource: product.ModeFromHELLO, IdentitySource: product.IdentityFromProductConfig,
		Transport: product.Transport{Kind: transport.KindSerial, BootBaud: 115200, AutoBaud: true},
		Features:  []product.Feature{{Page: "debug", ID: "reprobe", Mode: product.ModeApp, DBG1: dbg1.CapReprobe}},
	}})
}
