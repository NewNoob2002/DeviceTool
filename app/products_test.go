package app

import (
	"devicetool/core/product"
	"devicetool/core/transport"
	_ "devicetool/products/builtin"
)

var (
	testUSBProductID    = testProductID(transport.KindUSB)
	testSerialProductID = testProductID(transport.KindSerial)
)

func testProductID(kind transport.Kind) product.ID {
	for _, p := range product.All() {
		d := p.Descriptor()
		if d.Transport.Kind == kind && d.SupportsFWUP() {
			return d.ID
		}
	}
	panic("missing test product for " + string(kind))
}
