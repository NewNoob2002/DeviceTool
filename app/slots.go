package app

import (
	"context"
	"fmt"
	"time"

	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
)

// SlotView 为前端展示单个 MCUboot 槽的解码结果。
type SlotView struct {
	State                uint8
	ValidFlags           uint8
	SwapMagic            uint8
	ImageOK              uint8
	CopyDone             uint8
	Version              string
	ImageSize            uint32
	HeaderAndProtTLVSize uint32
	HashPrefixHex        string
}

// SlotInfoSnapshot 保存最近一次从 Boot Recovery 读取的双槽状态。
type SlotInfoSnapshot struct {
	Primary   SlotView
	Secondary SlotView
	HashMatch bool
	FetchedAt string
}

func makeSlotView(r fwup.SlotRecord) SlotView {
	return SlotView{
		State:                r.State,
		ValidFlags:           r.ValidFlags,
		SwapMagic:            r.SwapMagic,
		ImageOK:              r.ImageOK,
		CopyDone:             r.CopyDone,
		Version:              r.Version.String(),
		ImageSize:            r.ImageSize,
		HeaderAndProtTLVSize: r.HeaderAndProtTLVSize,
		HashPrefixHex: fmt.Sprintf("%02X %02X %02X %02X",
			r.ImageHashPrefix[0], r.ImageHashPrefix[1], r.ImageHashPrefix[2], r.ImageHashPrefix[3]),
	}
}

// ReadSlotInfo 从支持 FWUP bit 6 的 Boot Recovery 读取 Primary/Secondary 双槽状态。
func (s *Service) ReadSlotInfo() (SlotInfoSnapshot, error) {
	end, err := s.begin(i18nMessage("backend.busy.readSlots"))
	if err != nil {
		return SlotInfoSnapshot{}, err
	}
	defer end()
	if s.conn == nil {
		return SlotInfoSnapshot{}, i18nError("backend.connection.required")
	}
	d := s.conn.Device()
	if d.Mode != product.ModeBoot {
		return SlotInfoSnapshot{}, i18nError("backend.slots.bootRequired")
	}
	if !d.FWUP.HasCapability(fwup.CapSlotInfo) {
		return SlotInfoSnapshot{}, i18nError("backend.slots.capabilityRequired")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	resp, err := s.conn.SlotInfo(ctx)
	if err != nil {
		s.mu.Lock()
		s.state.SlotsError = err.Error()
		s.dirty = true
		s.mu.Unlock()
		return SlotInfoSnapshot{}, err
	}
	hashMatch := resp.Primary.State == 1 && resp.Secondary.State == 1 &&
		resp.Primary.ImageHashPrefix == resp.Secondary.ImageHashPrefix
	snap := SlotInfoSnapshot{
		Primary:   makeSlotView(resp.Primary),
		Secondary: makeSlotView(resp.Secondary),
		HashMatch: hashMatch,
		FetchedAt: time.Now().Format("15:04:05"),
	}
	s.mu.Lock()
	s.state.Slots = &snap
	s.state.SlotsError = ""
	s.dirty = true
	s.mu.Unlock()
	return snap, nil
}
