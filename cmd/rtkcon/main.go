package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"devicetool/core/rtkconsole"
)

const (
	defaultHost    = "192.168.10.12"
	defaultTimeout = 30 * time.Second
)

type authFlags struct {
	host    string
	keyPath string
	offline bool
	sigHex  string
}

type authSource struct {
	key       *ecdsa.PrivateKey
	offline   bool
	signature [rtkconsole.SignatureSize]byte
	hasSig    bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "shell":
		return runShell(ctx, args[1:], stdin, stdout, stderr)
	case "exec":
		return runExec(ctx, args[1:], stdin, stdout, stderr)
	case "tail":
		return runTail(ctx, args[1:], stdin, stdout, stderr)
	case "challenge":
		return runChallenge(ctx, args[1:], stdout, stderr)
	case "sign":
		return runSign(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "rtkcon: unknown subcommand %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: rtkcon <subcommand> [options]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Subcommands:")
	fmt.Fprintln(w, "  shell       Interactive maintenance console (supports :log on|off, :status, :help, :quit)")
	fmt.Fprintln(w, "  exec        Execute a single command, print O-channel output to stdout, and exit with device rc")
	fmt.Fprintln(w, "  tail        Stream device L-channel async logs to stdout")
	fmt.Fprintln(w, "  challenge   Request a 300s offline challenge for remote signing")
	fmt.Fprintln(w, "  sign        Sign an offline challenge using an ECDSA P-256 admin private key PEM")
}

func bindAuthFlags(fs *flag.FlagSet, af *authFlags) {
	fs.StringVar(&af.host, "host", defaultHost, "device host or ws:// URL")
	fs.StringVar(&af.keyPath, "key", "", "ECDSA P-256 admin private key PEM path (or RTK_MAINT_KEY env)")
	fs.BoolVar(&af.offline, "offline", false, "use interactive 300s offline challenge-response login")
	fs.StringVar(&af.sigHex, "sig", "", "128-char hex offline signature (skips challenge request)")
}

func loadAuthSource(af authFlags) (authSource, error) {
	if af.sigHex != "" {
		sig, err := rtkconsole.DecodeSignatureHex(strings.TrimSpace(af.sigHex))
		if err != nil {
			return authSource{}, err
		}
		return authSource{offline: true, signature: sig, hasSig: true}, nil
	}
	if af.offline {
		return authSource{offline: true}, nil
	}
	keyPath := strings.TrimSpace(af.keyPath)
	if keyPath == "" {
		keyPath = strings.TrimSpace(os.Getenv("RTK_MAINT_KEY"))
	}
	if keyPath == "" {
		return authSource{}, errors.New("either --key <admin.pem> (or RTK_MAINT_KEY), --offline, or --sig <hex> is required")
	}
	pemBytes, err := os.ReadFile(keyPath)
	if err != nil {
		return authSource{}, fmt.Errorf("read private key %q: %w", keyPath, err)
	}
	key, err := rtkconsole.ParseAdminKeyPEM(pemBytes)
	if err != nil {
		return authSource{}, err
	}
	return authSource{key: key}, nil
}

func dialConsole(ctx context.Context, host string, auth authSource, callbacks rtkconsole.Callbacks, stdin io.Reader, stderr io.Writer) (*rtkconsole.Client, rtkconsole.SessionInfo, error) {
	if auth.key != nil {
		return rtkconsole.DialOnline(ctx, host, auth.key, callbacks)
	}
	var sig [rtkconsole.SignatureSize]byte
	if auth.hasSig {
		sig = auth.signature
	} else {
		sn, challenge, ttl, err := rtkconsole.RequestOfflineChallenge(ctx, host)
		if err != nil {
			return nil, rtkconsole.SessionInfo{}, err
		}
		challengeHex := rtkconsole.EncodeChallengeHex(challenge)
		fmt.Fprintf(stderr, "[rtkcon] offline challenge issued (TTL=%ds)\n", ttl)
		fmt.Fprintf(stderr, "  SN:        %s\n", sn)
		fmt.Fprintf(stderr, "  Challenge: %s\n", challengeHex)
		fmt.Fprintf(stderr, "  Sign cmd:  rtkcon sign --sn %s --challenge %s --key <admin.pem>\n", sn, challengeHex)
		fmt.Fprint(stderr, "Paste 128-hex signature: ")

		reader := bufio.NewReader(stdin)
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, rtkconsole.SessionInfo{}, fmt.Errorf("read signature: %w", err)
		}
		sig, err = rtkconsole.DecodeSignatureHex(strings.TrimSpace(line))
		if err != nil {
			return nil, rtkconsole.SessionInfo{}, err
		}
	}
	return rtkconsole.DialWithOfflineSignature(ctx, host, sig, callbacks)
}

