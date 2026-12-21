package rtkconsole

import (
	"bytes"
	"strings"
	"testing"
)

func TestProtoUplinkRoundtripsAndBounds(t *testing.T) {
	var sig [SignatureSize]byte
	sig[0] = 0xAA
	sig[SignatureSize-1] = 0x55

	rawAuth, err := EncodeAuth(AuthModeOffline, sig)
	if err != nil {
		t.Fatalf("EncodeAuth failed: %v", err)
	}
	if len(rawAuth) != 2+SignatureSize {
		t.Fatalf("unexpected auth frame length: %d", len(rawAuth))
	}
	decodedAuth, err := DecodeAuth(rawAuth)
	if err != nil {
		t.Fatalf("DecodeAuth failed: %v", err)
	}
	if decodedAuth.Mode != AuthModeOffline || decodedAuth.Signature != sig {
		t.Fatalf("DecodeAuth mismatch: %+v", decodedAuth)
	}
	if _, err = EncodeAuth(2, sig); err == nil {
		t.Fatal("expected invalid auth mode to fail")
	}
	rawAuth[1] = 2
	if _, err = DecodeAuth(rawAuth); err == nil {
		t.Fatal("expected DecodeAuth with invalid mode to fail")
	}

	if err = DecodeOfflineRequest(EncodeOfflineRequest()); err != nil {
		t.Fatalf("DecodeOfflineRequest failed: %v", err)
	}
	if err = DecodeOfflineRequest([]byte{FrameOffline, 0}); err == nil {
		t.Fatal("expected trailing byte in offline request to fail")
	}

	maxCmd := strings.Repeat("a", MaxCommandSize)
	rawCmd, err := EncodeCommand(0x1234, maxCmd)
	if err != nil {
		t.Fatalf("EncodeCommand(255) failed: %v", err)
	}
	decodedCmd, err := DecodeCommand(rawCmd)
	if err != nil {
		t.Fatalf("DecodeCommand(255) failed: %v", err)
	}
	if decodedCmd.Sequence != 0x1234 || decodedCmd.Command != maxCmd {
		t.Fatalf("DecodeCommand mismatch: seq=0x%x len=%d", decodedCmd.Sequence, len(decodedCmd.Command))
	}
	if _, err = EncodeCommand(1, strings.Repeat("a", MaxCommandSize+1)); err == nil {
		t.Fatal("expected 256-byte command to fail")
	}
	if _, err = EncodeCommand(1, ""); err == nil {
		t.Fatal("expected empty command to fail")
	}
	for _, bad := range []string{"a\nb", "a\rb", "a\x00b"} {
		if _, err = EncodeCommand(1, bad); err == nil {
			t.Fatalf("expected forbidden byte command %q to fail", bad)
		}
	}

	rawStream, err := EncodeStream(1)
	if err != nil {
		t.Fatalf("EncodeStream failed: %v", err)
	}
	decodedStream, err := DecodeStream(rawStream)
	if err != nil || decodedStream.Flags != 1 {
		t.Fatalf("DecodeStream failed: %+v, %v", decodedStream, err)
	}
	if _, err = EncodeStream(2); err == nil {
		t.Fatal("expected reserved stream flags to fail")
	}

	if err = DecodeHeartbeat(EncodeHeartbeat()); err != nil {
		t.Fatalf("DecodeHeartbeat failed: %v", err)
	}
	if err = DecodeHeartbeat([]byte{FrameHeartbeat, 1}); err == nil {
		t.Fatal("expected invalid heartbeat length to fail")
	}
}

