package app

import (
	"devicetool/core"
	"devicetool/core/product"
	"devicetool/core/transport"
)

// blankTarget 解析空片烧录的目标。空片无法应答任何协议，产品只能由用户指定。
func (s *Service) blankTarget(candidateKey string, id product.ID) (core.Candidate, product.FirmwareInspector, product.FirmwareFlasher, error) {
	fail := func(err error) (core.Candidate, product.FirmwareInspector, product.FirmwareFlasher, error) {
		return core.Candidate{}, nil, nil, err
	}
	if s.conn != nil {
		return fail(i18nError("backend.connection.disconnectFirst"))
	}
	if blocksInstall(s.Snapshot().Upgrade.Status) {
		return fail(i18nError("backend.upgrade.verifyPrevious"))
	}
	p, _ := product.Lookup(id)
	inspector, canInspect := p.(product.FirmwareInspector)
	flasher, canFlash := p.(product.FirmwareFlasher)
	if !canInspect || !canFlash || p.Descriptor().Transport.Kind != transport.KindSerial {
		return fail(i18nError("backend.upgrade.blankUnsupported"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.candidates {
		if item.Key == candidateKey && item.TransportKind() == transport.KindSerial {
			candidate := item.Candidate
			candidate.Product, candidate.Transport = id, transport.KindSerial
			return candidate, inspector, flasher, nil
		}
	}
	return fail(i18nError("backend.connection.candidateMissing"))
}

// ChooseBlankFirmware 在未连接设备时为空片或无法启动的设备选择固件。
func (s *Service) ChooseBlankFirmware(candidateKey string, id product.ID) error {
	end, err := s.begin(i18nMessage("backend.busy.chooseFirmware"))
	if err != nil {
		return err
	}
	defer end()
	_, inspector, _, err := s.blankTarget(candidateKey, id)
	if err != nil {
		return err
	}
	selected, err := s.pickFirmware(inspector, maxInspectedImage)
	if selected == nil || err != nil {
		return err
	}
	selected.preview.BlankFor = id
	s.setPrepared(selected)
	return nil
}

// FlashBlank 跳过应用握手，直接通过 ROM 下载模式烧录。纯应用镜像不含引导程序，
// 只有用户确认设备仅应用损坏（appOnly）时才接受。
func (s *Service) FlashBlank(candidateKey string, id product.ID, appOnly bool) error {
	end, err := s.begin(i18nMessage("backend.busy.install"))
	if err != nil {
		return err
	}
	defer end()
	candidate, _, flasher, err := s.blankTarget(candidateKey, id)
	if err != nil {
		return err
	}
	selected := s.prepared
	if selected == nil || selected.preview.BlankFor != id {
		return i18nError("backend.upgrade.imageRequired")
	}
	if !selected.preview.Bootable && !appOnly {
		return i18nError("backend.upgrade.blankNeedsBootloader")
	}
	s.preferredBaud = 0
	if err := s.installDirect(core.Device{Candidate: candidate}, selected, flasher.FlashFirmware); err != nil {
		return err // 保留镜像，便于直接重试
	}
	s.setPrepared(nil)
	return nil
}
