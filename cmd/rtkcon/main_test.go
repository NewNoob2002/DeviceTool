package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"devicetool/core/rtkconsole"

	"github.com/coder/websocket"
)

const testPrivateKeyPEM = "-----BEGIN EC PRIVATE KEY-----\n" +
	"MHcCAQEEIFCrRUhZ8hhI6GtHxbsZjYEc8ON2Q55mEM8zmNvQ/fP/oAoGCCqGSM49\n" +
	"AwEHoUQDQgAEAyjJ5UrLJrg1jQW4Cb13mMYxIOgqJM87V8z7xzn1GFjXOmLf02Qk\n" +
	"mGxsAoWNUTPv2hM1A0QUUYA8dwk+KtkUJQ==\n" +
	"-----END EC PRIVATE KEY-----\n"

func writeTestKeyFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "admin.pem")
	if err := os.WriteFile(path, []byte(testPrivateKeyPEM), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return path
}

func startMockDevice(t *testing.T, sn string) (*httptest.Server, *[]byte) {
	t.Helper()
	priv, err := rtkconsole.ParseAdminKeyPEM([]byte(testPrivateKeyPEM))
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	fp := rtkconsole.PublicKeyFingerprint(&priv.PublicKey)

	var (
		mu               sync.Mutex
		offlineChallenge [rtkconsole.ChallengeSize]byte
		offlineActive    bool
		streamEvents     []byte
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/console" {
			http.NotFound(w, r)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx := context.Background()
		var online [rtkconsole.ChallengeSize]byte
		_, _ = rand.Read(online[:])
		rawN, _ := rtkconsole.EncodeNonce(rtkconsole.NonceFrame{
			ProtocolVersion: rtkconsole.ProtocolVersion,
			Flags:           1,
			TTLSeconds:      15,
			Serial:          sn,
			Challenge:       online,
		})
		_ = conn.Write(ctx, websocket.MessageBinary, rawN)

		_, first, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if first[0] == rtkconsole.FrameOffline {
			mu.Lock()
			_, _ = rand.Read(offlineChallenge[:])
			offlineActive = true
			off := offlineChallenge
			mu.Unlock()
			offN, _ := rtkconsole.EncodeNonce(rtkconsole.NonceFrame{
				ProtocolVersion: rtkconsole.ProtocolVersion,
				Flags:           3,
				TTLSeconds:      300,
				Serial:          sn,
				Challenge:       off,
			})
			_ = conn.Write(ctx, websocket.MessageBinary, offN)
			_ = conn.Close(websocket.StatusNormalClosure, "offline")
			return
		}

		auth, err := rtkconsole.DecodeAuth(first)
		if err != nil {
			_ = conn.Close(4401, "bad auth")
			return
		}
		valid := false
		if auth.Mode == rtkconsole.AuthModeOnline {
			valid = rtkconsole.VerifySignature(&priv.PublicKey, sn, online, auth.Signature)
		} else {
			mu.Lock()
			if offlineActive {
				valid = rtkconsole.VerifySignature(&priv.PublicKey, sn, offlineChallenge, auth.Signature)
				offlineActive = false
			}
			mu.Unlock()
		}
		if !valid {
			failK, _ := rtkconsole.EncodeAuthResult(rtkconsole.AuthResultFrame{Status: rtkconsole.AuthBadSig})
			_ = conn.Write(ctx, websocket.MessageBinary, failK)
			_ = conn.Close(4401, "bad sig")
			return
		}
		okK, _ := rtkconsole.EncodeAuthResult(rtkconsole.AuthResultFrame{Status: rtkconsole.AuthOK, Profile: 1, Fingerprint: fp})
		_ = conn.Write(ctx, websocket.MessageBinary, okK)

		for {
			_, msg, err := conn.Read(ctx)
			if err != nil {
				return
			}
			switch msg[0] {
			case rtkconsole.FrameStream:
				sf, _ := rtkconsole.DecodeStream(msg)
				mu.Lock()
				streamEvents = append(streamEvents, sf.Flags)
				mu.Unlock()
				if sf.Flags == 1 {
					logF, _ := rtkconsole.EncodeStreamData(rtkconsole.FrameLog, []byte("I (10) bg: hello log\n"))
					_ = conn.Write(ctx, websocket.MessageBinary, logF)
				}
			case rtkconsole.FrameCommand:
				cmd, _ := rtkconsole.DecodeCommand(msg)
				var out []byte
				var rc int32
				switch cmd.Command {
				case "status sys":
					out = []byte("uptime=123\nOK\n")
				case "fail cmd":
					out = []byte("ERR bad_arg\n")
					rc = 7
				case "factory web-reset":
					out = []byte("Web password reset to default\nOK\n")
				default:
					out = []byte("OK\n")
				}
				oFrame, _ := rtkconsole.EncodeStreamData(rtkconsole.FrameOutput, out)
				eFrame, _ := rtkconsole.EncodeCommandEnd(rtkconsole.CommandEndFrame{Sequence: cmd.Sequence, ReturnCode: rc})
				_ = conn.Write(ctx, websocket.MessageBinary, oFrame)
				_ = conn.Write(ctx, websocket.MessageBinary, eFrame)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &streamEvents
}

func TestRTKConExecAndReturnCodes(t *testing.T) {
	srv, _ := startMockDevice(t, "P2-CLI-01")
	keyFile := writeTestKeyFile(t)
	wsHost := "ws://" + strings.TrimPrefix(srv.URL, "http://")

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"exec", "--host", wsHost, "--key", keyFile, "status sys"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exec status sys failed: code=%d stderr=%s", code, stderr.String())
	}
	if stdout.String() != "uptime=123\nOK\n" {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run(context.Background(), []string{"exec", "--host", wsHost, "--key", keyFile, "fail", "cmd"}, strings.NewReader(""), &stdout, &stderr)
	if code != 7 {
		t.Fatalf("expected exit code 7, got %d (stderr=%s)", code, stderr.String())
	}
	if stdout.String() != "ERR bad_arg\n" {
		t.Fatalf("unexpected failure stdout: %q", stdout.String())
	}
}

func TestRTKConOfflineChallengeSignAndExec(t *testing.T) {
	srv, _ := startMockDevice(t, "P2-OFF-01")
	keyFile := writeTestKeyFile(t)
	wsHost := "ws://" + strings.TrimPrefix(srv.URL, "http://")

	var chalOut, chalErr bytes.Buffer
	if code := run(context.Background(), []string{"challenge", "--host", wsHost}, strings.NewReader(""), &chalOut, &chalErr); code != 0 {
		t.Fatalf("challenge failed: code=%d stderr=%s", code, chalErr.String())
	}
	var sn, challengeHex string
	for _, line := range strings.Split(strings.TrimSpace(chalOut.String()), "\n") {
		if strings.HasPrefix(line, "SN=") {
			sn = strings.TrimPrefix(line, "SN=")
		} else if strings.HasPrefix(line, "CHALLENGE=") {
			challengeHex = strings.TrimPrefix(line, "CHALLENGE=")
		}
	}
	if sn != "P2-OFF-01" || len(challengeHex) != 64 {
		t.Fatalf("unexpected challenge output: %q", chalOut.String())
	}

	var signOut, signErr bytes.Buffer
	if code := run(context.Background(), []string{"sign", "--sn", sn, "--challenge", challengeHex, "--key", keyFile}, strings.NewReader(""), &signOut, &signErr); code != 0 {
		t.Fatalf("sign failed: code=%d stderr=%s", code, signErr.String())
	}
	sigHex := strings.TrimSpace(signOut.String())
	if len(sigHex) != 128 {
		t.Fatalf("expected 128-hex signature, got %q", sigHex)
	}

	var execOut, execErr bytes.Buffer
	if code := run(context.Background(), []string{"exec", "--host", wsHost, "--sig", sigHex, "factory web-reset"}, strings.NewReader(""), &execOut, &execErr); code != 0 {
		t.Fatalf("offline exec failed: code=%d stderr=%s", code, execErr.String())
	}
	if !strings.Contains(execOut.String(), "Web password reset to default") {
		t.Fatalf("unexpected web-reset output: %q", execOut.String())
	}
}

func TestRTKConShellAndLogFile(t *testing.T) {
	srv, _ := startMockDevice(t, "P2-SH-01")
	keyFile := writeTestKeyFile(t)
	wsHost := "ws://" + strings.TrimPrefix(srv.URL, "http://")
	logPath := filepath.Join(t.TempDir(), "session.log")

	input := strings.NewReader(":status\nstatus sys\n:log off\n:log on\n:quit\n")
	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	code := run(ctx, []string{"shell", "--host", wsHost, "--key", keyFile, "--no-reconnect", "--log-file", logPath}, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("shell failed: code=%d stderr=%s", code, stderr.String())
	}
	if stdout.String() != "uptime=123\nOK\n" {
		t.Fatalf("unexpected shell stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "connected sn=P2-SH-01 profile=prod") {
		t.Fatalf("expected session banner in stderr, got: %s", stderr.String())
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	logText := string(logBytes)
	if !strings.Contains(logText, "[O] uptime=123") || !strings.Contains(logText, "[L] I (10) bg: hello log") {
		t.Fatalf("expected both [O] and [L] entries in log file, got:\n%s", logText)
	}
}
