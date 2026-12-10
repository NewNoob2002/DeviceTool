package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/transport"
	"devicetool/core/transport/serial"
	"devicetool/core/transport/usb"
	"go.bug.st/serial/enumerator"
)

type systemBackend struct{}

func (systemBackend) Discover(ctx context.Context) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	serialProduct, err := SerialProduct()
	if err != nil {
		return nil, err
	}
	var results []Candidate
	var usbErr error
	for _, p := range product.All() {
		descriptor := p.Descriptor()
		if descriptor.Transport.Kind != transport.KindUSB {
			continue
		}
		if err := ctx.Err(); err != nil {
			return results, errors.Join(usbErr, err)
		}
		devices, err := usb.EnumerateMatching(descriptor.Transport.VID, usbPIDMatcher(descriptor.Transport))
		usbErr = errors.Join(usbErr, err)
		for _, d := range devices {
			name := d.Product
			if name == "" {
				name = fmt.Sprintf("%s %04x:%04x", descriptor.Name, d.VID, d.PID)
			}
			results = append(results, Candidate{
				Product: descriptor.ID, Name: name, Mode: descriptor.Transport.ModeForPID(d.PID), SerialNumber: d.SerialNumber,
				VID: d.VID, PID: d.PID, Bus: d.Bus, Address: d.Address,
			})
		}
	}
	if err := ctx.Err(); err != nil || serialProduct == nil {
		return results, errors.Join(usbErr, err)
	}
	serialID := serialProduct.Descriptor().ID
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
			candidate := Candidate{Product: serialID, Name: port, Port: port}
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
	descriptor, err := d.Descriptor()
	if err != nil {
		return nil, err
	}
	switch descriptor.Transport.Kind {
	case transport.KindUSB:
		iface := usb.InterfaceFWUP
		if protocol == framing.KindDBG1 {
			iface = usb.InterfaceDBG1
		}
		vid := d.VID
		if vid == 0 {
			vid = descriptor.Transport.VID
		}
		cfg := usb.OpenConfig{
			VID: vid, PID: d.PID, SerialNumber: d.SerialNumber, Interface: iface,
			MatchPID: usbPIDMatcher(descriptor.Transport),
		}
		if d.Bus > 0 && d.Address > 0 {
			cfg.Location = &usb.Location{Bus: d.Bus, Address: d.Address}
		}
		return usb.Open(cfg)
	case transport.KindSerial:
		return serial.Open(serial.Config{PortName: d.Port, BaudRate: rate})
	default:
		return nil, fmt.Errorf("core: unsupported transport %q for product %q", descriptor.Transport.Kind, d.Product)
	}
}

func usbPIDMatcher(t product.Transport) func(uint16) (usb.Mode, bool) {
	return func(pid uint16) (usb.Mode, bool) {
		switch t.ModeForPID(pid) {
		case product.ModeBoot:
			return usb.ModeBoot, true
		case product.ModeApp:
			return usb.ModeApp, true
		default:
			return usb.ModeAny, false
		}
	}
}

// SerialProduct 返回唯一的串口产品；没有串口产品时返回 nil。
func SerialProduct() (product.Product, error) {
	// TODO(P2): 按 USB 信息和握手识别每个串口所属的产品。
	var selected product.Product
	for _, p := range product.All() {
		if !p.Descriptor().SerialLink() {
			continue
		}
		if selected != nil {
			return nil, errors.New("core: multiple serial products registered; cannot identify the product for a serial port")
		}
		selected = p
	}
	return selected, nil
}
