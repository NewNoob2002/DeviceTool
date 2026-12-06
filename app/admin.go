package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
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
	end, err := s.begin("正在获取管理员挑战")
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
	s.note("INFO", "已获取 32 字节管理员 TRNG 挑战")
	return challengeHex, nil
}

// ChooseAdminKey 打开文件选择框加载本地 ECDSA-P256 管理员私钥（仅保存在进程内存中，不落盘、不发送给设备）。
func (s *Service) ChooseAdminKey() (AdminKeyInfo, error) {
	end, err := s.begin("正在加载管理员私钥")
	if err != nil {
		return AdminKeyInfo{}, err
	}
	defer end()
	desktop := application.Get()
	path, err := desktop.Dialog.OpenFile().AttachToWindow(desktop.Window.Current()).
		SetTitle("选择管理员 ECDSA-P256 私钥 PEM").AddFilter("PEM 私钥", "*.pem;*.key").PromptForSingleSelection()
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
	end, err := s.begin("正在执行管理员认证")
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
		return errors.New("请先选择本地 ECDSA-P256 管理员私钥文件")
	}
	if !hasChallenge {
		return errors.New("请先获取管理员 TRNG 挑战")
	}
	sig, err := fwup.SignAdminChallenge(key, challenge)
	if err != nil {
		return err
	}
	return s.submitAdminAuth(sig)
}

// AuthenticateAdminWithSignature 提交外部生成的 64 字节 r||s 十六进制签名完成管理员认证。
func (s *Service) AuthenticateAdminWithSignature(sigHex string) error {
	end, err := s.begin("正在提交管理员签名认证")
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
		return errors.New("请先获取管理员 TRNG 挑战")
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
		return fmt.Errorf("签名必须为 64 字节（128 位十六进制）原始 r||s，当前解码长度 %d", len(raw))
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
		s.note("WARN", "管理员认证失败："+err.Error())
		return err
	}
	s.note("INFO", "管理员认证已通过（当前会话有效）")
	return nil
}

// FactoryErase 在已通过管理员认证的会话中执行出厂擦除，并要求手工确认设备序列号。
func (s *Service) FactoryErase(confirmSerial string) error {
	end, err := s.begin("正在执行出厂擦除")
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
		return errors.New("请先完成管理员签名认证")
	}
	expected := d.SerialNumber
	if expected == "" && s.state.Config != nil {
		expected = s.state.Config.DeviceSerial
	}
	confirmSerial = strings.TrimSpace(confirmSerial)
	if expected != "" && confirmSerial != expected {
		return errors.New("确认序列号与当前已连接设备不一致")
	}
	if expected == "" && confirmSerial != "FACTORY_ERASE" {
		return errors.New("当前设备序列号为空，请输入 FACTORY_ERASE 以确认擦除")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()
	if err := s.conn.FactoryErase(ctx); err != nil {
		s.mu.Lock()
		s.state.Admin.Authenticated = false
		s.dirty = true
		s.mu.Unlock()
		s.note("ERROR", "出厂擦除失败："+err.Error())
		return err
	}
	s.note("WARN", fmt.Sprintf("已对设备 %s 发出出厂擦除（Secondary→Scratch→Primary→product_kv，保留 app_kv），设备将复位并停留在 Boot Recovery。", expected))
	s.resetAdminSession()
	if err := s.detach(); err != nil {
		s.note("WARN", "出厂擦除后断开旧连接失败："+err.Error())
	}
	return nil
}

func (s *Service) requireAdminBoot() error {
	if s.conn == nil {
		return errors.New("请先连接设备")
	}
	d := s.conn.Device()
	if d.Mode != product.ModeBoot {
		return errors.New("管理员操作仅可在 Boot Recovery 模式下执行")
	}
	if !d.FWUP.HasCapability(fwup.CapAdmin) {
		return errors.New("当前 Boot 固件未启用管理员能力（FWUP bit 5）")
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