func TestProtoDownlinkRoundtripsAndBounds(t *testing.T) {
	var challenge [ChallengeSize]byte
	for i := range challenge {
		challenge[i] = byte(i + 1)
	}
	nonce := NonceFrame{
		ProtocolVersion: ProtocolVersion,
		Flags:           3,
		TTLSeconds:      300,
		Serial:          "P2-RTK-001",
		Challenge:       challenge,
	}
	rawNonce, err := EncodeNonce(nonce)
	if err != nil {
		t.Fatalf("EncodeNonce failed: %v", err)
	}
	decodedNonce, err := DecodeNonce(rawNonce)
	if err != nil {
		t.Fatalf("DecodeNonce failed: %v", err)
	}
	if decodedNonce != nonce || !decodedNonce.PubKeyReady() || !decodedNonce.Offline() {
		t.Fatalf("DecodeNonce mismatch: %+v", decodedNonce)
	}

	okRes := AuthResultFrame{
		Status:      AuthOK,
		Profile:     1,
		Fingerprint: [8]byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88},
	}
	rawOK, err := EncodeAuthResult(okRes)
	if err != nil || len(rawOK) != 13 {
		t.Fatalf("EncodeAuthResult(OK) failed: len=%d err=%v", len(rawOK), err)
	}
	decodedOK, err := DecodeAuthResult(rawOK)
	if err != nil || decodedOK != okRes {
		t.Fatalf("DecodeAuthResult(OK) mismatch: %+v err=%v", decodedOK, err)
	}

	failRes := AuthResultFrame{Status: AuthThrottled, RetryAfterSeconds: 30}
	rawFail, err := EncodeAuthResult(failRes)
	if err != nil || len(rawFail) != 4 {
		t.Fatalf("EncodeAuthResult(fail) failed: len=%d err=%v", len(rawFail), err)
	}
	decodedFail, err := DecodeAuthResult(rawFail)
	if err != nil || decodedFail != failRes {
		t.Fatalf("DecodeAuthResult(fail) mismatch: %+v err=%v", decodedFail, err)
	}

	rawOut, err := EncodeStreamData(FrameOutput, []byte("OK\n"))
	if err != nil {
		t.Fatalf("EncodeStreamData(O) failed: %v", err)
	}
	outPayload, err := DecodeStreamData(rawOut, FrameOutput)
	if err != nil || !bytes.Equal(outPayload, []byte("OK\n")) {
		t.Fatalf("DecodeStreamData(O) mismatch: %q err=%v", outPayload, err)
	}
	if _, err = EncodeStreamData(FrameLog, nil); err == nil {
		t.Fatal("expected empty stream payload to fail")
	}
	if _, err = EncodeStreamData(FrameLog, make([]byte, MaxStreamPayload+1)); err == nil {
		t.Fatal("expected oversized stream payload to fail")
	}

	end := CommandEndFrame{Sequence: 0xFFFF, ReturnCode: -2, Flags: 1}
	rawEnd, err := EncodeCommandEnd(end)
	if err != nil || len(rawEnd) != 8 {
		t.Fatalf("EncodeCommandEnd failed: len=%d err=%v", len(rawEnd), err)
	}
	decodedEnd, err := DecodeCommandEnd(rawEnd)
	if err != nil || decodedEnd != end || !decodedEnd.Truncated() {
		t.Fatalf("DecodeCommandEnd mismatch: %+v err=%v", decodedEnd, err)
	}

	dropped := DroppedFrame{OutputDropped: 123, LogDropped: 456789}
	decodedDropped, err := DecodeDropped(EncodeDropped(dropped))
	if err != nil || decodedDropped != dropped {
		t.Fatalf("DecodeDropped mismatch: %+v err=%v", decodedDropped, err)
	}

	busy := BusyFrame{Reason: BusyOTAPaused, Sequence: 42}
	decodedBusy, err := DecodeBusy(EncodeBusy(busy))
	if err != nil || decodedBusy != busy {
		t.Fatalf("DecodeBusy mismatch: %+v err=%v", decodedBusy, err)
	}

	parsed, err := ParseFrame(rawEnd)
	if err != nil {
		t.Fatalf("ParseFrame(E) failed: %v", err)
	}
	if got, ok := parsed.(CommandEndFrame); !ok || got != end {
		t.Fatalf("ParseFrame(E) unexpected result: %#v", parsed)
	}
	if _, err = ParseFrame([]byte{FrameOutput}); err == nil {
		t.Fatal("expected ParseFrame on empty O frame to fail")
	}
}
