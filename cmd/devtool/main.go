// Package main 实现 DeviceTool 命令行工具（devtool），复用 core 协议与会话层。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"devicetool/core"
	"devicetool/core/image"
	"devicetool/core/product"
	"devicetool/core/protocol/fwup"
	"devicetool/core/session"
	"devicetool/core/transport"
	"devicetool/core/transport/serial"
	"devicetool/core/transport/usb"
	"devicetool/core/updater"
	"devicetool/core/updater/esprom"
	_ "devicetool/products/builtin"
	"devicetool/products/slam"
)

type connFlags struct {
	productID     string
	transportKind string
	port          string
	baud          int
	baudSet       bool
	serialNumber  string
	mode          string
	pidHex        string
	timeoutSec    int
	timeoutSet    bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stderr)
		return nil
	}

	subcmd := args[0]
	rest := args[1:]

	switch subcmd {
	case "catalog":
		if len(rest) != 0 {
			return errors.New("catalog takes no arguments")
		}
		products := product.All()
		descriptors := make([]product.Descriptor, 0, len(products))
		for _, p := range products {
			descriptors = append(descriptors, p.Descriptor())
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(descriptors)
	case "scan":
		return runScan(context.Background(), core.New(nil, nil), rest, stdout, stderr)
	case "dbg":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return runDBG(ctx, core.New(nil, nil), rest, stdout, stderr)
	case "hello":
		return runHello(rest, stdout, stderr)
	case "info":
		return runInfo(rest, stdout, stderr)
	case "slot-info":
		return runSlotInfo(rest, stdout, stderr)
	case "install":
		return runInstall(rest, stdout, stderr)
	case "reboot":
		return runReboot(rest, stdout, stderr)
	case "provision":
		return runProvision(rest, stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", subcmd)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "devtool - DeviceTool CLI")
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  devtool catalog")
	fmt.Fprintln(w, "  devtool scan [--json] [--probe] [--port <path>] [--baud <rate>] [--timeout <sec>]")
	fmt.Fprintln(w, "  devtool dbg [--json] [--watch <间隔如 1s>] [flags]")
	fmt.Fprintln(w, "  devtool hello [--catch-window] [flags]")
	fmt.Fprintln(w, "  devtool info [flags]")
	fmt.Fprintln(w, "  devtool slot-info [flags]")
	fmt.Fprintln(w, "  devtool install [--post-install-wait <duration>] [--rom] [flags] [<image.bin>]")
	fmt.Fprintln(w, "  devtool reboot [--target boot|app] [flags]")
	fmt.Fprintln(w, "  devtool provision --device-serial <sn> --hw-version <ver> [--app-pid <hex> | --part-number <pn>] [flags]")
	fmt.Fprintln(w, "通用连接参数:")
	fmt.Fprintln(w, "  --transport usb|serial|fake  传输方式（默认 usb）")
	fmt.Fprintln(w, "  --product <id>               产品标识（dbg / install）")
	fmt.Fprintln(w, "  --port <path>                串口设备路径（serial 模式必填）")
	fmt.Fprintln(w, "  --baud <rate>                串口波特率（默认 115200）")
	fmt.Fprintln(w, "  --serial <usb-sn>            USB 序列号过滤")
	fmt.Fprintln(w, "  --mode any|boot|app          USB 设备模式过滤（默认 any）")
	fmt.Fprintln(w, "  --pid <hex>                  USB PID 十六进制过滤")
	fmt.Fprintln(w, "  --timeout <sec>              命令总超时秒数（默认 15，直接烧录为 180）")
	fmt.Fprintln(w, "scan 的 --timeout 对每个候选单独计时（默认 3 秒）。dbg --watch 每次读取单独计时，按 Ctrl-C 停止。")
}

func registerConnFlags(fs *flag.FlagSet, cf *connFlags) {
	if fs.Name() == "dbg" || fs.Name() == "install" || fs.Name() == "provision" {
		fs.StringVar(&cf.productID, "product", "", "product ID")
	}
	fs.StringVar(&cf.transportKind, "transport", "usb", "transport type: usb|serial|fake")
	fs.StringVar(&cf.port, "port", "", "serial port path")
	fs.IntVar(&cf.baud, "baud", serial.DefaultBaudRate, "serial baud rate")
	fs.StringVar(&cf.serialNumber, "serial", "", "USB serial number")
	fs.StringVar(&cf.mode, "mode", "any", "USB mode filter: any|boot|app")
	fs.StringVar(&cf.pidHex, "pid", "", "USB product ID in hex")
	fs.IntVar(&cf.timeoutSec, "timeout", 15, "overall timeout in seconds")
}

func applyProductTransport(fs *flag.FlagSet, cf *connFlags) {
	if cf.productID == "" {
		return
	}
	var explicit bool
	fs.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "transport" })
	if p, ok := product.Lookup(product.ID(cf.productID)); ok && !explicit {
		cf.transportKind = string(p.Descriptor().Transport.Kind)
	}
}

