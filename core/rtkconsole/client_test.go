package rtkconsole

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type mockConsoleServer struct {
	server *httptest.Server
	pub    *ecdsa.PublicKey
	sn     string

	mu               sync.Mutex
	offlineChallenge [ChallengeSize]byte
	offlineActive    bool
	streamFlags      []byte
	heartbeats       atomic.Int32
}

func newMockConsoleServer(t *testing.T, pub *ecdsa.PublicKey, sn string, handler func(*mockConsoleServer, *websocket.Conn)) *mockConsoleServer {
	t.Helper()
	m := &mockConsoleServer{pub: pub, sn: sn}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/console" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		handler(m, conn)
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockConsoleServer) wsHost() string {
	return "ws://" + strings.TrimPrefix(m.server.URL, "http://")
}

func mustWriteBinary(t *testing.T, ctx context.Context, conn *websocket.Conn, payload []byte) {
	t.Helper()
	if err := conn.Write(ctx, websocket.MessageBinary, payload); err != nil {
		t.Fatalf("server write failed: %v", err)
	}
}

func TestClientOnlineExecSplitAndNotices(t *testing.T) {
	priv, err := ParseAdminKeyPEM([]byte(testFirmwarePrivateKeyPEM))
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	fp := PublicKeyFingerprint(&priv.PublicKey)

	srv := newMockConsoleServer(t, &priv.PublicKey, "P2-HIL-01", func(m *mockConsoleServer, conn *websocket.Conn) {
		ctx := context.Background()
		var challenge [ChallengeSize]byte
		_, _ = rand.Read(challenge[:])
		nonceRaw, _ := EncodeNonce(NonceFrame{
			ProtocolVersion: ProtocolVersion,
			Flags:           1, // pubkey_ready=1, offline=0
			TTLSeconds:      15,
			Serial:          m.sn,
			Challenge:       challenge,
		})
		_ = conn.Write(ctx, websocket.MessageBinary, nonceRaw)

		_, frame, readErr := conn.Read(ctx)
		if readErr != nil {
			return
		}
		auth, decErr := DecodeAuth(frame)
		if decErr != nil || auth.Mode != AuthModeOnline || !VerifySignature(m.pub, m.sn, challenge, auth.Signature) {
			failRaw, _ := EncodeAuthResult(AuthResultFrame{Status: AuthBadSig})
			_ = conn.Write(ctx, websocket.MessageBinary, failRaw)
			_ = conn.Close(4401, "bad sig")
			return
		}
		okRaw, _ := EncodeAuthResult(AuthResultFrame{Status: AuthOK, Profile: 1, Fingerprint: fp})
		_ = conn.Write(ctx, websocket.MessageBinary, okRaw)

		for {
			_, msg, err := conn.Read(ctx)
			if err != nil {
				return
			}
			switch msg[0] {
			case FrameStream:
				sf, _ := DecodeStream(msg)
				m.mu.Lock()
				m.streamFlags = append(m.streamFlags, sf.Flags)
				m.mu.Unlock()
			case FrameHeartbeat:
				m.heartbeats.Add(1)
			case FrameCommand:
				cmd, _ := DecodeCommand(msg)
				// 穿插发送 O、L、D、B(OTA_PAUSED)、O、E，验证 O/L 严格分流且 B(5) 不打断 Exec。
				o1, _ := EncodeStreamData(FrameOutput, []byte("part1-"))
				l1, _ := EncodeStreamData(FrameLog, []byte("I (100) app: bg log\n"))
				d1 := EncodeDropped(DroppedFrame{OutputDropped: 12, LogDropped: 345})
				b5 := EncodeBusy(BusyFrame{Reason: BusyOTAPaused, Sequence: 0})
				o2, _ := EncodeStreamData(FrameOutput, []byte(cmd.Command+"\nOK\n"))
				e1, _ := EncodeCommandEnd(CommandEndFrame{Sequence: cmd.Sequence, ReturnCode: 0, Flags: 1})
				for _, f := range [][]byte{o1, l1, d1, b5, o2, e1} {
					_ = conn.Write(ctx, websocket.MessageBinary, f)
				}
			}
		}
	})

	var (
		mu         sync.Mutex
		gotLogs    bytes.Buffer
		gotOutCB   bytes.Buffer
		gotDropO   uint32
		gotDropL   uint32
		gotNotice  byte
		noticeSeen bool
	)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, info, err := dialOnlineKey(ctx, srv.wsHost(), priv, Callbacks{
		OnOutput: func(b []byte) {
			mu.Lock()
			gotOutCB.Write(b)
			mu.Unlock()
		},
		OnLog: func(b []byte) {
			mu.Lock()
			gotLogs.Write(b)
			mu.Unlock()
		},
		OnDropped: func(o, l uint32) {
			mu.Lock()
			gotDropO, gotDropL = o, l
			mu.Unlock()
		},
		OnNotice: func(reason byte, _ uint16) {
			mu.Lock()
			gotNotice = reason
			noticeSeen = true
			mu.Unlock()
		},
	}, 25*time.Millisecond)
	if err != nil {
		t.Fatalf("DialOnline failed: %v", err)
	}
	defer client.Close()

	if info.SN != "P2-HIL-01" || info.Profile != 1 || info.Fingerprint != fp {
		t.Fatalf("unexpected session info: %+v", info)
	}
	if err = client.SetLogStream(ctx, true); err != nil {
		t.Fatalf("SetLogStream(true) failed: %v", err)
	}
	res, err := client.Exec(ctx, "status sys")
	if err != nil {
		t.Fatalf("Exec failed: %v", err)
	}
	wantOut := "part1-status sys\nOK\n"
	if string(res.Output) != wantOut || res.ReturnCode != 0 || !res.Truncated {
		t.Fatalf("unexpected ExecResult: out=%q rc=%d trunc=%v", res.Output, res.ReturnCode, res.Truncated)
	}

	// 等待至少 1 个心跳被服务端收到。
	deadline := time.Now().Add(500 * time.Millisecond)
	for srv.heartbeats.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.heartbeats.Load() == 0 {
		t.Fatal("expected heartbeat frame to be sent")
	}

	mu.Lock()
	defer mu.Unlock()
	if gotOutCB.String() != wantOut {
		t.Fatalf("OnOutput mismatch: %q", gotOutCB.String())
	}
	if gotLogs.String() != "I (100) app: bg log\n" {
		t.Fatalf("OnLog mismatch: %q", gotLogs.String())
	}
	if gotDropO != 12 || gotDropL != 345 {
		t.Fatalf("OnDropped mismatch: o=%d l=%d", gotDropO, gotDropL)
	}
	if !noticeSeen || gotNotice != BusyOTAPaused {
		t.Fatalf("OnNotice mismatch: seen=%v reason=%d", noticeSeen, gotNotice)
	}
}

