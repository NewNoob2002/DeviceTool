package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"devicetool/core/product"
	"devicetool/core/protocol/fwup"
)

// ProvisionResult 描述产测一次性产品配置写入结果。
type ProvisionResult struct {
	Status string // "written" | "already_provisioned_match"
	Config fwup.ProductConfig
}

// Provision 在 Boot Recovery 中写入一次性产品配置；已配置且参数完全一致时按幂等返回。
func (s *Service) Provision(deviceSerial, hardwareVersion string, applicationPID uint16) (ProvisionResult, error) {
	end, err := s.begin(i18nMessage("backend.busy.provision"))
	if err != nil {
		return ProvisionResult{}, err
	}
	defer end()
	if s.conn == nil {
		return ProvisionResult{}, i18nError("backend.connection.required")
	}
	d := s.conn.Device()
	if d.Mode != product.ModeBoot {
		return ProvisionResult{}, i18nError("backend.provision.bootRequired")
	}
	if !d.FWUP.HasCapability(fwup.CapProductConfig) {
		return ProvisionResult{}, i18nError("backend.provision.capabilityRequired")
	}

	deviceSerial = strings.TrimSpace(deviceSerial)
	hardwareVersion = strings.TrimSpace(hardwareVersion)
	if !fwup.ValidDeviceSerial(deviceSerial) {
		return ProvisionResult{}, i18nError("backend.provision.serialFormat")
	}
	if !fwup.ValidHardwareVersion(hardwareVersion) {
		return ProvisionResult{}, i18nError("backend.provision.hardwareVersionFormat")
	}
	descriptor := s.conn.Descriptor()
	if applicationPID == 0 {
		applicationPID = 0x0002
		if descriptor.ModeSource == product.ModeFromUSBPID {
			applicationPID = descriptor.Transport.AppPIDMin
		}
	}
	if descriptor.ModeSource == product.ModeFromUSBPID &&
		(applicationPID < descriptor.Transport.AppPIDMin || applicationPID > descriptor.Transport.AppPIDMax) {
		return ProvisionResult{}, i18nError("backend.provision.pidRange", messageArgs{
			"name": descriptor.Name,
			"min":  fmt.Sprintf("0x%04X", descriptor.Transport.AppPIDMin),
			"max":  fmt.Sprintf("0x%04X", descriptor.Transport.AppPIDMax),
		})
	}

	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()

	// 写入前先回读当前设备配置，保持幂等并拦截覆盖冲突。
	current, err := s.conn.ProductConfig(ctx)
	if err != nil {
		return ProvisionResult{}, err
	}
	if current.Provisioned {
		if current.DeviceSerial == deviceSerial && current.HardwareVersion == hardwareVersion && current.ApplicationPID == applicationPID {
			s.updateProductConfigState(current)
			s.note("INFO", i18nMessage("backend.provision.alreadyConfigured", messageArgs{"serial": current.DeviceSerial, "hardware": current.HardwareVersion, "pid": fmt.Sprintf("0x%04X", current.ApplicationPID)}))
			return ProvisionResult{Status: "already_provisioned_match", Config: current}, nil
		}
		return ProvisionResult{}, i18nError("backend.provision.conflict", messageArgs{"serial": current.DeviceSerial, "hardware": current.HardwareVersion, "pid": fmt.Sprintf("0x%04X", current.ApplicationPID)})
	}

	written, err := s.conn.Provision(ctx, fwup.ProductConfig{
		DeviceSerial:    deviceSerial,
		HardwareVersion: hardwareVersion,
		ApplicationPID:  applicationPID,
	})
	if err != nil {
		return ProvisionResult{}, err
	}
	s.updateProductConfigState(written)
	s.note("INFO", i18nMessage("backend.provision.written", messageArgs{"serial": written.DeviceSerial, "hardware": written.HardwareVersion, "pid": fmt.Sprintf("0x%04X", written.ApplicationPID)}))
	return ProvisionResult{Status: "written", Config: written}, nil
}