var openSerialPort = func(cfg serial.Config) (transport.Transport, error) {
	return serial.Open(cfg)
}

func openSession(cf connFlags) (*session.Session, error) {
	var tr transport.Transport
	var err error

	switch strings.ToLower(cf.transportKind) {
	case "fake":
		tr = newFakeBootTransport()
	case "serial":
		tr, err = openSerialPort(serial.Config{
			PortName: cf.port,
			BaudRate: cf.baud,
		})
	case "usb":
		mode, parseErr := parseUSBMode(cf.mode)
		if parseErr != nil {
			return nil, parseErr
		}
		var pid uint16
		if cf.pidHex != "" {
			v, parseErr := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(cf.pidHex, "0x"), "0X"), 16, 16)
			if parseErr != nil {
				return nil, fmt.Errorf("invalid --pid %q: %w", cf.pidHex, parseErr)
			}
			pid = uint16(v)
		}
		id := product.ID(cf.productID)
		if id == "" {
			id = slam.ID
		}
		p, ok := product.Lookup(id)
		if !ok || p.Descriptor().Transport.Kind != transport.KindUSB || !p.Descriptor().SupportsFWUP() {
			return nil, fmt.Errorf("product %q does not support USB FWUP", id)
		}
		var fwupNames []string
		if names, ok := p.(product.USBInterfaceNamer); ok {
			fwupNames, _ = names.USBInterfaceNames()
		}
		tr, err = usb.Open(usb.OpenConfig{
			VID:            p.Descriptor().Transport.VID,
			InterfaceNames: fwupNames,
			PID:            pid,
			Mode:           mode,
			SerialNumber:   cf.serialNumber,
			Interface:      usb.InterfaceFWUP,
		})
	default:
		return nil, fmt.Errorf("unsupported transport %q", cf.transportKind)
	}
	if err != nil {
		return nil, err
	}
	return session.New(tr, session.Options{}), nil
}

func parseUSBMode(s string) (usb.Mode, error) {
	switch strings.ToLower(s) {
	case "", "any":
		return usb.ModeAny, nil
	case "boot":
		return usb.ModeBoot, nil
	case "app":
		return usb.ModeApp, nil
	default:
		return usb.ModeAny, fmt.Errorf("invalid --mode %q", s)
	}
}

func runHello(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("hello", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	var catchWindow bool
	registerConnFlags(fs, &cf)
	fs.BoolVar(&catchWindow, "catch-window", false, "continuously send HELLO at 115200 until Boot window responds")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("hello takes no positional arguments")
	}
	if catchWindow && strings.EqualFold(cf.transportKind, "serial") {
		cf.baud = serial.DefaultBaudRate
	}

	sess, err := openSession(cf)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	defer sess.CloseGracefully(ctx)

	var hello fwup.HelloResponse
	if catchWindow {
		fmt.Fprintf(stderr, "正在以 %d 波特率持续发送 HELLO 等待 Boot 窗口应答，请给设备重新上电或复位（超时 %ds）...\n",
			serial.DefaultBaudRate, cf.timeoutSec)
		hello, err = sess.CatchBootWindow(ctx, session.DefaultCatchWindowInterval)
	} else {
		hello, err = sess.Hello(ctx)
	}
	if err != nil {
		return err
	}
	tinfo := sess.TransportInfo()
	mode := "application"
	if hello.IsBootRecovery() {
		mode = "boot-recovery"
	}
	fmt.Fprintf(stdout, "transport=%s name=%s mode=%s max_payload=%d capabilities=0x%08x timeout_ms=%d\n",
		tinfo.Kind, tinfo.Name, mode, hello.MaxPayload, hello.Capabilities, hello.SessionTimeoutMs)
	return nil
}

