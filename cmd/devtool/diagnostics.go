package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/transport/serial"
	"devicetool/core/transport/usb"
)

type scanRow struct {
	Product      product.ID `json:"product"`
	Name         string     `json:"name"`
	Mode         string     `json:"mode"`
	SerialNumber string     `json:"serial_number"`
	Port         string     `json:"port"`
	VID          uint16     `json:"vid"`
	PID          uint16     `json:"pid"`
	Bus          int        `json:"bus,omitempty"`
	Address      int        `json:"address,omitempty"`
	Probe        *scanProbe `json:"probe,omitempty"`
}

type scanProbe struct {
	Mode               string `json:"mode,omitempty"`
	ApplicationVersion string `json:"application_version,omitempty"`
	BootloaderVersion  string `json:"bootloader_version,omitempty"`
	DeviceSerial       string `json:"device_serial,omitempty"`
	Error              string `json:"error,omitempty"`
}

func diagnosticMode(mode product.Mode) string {
	switch mode {
	case product.ModeApp:
		return "application"
	case product.ModeBoot:
		return "boot-recovery"
	default:
		return "unknown"
	}
}

func runScan(ctx context.Context, client *core.Client, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output candidates as a JSON array")
	probe := fs.Bool("probe", false, "send HELLO and read firmware versions on each candidate")
	port := fs.String("port", "", "only list or probe this serial port")
	baud := fs.Int("baud", serial.DefaultBaudRate, "serial baud rate for probing")
	timeoutSec := fs.Int("timeout", 3, "timeout in seconds per probe")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("scan takes no positional arguments")
	}
	timeout := time.Duration(*timeoutSec) * time.Second
	if timeout <= 0 || *baud <= 0 {
		return errors.New("--timeout and --baud must be positive")
	}

	discoverCtx, cancel := context.WithTimeout(ctx, timeout)
	candidates, err := client.Discover(discoverCtx)
	cancel()
	if err != nil {
		if len(candidates) == 0 {
			return fmt.Errorf("scan: %w", err)
		}
		fmt.Fprintf(stderr, "scan: %v\n", err)
	}

	rows := make([]scanRow, 0, len(candidates))
	for _, candidate := range candidates {
		if *port != "" && candidate.Port != *port {
			continue
		}
		row := scanRow{
			Product: candidate.Product, Name: candidate.Name, Mode: diagnosticMode(candidate.Mode),
			SerialNumber: candidate.SerialNumber, Port: candidate.Port, VID: candidate.VID, PID: candidate.PID,
			Bus: candidate.Bus, Address: candidate.Address,
		}
		if *probe {
			probeCtx, cancel := context.WithTimeout(ctx, timeout)
			result, id, err := probeCandidate(probeCtx, client, candidate, *baud)
			cancel()
			if err != nil {
				result.Error = err.Error()
			} else {
				row.Product = id
			}
			row.Probe = &result
		}
		rows = append(rows, row)
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(rows)
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintln(stdout, "未发现候选设备")
		return err
	}
	for _, row := range rows {
		id := row.Product
		if id == "" {
			id = "unknown"
		}
		line := fmt.Sprintf("product=%s name=%q port=%q vid=0x%04x pid=0x%04x serial=%q mode=%s",
			id, row.Name, row.Port, row.VID, row.PID, row.SerialNumber, row.Mode)
		if row.Bus > 0 && row.Address > 0 {
			line += fmt.Sprintf(" bus=%d address=%d", row.Bus, row.Address)
		}
		if p := row.Probe; p != nil {
			if p.Mode != "" {
				line += fmt.Sprintf(" probe_mode=%s device_serial=%q", p.Mode, p.DeviceSerial)
			}
			if p.ApplicationVersion != "" {
				line += fmt.Sprintf(" application=%s bootloader=%s", p.ApplicationVersion, p.BootloaderVersion)
			}
			if p.Error != "" {
				line += fmt.Sprintf(" probe_error=%q", p.Error)
			}
		}
		if _, err := fmt.Fprintln(stdout, line); err != nil {
			return err
		}
	}
	return nil
}

func probeCandidate(ctx context.Context, client *core.Client, candidate core.Candidate, baud int) (scanProbe, product.ID, error) {
	opts := core.ConnectOptions{SkipDBG1: candidate.Product != ""}
	if candidate.TransportKind() == transport.KindSerial {
		opts.BaudRate = baud
	}
	conn, err := client.Connect(ctx, candidate, opts)
	if err != nil {
		return scanProbe{}, "", err
	}
	defer conn.Close()
	device := conn.Device()
	result := scanProbe{Mode: diagnosticMode(device.Mode), DeviceSerial: device.SerialNumber}
	id := device.Candidate.Product
	if !conn.Descriptor().SupportsFWUP() {
		return result, id, nil
	}
	info, err := conn.DeviceInfo(ctx)
	if err != nil {
		return result, id, err
	}
	result.ApplicationVersion = info.ApplicationVersion.String()
	result.BootloaderVersion = info.BootloaderVersion.String()
	return result, id, nil
}

