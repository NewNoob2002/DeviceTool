package core

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"devicetool/core/baud"
	"devicetool/core/framing"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/transport/usb"
)

type serialIdentity struct {
	fixtureProduct
	hardware, board uint32
}

func (p serialIdentity) MatchPort(info product.PortInfo) bool {
	return product.MatchPort(p.fixtureProduct, info)
}

func (p serialIdentity) MatchProbe(probe product.ProbeResult) bool {
	return product.MatchProbe(p.fixtureProduct, probe) &&
		(!probe.HasDevice || probe.DeviceInfo.HardwareID == 0 ||
			(probe.DeviceInfo.HardwareID == p.hardware && probe.DeviceInfo.BoardID == p.board))
}

func serialFixture(id product.ID) fixtureProduct {
	return fixtureProduct{descriptor: product.Descriptor{
		ID: id, ModeSource: product.ModeFromHELLO, IdentitySource: product.IdentityFromUSB,
		Transport: product.Transport{Kind: transport.KindSerial, BootBaud: 115200, AutoBaud: true},
	}}
}

func serialDiscovery(reg *product.Registry, ports ...product.PortInfo) systemBackend {
	return systemBackend{registry: reg, listSerialPorts: func() ([]product.PortInfo, error) { return ports, nil }}
}

const serialAppCaps = fwup.CapProductConfig | fwup.CapReboot

type identityLink struct {
	fwupCaps  uint32
	hardware  uint32
	board     uint32
	productID string
	tlv       []byte
}

func (link identityLink) respond(t *testing.T, raw []byte) []fake.Step {
	t.Helper()
	if req, err := dbg1.DecodeFrame(raw); err == nil {
		var body []byte
		switch req.Command {
		case dbg1.CmdHello:
			body, err = dbg1.EncodeHelloInfo(dbg1.HelloInfo{
				Major: dbg1.VersionMajor, Minor: dbg1.VersionMinor, MaxPayload: dbg1.MaxPayload,
				Capabilities: dbg1.CapTelemetry | dbg1.CapStats, TelemetryVersion: 1, ProductID: link.productID,
			})
			if err != nil {
				return []fake.Step{{Err: err}}
			}
		case dbg1.CmdTelemetryGet, dbg1.CmdStats:
			body = link.tlv
		default:
			t.Errorf("unexpected DBG1 command %s", req.Command)
			return nil
		}
		return []fake.Step{{Data: debugWire(t, dbg1.Frame{
			Command: req.Command, Sequence: req.Sequence, Flags: dbg1.FlagResponse, Payload: append([]byte{0, 0}, body...),
		})}}
	}
	req, err := fwup.DecodeFrame(raw)
	if err != nil {
		return []fake.Step{{Err: err}}
	}
	if link.fwupCaps == 0 {
		return nil
	}
	var body []byte
	switch req.Command {
	case fwup.CmdHello:
		body = fwup.EncodeHelloResponse(fwup.HelloResponse{MaxPayload: fwup.MaxPayload, Capabilities: link.fwupCaps})
	case fwup.CmdDeviceInfo:
		body = fwup.EncodeDeviceInfoResponse(fwup.DeviceInfoResponse{HardwareID: link.hardware, BoardID: link.board})
	case fwup.CmdAbort:
	default:
		t.Errorf("unexpected FWUP command %s", req.Command)
		return nil
	}
	return []fake.Step{{Data: fwResponse(t, req, body)}}
}

func (link identityLink) open(t *testing.T, info transport.Info) *fake.Transport {
	tr := fake.New(info)
	tr.SetResponder(func(raw []byte) []fake.Step { return link.respond(t, raw) })
	return tr
}

