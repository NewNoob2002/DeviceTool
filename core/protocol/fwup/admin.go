package fwup

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
)

// AdminDomain 为 Boot 管理员认证签名域分隔前缀，须与固件 FW_UPDATE_ADMIN_DOMAIN 一致。
const AdminDomain = "HC32-FWUP-ADMIN-V1"

// DecodeAdminChallengeResponse 解码 ADMIN_CHALLENGE 响应体（32 字节 TRNG 挑战）。
func DecodeAdminChallengeResponse(body []byte) ([AdminChallengeSize]byte, error) {
	var challenge [AdminChallengeSize]byte
	if len(body) != AdminChallengeSize {
		return challenge, fmt.Errorf("%w: ADMIN_CHALLENGE body len %d", ErrInvalidLength, len(body))
	}
	copy(challenge[:], body)
	return challenge, nil
}

// ParseAdminKeyPEM 解析 PKCS#8（PRIVATE KEY）或 SEC1（EC PRIVATE KEY）格式的 ECDSA-P256 私钥。
func ParseAdminKeyPEM(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	rest := pemBytes
	for len(rest) > 0 {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		switch block.Type {
		case "PRIVATE KEY":
			parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("fwup: parse PKCS#8 admin key: %w", err)
			}
			key, ok := parsed.(*ecdsa.PrivateKey)
			if !ok || key.Curve != elliptic.P256() {
				return nil, errors.New("fwup: administrator key must be an ECDSA-P256 private key")
			}
			return key, nil
		case "EC PRIVATE KEY":
			key, err := x509.ParseECPrivateKey(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("fwup: parse SEC1 admin key: %w", err)
			}
			if key.Curve != elliptic.P256() {
				return nil, errors.New("fwup: administrator key must be an ECDSA-P256 private key")
			}
			return key, nil
		}
	}
	return nil, errors.New("fwup: administrator key must be an ECDSA-P256 private key PEM")
}

// AdminChallengeDigest 计算管理员认证的域分隔摘要 SHA-256("HC32-FWUP-ADMIN-V1" || challenge)。
func AdminChallengeDigest(challenge [AdminChallengeSize]byte) [sha256.Size]byte {
	h := sha256.New()
	_, _ = h.Write([]byte(AdminDomain))
	_, _ = h.Write(challenge[:])
	var digest [sha256.Size]byte
	copy(digest[:], h.Sum(nil))
	return digest
}

// SignAdminChallenge 使用 ECDSA-P256 私钥对域分隔挑战签名，输出 64 字节大端 r||s 原始签名。
func SignAdminChallenge(key *ecdsa.PrivateKey, challenge [AdminChallengeSize]byte) ([AdminSignatureSize]byte, error) {
	var sig [AdminSignatureSize]byte
	if key == nil || key.Curve != elliptic.P256() {
		return sig, errors.New("fwup: administrator key must be an ECDSA-P256 private key")
	}
	digest := AdminChallengeDigest(challenge)
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return sig, err
	}
	r.FillBytes(sig[0:32])
	s.FillBytes(sig[32:64])
	return sig, nil
}

// VerifyAdminSignature 验证 64 字节 r||s 原始签名是否匹配指定 P-256 公钥与挑战。
func VerifyAdminSignature(pub *ecdsa.PublicKey, challenge [AdminChallengeSize]byte, sig [AdminSignatureSize]byte) bool {
	if pub == nil || pub.Curve != elliptic.P256() {
		return false
	}
	r := new(big.Int).SetBytes(sig[0:32])
	s := new(big.Int).SetBytes(sig[32:64])
	if r.Sign() <= 0 || s.Sign() <= 0 {
		return false
	}
	digest := AdminChallengeDigest(challenge)
	return ecdsa.Verify(pub, digest[:], r, s)
}

// AdminKeyFingerprint 返回未压缩公钥点 SHA-256 的前 8 字节十六进制（与 SLAM updater 一致）。
func AdminKeyFingerprint(pub *ecdsa.PublicKey) string {
	if pub == nil || pub.Curve != elliptic.P256() || pub.X == nil || pub.Y == nil {
		return ""
	}
	var point [65]byte
	point[0] = 0x04
	pub.X.FillBytes(point[1:33])
	pub.Y.FillBytes(point[33:65])
	sum := sha256.Sum256(point[:])
	return hex.EncodeToString(sum[:8])
}