func runSign(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var sn, challengeHex, keyPath string
	fs.StringVar(&sn, "sn", "", "device serial number")
	fs.StringVar(&challengeHex, "challenge", "", "64-char hex challenge")
	fs.StringVar(&keyPath, "key", "", "ECDSA P-256 admin private key PEM path (or RTK_MAINT_KEY env)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if keyPath == "" {
		keyPath = strings.TrimSpace(os.Getenv("RTK_MAINT_KEY"))
	}
	if sn == "" || challengeHex == "" || keyPath == "" {
		fmt.Fprintln(stderr, "rtkcon sign: --sn, --challenge, and --key are required")
		return 2
	}
	challenge, err := rtkconsole.DecodeChallengeHex(strings.TrimSpace(challengeHex))
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon sign: %v\n", err)
		return 2
	}
	pemBytes, err := os.ReadFile(keyPath)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon sign: read key: %v\n", err)
		return 1
	}
	key, err := rtkconsole.ParseAdminKeyPEM(pemBytes)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon sign: %v\n", err)
		return 1
	}
	sig, err := rtkconsole.SignChallenge(key, sn, challenge)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon sign: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, rtkconsole.EncodeSignatureHex(sig))
	return 0
}

func runChallenge(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("challenge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var host string
	var timeout time.Duration
	fs.StringVar(&host, "host", defaultHost, "device host or ws:// URL")
	fs.DurationVar(&timeout, "timeout", 10*time.Second, "request timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sn, challenge, ttl, err := rtkconsole.RequestOfflineChallenge(reqCtx, host)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon challenge: %v\n", err)
		return 1
	}
	challengeHex := rtkconsole.EncodeChallengeHex(challenge)
	fmt.Fprintf(stdout, "SN=%s\nCHALLENGE=%s\nTTL=%d\n", sn, challengeHex, ttl)
	fmt.Fprintf(stderr, "Sign cmd: rtkcon sign --sn %s --challenge %s --key <admin.pem>\n", sn, challengeHex)
	return 0
}

func runExec(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var af authFlags
	var timeout time.Duration
	bindAuthFlags(fs, &af)
	fs.DurationVar(&timeout, "timeout", defaultTimeout, "connect and command execution timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cmdLine := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if cmdLine == "" {
		fmt.Fprintln(stderr, "rtkcon exec: command argument is required")
		return 2
	}
	auth, err := loadAuthSource(af)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon exec: %v\n", err)
		return 2
	}

	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var ioMu sync.Mutex
	callbacks := rtkconsole.Callbacks{
		OnOutput: func(chunk []byte) {
			ioMu.Lock()
			_, _ = stdout.Write(chunk)
			ioMu.Unlock()
		},
		OnDropped: func(oDrop, lDrop uint32) {
			ioMu.Lock()
			fmt.Fprintf(stderr, "[rtkcon] warning: dropped bytes output=%d log=%d\n", oDrop, lDrop)
			ioMu.Unlock()
		},
		OnNotice: func(reason byte, _ uint16) {
			if reason == rtkconsole.BusyOTAPaused {
				ioMu.Lock()
				fmt.Fprintln(stderr, "[rtkcon] notice: OTA active, async log stream paused")
				ioMu.Unlock()
			}
		},
	}

	client, _, err := dialConsole(execCtx, af.host, auth, callbacks, stdin, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon exec: %v\n", err)
		return 1
	}
	defer client.Close()

	res, err := client.Exec(execCtx, cmdLine)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon exec: %v\n", err)
		return 1
	}
	if res.Truncated {
		ioMu.Lock()
		fmt.Fprintln(stderr, "[rtkcon] warning: command output was truncated by device backpressure")
		ioMu.Unlock()
	}
	if res.ReturnCode == 0 {
		return 0
	}
	if res.ReturnCode > 0 && res.ReturnCode <= 125 {
		return int(res.ReturnCode)
	}
	ioMu.Lock()
	fmt.Fprintf(stderr, "[rtkcon] command exited with rc=%d\n", res.ReturnCode)
	ioMu.Unlock()
	return 1
}