func TestSerialProductIdentification(t *testing.T) {
	first := serialIdentity{fixtureProduct: serialFixture("serial-a"), hardware: 0x1001, board: 1}
	second := serialIdentity{fixtureProduct: serialFixture("serial-b"), hardware: 0x1002, board: 2}
	reg := product.NewRegistry()
	reg.Register(first)
	reg.Register(second)

	b := serialDiscovery(reg,
		product.PortInfo{Kind: transport.KindSerial, Port: "port-a", Name: "port-a"},
		product.PortInfo{Kind: transport.KindSerial, Port: "port-b", Name: "port-b"},
	)
	candidates, err := NewWithRegistry(b, nil, reg).Discover(t.Context())
	if err != nil || len(candidates) != 2 {
		t.Fatalf("Discover = %+v, %v", candidates, err)
	}
	for _, c := range candidates {
		if c.TransportKind() != transport.KindSerial || c.Product != "" ||
			!slices.Equal(c.PossibleProducts, []product.ID{"serial-a", "serial-b"}) {
			t.Fatalf("unexpected serial candidate: %+v", c)
		}
	}
	for _, tt := range []struct {
		name        string
		index       int
		explicit    product.ID
		only        product.ID
		link        identityLink
		want        product.ID
		wantMode    product.Mode
		wantErr     error
		deviceCalls int
		debugCalls  int
	}{
		{name: "extended-a", link: identityLink{fwupCaps: serialAppCaps, productID: "serial-a", hardware: second.hardware, board: second.board}, want: "serial-a", wantMode: product.ModeApp, debugCalls: 1},
		{name: "extended-b", index: 1, link: identityLink{fwupCaps: serialAppCaps, productID: "serial-b"}, want: "serial-b", wantMode: product.ModeApp, debugCalls: 1},
		{name: "legacy-app", link: identityLink{fwupCaps: serialAppCaps, hardware: second.hardware, board: second.board}, want: "serial-b", wantMode: product.ModeApp, deviceCalls: 1, debugCalls: 1},
		{name: "legacy-boot", link: identityLink{fwupCaps: fwup.CapBootInstallMask, hardware: first.hardware, board: first.board}, want: "serial-a", wantMode: product.ModeBoot, deviceCalls: 1},
		{name: "legacy-ambiguous", link: identityLink{fwupCaps: serialAppCaps}, wantErr: ErrProductAmbiguous, deviceCalls: 1, debugCalls: 1},
		{name: "legacy-no-match", link: identityLink{fwupCaps: serialAppCaps, hardware: second.hardware, board: first.board}, wantErr: ErrProductUnknown, deviceCalls: 1, debugCalls: 1},
		{name: "explicit-mismatch", explicit: "serial-b", link: identityLink{fwupCaps: serialAppCaps, productID: "serial-a"}, wantErr: ErrProductMismatch, debugCalls: 1},
		{name: "outside-eligible", only: "serial-a", link: identityLink{fwupCaps: serialAppCaps, productID: "serial-b"}, wantErr: ErrProductMismatch, debugCalls: 1},
		{name: "unregistered", link: identityLink{fwupCaps: serialAppCaps, productID: "missing"}, wantErr: ErrProductUnknown, debugCalls: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			candidate := candidates[tt.index]
			candidate.Product = tt.explicit
			if tt.only != "" {
				candidate.PossibleProducts = []product.ID{tt.only}
			}
			tr := tt.link.open(t, transport.Info{Kind: transport.KindSerial, BaudRate: 115200})
			client := NewWithRegistry(testBackend{open: func(_ Candidate, k framing.Kind, rate int) (transport.Transport, error) {
				if k != framing.KindFWUP || rate != 115200 {
					t.Fatalf("Open kind=%v rate=%d", k, rate)
				}
				return tr, nil
			}}, nil, reg)
			conn, err := client.Connect(ctx, candidate, ConnectOptions{BaudRate: 115200})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Connect = %v, want %v", err, tt.wantErr)
			}
			if err == nil {
				defer conn.Close()
				if d := conn.Device(); d.Candidate.Product != tt.want || d.Mode != tt.wantMode {
					t.Fatalf("Device = %+v", d)
				}
			} else if _, err := tr.Recv(ctx, make([]byte, 1)); !errors.Is(err, transport.ErrClosed) {
				t.Fatalf("identification failure leaked transport: %v", err)
			}
			var deviceCalls, debugCalls int
			for _, sent := range tr.Sent() {
				if f, err := fwup.DecodeFrame(sent); err == nil && f.Command == fwup.CmdDeviceInfo {
					deviceCalls++
				}
				if f, err := dbg1.DecodeFrame(sent); err == nil && f.Command == dbg1.CmdHello {
					debugCalls++
				}
			}
			if deviceCalls != tt.deviceCalls || debugCalls != tt.debugCalls {
				t.Fatalf("DEVICE_INFO=%d DBG1 HELLO=%d, want %d and %d", deviceCalls, debugCalls, tt.deviceCalls, tt.debugCalls)
			}
		})
	}
}

