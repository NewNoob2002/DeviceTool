package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/transport"
	"devicetool/core/transport/serial"
	"devicetool/core/transport/usb"
	"go.bug.st/serial/enumerator"
)

type systemBackend struct {
	registry        *product.Registry
	enumerateUSB    func(usb.OpenConfig) ([]usb.DeviceDesc, error)
	listSerialPorts func() ([]product.PortInfo, error)
}

func (b systemBackend) products() *product.Registry {
	if b.registry != nil {
		return b.registry
	}
	return product.DefaultRegistry()
}

func (b systemBackend) Discover(ctx context.Context) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	enumerateUSB := b.enumerateUSB
	if enumerateUSB == nil {
		enumerateUSB = usb.EnumerateInterface
	}
	var results []Candidate
	var usbErr error
	type usbKey struct {
		bus, address int
		vid, pid     uint16
		serial       string
	}
	seen := make(map[usbKey]int)
	var serialProducts []product.Product
	for _, p := range b.products().All() {
		d := p.Descriptor()
		switch d.Transport.Kind {
		case transport.KindSerial:
			serialProducts = append(serialProducts, p)
			continue
		case transport.KindUSB:
		default:
			continue
		}
		if err := ctx.Err(); err != nil {
			return results, errors.Join(usbErr, err)
		}
		iface := usb.InterfaceFWUP
		if !d.SupportsFWUP() {
			iface = usb.InterfaceDBG1
		}
		devices, err := enumerateUSB(usb.OpenConfig{
			VID: d.Transport.VID, MatchPID: usbPIDMatcher(d.Transport), Interface: iface,
			InterfaceNames: usbInterfaceNames(p, iface),
		})
		usbErr = errors.Join(usbErr, err)
		for _, dev := range devices {
			port := product.PortInfo{Kind: transport.KindUSB, Name: dev.Product,
				SerialNumber: dev.SerialNumber, VID: dev.VID, PID: dev.PID}
			if !product.MatchPort(p, port) {
				continue
			}
			k := usbKey{dev.Bus, dev.Address, dev.VID, dev.PID, dev.SerialNumber}
			mode := d.Transport.ModeForPID(dev.PID)
			if i, ok := seen[k]; ok {
				candidate := &results[i]
				if slices.Contains(candidate.PossibleProducts, d.ID) {
					continue
				}
				candidate.Product = ""
				candidate.PossibleProducts = append(candidate.PossibleProducts, d.ID)
				if candidate.Mode != mode {
					candidate.Mode = product.ModeUnknown
				}
				continue
			}
			name := dev.Product
			if name == "" {
				name = fmt.Sprintf("%s %04x:%04x", d.Name, dev.VID, dev.PID)
			}
			seen[k] = len(results)
			results = append(results, Candidate{
				Transport: transport.KindUSB, Product: d.ID, PossibleProducts: []product.ID{d.ID},
				Name: name, Mode: mode, SerialNumber: dev.SerialNumber,
				VID: dev.VID, PID: dev.PID, Bus: dev.Bus, Address: dev.Address,
			})
		}
	}
	if err := ctx.Err(); err != nil || len(serialProducts) == 0 {
		return results, errors.Join(usbErr, err)
	}
	listPorts := b.listSerialPorts
	if listPorts == nil {
		listPorts = listSerialPorts
	}
	ports, serialErr := listPorts()
	for _, port := range ports {
		var ids []product.ID
		for _, p := range serialProducts {
			if product.MatchPort(p, port) {
				ids = append(ids, p.Descriptor().ID)
			}
		}
		if len(ids) > 0 {
			results = append(results, Candidate{
				Transport: transport.KindSerial, PossibleProducts: ids, Name: port.Name, Port: port.Port,
				SerialNumber: port.SerialNumber, VID: port.VID, PID: port.PID,
			})
		}
	}
	return results, errors.Join(usbErr, serialErr, ctx.Err())
}

// Presence 返回当前在线设备的摘要，不打开任何设备或串口。内容变化即表示有设备插拔或重新枚举。
func (b systemBackend) Presence() (string, error) {
	vids := make(map[uint16]bool)
	for _, p := range b.products().All() {
		if t := p.Descriptor().Transport; t.Kind == transport.KindUSB {
			vids[t.VID] = true
		}
	}
	items, err := usb.Present(func(vid uint16) bool { return vids[vid] })
	if err != nil {
		return "", err
	}
	ports, err := serial.ListPorts()
	if err != nil {
		return "", err
	}
	items = append(items, ports...)
	sort.Strings(items)
	return strings.Join(items, "\n"), nil
}