func runSlotInfo(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("slot-info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	registerConnFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("slot-info takes no positional arguments")
	}

	sess, err := openSession(cf)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	defer sess.CloseGracefully(ctx)

	slots, err := sess.SlotInfo(ctx)
	if err != nil {
		return err
	}
	printSlotRecord(stdout, "primary", slots.Primary)
	printSlotRecord(stdout, "secondary", slots.Secondary)
	return nil
}

func printSlotRecord(w io.Writer, name string, r fwup.SlotRecord) {
	stateName := "empty"
	if r.State != 0 {
		stateName = "image"
	}
	swapName := "unset"
	switch r.SwapMagic {
	case 1:
		swapName = "good"
	case 2:
		swapName = "bad"
	}
	fmt.Fprintf(w,
		"slot=%s state=%s valid=0x%02x(hdr=%v,sig=%v,compat=%v) swap_magic=%s image_ok=%d copy_done=%d version=%s image_size=%d hdr_prot_tlv=%d hash=%02x%02x%02x%02x\n",
		name, stateName, r.ValidFlags,
		r.ValidFlags&0x01 != 0, r.ValidFlags&0x02 != 0, r.ValidFlags&0x04 != 0,
		swapName, r.ImageOK, r.CopyDone, r.Version, r.ImageSize, r.HeaderAndProtTLVSize,
		r.ImageHashPrefix[0], r.ImageHashPrefix[1], r.ImageHashPrefix[2], r.ImageHashPrefix[3])
}

func runInfo(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	registerConnFlags(fs, &cf)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("info takes no positional arguments")
	}

	sess, err := openSession(cf)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	defer sess.CloseGracefully(ctx)

	hello, err := sess.Hello(ctx)
	if err != nil {
		return err
	}
	info, err := sess.DeviceInfo(ctx)
	if err != nil {
		return err
	}
	mode := "application"
	if hello.IsBootRecovery() {
		mode = "boot-recovery"
	}
	fmt.Fprintf(stdout, "application=%s bootloader=%s\n", info.ApplicationVersion, info.BootloaderVersion)
	fmt.Fprintf(stdout, "hardware=0x%08x board=%d revision=%d capacity=%d write_alignment=%d erase_alignment=%d\n",
		info.HardwareID, info.BoardID, info.BoardRevision, info.ImageCapacity, info.WriteAlignment, info.EraseAlignment)
	fmt.Fprintf(stdout, "mode=%s capabilities=0x%08x\n", mode, hello.Capabilities)
	if hello.HasCapability(fwup.CapProductConfig) {
		if cfg, cfgErr := sess.ProductConfigGet(ctx); cfgErr == nil {
			fmt.Fprintf(stdout, "provisioned=%v device_serial=%s hardware_version=%s app_pid=0x%04x\n",
				cfg.Provisioned, cfg.DeviceSerial, cfg.HardwareVersion, cfg.ApplicationPID)
		}
	}
	return nil
}

func runInstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	var skipProvision, rom bool
	registerConnFlags(fs, &cf)
	fs.BoolVar(&rom, "rom", false, "flash through the ESP32 ROM loader instead of OTA (blank or unbootable devices)")
	waitFlag := fs.Duration("post-install-wait", -time.Second, "wait after COMMIT for firmware startup (-1s: auto)")
	fs.BoolVar(&skipProvision, "skip-provision-check", false, "skip product_config provisioned check")
	if err := fs.Parse(args); err != nil {
		return err
	}

	applyProductTransport(fs, &cf)
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "baud":
			cf.baudSet = true
		case "timeout":
			cf.timeoutSet = true
		}
	})

	if *waitFlag < 0 && *waitFlag != -time.Second {
		return errors.New("--post-install-wait must be non-negative or -1s for auto")
	}
	wait := installWait(cf.transportKind, *waitFlag)

	var rawImg []byte
	var err error
	if fs.NArg() == 1 {
		rawImg, err = os.ReadFile(fs.Arg(0))
		if err != nil {
			return fmt.Errorf("read image: %w", err)
		}
	} else if fs.NArg() == 0 && strings.EqualFold(cf.transportKind, "fake") {
		rawImg = buildSyntheticTestImage(0x00004600, 1, 2, fwup.Version{Major: 2, Minor: 0, Revision: 1})
	} else {
		return errors.New("install requires <image.bin> (or omit path only with --transport fake)")
	}

	var selected product.Product
	isSerial := strings.EqualFold(cf.transportKind, "serial")
	if cf.productID != "" {
		var ok bool
		selected, ok = product.Lookup(product.ID(cf.productID))
		if !ok {
			return fmt.Errorf("%w: %q", core.ErrProductUnknown, cf.productID)
		}
		if !strings.EqualFold(cf.transportKind, "fake") && selected.Descriptor().Transport.Kind != transport.Kind(strings.ToLower(cf.transportKind)) {
			return fmt.Errorf("product %q does not support %s transport", cf.productID, cf.transportKind)
		}
	}
	if flasher, ok := selected.(product.FirmwareFlasher); ok {
		if !isSerial {
			return errors.New("direct firmware flashing requires --transport serial")
		}
		var info updater.ImageInfo
		if inspector, ok := selected.(product.FirmwareInspector); ok {
			info, err = inspector.InspectFirmware(rawImg)
			if err != nil {
				return err
			}
		}
		baud := selected.Descriptor().Transport.BootBaud
		if updater, ok := selected.(product.FirmwareUpdater); ok && !rom {
			// OTA 不可用时只报错，由用户决定是否改用 --rom。
			if err := installDirect(cf, rawImg, info, baud, updater.UpdateFirmware, stdout); err != nil {
				return fmt.Errorf("%w (use --rom for blank devices or firmware without OTA)", err)
			}
			return nil
		}
		return installDirect(cf, rawImg, info, baud, flasher.FlashFirmware, stdout)
	}

	img, err := image.Parse(rawImg)
	if err != nil {
		if cf.productID == "" && isSerial {
			if info, inspectErr := esprom.ParseImage(rawImg); inspectErr == nil {
				return installDirect(cf, rawImg, info, esprom.BootBaud, esprom.Flash, stdout)
			}
		}
		return err
	}

	sess, err := openSession(cf)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	defer sess.Close()

	info, err := sess.Install(ctx, img.Bytes, img.Meta, session.InstallOptions{
		SkipProvisionCheck: skipProvision,
		OnProgress: func(p session.InstallProgress) {
			switch p.Stage {
			case session.StageTransferring:
				fmt.Fprintf(stdout, "transfer %d/%d\n", p.SentBytes, p.TotalBytes)
			default:
				fmt.Fprintf(stdout, "%s\n", p.Stage)
			}
		},
	})
	_ = sess.Close()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "installed version=%s hardware=0x%08x bytes=%d\n", img.Meta.Version, info.HardwareID, len(img.Bytes))
	if wait > 0 {
		fmt.Fprintf(stderr, "waiting %s for firmware swap and Boot listen window...\n", wait)
		waitCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-waitCtx.Done():
			return waitCtx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func installDirect(cf connFlags, data []byte, info updater.ImageInfo, bootBaud int,
	flash func(context.Context, transport.Transport, []byte, updater.FlashOptions) error, stdout io.Writer,
) error {
	if cf.port == "" || cf.baud <= 0 || cf.timeoutSec <= 0 {
		return errors.New("direct flashing requires --port and positive --timeout and --baud values")
	}
	if bootBaud <= 0 {
		bootBaud = serial.DefaultBaudRate
	}
	tr, err := openSerialPort(serial.Config{PortName: cf.port, BaudRate: bootBaud})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if !cf.timeoutSet {
		cf.timeoutSec = 180
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	baud := cf.baud
	if !cf.baudSet {
		// 0 lets the product select its default flash speed.
		baud = 0
	}
	opts := updater.FlashOptions{
		BaudRate: baud, Offset: info.FlashOffset, VerifyMD5: true,
		OnProgress: func(p updater.Progress) {
			if p.Stage == updater.StageTransferring {
				fmt.Fprintf(stdout, "transfer %d/%d\n", p.SentBytes, p.TotalBytes)
			} else {
				fmt.Fprintln(stdout, p.Stage)
			}
			if p.Message != "" {
				fmt.Fprintln(stdout, p.Message)
			}
		},
	}
	if err := errors.Join(flash(ctx, tr, data, opts), tr.Close()); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "installed format=%s project=%q version=%q offset=0x%x bytes=%d\n",
		info.Format, info.ProjectName, info.Version, info.FlashOffset, len(data))
	return nil
}

func installWait(kind string, override time.Duration) time.Duration {
	if override != -time.Second {
		return override
	}
	if !strings.EqualFold(kind, "serial") {
		return 0
	}
	var delayMS int
	for _, p := range product.All() {
		d := p.Descriptor()
		if d.SerialLink() {
			delayMS = max(delayMS, d.PostInstallReconnectDelayMS)
		}
	}
	if delayMS == 0 {
		return 8 * time.Second
	}
	return time.Duration(delayMS) * time.Millisecond
}

// runReboot 发送 REBOOT；--target boot 进入 Recovery（App → Boot 安装入口），app 回到应用。
// 设备复位后会断开并重新枚举，因此不等待后续应答。
func runReboot(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("reboot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	registerConnFlags(fs, &cf)
	target := fs.String("target", "boot", "reboot target: boot|app")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var t fwup.RebootTarget
	switch *target {
	case "boot":
		t = fwup.RebootRecovery
	case "app":
		t = fwup.RebootApplication
	default:
		return fmt.Errorf("unknown reboot target %q", *target)
	}
	sess, err := openSession(cf)
	if err != nil {
		return err
	}
	defer sess.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	if _, err := sess.Hello(ctx); err != nil {
		return err
	}
	if err := sess.Reboot(ctx, t); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "reboot target=%s sent\n", *target)
	return nil
}

// runProvision 写入一次性产品配置（FWUP：烧 Boot 后、装 App 前；ExtSpeaker DBG1：App 正常模式写 fctry）。
// 设备已配置时拒绝再次写入；若已有配置与请求完全一致则视为成功，便于产线重跑。
func runProvision(args []string, stdout, stderr io.Writer) error {
	return runProvisionWithClient(context.Background(), core.New(nil, nil), args, stdout, stderr)
}

func runProvisionWithClient(ctx context.Context, client *core.Client, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("provision", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf connFlags
	registerConnFlags(fs, &cf)
	var deviceSerial, hwVersion, partNumber, appPIDHex string
	fs.StringVar(&deviceSerial, "device-serial", "", "device serial number")
	fs.StringVar(&hwVersion, "hw-version", "", "hardware version (1..16 ASCII letters/digits/'.')")
	fs.StringVar(&partNumber, "part-number", "", "part number for DBG1 identity products (1..16 ASCII letters/digits/'.'/'-')")
	fs.StringVar(&appPIDHex, "app-pid", "0002", "application USB PID in hex")
	if err := fs.Parse(args); err != nil {
		return err
	}
	applyProductTransport(fs, &cf)
	if fs.NArg() != 0 {
		return errors.New("provision takes no positional arguments")
	}
	if partNumber != "" || cf.productID == "extspeaker" {
		return runIdentityProvision(ctx, client, cf, deviceSerial, hwVersion, partNumber, stdout)
	}
	pid, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(appPIDHex), "0x"), 16, 16)
	if err != nil {
		return fmt.Errorf("invalid --app-pid %q: %w", appPIDHex, err)
	}
	want := fwup.ProductConfig{
		ApplicationPID:  uint16(pid),
		DeviceSerial:    deviceSerial,
		HardwareVersion: hwVersion,
	}
	// 先在主机侧校验，避免把格式错误交给设备。
	if _, err := fwup.EncodeProductConfigSetRequest(want); err != nil {
		return fmt.Errorf("invalid product config (--device-serial/--hw-version): %w", err)
	}

	sess, err := openSession(cf)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(cf.timeoutSec)*time.Second)
	defer cancel()
	defer sess.CloseGracefully(ctx)

	cur, err := sess.ProductConfigGet(ctx)
	if err != nil {
		return err
	}
	if cur.Provisioned {
		if cur.DeviceSerial == want.DeviceSerial && cur.HardwareVersion == want.HardwareVersion &&
			cur.ApplicationPID == want.ApplicationPID {
			fmt.Fprintf(stdout, "already provisioned device_serial=%s hardware_version=%s app_pid=0x%04x\n",
				cur.DeviceSerial, cur.HardwareVersion, cur.ApplicationPID)
			return nil
		}
		return fmt.Errorf("device already provisioned with device_serial=%s hardware_version=%s app_pid=0x%04x",
			cur.DeviceSerial, cur.HardwareVersion, cur.ApplicationPID)
	}
	got, err := sess.ProductConfigSet(ctx, want)
	if err != nil {
		return err
	}
	if !got.Provisioned || got.DeviceSerial != want.DeviceSerial || got.HardwareVersion != want.HardwareVersion ||
		got.ApplicationPID != want.ApplicationPID {
		return fmt.Errorf("device returned unexpected product config: %+v", got)
	}
	fmt.Fprintf(stdout, "provisioned device_serial=%s hardware_version=%s app_pid=0x%04x\n",
		got.DeviceSerial, got.HardwareVersion, got.ApplicationPID)
	return nil
}

