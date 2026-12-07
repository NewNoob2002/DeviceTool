package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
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
	if applicationPID == 0 {
		applicationPID = 0x0002
	}
	if d.Candidate.Product == product.SLAM && (applicationPID < 0x0002 || applicationPID > 0x00ff) {
		return ProvisionResult{}, i18nError("backend.provision.slamPIDRange")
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
	if s.state.Device != nil && s.state.Device.Candidate.Product == product.USBHost && cfg.Provisioned && cfg.DeviceSerial != "" {
		s.state.Device.SerialNumber = cfg.DeviceSerial
		if s.reconnectFrom != nil {
			s.reconnectFrom.SerialNumber = cfg.DeviceSerial
		}
	}
	s.dirty = true
}