func runTail(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tail", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var af authFlags
	var logFile string
	var noReconnect bool
	bindAuthFlags(fs, &af)
	fs.StringVar(&logFile, "log-file", "", "append timestamped logs to file")
	fs.BoolVar(&noReconnect, "no-reconnect", false, "disable automatic reconnect")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	auth, err := loadAuthSource(af)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon tail: %v\n", err)
		return 2
	}

	var tee *logTee
	if logFile != "" {
		tee, err = openLogTee(logFile)
		if err != nil {
			fmt.Fprintf(stderr, "rtkcon tail: %v\n", err)
			return 1
		}
		defer tee.Close()
	}

	var ioMu sync.Mutex
	backoff := time.Second
	canReconnect := auth.key != nil && !noReconnect

	for {
		callbacks := rtkconsole.Callbacks{
			OnLog: func(chunk []byte) {
				ioMu.Lock()
				_, _ = stdout.Write(chunk)
				ioMu.Unlock()
				if tee != nil {
					tee.Write("L", chunk)
				}
			},
			OnDropped: func(oDrop, lDrop uint32) {
				ioMu.Lock()
				fmt.Fprintf(stderr, "[rtkcon] warning: dropped bytes output=%d log=%d\n", oDrop, lDrop)
				ioMu.Unlock()
			},
			OnNotice: func(reason byte, _ uint16) {
				ioMu.Lock()
				fmt.Fprintf(stderr, "[rtkcon] notice: %s\n", rtkconsole.BusyReason(reason))
				ioMu.Unlock()
			},
		}

		dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		client, info, dialErr := dialConsole(dialCtx, af.host, auth, callbacks, stdin, stderr)
		cancel()
		if dialErr != nil {
			if ctx.Err() != nil {
				return 0
			}
			if !canReconnect {
				fmt.Fprintf(stderr, "rtkcon tail: %v\n", dialErr)
				return 1
			}
			fmt.Fprintf(stderr, "[rtkcon] connect failed (%v), retrying in %s...\n", dialErr, backoff)
			if !sleepContext(ctx, backoff) {
				return 0
			}
			backoff = nextBackoff(backoff)
			continue
		}
		backoff = time.Second
		fmt.Fprintf(stderr, "[rtkcon] tailing sn=%s profile=%s fp=%s\n",
			info.SN, rtkconsole.ProfileName(info.Profile), hex.EncodeToString(info.Fingerprint[:]))

		streamCtx, streamCancel := context.WithTimeout(ctx, 5*time.Second)
		streamErr := client.SetLogStream(streamCtx, true)
		streamCancel()
		if streamErr != nil {
			_ = client.Close()
			if !canReconnect {
				fmt.Fprintf(stderr, "rtkcon tail: enable log stream: %v\n", streamErr)
				return 1
			}
			continue
		}

		waitDone := make(chan error, 1)
		go func() {
			waitDone <- client.Wait()
		}()

		select {
		case <-ctx.Done():
			_ = client.Close()
			<-waitDone
			return 0
		case waitErr := <-waitDone:
			if !canReconnect {
				if waitErr != nil && !errors.Is(waitErr, io.EOF) {
					fmt.Fprintf(stderr, "[rtkcon] disconnected: %v\n", waitErr)
					return 1
				}
				return 0
			}
			fmt.Fprintf(stderr, "[rtkcon] disconnected (%v), reconnecting in %s...\n", waitErr, backoff)
			if !sleepContext(ctx, backoff) {
				return 0
			}
			backoff = nextBackoff(backoff)
		}
	}
}

