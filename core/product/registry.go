package product

import (
	"fmt"
	"slices"
	"sync"

	"devicetool/core/protocol/dbg1"
)

// Product 提供产品发现与连接所需的静态描述。
type Product interface {
	Descriptor() Descriptor
}

type DebugConfigEncoder interface {
	EncodeDebugConfigSet(key uint16, value int32) ([]byte, error)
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

var registry = struct {
	sync.RWMutex
	byID    map[ID]Product
	ordered []Product
}{byID: make(map[ID]Product)}

// Register 注册产品。产品包通常在 init 中调用。
func Register(p Product) {
	id := p.Descriptor().ID
	if id == "" {
		panic("product: empty ID")
	}
	registry.Lock()
	defer registry.Unlock()
	if _, exists := registry.byID[id]; exists {
		panic(fmt.Sprintf("product: duplicate ID %q", id))
	}
	registry.byID[id] = p
	registry.ordered = append(registry.ordered, p)
}

func Lookup(id ID) (Product, bool) {
	registry.RLock()
	defer registry.RUnlock()
	p, ok := registry.byID[id]
	return p, ok
}

// All 按注册顺序返回产品列表的副本。
func All() []Product {
	registry.RLock()
	defer registry.RUnlock()
	return slices.Clone(registry.ordered)
}