func TestSerialDiscoveryNarrowsByUSBBridge(t *testing.T) {
	reg := product.NewRegistry()
	a, b := serialFixture("bridge-a"), serialFixture("bridge-b")
	a.descriptor.Transport.USBBridges = []product.USBBridge{{VID: 0x1234, PID: 0x01}}
	b.descriptor.Transport.USBBridges = []product.USBBridge{{VID: 0x1234, PID: 0x02}}
	reg.Register(a)
	reg.Register(b)
	backend := serialDiscovery(reg,
		product.PortInfo{Kind: transport.KindSerial, Port: "a", Name: "a", VID: 0x1234, PID: 0x01, SerialNumber: "bridge-serial"},
		product.PortInfo{Kind: transport.KindSerial, Port: "b", Name: "b", VID: 0x1234, PID: 0x02},
		product.PortInfo{Kind: transport.KindSerial, Port: "other", Name: "other", VID: 0x1234, PID: 0x03},
		product.PortInfo{Kind: transport.KindSerial, Port: "native", Name: "native"},
	)
	got, err := backend.Discover(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("Discover = %+v, %v", got, err)
	}
	if got[0].SerialNumber != "bridge-serial" || got[0].VID != 0x1234 || got[0].PID != 1 {
		t.Fatalf("bridge details lost: %+v", got[0])
	}
	for i, id := range []product.ID{"bridge-a", "bridge-b"} {
		if got[i].Product != "" || !slices.Equal(got[i].PossibleProducts, []product.ID{id}) {
			t.Fatalf("bridge candidate = %+v, want only %q", got[i], id)
		}
	}
}

func TestSerialDBG1OnlyAndProductTelemetryTags(t *testing.T) {
	full, debug := serialFixture("full"), serialFixture("debug")
	full.tags, debug.tags = dbg1.NewTagTable(), dbg1.NewTagTable()
	full.tags.RegisterUint8(0x60, "full_count")
	debug.tags.RegisterUint32(0x60, "debug_count")
	debug.descriptor.Transport.Protocols = []string{"dbg1"}
	debug.descriptor.Features = []product.Feature{{ID: "telemetry", Mode: product.ModeApp, DBG1: dbg1.CapTelemetry}}
	reg := product.NewRegistry()
	reg.Register(full)
	reg.Register(debug)

	for _, tt := range []struct {
		name      string
		rate      int
		onlyDBG1  bool
		wantFirst framing.Kind
		link      identityLink
		wantID    product.ID
		wantName  string
		wantValue any
	}{
		{"full-auto", 0, false, framing.KindFWUP, identityLink{fwupCaps: serialAppCaps, productID: "full", tlv: []byte{0x60, 1, 7}}, "full", "full_count", uint8(7)},
		{"debug-auto-mixed", 0, false, framing.KindFWUP, identityLink{productID: "debug", tlv: []byte{0x60, 4, 8, 0, 0, 0}}, "debug", "debug_count", uint32(8)},
		{"debug-fixed-mixed-legacy", 57600, false, framing.KindFWUP, identityLink{tlv: []byte{0x60, 4, 9, 0, 0, 0}}, "debug", "debug_count", uint32(9)},
		{"debug-auto-only", 0, true, framing.KindDBG1, identityLink{productID: "debug", tlv: []byte{0x60, 4, 10, 0, 0, 0}}, "debug", "debug_count", uint32(10)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			candidate := Candidate{Transport: transport.KindSerial, Port: "loopback", SerialNumber: "adapter-serial"}
			if tt.onlyDBG1 {
				candidate.PossibleProducts = []product.ID{"debug"}
			}
			var tr *fake.Transport
			var opened framing.Kind
			client := NewWithRegistry(testBackend{open: func(_ Candidate, k framing.Kind, rate int) (transport.Transport, error) {
				opened = k
				tr = tt.link.open(t, transport.Info{Kind: transport.KindSerial, BaudRate: rate})
				return tr, nil
			}}, nil, reg)
			conn, err := client.Connect(ctx, candidate, ConnectOptions{BaudRate: tt.rate})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			device := conn.Device()
			if device.Candidate.Product != tt.wantID || device.Mode != product.ModeApp ||
				device.SerialNumber != "adapter-serial" || opened != tt.wantFirst || !conn.PassiveReceive() {
				t.Fatalf("device=%+v protocol=%v passive=%t", device, opened, conn.PassiveReceive())
			}
			if tt.rate == 0 && device.BaudEvidence != baud.ActiveHello || tt.rate > 0 && device.BaudRate != tt.rate {
				t.Fatalf("unexpected baud result: %+v", device)
			}
			checkFields := func(fields []dbg1.TLV) {
				t.Helper()
				if len(fields) != 1 || fields[0].Name() != tt.wantName || fields[0].Value != tt.wantValue {
					t.Fatalf("fields=%+v, want %q=%v", fields, tt.wantName, tt.wantValue)
				}
			}
			for _, read := range []func(context.Context) ([]dbg1.TLV, error){conn.Telemetry, conn.Stats} {
				fields, err := read(ctx)
				if err != nil {
					t.Fatal(err)
				}
				checkFields(fields)
			}
			sub := conn.Subscribe(ctx, 1)
			defer sub.Close()
			tr.Enqueue(fake.Step{Data: debugWire(t, dbg1.Frame{
				Command: dbg1.CmdEvtTelemetry, Flags: dbg1.FlagEvent, Payload: tt.link.tlv,
			})})
			if ev := waitEvent(t, ctx, sub); ev.Debug == nil {
				t.Fatalf("expected debug event, got %+v", ev)
			} else {
				checkFields(ev.Debug.Fields)
			}
			if stats := conn.SessionStats(); stats.MaintenanceFrames < 4 {
				t.Fatalf("stats lost DBG1 frames: %+v", stats)
			}
			if tt.wantID == "debug" {
				if features := device.VisibleFeatures(); len(features) != 1 || features[0].ID != "telemetry" {
					t.Fatalf("features from injected registry = %+v", features)
				}
				checkNoFWUP(t, ctx, conn)
				if err := conn.SetPassiveReceive(ctx, false); err != nil || conn.PassiveReceive() {
					t.Fatalf("disable passive receive: %v", err)
				}
				if err := conn.SetPassiveReceive(ctx, true); err != nil || !conn.PassiveReceive() {
					t.Fatalf("enable passive receive: %v", err)
				}
			}
			if err := conn.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := tr.Recv(ctx, make([]byte, 1)); !errors.Is(err, transport.ErrClosed) {
				t.Fatalf("Close did not close transport: %v", err)
			}
			var fwupRequests, dbg1Probes int
			for _, raw := range tr.Sent() {
				if _, err := fwup.DecodeFrame(raw); err == nil {
					fwupRequests++
				}
				if f, err := dbg1.DecodeFrame(raw); err == nil && f.Command == dbg1.CmdHello && f.Sequence == 0 {
					dbg1Probes++
				}
			}
			if tt.onlyDBG1 && fwupRequests != 0 {
				t.Fatalf("DBG1-only candidate emitted %d FWUP requests", fwupRequests)
			}
			if tt.rate == 0 && tt.wantID == "debug" && dbg1Probes != 1 || tt.wantID == "full" && dbg1Probes != 0 {
				t.Fatalf("unexpected number of DBG1 baud probes: %d", dbg1Probes)
			}
		})
	}
}

