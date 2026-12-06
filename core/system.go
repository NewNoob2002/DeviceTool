package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/hc32-proj/devicetool/core/framing"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/transport"
	"github.com/hc32-proj/devicetool/core/transport/serial"
	"github.com/hc32-proj/devicetool/core/transport/usb"
	"go.bug.st/serial/enumerator"
)

type systemBackend struct{}

func (systemBackend) Discover(ctx context.Context) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	descriptor, _ := product.Lookup(product.SLAM)
	devices, usbErr := usb.Enumerate(descriptor.Transport.VID)
	var results []Candidate
	for _, d := range devices {
		name := d.Product
		if name == "" {
			name = fmt.Sprintf("SLAM %04x:%04x", d.VID, d.PID)
		}
		mode := product.ModeApp
		if d.Mode == usb.ModeBoot {
			mode = product.ModeBoot
		}
		results = append(results, Candidate{
			Product: product.SLAM, Name: name, Mode: mode, SerialNumber: d.SerialNumber,
			VID: d.VID, PID: d.PID, Bus: d.Bus, Address: d.Address,
		})
	}
	if err := ctx.Err(); err != nil {
		return results, errors.Join(usbErr, err)
	}
	ports, serialErr := serial.ListPorts()
	if serialErr == nil && len(ports) != 0 {
		usbPorts := make(map[string]*enumerator.PortDetails, len(ports))
		details, _ := enumerator.GetDetailedPortsList()
		for _, p := range details {
			if p.IsUSB {
				usbPorts[p.Name] = p
			}
		}
		sort.Strings(ports)
		for _, port := range ports {
			candidate := Candidate{Product: product.USBHost, Name: port, Port: port}
			if detail := usbPorts[port]; detail != nil {
				candidate.SerialNumber = detail.SerialNumber
				vid, _ := strconv.ParseUint(detail.VID, 16, 16)
				pid, _ := strconv.ParseUint(detail.PID, 16, 16)
				candidate.VID, candidate.PID = uint16(vid), uint16(pid)
			}
			results = append(results, candidate)
		}
	}
	return results, errors.Join(usbErr, serialErr, ctx.Err())
}

func (systemBackend) Open(ctx context.Context, d Candidate, protocol framing.Kind, rate int) (transport.Transport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch d.Product {
	case product.SLAM:
		iface := usb.InterfaceFWUP
		if protocol == framing.KindDBG1 {
			iface = usb.InterfaceDBG1
		}
		cfg := usb.OpenConfig{VID: d.VID, PID: d.PID, SerialNumber: d.SerialNumber, Interface: iface}
		if d.Bus > 0 && d.Address > 0 {
			cfg.Location = &usb.Location{Bus: d.Bus, Address: d.Address}
		}
		return usb.Open(cfg)
	case product.USBHost:
		return serial.Open(serial.Config{PortName: d.Port, BaudRate: rate})
	default:
		return nil, fmt.Errorf("core: unsupported product %q", d.Product)
	}
}
