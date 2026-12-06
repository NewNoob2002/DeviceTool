package fwup

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"testing"
)

// 与 SLAM Tools/updater/src/admin.rs 共用的测试私钥（标量 0x01..0x20，仅用于单元测试）。
const testAdminKeyPKCS8 = `-----BEGIN PRIVATE KEY-----
MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgAQIDBAUGBwgJCgsM
DQ4PEBESExQVFhcYGRobHB0eHyChRANCAARRXD1uueOWuQTT/sp/VP3NDMHpl783
XcpRWtCmw7QDX0U2vjpQ8xj7+aVHWQKiIVAr7w1X4IxTsswKVvF9n5NU
-----END PRIVATE KEY-----
`

func TestAdminKeyParsingSignAndVerify(t *testing.T) {
	key, err := ParseAdminKeyPEM([]byte(testAdminKeyPKCS8))
	if err != nil {
		t.Fatalf("ParseAdminKeyPEM PKCS8: %v", err)
	}
	var challenge [AdminChallengeSize]byte
	for i := range challenge {
		challenge[i] = byte(0x40 + i)
	}
	sig, err := SignAdminChallenge(key, challenge)
	if err != nil {
		t.Fatalf("SignAdminChallenge: %v", err)
	}
	if !VerifyAdminSignature(&key.PublicKey, challenge, sig) {
		t.Fatal("VerifyAdminSignature rejected valid signature")
	}
	challenge[0] ^= 1
	if VerifyAdminSignature(&key.PublicKey, challenge, sig) {
		t.Fatal("VerifyAdminSignature accepted tampered challenge")
	}
	if fp := AdminKeyFingerprint(&key.PublicKey); len(fp) != 16 {
		t.Fatalf("fingerprint %q len != 16", fp)
	}

	// SEC1 格式私钥也应被接受。
	sec1DER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	sec1PEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1DER})
	if _, err := ParseAdminKeyPEM(sec1PEM); err != nil {
		t.Fatalf("ParseAdminKeyPEM SEC1: %v", err)
	}

	// 非 P-256 私钥和公钥应被拒绝。
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p384DER, err := x509.MarshalPKCS8PrivateKey(p384)
	if err != nil {
		t.Fatal(err)
	}
	p384PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p384DER})
	if _, err := ParseAdminKeyPEM(p384PEM); err == nil {
		t.Fatal("expected P-384 key rejection")
	}
	if _, err := ParseAdminKeyPEM([]byte("not a pem")); err == nil {
		t.Fatal("expected garbage PEM rejection")
	}

	// DecodeAdminChallengeResponse 校验长度。
	if got, err := DecodeAdminChallengeResponse(challenge[:]); err != nil || got != challenge {
		t.Fatalf("DecodeAdminChallengeResponse = %x, %v", got, err)
	}
	if _, err := DecodeAdminChallengeResponse(challenge[:31]); !errors.Is(err, ErrInvalidLength) {
		t.Fatalf("expected ErrInvalidLength, got %v", err)
	}
}