type shellState struct {
	mu         sync.Mutex
	client     *rtkconsole.Client
	info       rtkconsole.SessionInfo
	logEnabled bool
}

func (s *shellState) get() (*rtkconsole.Client, rtkconsole.SessionInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client, s.info, s.logEnabled
}

func (s *shellState) setClient(c *rtkconsole.Client, info rtkconsole.SessionInfo) {
	s.mu.Lock()
	s.client = c
	s.info = info
	s.mu.Unlock()
}

func (s *shellState) clearClient(c *rtkconsole.Client) {
	s.mu.Lock()
	if s.client == c {
		s.client = nil
	}
	s.mu.Unlock()
}

func (s *shellState) setLogEnabled(enabled bool) {
	s.mu.Lock()
	s.logEnabled = enabled
	s.mu.Unlock()
}

func runShell(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("shell", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var af authFlags
	var noLog bool
	var logFile string
	var noReconnect bool
	var timeout time.Duration
	bindAuthFlags(fs, &af)
	fs.BoolVar(&noLog, "no-log", false, "start with async L log stream disabled")
	fs.StringVar(&logFile, "log-file", "", "append timestamped O/L output to file")
	fs.BoolVar(&noReconnect, "no-reconnect", false, "disable automatic reconnect")
	fs.DurationVar(&timeout, "timeout", defaultTimeout, "per-command execution timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	auth, err := loadAuthSource(af)
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon shell: %v\n", err)
		return 2
	}

	var tee *logTee
	if logFile != "" {
		tee, err = openLogTee(logFile)
		if err != nil {
			fmt.Fprintf(stderr, "rtkcon shell: %v\n", err)
			return 1
		}
		defer tee.Close()
	}

	shellCtx, cancelShell := context.WithCancel(ctx)
	defer cancelShell()

	var ioMu sync.Mutex
	state := &shellState{logEnabled: !noLog}
	disconnectCh := make(chan struct{}, 1)

	makeCallbacks := func() rtkconsole.Callbacks {
		return rtkconsole.Callbacks{
			OnOutput: func(chunk []byte) {
				ioMu.Lock()
				_, _ = stdout.Write(chunk)
				ioMu.Unlock()
				if tee != nil {
					tee.Write("O", chunk)
				}
			},
			OnLog: func(chunk []byte) {
				ioMu.Lock()
				writePrefixedLog(stderr, chunk)
				ioMu.Unlock()
				if tee != nil {
					tee.Write("L", chunk)
				}
			},
			OnDropped: func(oDrop, lDrop uint32) {
				ioMu.Lock()
				fmt.Fprintf(stderr, "[rtkcon] warning: dropped bytes output=%d log=%d\n", oDrop, lDrop)
				ioMu.Unlock()
			},
			OnNotice: func(reason byte, _ uint16) {
				ioMu.Lock()
				fmt.Fprintf(stderr, "[rtkcon] notice: %s\n", rtkconsole.BusyReason(reason))
				ioMu.Unlock()
			},
			OnDisconnect: func(err error) {
				if shellCtx.Err() == nil {
					ioMu.Lock()
					fmt.Fprintf(stderr, "[rtkcon] disconnected: %v\n", err)
					ioMu.Unlock()
					select {
					case disconnectCh <- struct{}{}:
					default:
					}
				}
			},
		}
	}

	dialCtx, dialCancel := context.WithTimeout(shellCtx, 10*time.Second)
	client, info, err := dialConsole(dialCtx, af.host, auth, makeCallbacks(), stdin, stderr)
	dialCancel()
	if err != nil {
		fmt.Fprintf(stderr, "rtkcon shell: %v\n", err)
		return 1
	}
	state.setClient(client, info)

	ioMu.Lock()
	fmt.Fprintf(stderr, "[rtkcon] connected sn=%s profile=%s fp=%s (type :help for local commands)\n",
		info.SN, rtkconsole.ProfileName(info.Profile), hex.EncodeToString(info.Fingerprint[:]))
	ioMu.Unlock()

	if !noLog {
		sCtx, sCancel := context.WithTimeout(shellCtx, 5*time.Second)
		if err = client.SetLogStream(sCtx, true); err != nil {
			ioMu.Lock()
			fmt.Fprintf(stderr, "[rtkcon] warning: failed to enable log stream: %v\n", err)
			ioMu.Unlock()
		}
		sCancel()
	}

	if auth.key != nil && !noReconnect {
		go func() {
			backoff := time.Second
			for {
				select {
				case <-shellCtx.Done():
					return
				case <-disconnectCh:
				}
				oldClient, _, _ := state.get()
				if oldClient != nil {
					state.clearClient(oldClient)
				}
				backoff = time.Second
				for shellCtx.Err() == nil {
					ioMu.Lock()
					fmt.Fprintf(stderr, "[rtkcon] reconnecting in %s...\n", backoff)
					ioMu.Unlock()
					if !sleepContext(shellCtx, backoff) {
						return
					}
					rCtx, rCancel := context.WithTimeout(shellCtx, 10*time.Second)
					nextClient, nextInfo, rErr := rtkconsole.DialOnline(rCtx, af.host, auth.key, makeCallbacks())
					rCancel()
					if rErr != nil {
						backoff = nextBackoff(backoff)
						continue
					}
					state.setClient(nextClient, nextInfo)
					_, _, wantLog := state.get()
					if wantLog {
						sCtx, sCancel := context.WithTimeout(shellCtx, 5*time.Second)
						_ = nextClient.SetLogStream(sCtx, true)
						sCancel()
					}
					ioMu.Lock()
					fmt.Fprintf(stderr, "[rtkcon] reconnected sn=%s profile=%s\n",
						nextInfo.SN, rtkconsole.ProfileName(nextInfo.Profile))
					ioMu.Unlock()
					break
				}
			}
		}()
	}

	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 1024), 4096)
	for scanner.Scan() {
		if shellCtx.Err() != nil {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, ":") {
			if handleLocalCommand(shellCtx, line, state, &ioMu, stderr) {
				break
			}
			continue
		}
		activeClient, _, _ := state.get()
		if activeClient == nil {
			ioMu.Lock()
			fmt.Fprintln(stderr, "[rtkcon] not connected (waiting for reconnect)")
			ioMu.Unlock()
			continue
		}
		cmdCtx, cmdCancel := context.WithTimeout(shellCtx, timeout)
		res, execErr := activeClient.Exec(cmdCtx, line)
		cmdCancel()
		if execErr != nil {
			ioMu.Lock()
			fmt.Fprintf(stderr, "[rtkcon] exec error: %v\n", execErr)
			ioMu.Unlock()
			continue
		}
		if res.Truncated {
			ioMu.Lock()
			fmt.Fprintln(stderr, "[rtkcon] warning: command output was truncated")
			ioMu.Unlock()
		}
		if res.ReturnCode != 0 {
			ioMu.Lock()
			fmt.Fprintf(stderr, "[rtkcon] rc=%d\n", res.ReturnCode)
			ioMu.Unlock()
		}
	}

	cancelShell()
	activeClient, _, _ := state.get()
	if activeClient != nil {
		_ = activeClient.Close()
	}
	return 0
}

