package app

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// AdminState 描述当前会话的 Boot 管理员认证与私钥加载状态（不暴露私钥内容）。
type AdminState struct {
	ChallengeHex   string
	Authenticated  bool
	KeyFileName    string
	KeyFingerprint string
}

// AdminKeyInfo 为加载本地管理员私钥后的摘要信息。
type AdminKeyInfo struct {
	FileName    string
	Fingerprint string
}

// RequestAdminChallenge 向具备 FWUP CapAdmin 的 Boot Recovery 请求 32 字节 TRNG 挑战。
func (s *Service) RequestAdminChallenge() (string, error) {
	end, err := s.begin(i18nMessage("backend.busy.adminChallenge"))
	if err != nil {
		return "", err
	}
	defer end()
	if err := s.requireAdminBoot(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	challenge, err := s.conn.AdminChallenge(ctx)
	if err != nil {
		return "", err
	}
	challengeHex := strings.ToUpper(hex.EncodeToString(challenge[:]))
	s.mu.Lock()
	s.adminChallenge = challenge
	s.adminHasChallenge = true
	s.state.Admin.ChallengeHex = challengeHex
	s.state.Admin.Authenticated = false
	s.dirty = true
	s.mu.Unlock()
	s.note("INFO", i18nMessage("backend.admin.challengeReceived"))
	return challengeHex, nil
}

// ChooseAdminKey 打开文件选择框加载本地 ECDSA-P256 管理员私钥（仅保存在进程内存中，不落盘、不发送给设备）。
func (s *Service) ChooseAdminKey() (AdminKeyInfo, error) {
	end, err := s.begin(i18nMessage("backend.busy.adminLoadKey"))
	if err != nil {
		return AdminKeyInfo{}, err
	}
	defer end()
	title, filter := s.dialogLabels("选择管理员 ECDSA-P256 私钥 PEM", "PEM 私钥", "Choose an ECDSA-P256 administrator private key", "PEM private key")
	desktop := application.Get()
	path, err := desktop.Dialog.OpenFile().AttachToWindow(desktop.Window.Current()).
		SetTitle(title).AddFilter(filter, "*.pem;*.key").PromptForSingleSelection()
	if path == "" || err != nil {
		return AdminKeyInfo{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return AdminKeyInfo{}, err
	}
	return s.loadAdminKeyPEM(filepath.Base(path), raw)
}

func (s *Service) loadAdminKeyPEM(fileName string, pemBytes []byte) (AdminKeyInfo, error) {
	key, err := fwup.ParseAdminKeyPEM(pemBytes)
	if err != nil {
		return AdminKeyInfo{}, err
	}
	info := AdminKeyInfo{
		FileName:    fileName,
		Fingerprint: fwup.AdminKeyFingerprint(&key.PublicKey),
	}
	s.mu.Lock()
	s.adminKey = key
	s.state.Admin.KeyFileName = info.FileName
	s.state.Admin.KeyFingerprint = info.Fingerprint
	s.dirty = true
	s.mu.Unlock()
	return info, nil
}

// ClearAdminKey 清除内存中已加载的管理员私钥。
func (s *Service) ClearAdminKey() {
	s.mu.Lock()
	s.adminKey = nil
	s.state.Admin.KeyFileName = ""
	s.state.Admin.KeyFingerprint = ""
	s.dirty = true
	s.mu.Unlock()
}

// AuthenticateAdminWithKey 使用内存中已加载的私钥对当前挑战签名并提交 ADMIN_AUTH。
func (s *Service) AuthenticateAdminWithKey() error {
	end, err := s.begin(i18nMessage("backend.busy.adminAuthenticate"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireAdminBoot(); err != nil {
		return err
	}
	s.mu.Lock()
	key := s.adminKey
	hasChallenge := s.adminHasChallenge
	challenge := s.adminChallenge
	s.mu.Unlock()
	if key == nil {
		return i18nError("backend.admin.keyRequired")
	}
	if !hasChallenge {
		return i18nError("backend.admin.challengeRequired")
	}
	sig, err := fwup.SignAdminChallenge(key, challenge)
	if err != nil {
		return err
	}
	return s.submitAdminAuth(sig)
}

// AuthenticateAdminWithSignature 提交外部生成的 64 字节 r||s 十六进制签名完成管理员认证。
func (s *Service) AuthenticateAdminWithSignature(sigHex string) error {
	end, err := s.begin(i18nMessage("backend.busy.adminSubmitSignature"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireAdminBoot(); err != nil {
		return err
	}
	s.mu.Lock()
	hasChallenge := s.adminHasChallenge
	s.mu.Unlock()
	if !hasChallenge {
		return i18nError("backend.admin.challengeRequired")
	}
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n', ':', '-':
			return -1
		default:
			return r
		}
	}, sigHex)
	raw, err := hex.DecodeString(cleaned)
	if err != nil || len(raw) != fwup.AdminSignatureSize {
		return i18nError("backend.admin.signatureLength", messageArgs{"actual": len(raw)})
	}
	var sig [fwup.AdminSignatureSize]byte
	copy(sig[:], raw)
	return s.submitAdminAuth(sig)
}

func (s *Service) submitAdminAuth(sig [fwup.AdminSignatureSize]byte) error {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	err := s.conn.AdminAuth(ctx, sig)
	s.mu.Lock()
	// 每次挑战仅允许一次认证尝试，无论成功或失败均消耗当前挑战。
	s.adminHasChallenge = false
	s.adminChallenge = [fwup.AdminChallengeSize]byte{}
	s.state.Admin.ChallengeHex = ""
	if err == nil {
		s.state.Admin.Authenticated = true
	} else {
		s.state.Admin.Authenticated = false
	}
	s.dirty = true
	s.mu.Unlock()
	if err != nil {
		s.note("WARN", i18nMessage("backend.admin.authenticationFailed", messageArgs{"error": err.Error()}))
		return err
	}
	s.note("INFO", i18nMessage("backend.admin.authenticated"))
	return nil
}

// FactoryErase 在已通过管理员认证的会话中执行出厂擦除，并要求手工确认设备序列号。
func (s *Service) FactoryErase(confirmSerial string) error {
	end, err := s.begin(i18nMessage("backend.busy.factoryErase"))
	if err != nil {
		return err
	}
	defer end()
	if err := s.requireAdminBoot(); err != nil {
		return err
	}
	d := s.conn.Device()
	s.mu.Lock()
	authed := s.state.Admin.Authenticated
	s.mu.Unlock()
	if !authed {
		return i18nError("backend.admin.authenticationRequired")
	}
	expected := d.SerialNumber
	if expected == "" && s.state.Config != nil {
		expected = s.state.Config.DeviceSerial
	}
	confirmSerial = strings.TrimSpace(confirmSerial)
	if expected != "" && confirmSerial != expected {
		return i18nError("backend.admin.eraseSerialMismatch")
	}
	if expected == "" && confirmSerial != "FACTORY_ERASE" {
		return i18nError("backend.admin.eraseConfirmationRequired")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()
	if err := s.conn.FactoryErase(ctx); err != nil {
		s.mu.Lock()
		s.state.Admin.Authenticated = false
		s.dirty = true
		s.mu.Unlock()
		s.note("ERROR", i18nMessage("backend.admin.eraseFailed", messageArgs{"error": err.Error()}))
		return err
	}
	s.note("WARN", i18nMessage("backend.admin.eraseSent", messageArgs{"serial": expected}))
	s.resetAdminSession()
	if err := s.detach(); err != nil {
		s.note("WARN", i18nMessage("backend.admin.eraseDisconnectFailed", messageArgs{"error": err.Error()}))
	}
	return nil
}

func (s *Service) requireAdminBoot() error {
	if s.conn == nil {
		return i18nError("backend.connection.required")
	}
	d := s.conn.Device()
	if d.Mode != product.ModeBoot {
		return i18nError("backend.admin.bootRequired")
	}
	if !d.FWUP.HasCapability(fwup.CapAdmin) {
		return i18nError("backend.admin.capabilityRequired")
	}
	return nil
}

func (s *Service) resetAdminSession() {
	s.mu.Lock()
	s.adminHasChallenge = false
	s.adminChallenge = [fwup.AdminChallengeSize]byte{}
	s.state.Admin.ChallengeHex = ""
	s.state.Admin.Authenticated = false
	s.dirty = true
	s.mu.Unlock()
}