func TestClientOfflineChallengeAndLoginFlow(t *testing.T) {
	priv, _ := ParseAdminKeyPEM([]byte(testFirmwarePrivateKeyPEM))
	fp := PublicKeyFingerprint(&priv.PublicKey)

	srv := newMockConsoleServer(t, &priv.PublicKey, "P2-OFFLINE-99", func(m *mockConsoleServer, conn *websocket.Conn) {
		ctx := context.Background()
		var online [ChallengeSize]byte
		_, _ = rand.Read(online[:])
		nonceRaw, _ := EncodeNonce(NonceFrame{
			ProtocolVersion: ProtocolVersion,
			Flags:           1,
			TTLSeconds:      15,
			Serial:          m.sn,
			Challenge:       online,
		})
		_ = conn.Write(ctx, websocket.MessageBinary, nonceRaw)

		_, frame, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if frame[0] == FrameOffline {
			m.mu.Lock()
			_, _ = rand.Read(m.offlineChallenge[:])
			m.offlineActive = true
			off := m.offlineChallenge
			m.mu.Unlock()
			offRaw, _ := EncodeNonce(NonceFrame{
				ProtocolVersion: ProtocolVersion,
				Flags:           3, // pubkey_ready=1, offline=1
				TTLSeconds:      300,
				Serial:          m.sn,
				Challenge:       off,
			})
			_ = conn.Write(ctx, websocket.MessageBinary, offRaw)
			_ = conn.Close(websocket.StatusNormalClosure, "offline issued")
			return
		}
		auth, err := DecodeAuth(frame)
		if err != nil || auth.Mode != AuthModeOffline {
			_ = conn.Close(4401, "expected offline auth")
			return
		}
		m.mu.Lock()
		active := m.offlineActive
		off := m.offlineChallenge
		m.offlineActive = false
		m.mu.Unlock()
		if !active || !VerifySignature(m.pub, m.sn, off, auth.Signature) {
			failRaw, _ := EncodeAuthResult(AuthResultFrame{Status: AuthBadSig})
			_ = conn.Write(ctx, websocket.MessageBinary, failRaw)
			_ = conn.Close(4401, "bad offline sig")
			return
		}
		okRaw, _ := EncodeAuthResult(AuthResultFrame{Status: AuthOK, Profile: 1, Fingerprint: fp})
		_ = conn.Write(ctx, websocket.MessageBinary, okRaw)

		_, cmdFrame, err := conn.Read(ctx)
		if err != nil {
			return
		}
		cmd, _ := DecodeCommand(cmdFrame)
		o, _ := EncodeStreamData(FrameOutput, []byte("Web password reset to default\nOK\n"))
		e, _ := EncodeCommandEnd(CommandEndFrame{Sequence: cmd.Sequence, ReturnCode: 0})
		_ = conn.Write(ctx, websocket.MessageBinary, o)
		_ = conn.Write(ctx, websocket.MessageBinary, e)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sn, challenge, ttl, err := RequestOfflineChallenge(ctx, srv.wsHost())
	if err != nil {
		t.Fatalf("RequestOfflineChallenge failed: %v", err)
	}
	if sn != "P2-OFFLINE-99" || ttl != 300 {
		t.Fatalf("unexpected offline challenge: sn=%q ttl=%d", sn, ttl)
	}

	sig, err := SignChallenge(priv, sn, challenge)
	if err != nil {
		t.Fatalf("SignChallenge failed: %v", err)
	}
	client, info, err := DialWithOfflineSignature(ctx, srv.wsHost(), sig, Callbacks{})
	if err != nil {
		t.Fatalf("DialWithOfflineSignature failed: %v", err)
	}
	defer client.Close()

	if info.SN != sn || info.Profile != 1 {
		t.Fatalf("unexpected offline session info: %+v", info)
	}
	res, err := client.Exec(ctx, "factory web-reset")
	if err != nil {
		t.Fatalf("Exec(factory web-reset) failed: %v", err)
	}
	if !strings.Contains(string(res.Output), "Web password reset to default") || res.ReturnCode != 0 {
		t.Fatalf("unexpected web-reset output: %+v", res)
	}
}

func TestClientErrorPaths(t *testing.T) {
	priv, _ := ParseAdminKeyPEM([]byte(testFirmwarePrivateKeyPEM))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Run("SessionBusy", func(t *testing.T) {
		srv := newMockConsoleServer(t, &priv.PublicKey, "SN1", func(_ *mockConsoleServer, conn *websocket.Conn) {
			_ = conn.Write(context.Background(), websocket.MessageBinary, EncodeBusy(BusyFrame{Reason: BusySession}))
			_ = conn.Close(4409, "busy")
		})
		_, _, err := DialOnline(ctx, srv.wsHost(), priv, Callbacks{})
		if err == nil || !strings.Contains(err.Error(), "busy") {
			t.Fatalf("expected busy error, got: %v", err)
		}
	})

	t.Run("Throttled", func(t *testing.T) {
		srv := newMockConsoleServer(t, &priv.PublicKey, "SN1", func(_ *mockConsoleServer, conn *websocket.Conn) {
			raw, _ := EncodeAuthResult(AuthResultFrame{Status: AuthThrottled, RetryAfterSeconds: 30})
			_ = conn.Write(context.Background(), websocket.MessageBinary, raw)
			_ = conn.Close(4429, "throttled")
		})
		_, _, err := DialOnline(ctx, srv.wsHost(), priv, Callbacks{})
		if err == nil || !strings.Contains(err.Error(), "throttled") || !strings.Contains(err.Error(), "30s") {
			t.Fatalf("expected throttled error, got: %v", err)
		}
	})

	t.Run("PubKeyUnavailable", func(t *testing.T) {
		srv := newMockConsoleServer(t, &priv.PublicKey, "SN1", func(_ *mockConsoleServer, conn *websocket.Conn) {
			raw, _ := EncodeNonce(NonceFrame{ProtocolVersion: ProtocolVersion, Flags: 0, TTLSeconds: 15, Serial: "SN1"})
			_ = conn.Write(context.Background(), websocket.MessageBinary, raw)
			_ = conn.Close(4403, "no pubkey")
		})
		_, _, err := DialOnline(ctx, srv.wsHost(), priv, Callbacks{})
		if err == nil || !strings.Contains(err.Error(), "public key is unavailable") {
			t.Fatalf("expected pubkey unavailable error, got: %v", err)
		}
	})

	t.Run("GoingAwayDuringExec", func(t *testing.T) {
		srv := newMockConsoleServer(t, &priv.PublicKey, "SN1", func(_ *mockConsoleServer, conn *websocket.Conn) {
			rawN, _ := EncodeNonce(NonceFrame{ProtocolVersion: ProtocolVersion, Flags: 1, TTLSeconds: 15, Serial: "SN1"})
			_ = conn.Write(context.Background(), websocket.MessageBinary, rawN)
			_, _, _ = conn.Read(context.Background())
			rawK, _ := EncodeAuthResult(AuthResultFrame{Status: AuthOK, Profile: 0})
			_ = conn.Write(context.Background(), websocket.MessageBinary, rawK)
			_, _, _ = conn.Read(context.Background())
			_ = conn.Close(1001, "rebooting")
		})
		client, _, err := DialOnline(ctx, srv.wsHost(), priv, Callbacks{})
		if err != nil {
			t.Fatalf("DialOnline failed: %v", err)
		}
		defer client.Close()
		_, err = client.Exec(ctx, "sys reboot")
		if err == nil || !strings.Contains(err.Error(), "1001") {
			t.Fatalf("expected 1001 close error, got: %v", err)
		}
	})
}