func TestSerialFixedBaudDBG1OnlySkipsBaudMatch(t *testing.T) {
	fixed := serialFixture("fixed-dbg1")
	fixed.descriptor.Transport.AutoBaud = false
	fixed.descriptor.Transport.BootBaud = 230400
	fixed.descriptor.Transport.Protocols = []string{"dbg1"}
	reg := product.NewRegistry()
	reg.Register(fixed)

	link := identityLink{productID: "fixed-dbg1"}
	var openedRate int
	var tr *fake.Transport
	client := NewWithRegistry(testBackend{open: func(_ Candidate, k framing.Kind, rate int) (transport.Transport, error) {
		if k != framing.KindDBG1 {
			t.Fatalf("Open kind = %v, want DBG1", k)
		}
		openedRate = rate
		tr = link.open(t, transport.Info{Kind: transport.KindSerial, BaudRate: rate})
		return tr, nil
	}}, nil, reg)
	conn, err := client.Connect(t.Context(), Candidate{Transport: transport.KindSerial, Port: "fixed"}, ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if openedRate != 230400 || conn.Device().BaudRate != 230400 || conn.Device().BaudEvidence != "" || conn.Device().Candidate.Product != "fixed-dbg1" {
		t.Fatalf("unexpected fixed-baud connection: openedRate=%d device=%+v", openedRate, conn.Device())
	}
}

func checkNoFWUP(t *testing.T, ctx context.Context, conn *Connection) {
	t.Helper()
	_, info := conn.DeviceInfo(ctx)
	_, probe := conn.ProbeDevice(ctx)
	_, config := conn.ProductConfig(ctx)
	_, provision := conn.Provision(ctx, fwup.ProductConfig{})
	_, slot := conn.SlotInfo(ctx)
	_, challenge := conn.AdminChallenge(ctx)
	_, install := conn.InstallWithProgress(ctx, nil, nil)
	for _, check := range []struct {
		name string
		err  error
	}{
		{"DeviceInfo", info}, {"ProbeDevice", probe}, {"ProductConfig", config}, {"Provision", provision},
		{"SlotInfo", slot}, {"AdminChallenge", challenge}, {"InstallWithProgress", install},
		{"Reboot", conn.Reboot(ctx, fwup.RebootApplication)},
		{"AdminAuth", conn.AdminAuth(ctx, [fwup.AdminSignatureSize]byte{})},
		{"FactoryErase", conn.FactoryErase(ctx)},
	} {
		if !errors.Is(check.err, session.ErrCapability) {
			t.Errorf("%s: got %v, want ErrCapability", check.name, check.err)
		}
	}
}

func TestUSBDiscoveryAndProductIdentification(t *testing.T) {
	descriptor := product.Descriptor{
		ID: "usb-a", ModeSource: product.ModeFromUSBPID, IdentitySource: product.IdentityFromUSB,
		Transport: product.Transport{Kind: transport.KindUSB, VID: 0x8765, BootPID: 1, AppPIDMin: 2, AppPIDMax: 5},
	}
	reg := product.NewRegistry()
	reg.Register(fixtureProduct{descriptor: descriptor})
	descriptor.ID = "usb-b"
	descriptor.Transport.AppPIDMax = 3
	reg.Register(fixtureProduct{descriptor: descriptor})

	b := systemBackend{registry: reg, enumerateUSB: func(cfg usb.OpenConfig) ([]usb.DeviceDesc, error) {
		var devices []usb.DeviceDesc
		for _, dev := range []usb.DeviceDesc{
			{VID: 0x8765, PID: 2, Bus: 1, Address: 2, SerialNumber: "shared"},
			{VID: 0x8765, PID: 4, Bus: 1, Address: 3, SerialNumber: "specific"},
		} {
			if _, ok := cfg.MatchPID(dev.PID); ok {
				devices = append(devices, dev)
			}
		}
		return devices, nil
	}}
	candidates, err := b.Discover(t.Context())
	if err != nil || len(candidates) != 2 || candidates[0].TransportKind() != transport.KindUSB ||
		candidates[0].Product != "" || !slices.Equal(candidates[0].PossibleProducts, []product.ID{"usb-a", "usb-b"}) ||
		candidates[1].Product != "usb-a" || !slices.Equal(candidates[1].PossibleProducts, []product.ID{"usb-a"}) {
		t.Fatalf("Discover = %+v, %v", candidates, err)
	}
	if cfg, err := b.usbConfig(candidates[0], framing.KindDBG1); err != nil ||
		cfg.Interface != usb.InterfaceDBG1 || cfg.PID != 2 || cfg.Location == nil || cfg.Location.Address != 2 {
		t.Fatalf("open overlapping USB candidate = %+v, %v", cfg, err)
	}
	for _, tt := range []struct {
		name    string
		index   int
		id      string
		want    product.ID
		wantErr error
		skip    bool
	}{
		{name: "legacy", index: 1, want: "usb-a"},
		{name: "extended", index: 1, id: "usb-a", want: "usb-a"},
		{name: "mismatch", index: 1, id: "usb-b", wantErr: ErrProductMismatch},
		{name: "overlap", id: "usb-b", want: "usb-b"},
		{name: "known-probe-skips-debug", index: 1, id: "usb-b", want: "usb-a", skip: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			candidate := candidates[tt.index]
			info := transport.Info{Kind: transport.KindUSB, VID: candidate.VID, PID: candidate.PID, SerialNumber: candidate.SerialNumber}
			link := identityLink{fwupCaps: serialAppCaps, productID: tt.id}
			control, debug := link.open(t, info), link.open(t, info)
			defer debug.Close()
			client := NewWithRegistry(testBackend{open: func(_ Candidate, k framing.Kind, _ int) (transport.Transport, error) {
				if k == framing.KindDBG1 {
					if tt.skip {
						t.Error("skipped DBG1 interface was opened")
					}
					return debug, nil
				}
				return control, nil
			}}, nil, reg)
			conn, err := client.Connect(t.Context(), candidate, ConnectOptions{SkipDBG1: tt.skip})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Connect = %v, want %v", err, tt.wantErr)
			}
			if err == nil {
				defer conn.Close()
				if d := conn.Device(); d.Candidate.Product != tt.want || d.Mode != product.ModeApp || d.SerialNumber != candidate.SerialNumber {
					t.Fatalf("Device = %+v", d)
				}
			} else {
				for _, tr := range []*fake.Transport{control, debug} {
					if _, err := tr.Recv(t.Context(), make([]byte, 1)); !errors.Is(err, transport.ErrClosed) {
						t.Fatalf("mismatched USB left an open interface: %v", err)
					}
				}
			}
		})
	}
}