func handleLocalCommand(ctx context.Context, line string, state *shellState, ioMu *sync.Mutex, stderr io.Writer) bool {
	fields := strings.Fields(line)
	switch fields[0] {
	case ":quit", ":exit":
		return true
	case ":help":
		ioMu.Lock()
		fmt.Fprintln(stderr, "Local commands:")
		fmt.Fprintln(stderr, "  :log on|off   Enable or disable async L log stream")
		fmt.Fprintln(stderr, "  :status       Show current maintenance session info")
		fmt.Fprintln(stderr, "  :help         Show this help")
		fmt.Fprintln(stderr, "  :quit         Close session and exit")
		ioMu.Unlock()
	case ":status":
		c, info, logOn := state.get()
		ioMu.Lock()
		if c == nil {
			fmt.Fprintf(stderr, "[rtkcon] status=disconnected log=%v\n", logOn)
		} else {
			fmt.Fprintf(stderr, "[rtkcon] status=connected sn=%s profile=%s fp=%s log=%v\n",
				info.SN, rtkconsole.ProfileName(info.Profile), hex.EncodeToString(info.Fingerprint[:]), logOn)
		}
		ioMu.Unlock()
	case ":log":
		if len(fields) != 2 || (fields[1] != "on" && fields[1] != "off") {
			ioMu.Lock()
			fmt.Fprintln(stderr, "[rtkcon] usage: :log on|off")
			ioMu.Unlock()
			return false
		}
		enable := fields[1] == "on"
		state.setLogEnabled(enable)
		c, _, _ := state.get()
		if c == nil {
			ioMu.Lock()
			fmt.Fprintf(stderr, "[rtkcon] log stream will be %s after reconnect\n", fields[1])
			ioMu.Unlock()
			return false
		}
		sCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := c.SetLogStream(sCtx, enable)
		cancel()
		ioMu.Lock()
		if err != nil {
			fmt.Fprintf(stderr, "[rtkcon] set log stream failed: %v\n", err)
		} else {
			fmt.Fprintf(stderr, "[rtkcon] log stream %s\n", fields[1])
		}
		ioMu.Unlock()
	default:
		ioMu.Lock()
		fmt.Fprintf(stderr, "[rtkcon] unknown local command %q (try :help)\n", fields[0])
		ioMu.Unlock()
	}
	return false
}