func selectDBGCandidate(ctx context.Context, client *core.Client, cf connFlags) (core.Candidate, error) {
	id := product.ID(cf.productID)
	if id != "" {
		p, ok := product.Lookup(id)
		if !ok {
			return core.Candidate{}, fmt.Errorf("%w: %q", core.ErrProductUnknown, id)
		}
		if cf.transportKind != "fake" && !strings.EqualFold(string(p.Descriptor().Transport.Kind), cf.transportKind) {
			return core.Candidate{}, fmt.Errorf("product %q does not support %s transport", id, cf.transportKind)
		}
	}
	switch strings.ToLower(cf.transportKind) {
	case "serial":
		if cf.port == "" {
			return core.Candidate{}, errors.New("serial: port name is required")
		}
		candidate := core.Candidate{Product: id, Transport: transport.KindSerial, Port: cf.port}
		if id == "" {
			for _, p := range product.All() {
				if d := p.Descriptor(); d.SerialLink() {
					candidate.PossibleProducts = append(candidate.PossibleProducts, d.ID)
				}
			}
		}
		return candidate, nil
	case "usb", "fake":
	default:
		return core.Candidate{}, fmt.Errorf("unsupported transport %q", cf.transportKind)
	}

	mode, err := parseUSBMode(cf.mode)
	if err != nil {
		return core.Candidate{}, err
	}
	var pid uint64
	if cf.pidHex != "" {
		pid, err = strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(cf.pidHex, "0x"), "0X"), 16, 16)
		if err != nil {
			return core.Candidate{}, fmt.Errorf("invalid --pid %q: %w", cf.pidHex, err)
		}
	}
	candidates, discoverErr := client.Discover(ctx)
	var selected core.Candidate
	found := false
	for _, candidate := range candidates {
		if candidate.TransportKind() != transport.KindUSB ||
			id != "" && candidate.Product != id && !slices.Contains(candidate.PossibleProducts, id) ||
			cf.serialNumber != "" && candidate.SerialNumber != cf.serialNumber ||
			pid != 0 && candidate.PID != uint16(pid) ||
			mode == usb.ModeBoot && candidate.Mode != product.ModeBoot ||
			mode == usb.ModeApp && candidate.Mode != product.ModeApp {
			continue
		}
		if found {
			return core.Candidate{}, fmt.Errorf("%w; use --serial or --pid", transport.ErrMultipleDevices)
		}
		selected, found = candidate, true
	}
	if !found {
		return core.Candidate{}, errors.Join(transport.ErrNotFound, discoverErr)
	}
	if id != "" {
		selected.Product = id
	}
	return selected, nil
}

func runDBG(ctx context.Context, client *core.Client, args []string, stdout, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("dbg", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	registerConnFlags(fs, &cf)
	asJSON := fs.Bool("json", false, "output one JSON object per sample")
	var watch time.Duration
	fs.Func("watch", "poll at this interval (e.g. 1s or 500ms) until Ctrl-C", func(value string) error {
		interval, err := time.ParseDuration(value)
		if err != nil || interval <= 0 {
			return errors.New("watch interval must be a positive duration (e.g. 1s or 500ms)")
		}
		watch = interval
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	applyProductTransport(fs, &cf)
	if fs.NArg() != 0 {
		return errors.New("dbg takes no positional arguments")
	}
	timeout := time.Duration(cf.timeoutSec) * time.Second
	if timeout <= 0 || strings.EqualFold(cf.transportKind, "serial") && cf.baud <= 0 {
		return errors.New("--timeout and --baud must be positive")
	}
	if watch > 0 {
		defer func() {
			if ctx.Err() == context.Canceled && errors.Is(err, context.Canceled) {
				err = nil
			}
		}()
	}
	if strings.EqualFold(cf.transportKind, "fake") {
		client = core.New(fakeBootBackend{}, nil)
	}
	connectCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	candidate, err := selectDBGCandidate(connectCtx, client, cf)
	if err != nil {
		return err
	}
	var opts core.ConnectOptions
	if candidate.Port != "" {
		opts.BaudRate = cf.baud
	}
	conn, err := client.Connect(connectCtx, candidate, opts)
	if err != nil {
		return err
	}
	defer conn.Close()
	device := conn.Device()
	if device.Mode != product.ModeApp {
		return fmt.Errorf("DBG1 requires App mode (current mode: %s)", diagnosticMode(device.Mode))
	}
	if device.DebugError != "" {
		return fmt.Errorf("DBG1 unavailable: %s", device.DebugError)
	}
	if device.DBG1.Capabilities&dbg1.CapTelemetry == 0 {
		return errors.New("device does not support DBG1 telemetry")
	}

	if err := writeDBGSample(connectCtx, conn, stdout, *asJSON); err != nil || watch == 0 {
		return err
	}
	cancel()
	ticker := time.NewTicker(watch)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		sampleCtx, cancel := context.WithTimeout(ctx, timeout)
		err := writeDBGSample(sampleCtx, conn, stdout, *asJSON)
		cancel()
		if err != nil {
			return err
		}
	}
}

func writeDBGSample(ctx context.Context, conn *core.Connection, stdout io.Writer, asJSON bool) error {
	fields, err := conn.Telemetry(ctx)
	if err != nil {
		return fmt.Errorf("DBG1 telemetry: %w", err)
	}
	if asJSON {
		sample := make(map[string]any, len(fields))
		for _, field := range fields {
			sample[field.Name()] = field.Value
		}
		return json.NewEncoder(stdout).Encode(sample)
	}
	var line strings.Builder
	line.WriteString("DBG1")
	for _, field := range fields {
		fmt.Fprintf(&line, " %s=%+v", field.Name(), field.Value)
	}
	_, err = fmt.Fprintln(stdout, line.String())
	return err
}