func runIdentityProvision(ctx context.Context, client *core.Client, cf connFlags, deviceSerial, hwVersion, partNumber string, stdout io.Writer) error {
	if cf.productID == "" {
		cf.productID = "extspeaker"
	}
	p, ok := product.Lookup(product.ID(cf.productID))
	if !ok {
		return fmt.Errorf("unknown product %q", cf.productID)
	}
	prov, ok := p.(product.IdentityProvisioner)
	if !ok {
		return fmt.Errorf("product %q does not support DBG1 identity provisioning", cf.productID)
	}
	want := product.ProductIdentity{
		DeviceSerial:    strings.TrimSpace(deviceSerial),
		HardwareVersion: strings.TrimSpace(hwVersion),
		PartNumber:      strings.TrimSpace(partNumber),
	}
	if err := prov.ValidateIdentity(want); err != nil {
		return fmt.Errorf("invalid product identity (--device-serial/--hw-version/--part-number): %w", err)
	}
	connectCtx, cancel := context.WithTimeout(ctx, time.Duration(cf.timeoutSec)*time.Second)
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
	if conn.Device().DBG1.Capabilities&prov.IdentityCapability() == 0 {
		return errors.New("device does not advertise DBG1 product config capability")
	}
	cur, err := prov.GetIdentity(connectCtx, conn.RequestDBG1)
	if err != nil {
		return err
	}
	if cur.Unavailable {
		return errors.New("device fctry partition is unavailable; cannot provision")
	}
	if cur.Provisioned {
		if cur.DeviceSerial == want.DeviceSerial && cur.HardwareVersion == want.HardwareVersion &&
			cur.PartNumber == want.PartNumber {
			fmt.Fprintf(stdout, "already provisioned device_serial=%s hw_version=%s part_number=%s\n",
				cur.DeviceSerial, cur.HardwareVersion, cur.PartNumber)
			return nil
		}
		return fmt.Errorf("device already provisioned with device_serial=%s hw_version=%s part_number=%s",
			cur.DeviceSerial, cur.HardwareVersion, cur.PartNumber)
	}
	got, err := prov.SetIdentity(connectCtx, want, conn.RequestDBG1)
	if err != nil {
		return err
	}
	if !got.Provisioned || got.DeviceSerial != want.DeviceSerial || got.HardwareVersion != want.HardwareVersion ||
		got.PartNumber != want.PartNumber {
		return fmt.Errorf("device returned unexpected product identity: %+v", got)
	}
	fmt.Fprintf(stdout, "provisioned device_serial=%s hw_version=%s part_number=%s\n",
		got.DeviceSerial, got.HardwareVersion, got.PartNumber)
	return nil
}