func (s *Service) updateProductConfigState(cfg fwup.ProductConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := cfg
	s.state.Config = &copied
	s.state.ConfigError = ""
	if s.state.Device != nil && s.conn.Descriptor().IdentitySource == product.IdentityFromProductConfig && cfg.Provisioned && cfg.DeviceSerial != "" {
		s.state.Device.SerialNumber = cfg.DeviceSerial
		if s.reconnectFrom != nil {
			s.reconnectFrom.SerialNumber = cfg.DeviceSerial
		}
	}
	s.dirty = true
}

// IdentityProvisionResult 描述基于 DBG1 的产品产测信息写入结果。
type IdentityProvisionResult struct {
	Status   string // "written" | "already_provisioned_match"
	Identity product.ProductIdentity
}

// ProvisionIdentity 通过产品实现的 IdentityProvisioner（如 ExtSpeaker DBG1 0x57/0x58）写入一次性产品信息。
func (s *Service) ProvisionIdentity(deviceSerial, hardwareVersion, partNumber string) (IdentityProvisionResult, error) {
	end, err := s.begin(i18nMessage("backend.busy.provision"))
	if err != nil {
		return IdentityProvisionResult{}, err
	}
	defer end()
	if s.conn == nil {
		return IdentityProvisionResult{}, i18nError("backend.connection.required")
	}
	prov, ok := s.conn.Product().(product.IdentityProvisioner)
	if !ok {
		return IdentityProvisionResult{}, i18nError("backend.provision.capabilityRequired")
	}
	if s.conn.Device().DBG1.Capabilities&prov.IdentityCapability() == 0 {
		return IdentityProvisionResult{}, i18nError("backend.provision.speakerCapabilityRequired")
	}
	want := product.ProductIdentity{
		DeviceSerial:    strings.TrimSpace(deviceSerial),
		HardwareVersion: strings.TrimSpace(hardwareVersion),
		PartNumber:      strings.TrimSpace(partNumber),
	}
	if err := prov.ValidateIdentity(want); err != nil {
		return IdentityProvisionResult{}, err
	}

	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()

	current, err := prov.GetIdentity(ctx, s.conn.RequestDBG1)
	if err != nil {
		return IdentityProvisionResult{}, err
	}
	if current.Unavailable {
		s.updateProductIdentityState(current)
		return IdentityProvisionResult{}, i18nError("backend.provision.fctryUnavailable")
	}
	if current.Provisioned {
		if current.DeviceSerial == want.DeviceSerial && current.HardwareVersion == want.HardwareVersion &&
			current.PartNumber == want.PartNumber {
			s.updateProductIdentityState(current)
			s.note("INFO", i18nMessage("backend.provision.identityAlreadyConfigured", messageArgs{"serial": current.DeviceSerial, "hardware": current.HardwareVersion, "pn": current.PartNumber}))
			return IdentityProvisionResult{Status: "already_provisioned_match", Identity: current}, nil
		}
		return IdentityProvisionResult{}, i18nError("backend.provision.identityConflict", messageArgs{"serial": current.DeviceSerial, "hardware": current.HardwareVersion, "pn": current.PartNumber})
	}
	written, err := prov.SetIdentity(ctx, want, s.conn.RequestDBG1)
	if err != nil {
		return IdentityProvisionResult{}, err
	}
	s.updateProductIdentityState(written)
	s.note("INFO", i18nMessage("backend.provision.identityWritten", messageArgs{"serial": written.DeviceSerial, "hardware": written.HardwareVersion, "pn": written.PartNumber}))
	return IdentityProvisionResult{Status: "written", Identity: written}, nil
}

func (s *Service) updateProductIdentityState(id product.ProductIdentity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := id
	s.state.ProductIdentity = &copied
	s.state.ProductIdentityError = ""
	s.dirty = true
}
