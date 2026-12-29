package product

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/transport"
	"devicetool/core/updater"
)

// Product 提供产品发现与连接所需的静态描述。
type Product interface {
	Descriptor() Descriptor
}

// FirmwareInspector 和 FirmwareFlasher 提供可选的产品专用升级路径。
type FirmwareInspector interface {
	InspectFirmware(data []byte) (updater.ImageInfo, error)
}

type FirmwareFlasher interface {
	FlashFirmware(ctx context.Context, tr transport.Transport, data []byte, opts updater.FlashOptions) error
}

// FirmwareUpdater 由可通过运行中的应用升级（OTA）的产品实现。设备报告 OTACapability 时，
// 正常升级使用 UpdateFirmware；FlashFirmware 只用于旧固件、空片和无法启动的设备。
type FirmwareUpdater interface {
	OTACapability() uint32
	UpdateFirmware(ctx context.Context, tr transport.Transport, data []byte, opts updater.FlashOptions) error
}

// TelemetryIdentityProvider 从遥测提取备用设备标识，用于没有转接器序列号的连接。
type TelemetryIdentityProvider interface {
	TelemetryIdentity(fields []dbg1.TLV) string
}

type DebugConfigEncoder interface {
	EncodeDebugConfigSet(key uint16, value int32) ([]byte, error)
}

// DebugConfigResultDecoder 解码 DBG1 CONFIG_SET 响应体及产品自定义告警码。
type DebugConfigResultDecoder interface {
	DecodeDebugConfigSetResult(body []byte) (storedValue int32, warnings []string, err error)
}

// TelemetrySnapshotBuilder 将产品专用遥测 TLV 转为前端视图，并返回未消费的 TLV。
type TelemetrySnapshotBuilder interface {
	BuildTelemetrySnapshot(fields []dbg1.TLV) (view any, remaining []dbg1.TLV)
}

type DebugRequester func(ctx context.Context, cmd dbg1.Command, payload []byte) ([]byte, error)

type ActionInfo struct {
	BusyMessageKey string
	RequiredDBG1   uint32
}

// ProductIdentity 描述通过非 FWUP 通道（如 DBG1）读写的产品产测身份。
type ProductIdentity struct {
	Provisioned     bool
	Unavailable     bool
	DeviceSerial    string
	HardwareVersion string
	PartNumber      string
}

// IdentityProvisioner 由使用 DBG1 等非 FWUP 通道进行产测的产品实现。
type IdentityProvisioner interface {
	IdentityCapability() uint32
	GetIdentity(ctx context.Context, callDBG1 DebugRequester) (ProductIdentity, error)
	SetIdentity(ctx context.Context, id ProductIdentity, callDBG1 DebugRequester) (ProductIdentity, error)
	ValidateIdentity(id ProductIdentity) error
}

// FirmwareSlot 描述设备上一个应用槽；Version 为空表示没有可识别的应用镜像。
type FirmwareSlot struct {
	Name    string
	Running bool
	Pending bool // 新固件尚未确认，此时复位会回滚到另一槽
	Version string
}

// FirmwareStatus 是设备报告的固件版本；Slots 为空表示当前固件不支持上报槽信息。
type FirmwareStatus struct {
	Current string
	Slots   []FirmwareSlot
}

// FirmwareReader 由通过 DBG1 等非 FWUP 通道报告固件版本的产品实现。
// 部分读取失败时，返回已得到的内容和错误。
type FirmwareReader interface {
	ReadFirmware(ctx context.Context, capabilities uint32, callDBG1 DebugRequester) (FirmwareStatus, error)
}

// ActionHandler 声明并执行产品专用的维护或调试操作。
type ActionHandler interface {
	DebugActionInfo(action string) (ActionInfo, bool)
	HandleAction(ctx context.Context, action string, args map[string]any, callDBG1 DebugRequester) (any, error)
}

type DebugConfigCatalog interface {
	DebugConfigDefinitions() []dbg1.ConfigEntry
	DebugConfigChoices(key uint16) []dbg1.ConfigChoice
}

type TelemetryTagProvider interface {
	TelemetryTags() *dbg1.TagTable
}

func TagTableFor(p Product) *dbg1.TagTable {
	if provider, ok := p.(TelemetryTagProvider); ok {
		if tags := provider.TelemetryTags(); tags != nil {
			return tags
		}
	}
	return dbg1.CommonTags()
}

// USBInterfaceNamer 提供产品额外认可的 USB 接口名称。
type USBInterfaceNamer interface {
	USBInterfaceNames() (fwup, dbg1 []string)
}

type PortInfo struct {
	Kind         transport.Kind
	Port         string
	Name         string
	SerialNumber string
	VID, PID     uint16
}

type ProbeResult struct {
	Transport  transport.Info
	HasFWUP    bool
	FWUP       fwup.HelloResponse
	HasDevice  bool
	DeviceInfo fwup.DeviceInfoResponse
	HasDBG1    bool
	DBG1       dbg1.HelloInfo
}

type Matcher interface {
	MatchPort(PortInfo) bool
	MatchProbe(ProbeResult) bool
}

func MatchPort(p Product, info PortInfo) bool {
	if m, ok := p.(Matcher); ok {
		return m.MatchPort(info)
	}
	t := p.Descriptor().Transport
	if info.Kind != t.Kind {
		return false
	}
	switch t.Kind {
	case transport.KindUSB:
		return info.VID == t.VID && t.ModeForPID(info.PID) != ModeUnknown
	case transport.KindSerial:
		return len(t.USBBridges) == 0 || slices.Contains(t.USBBridges, USBBridge{VID: info.VID, PID: info.PID})
	}
	return false
}

func MatchProbe(p Product, res ProbeResult) bool {
	d := p.Descriptor()
	if res.HasDBG1 && res.DBG1.ProductID != "" {
		return ID(res.DBG1.ProductID) == d.ID
	}
	if m, ok := p.(Matcher); ok {
		return m.MatchProbe(res)
	}
	if d.SupportsFWUP() {
		return res.HasFWUP && d.ModeFor(res.Transport, res.FWUP) != ModeUnknown
	}
	return d.SupportsDBG1() && !res.HasFWUP && res.HasDBG1
}

type Registry struct {
	mu      sync.RWMutex
	byID    map[ID]Product
	ordered []Product
}

var registry = NewRegistry()

func NewRegistry() *Registry { return &Registry{byID: make(map[ID]Product)} }

func DefaultRegistry() *Registry { return registry }

func Register(p Product)           { DefaultRegistry().Register(p) }
func Lookup(id ID) (Product, bool) { return DefaultRegistry().Lookup(id) }
func All() []Product               { return DefaultRegistry().All() }

// Register 注册产品。产品包通常在 init 中调用。
func (r *Registry) Register(p Product) {
	id := p.Descriptor().ID
	if id == "" {
		panic("product: empty ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byID[id]; exists {
		panic(fmt.Sprintf("product: duplicate ID %q", id))
	}
	if r.byID == nil {
		r.byID = make(map[ID]Product)
	}
	r.byID[id] = p
	r.ordered = append(r.ordered, p)
}

func (r *Registry) Lookup(id ID) (Product, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byID[id]
	return p, ok
}

// All 按注册顺序返回产品列表的副本。
func (r *Registry) All() []Product {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.ordered)
}
