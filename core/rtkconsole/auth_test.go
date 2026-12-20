package rtkconsole

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"testing"
)

// 与固件侧 RTK_main/tools/main_host_check/WebConsoleCheck.cpp 共享的跨语言测试密钥对。
const (
	testFirmwarePublicKeyHex = "040328c9e54acb26b8358d05b809bd7798c63120e82a24cf3b57ccfbc739f518" +
		"58d73a62dfd36424986c6c02858d5133efda133503441451803c77093e2ad91425"
	testFirmwarePrivateKeyPEM = "-----BEGIN EC PRIVATE KEY-----\n" +
		"MHcCAQEEIFCrRUhZ8hhI6GtHxbsZjYEc8ON2Q55mEM8zmNvQ/fP/oAoGCCqGSM49\n" +
		"AwEHoUQDQgAEAyjJ5UrLJrg1jQW4Cb13mMYxIOgqJM87V8z7xzn1GFjXOmLf02Qk\n" +
		"mGxsAoWNUTPv2hM1A0QUUYA8dwk+KtkUJQ==\n" +
		"-----END EC PRIVATE KEY-----\n"
)

func TestCrossLanguageVectorAndFingerprint(t *testing.T) {
	priv, err := ParseAdminKeyPEM([]byte(testFirmwarePrivateKeyPEM))
	if err != nil {
		t.Fatalf("ParseAdminKeyPEM(SEC1) failed: %v", err)
	}
	pub, err := ParsePublicKeyHex(testFirmwarePublicKeyHex)
	if err != nil {
		t.Fatalf("ParsePublicKeyHex failed: %v", err)
	}
	if priv.PublicKey.X.Cmp(pub.X) != 0 || priv.PublicKey.Y.Cmp(pub.Y) != 0 {
		t.Fatal("parsed SEC1 private key does not match firmware test public key")
	}

	rawPub, _ := hex.DecodeString(testFirmwarePublicKeyHex)
	expectedSum := sha256.Sum256(rawPub)
	gotFP := PublicKeyFingerprint(pub)
	if gotFP != [8]byte(expectedSum[:8]) {
		t.Fatalf("fingerprint mismatch: got %x want %x", gotFP, expectedSum[:8])
	}

	var challenge [ChallengeSize]byte
	for i := range challenge {
		challenge[i] = byte(0xA0 + i)
	}
	sn := "RTK-P2-2026"

	// 手动计算域分隔摘要并比对。
	manual := sha256.New()
	manual.Write([]byte("RTK-MAINT-WS-V1"))
	manual.Write([]byte{byte(len(sn))})
	manual.Write([]byte(sn))
	manual.Write(challenge[:])
	var wantDigest [sha256.Size]byte
	copy(wantDigest[:], manual.Sum(nil))
	if gotDigest := ChallengeDigest(sn, challenge); gotDigest != wantDigest {
		t.Fatalf("digest mismatch: got %x want %x", gotDigest, wantDigest)
	}

	order := elliptic.P256().Params().N
	half := new(big.Int).Rsh(new(big.Int).Set(order), 1)

	for i := 0; i < 32; i++ {
		sig, signErr := SignChallenge(priv, sn, challenge)
		if signErr != nil {
			t.Fatalf("SignChallenge(%d) failed: %v", i, signErr)
		}
		s := new(big.Int).SetBytes(sig[32:])
		if s.Cmp(half) > 0 {
			t.Fatalf("signature %d is not low-S", i)
		}
		if !VerifySignature(pub, sn, challenge, sig) {
			t.Fatalf("VerifySignature(%d) failed", i)
		}
		if VerifySignature(pub, "OTHER-SN", challenge, sig) {
			t.Fatal("VerifySignature accepted wrong SN")
		}

		// 构造 high-S 变体（s' = n - s），必须被拒绝。
		highS := new(big.Int).Sub(order, s)
		highSig := sig
		highS.FillBytes(highSig[32:])
		if VerifySignature(pub, sn, challenge, highSig) {
			t.Fatal("VerifySignature must reject high-S signature")
		}
		if _, decErr := DecodeSignatureHex(EncodeSignatureHex(highSig)); decErr == nil {
			t.Fatal("DecodeSignatureHex must reject high-S signature")
		}
	}

	// 零值与越界 r/s 必须被拒绝。
	var zeroSig [SignatureSize]byte
	if VerifySignature(pub, sn, challenge, zeroSig) {
		t.Fatal("VerifySignature must reject zero signature")
	}
	if _, decErr := DecodeSignatureHex(EncodeSignatureHex(zeroSig)); decErr == nil {
		t.Fatal("DecodeSignatureHex must reject zero signature")
	}
}

func TestParseAdminKeyPEMFormats(t *testing.T) {
	p256Key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(P256) failed: %v", err)
	}
	pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(p256Key)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey failed: %v", err)
	}
	pkcs8PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8Bytes})
	parsed, err := ParseAdminKeyPEM(pkcs8PEM)
	if err != nil {
		t.Fatalf("ParseAdminKeyPEM(PKCS#8) failed: %v", err)
	}
	if parsed.D.Cmp(p256Key.D) != 0 {
		t.Fatal("PKCS#8 parsed key mismatch")
	}

	p384Key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey(P384) failed: %v", err)
	}
	p384DER, _ := x509.MarshalPKCS8PrivateKey(p384Key)
	p384PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: p384DER})
	if _, err = ParseAdminKeyPEM(p384PEM); err == nil {
		t.Fatal("expected P-384 key to be rejected")
	}
}