func writePrefixedLog(w io.Writer, chunk []byte) {
	lines := bytes.Split(chunk, []byte{'\n'})
	for i, part := range lines {
		if i == len(lines)-1 && len(part) == 0 {
			break
		}
		_, _ = fmt.Fprintf(w, "[LOG] %s\n", part)
	}
}

func nextBackoff(current time.Duration) time.Duration {
	next := current * 2
	if next > 10*time.Second {
		return 10 * time.Second
	}
	return next
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type logTee struct {
	mu   sync.Mutex
	file *os.File
	bufs map[string][]byte
}

func openLogTee(path string) (*logTee, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open log file %q: %w", path, err)
	}
	return &logTee{file: f, bufs: make(map[string][]byte)}, nil
}

func (l *logTee) Write(tag string, data []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	buf := append(l.bufs[tag], data...)
	for {
		idx := bytes.IndexByte(buf, '\n')
		if idx < 0 {
			break
		}
		line := bytes.TrimSuffix(buf[:idx], []byte{'\r'})
		ts := time.Now().Format("2006-01-02T15:04:05.000")
		_, _ = fmt.Fprintf(l.file, "%s [%s] %s\n", ts, tag, line)
		buf = buf[idx+1:]
	}
	l.bufs[tag] = buf
}

func (l *logTee) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	ts := time.Now().Format("2006-01-02T15:04:05.000")
	for tag, rem := range l.bufs {
		if len(rem) > 0 {
			_, _ = fmt.Fprintf(l.file, "%s [%s] %s\n", ts, tag, bytes.TrimSuffix(rem, []byte{'\r'}))
		}
	}
	return l.file.Close()
}
