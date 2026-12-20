package rtkconsole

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

const authDomain = "RTK-MAINT-WS-V1"

func ParseAdminKeyPEM(data []byte) (*ecdsa.PrivateKey, error) {
	rest := data
	for len(rest) > 0 {
		block, next := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = next
		switch block.Type {
		case "PRIVATE KEY":
			parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rtkconsole: parse PKCS#8 key: %w", err)
			}
			key, ok := parsed.(*ecdsa.PrivateKey)
			if !ok || key.Curve != elliptic.P256() {
				return nil, errors.New("rtkconsole: key must be ECDSA P-256")
			}
			return key, nil
		case "EC PRIVATE KEY":
			key, err := x509.ParseECPrivateKey(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("rtkconsole: parse SEC1 key: %w", err)
			}
			if key.Curve != elliptic.P256() {
				return nil, errors.New("rtkconsole: key must be ECDSA P-256")
			}
			return key, nil
		}
	}
	return nil, errors.New("rtkconsole: ECDSA P-256 private key PEM not found")
}

func ChallengeDigest(sn string, challenge [ChallengeSize]byte) [sha256.Size]byte {
	h := sha256.New()
	_, _ = h.Write([]byte(authDomain))
	_, _ = h.Write([]byte{byte(len([]byte(sn)))})
	_, _ = h.Write([]byte(sn))
	_, _ = h.Write(challenge[:])
	var digest [sha256.Size]byte
	copy(digest[:], h.Sum(nil))
	return digest
}

func SignChallenge(key *ecdsa.PrivateKey, sn string, challenge [ChallengeSize]byte) ([SignatureSize]byte, error) {
	var out [SignatureSize]byte
	if key == nil || key.Curve != elliptic.P256() {
		return out, errors.New("rtkconsole: key must be ECDSA P-256")
	}
	if len([]byte(sn)) > MaxSerialSize {
		return out, errors.New("rtkconsole: serial number exceeds 255 bytes")
	}
	digest := ChallengeDigest(sn, challenge)
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return out, err
	}
	order := key.Curve.Params().N
	half := new(big.Int).Rsh(new(big.Int).Set(order), 1)
	if s.Cmp(half) > 0 {
		s.Sub(order, s)
	}
	r.FillBytes(out[:32])
	s.FillBytes(out[32:])
	return out, nil
}

func VerifySignature(pub *ecdsa.PublicKey, sn string, challenge [ChallengeSize]byte, signature [SignatureSize]byte) bool {
	if pub == nil || pub.Curve != elliptic.P256() || pub.X == nil || pub.Y == nil ||
		!pub.Curve.IsOnCurve(pub.X, pub.Y) || len([]byte(sn)) > MaxSerialSize {
		return false
	}
	r := new(big.Int).SetBytes(signature[:32])
	s := new(big.Int).SetBytes(signature[32:])
	order := pub.Curve.Params().N
	if r.Sign() <= 0 || r.Cmp(order) >= 0 || s.Sign() <= 0 || s.Cmp(order) >= 0 {
		return false
	}
	half := new(big.Int).Rsh(new(big.Int).Set(order), 1)
	if s.Cmp(half) > 0 {
		return false
	}
	digest := ChallengeDigest(sn, challenge)
	return ecdsa.Verify(pub, digest[:], r, s)
}

func PublicKeyFingerprint(pub *ecdsa.PublicKey) [8]byte {
	var out [8]byte
	if pub == nil || pub.Curve != elliptic.P256() || pub.X == nil || pub.Y == nil {
		return out
	}
	point := make([]byte, 65)
	point[0] = 4
	pub.X.FillBytes(point[1:33])
	pub.Y.FillBytes(point[33:])
	sum := sha256.Sum256(point)
	copy(out[:], sum[:8])
	return out
}

func PublicKeyFingerprintHex(pub *ecdsa.PublicKey) string {
	fingerprint := PublicKeyFingerprint(pub)
	return hex.EncodeToString(fingerprint[:])
}

func EncodeSignatureHex(signature [SignatureSize]byte) string {
	return hex.EncodeToString(signature[:])
}

func EncodeChallengeHex(challenge [ChallengeSize]byte) string {
	return hex.EncodeToString(challenge[:])
}

func DecodeChallengeHex(value string) ([ChallengeSize]byte, error) {
	var out [ChallengeSize]byte
	if len(value) != ChallengeSize*2 {
		return out, fmt.Errorf("rtkconsole: challenge must be %d hex characters", ChallengeSize*2)
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return out, fmt.Errorf("rtkconsole: invalid challenge hex: %w", err)
	}
	copy(out[:], decoded)
	return out, nil
}

func ParsePublicKeyHex(value string) (*ecdsa.PublicKey, error) {
	if len(value) != 130 {
		return nil, fmt.Errorf("rtkconsole: public key must be 130 hex characters")
	}
	raw, err := hex.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("rtkconsole: invalid public key hex: %w", err)
	}
	if raw[0] != 0x04 {
		return nil, errors.New("rtkconsole: public key must be uncompressed (0x04 prefix)")
	}
	x := new(big.Int).SetBytes(raw[1:33])
	y := new(big.Int).SetBytes(raw[33:65])
	curve := elliptic.P256()
	if !curve.IsOnCurve(x, y) {
		return nil, errors.New("rtkconsole: public key point is not on P-256 curve")
	}
	return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
}

func DecodeSignatureHex(value string) ([SignatureSize]byte, error) {
	var out [SignatureSize]byte
	if len(value) != SignatureSize*2 {
		return out, fmt.Errorf("rtkconsole: signature must be %d hex characters", SignatureSize*2)
	}
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return out, fmt.Errorf("rtkconsole: invalid signature hex: %w", err)
	}
	copy(out[:], decoded)
	order := elliptic.P256().Params().N
	r := new(big.Int).SetBytes(out[:32])
	s := new(big.Int).SetBytes(out[32:])
	half := new(big.Int).Rsh(new(big.Int).Set(order), 1)
	if r.Sign() <= 0 || r.Cmp(order) >= 0 || s.Sign() <= 0 || s.Cmp(order) >= 0 || s.Cmp(half) > 0 {
		return [SignatureSize]byte{}, errors.New("rtkconsole: signature has invalid r/s or is not low-S")
	}
	return out, nil
}