func listSerialPorts() ([]product.PortInfo, error) {
	ports, err := serial.ListPorts()
	if err != nil || len(ports) == 0 {
		return nil, err
	}
	usbPorts := make(map[string]*enumerator.PortDetails, len(ports))
	details, _ := enumerator.GetDetailedPortsList()
	for _, p := range details {
		if p.IsUSB {
			usbPorts[p.Name] = p
		}
	}
	sort.Strings(ports)
	result := make([]product.PortInfo, 0, len(ports))
	for _, port := range ports {
		info := product.PortInfo{Kind: transport.KindSerial, Name: port, Port: port}
		if detail := usbPorts[port]; detail != nil {
			info.SerialNumber = detail.SerialNumber
			vid, _ := strconv.ParseUint(detail.VID, 16, 16)
			pid, _ := strconv.ParseUint(detail.PID, 16, 16)
			info.VID, info.PID = uint16(vid), uint16(pid)
		}
		result = append(result, info)
	}
	return result, nil
}

func (b systemBackend) Open(ctx context.Context, d Candidate, protocol framing.Kind, rate int) (transport.Transport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	kind := d.TransportKind()
	if d.Transport == "" && d.Port == "" && d.Product != "" {
		if p, ok := b.products().Lookup(d.Product); ok {
			kind = p.Descriptor().Transport.Kind
		}
	}
	switch kind {
	case transport.KindUSB:
		cfg, err := b.usbConfig(d, protocol)
		if err != nil {
			return nil, err
		}
		return usb.Open(cfg)
	case transport.KindSerial:
		return serial.Open(serial.Config{PortName: d.Port, BaudRate: rate})
	default:
		return nil, fmt.Errorf("core: unsupported transport %q for product %q", kind, d.Product)
	}
}

func (b systemBackend) usbConfig(d Candidate, protocol framing.Kind) (usb.OpenConfig, error) {
	cfg := usb.OpenConfig{VID: d.VID, PID: d.PID, SerialNumber: d.SerialNumber, Interface: usb.InterfaceFWUP}
	if protocol == framing.KindDBG1 {
		cfg.Interface = usb.InterfaceDBG1
	}
	eligible := eligibleProducts(b.products(), d)
	var matchers []func(uint16) (usb.Mode, bool)
	for _, p := range eligible {
		t := p.Descriptor().Transport
		if t.Kind != transport.KindUSB || (d.VID != 0 && d.VID != t.VID) ||
			(protocol == framing.KindDBG1 && !t.SupportsDBG1()) ||
			(protocol == framing.KindFWUP && !t.SupportsFWUP()) {
			continue
		}
		if cfg.VID != 0 && cfg.VID != t.VID {
			return usb.OpenConfig{}, fmt.Errorf("%w: specify a USB VID", ErrProductAmbiguous)
		}
		cfg.VID = t.VID
		cfg.InterfaceNames = append(cfg.InterfaceNames, usbInterfaceNames(p, cfg.Interface)...)
		matchers = append(matchers, usbPIDMatcher(t))
	}
	if len(matchers) == 0 {
		return usb.OpenConfig{}, transport.ErrNotFound
	}
	cfg.MatchPID = func(pid uint16) (usb.Mode, bool) {
		for _, match := range matchers {
			mode, ok := match(pid)
			if ok && (cfg.Interface != usb.InterfaceDBG1 || mode == usb.ModeApp) {
				return mode, true
			}
		}
		return usb.ModeAny, false
	}
	if d.Bus > 0 && d.Address > 0 {
		cfg.Location = &usb.Location{Bus: d.Bus, Address: d.Address}
	}
	return cfg, nil
}

func usbInterfaceNames(p product.Product, iface int) []string {
	if custom, ok := p.(product.USBInterfaceNamer); ok {
		fwupNames, dbg1Names := custom.USBInterfaceNames()
		if iface == usb.InterfaceDBG1 {
			return dbg1Names
		}
		return fwupNames
	}
	return nil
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
