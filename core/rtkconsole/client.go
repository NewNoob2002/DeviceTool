package rtkconsole

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	defaultHeartbeatInterval = 15 * time.Second
	defaultWriteTimeout      = 5 * time.Second
)

type Callbacks struct {
	OnOutput     func([]byte)
	OnLog        func([]byte)
	OnDropped    func(outputDropped, logDropped uint32)
	OnNotice     func(reason byte, sequence uint16)
	OnDisconnect func(error)
}

type SessionInfo struct {
	SN          string
	Profile     byte
	Fingerprint [8]byte
}

func ProfileName(profile byte) string {
	switch profile {
	case 0:
		return "dev"
	case 1:
		return "prod"
	default:
		return fmt.Sprintf("unknown(%d)", profile)
	}
}

type ExecResult struct {
	Output     []byte
	ReturnCode int32
	Truncated  bool
}

type Client struct {
	conn              *websocket.Conn
	callbacks         Callbacks
	heartbeatInterval time.Duration

	writeMu    sync.Mutex
	execMu     sync.Mutex
	stateMu    sync.Mutex
	closed     chan struct{}
	closeOnce  sync.Once
	closeErr   error
	nextSeq    uint16
	execWaiter *execWaiter
}

func consoleURL(host string) (string, error) {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return "", errors.New("rtkconsole: host is required")
	}
	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return "", fmt.Errorf("rtkconsole: invalid host: %w", err)
		}
		if parsed.Host == "" {
			return "", errors.New("rtkconsole: host is required")
		}
		if parsed.Scheme == "" {
			parsed.Scheme = "ws"
		}
		parsed.Path = "/ws/console"
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return parsed.String(), nil
	}
	return "ws://" + trimmed + "/ws/console", nil
}

func DialOnline(ctx context.Context, host string, key *ecdsa.PrivateKey, callbacks Callbacks) (*Client, SessionInfo, error) {
	return dialOnlineKey(ctx, host, key, callbacks, defaultHeartbeatInterval)
}

func DialOnlineWithKey(ctx context.Context, host string, keyPEM []byte, callbacks Callbacks) (*Client, SessionInfo, error) {
	key, err := ParseAdminKeyPEM(keyPEM)
	if err != nil {
		return nil, SessionInfo{}, err
	}
	return dialOnlineKey(ctx, host, key, callbacks, defaultHeartbeatInterval)
}

func dialOnlineKey(ctx context.Context, host string, key *ecdsa.PrivateKey, callbacks Callbacks, heartbeat time.Duration) (*Client, SessionInfo, error) {
	if key == nil {
		return nil, SessionInfo{}, errors.New("rtkconsole: private key is required")
	}
	conn, err := dialConn(ctx, host)
	if err != nil {
		return nil, SessionInfo{}, err
	}
	nonce, err := readInitialNonce(ctx, conn)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	if nonce.Offline() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, errors.New("rtkconsole: device returned offline challenge during online login")
	}
	if !nonce.PubKeyReady() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, errors.New("rtkconsole: device maintenance public key is unavailable")
	}
	signature, err := SignChallenge(key, nonce.Serial, nonce.Challenge)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	frame, err := EncodeAuth(AuthModeOnline, signature)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	if err = writeFrame(ctx, conn, frame); err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, mapCloseError(err)
	}
	result, err := readAuthResult(ctx, conn)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	if err = authResultError(result); err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	client := newClient(conn, callbacks, heartbeat)
	info := SessionInfo{SN: nonce.Serial, Profile: result.Profile, Fingerprint: result.Fingerprint}
	client.start()
	return client, info, nil
}

func RequestOfflineChallenge(ctx context.Context, host string) (string, [ChallengeSize]byte, uint16, error) {
	var challenge [ChallengeSize]byte
	conn, err := dialConn(ctx, host)
	if err != nil {
		return "", challenge, 0, err
	}
	defer func() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	// 连接建立后设备会先主动下发在线 'N' 帧（或在受限/忙时下发 'K'/'B'）。
	initial, err := readInitialNonce(ctx, conn)
	if err != nil {
		return "", challenge, 0, err
	}
	if !initial.PubKeyReady() {
		return "", challenge, 0, errors.New("rtkconsole: device maintenance public key is unavailable")
	}
	if initial.Offline() {
		return initial.Serial, initial.Challenge, initial.TTLSeconds, nil
	}

	if err = writeFrame(ctx, conn, EncodeOfflineRequest()); err != nil {
		return "", challenge, 0, mapCloseError(err)
	}
	nonce, err := readInitialNonce(ctx, conn)
	if err != nil {
		return "", challenge, 0, err
	}
	if !nonce.PubKeyReady() {
		return "", challenge, 0, errors.New("rtkconsole: device maintenance public key is unavailable")
	}
	if !nonce.Offline() || nonce.TTLSeconds == 0 {
		return "", challenge, 0, errors.New("rtkconsole: device returned an invalid offline challenge")
	}
	return nonce.Serial, nonce.Challenge, nonce.TTLSeconds, nil
}

func DialWithOfflineSignature(ctx context.Context, host string, signature [SignatureSize]byte, callbacks Callbacks) (*Client, SessionInfo, error) {
	return dialWithOfflineSignature(ctx, host, signature, callbacks, defaultHeartbeatInterval)
}

func dialWithOfflineSignature(ctx context.Context, host string, signature [SignatureSize]byte, callbacks Callbacks, heartbeat time.Duration) (*Client, SessionInfo, error) {
	conn, err := dialConn(ctx, host)
	if err != nil {
		return nil, SessionInfo{}, err
	}
	// 重连后忽略新连接自带的在线挑战，但仍读取设备 SN 并确认公钥就绪。
	nonce, err := readInitialNonce(ctx, conn)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	if !nonce.PubKeyReady() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, errors.New("rtkconsole: device maintenance public key is unavailable")
	}
	frame, err := EncodeAuth(AuthModeOffline, signature)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	if err = writeFrame(ctx, conn, frame); err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, mapCloseError(err)
	}
	result, err := readAuthResult(ctx, conn)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	if err = authResultError(result); err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, SessionInfo{}, err
	}
	client := newClient(conn, callbacks, heartbeat)
	info := SessionInfo{SN: nonce.Serial, Profile: result.Profile, Fingerprint: result.Fingerprint}
	client.start()
	return client, info, nil
}

func dialConn(ctx context.Context, host string) (*websocket.Conn, error) {
	endpoint, err := consoleURL(host)
	if err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, endpoint, nil)
	if err != nil {
		return nil, mapCloseError(err)
	}
	return conn, nil
}

func newClient(conn *websocket.Conn, callbacks Callbacks, heartbeat time.Duration) *Client {
	if heartbeat <= 0 {
		heartbeat = defaultHeartbeatInterval
	}
	return &Client{
		conn:              conn,
		callbacks:         callbacks,
		heartbeatInterval: heartbeat,
		closed:            make(chan struct{}),
	}
}

func (c *Client) start() {
	go c.readLoop()
	go c.heartbeatLoop()
}

func (c *Client) writeCtx(ctx context.Context, frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.closed:
		return errors.New("rtkconsole: connection is closed")
	default:
	}
	writeCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		writeCtx, cancel = context.WithTimeout(ctx, defaultWriteTimeout)
		defer cancel()
	}
	return c.conn.Write(writeCtx, websocket.MessageBinary, frame)
}

func (c *Client) heartbeatLoop() {
	ticker := time.NewTicker(c.heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := c.writeCtx(context.Background(), EncodeHeartbeat()); err != nil {
				c.closeWithError(mapCloseError(err))
				return
			}
		case <-c.closed:
			return
		}
	}
}

func (c *Client) readLoop() {
	var loopErr error
	for {
		messageType, frame, err := c.conn.Read(context.Background())
		if err != nil {
			loopErr = mapCloseError(err)
			break
		}
		if messageType != websocket.MessageBinary {
			loopErr = errors.New("rtkconsole: device sent a non-binary frame")
			break
		}
		if len(frame) == 0 {
			loopErr = ErrInvalidFrame
			break
		}
		switch frame[0] {
		case FrameOutput:
			payload, decodeErr := DecodeStreamData(frame, FrameOutput)
			if decodeErr != nil {
				loopErr = decodeErr
				break
			}
			chunk := append([]byte(nil), payload...)
			c.stateMu.Lock()
			waiter := c.execWaiter
			c.stateMu.Unlock()
			if waiter != nil {
				waiter.addOutput(chunk)
			}
			if c.callbacks.OnOutput != nil {
				c.callbacks.OnOutput(chunk)
			}
		case FrameLog:
			payload, decodeErr := DecodeStreamData(frame, FrameLog)
			if decodeErr != nil {
				loopErr = decodeErr
				break
			}
			if c.callbacks.OnLog != nil {
				c.callbacks.OnLog(append([]byte(nil), payload...))
			}
		case FrameDropped:
			dropped, decodeErr := DecodeDropped(frame)
			if decodeErr != nil {
				loopErr = decodeErr
				break
			}
			if c.callbacks.OnDropped != nil {
				c.callbacks.OnDropped(dropped.OutputDropped, dropped.LogDropped)
			}
		case FrameBusy:
			busy, decodeErr := DecodeBusy(frame)
			if decodeErr != nil {
				loopErr = decodeErr
				break
			}
			if c.callbacks.OnNotice != nil {
				c.callbacks.OnNotice(busy.Reason, busy.Sequence)
			}
			// OTA_PAUSED 仅为日志暂停提示，不得中断在途命令或断开会话。
			if busy.Reason != BusyOTAPaused {
				c.signalExecForSequence(busy.Sequence, fmt.Errorf("rtkconsole: device rejected request: %s", BusyReason(busy.Reason)))
			}
		case FrameCommandEnd:
			end, decodeErr := DecodeCommandEnd(frame)
			if decodeErr != nil {
				loopErr = decodeErr
				break
			}
			c.stateMu.Lock()
			waiter := c.execWaiter
			if waiter != nil && waiter.sequence == end.Sequence {
				c.execWaiter = nil
			} else {
				waiter = nil
			}
			c.stateMu.Unlock()
			if waiter != nil {
				waiter.finish(end)
			}
		case FrameNonce, FrameAuthResult:
			loopErr = fmt.Errorf("rtkconsole: unexpected handshake frame 0x%02x", frame[0])
		default:
			loopErr = fmt.Errorf("%w: 0x%02x", ErrFrameType, frame[0])
		}
		if loopErr != nil {
			break
		}
	}
	c.closeWithError(loopErr)
}

type execWaiter struct {
	sequence uint16
	output   []byte
	result   chan ExecResult
	err      chan error
	mu       sync.Mutex
}

func (w *execWaiter) addOutput(data []byte) {
	w.mu.Lock()
	w.output = append(w.output, data...)
	w.mu.Unlock()
}

func (w *execWaiter) finish(end CommandEndFrame) {
	w.mu.Lock()
	output := append([]byte(nil), w.output...)
	w.mu.Unlock()
	w.result <- ExecResult{Output: output, ReturnCode: end.ReturnCode, Truncated: end.Truncated()}
}

func (c *Client) signalExec(err error) {
	c.stateMu.Lock()
	waiter := c.execWaiter
	c.execWaiter = nil
	c.stateMu.Unlock()
	if waiter != nil {
		waiter.err <- err
	}
}

func (c *Client) signalExecForSequence(sequence uint16, err error) {
	c.stateMu.Lock()
	waiter := c.execWaiter
	if waiter != nil && (sequence == 0 || waiter.sequence == sequence) {
		c.execWaiter = nil
	} else {
		waiter = nil
	}
	c.stateMu.Unlock()
	if waiter != nil {
		waiter.err <- err
	}
}

func (c *Client) Exec(ctx context.Context, command string) (ExecResult, error) {
	c.execMu.Lock()
	defer c.execMu.Unlock()

	select {
	case <-c.closed:
		return ExecResult{}, errors.New("rtkconsole: connection is closed")
	default:
	}

	c.stateMu.Lock()
	sequence := c.nextSeq
	c.nextSeq++
	waiter := &execWaiter{sequence: sequence, result: make(chan ExecResult, 1), err: make(chan error, 1)}
	c.execWaiter = waiter
	c.stateMu.Unlock()

	frame, err := EncodeCommand(sequence, command)
	if err != nil {
		c.clearWaiter(waiter)
		return ExecResult{}, err
	}
	if err = c.writeCtx(ctx, frame); err != nil {
		c.clearWaiter(waiter)
		return ExecResult{}, mapCloseError(err)
	}
	select {
	case result := <-waiter.result:
		return result, nil
	case err := <-waiter.err:
		return ExecResult{}, err
	case <-ctx.Done():
		c.clearWaiter(waiter)
		return ExecResult{}, ctx.Err()
	case <-c.closed:
		c.stateMu.Lock()
		err := c.closeErr
		c.stateMu.Unlock()
		if err != nil && !errors.Is(err, io.EOF) {
			return ExecResult{}, err
		}
		return ExecResult{}, errors.New("rtkconsole: connection closed while command was in flight")
	}
}

func (c *Client) clearWaiter(waiter *execWaiter) {
	c.stateMu.Lock()
	if c.execWaiter == waiter {
		c.execWaiter = nil
	}
	c.stateMu.Unlock()
}

func (c *Client) SetLogStream(ctx context.Context, enabled bool) error {
	flags := byte(0)
	if enabled {
		flags = 1
	}
	frame, err := EncodeStream(flags)
	if err != nil {
		return err
	}
	return mapCloseError(c.writeCtx(ctx, frame))
}

func (c *Client) Close() error {
	c.closeWithError(nil)
	return nil
}

func (c *Client) Wait() error {
	<-c.closed
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.closeErr
}

func (c *Client) closeWithError(err error) {
	c.closeOnce.Do(func() {
		if err == nil {
			err = io.EOF
		}
		c.stateMu.Lock()
		c.closeErr = err
		c.stateMu.Unlock()
		close(c.closed)
		_ = c.conn.Close(websocket.StatusNormalClosure, "")
		c.signalExec(err)
		if c.callbacks.OnDisconnect != nil {
			c.callbacks.OnDisconnect(err)
		}
	})
}

func readInitialNonce(ctx context.Context, conn *websocket.Conn) (NonceFrame, error) {
	messageType, frame, err := conn.Read(ctx)
	if err != nil {
		return NonceFrame{}, mapCloseError(err)
	}
	if messageType != websocket.MessageBinary {
		return NonceFrame{}, errors.New("rtkconsole: device sent a non-binary handshake frame")
	}
	if len(frame) == 0 {
		return NonceFrame{}, ErrInvalidFrame
	}
	switch frame[0] {
	case FrameNonce:
		return DecodeNonce(frame)
	case FrameAuthResult:
		result, decodeErr := DecodeAuthResult(frame)
		if decodeErr != nil {
			return NonceFrame{}, decodeErr
		}
		if err = authResultError(result); err != nil {
			return NonceFrame{}, err
		}
		return NonceFrame{}, errors.New("rtkconsole: unexpected auth OK before challenge")
	case FrameBusy:
		busy, decodeErr := DecodeBusy(frame)
		if decodeErr != nil {
			return NonceFrame{}, decodeErr
		}
		return NonceFrame{}, fmt.Errorf("rtkconsole: device rejected connection: %s", BusyReason(busy.Reason))
	default:
		return NonceFrame{}, fmt.Errorf("%w: 0x%02x", ErrFrameType, frame[0])
	}
}

func readAuthResult(ctx context.Context, conn *websocket.Conn) (AuthResultFrame, error) {
	messageType, frame, err := conn.Read(ctx)
	if err != nil {
		return AuthResultFrame{}, mapCloseError(err)
	}
	if messageType != websocket.MessageBinary {
		return AuthResultFrame{}, errors.New("rtkconsole: device sent a non-binary auth result")
	}
	if len(frame) == 0 {
		return AuthResultFrame{}, ErrInvalidFrame
	}
	switch frame[0] {
	case FrameAuthResult:
		return DecodeAuthResult(frame)
	case FrameBusy:
		busy, decodeErr := DecodeBusy(frame)
		if decodeErr != nil {
			return AuthResultFrame{}, decodeErr
		}
		return AuthResultFrame{}, fmt.Errorf("rtkconsole: device rejected authentication: %s", BusyReason(busy.Reason))
	default:
		return AuthResultFrame{}, fmt.Errorf("%w: 0x%02x", ErrFrameType, frame[0])
	}
}

func writeFrame(ctx context.Context, conn *websocket.Conn, frame []byte) error {
	return conn.Write(ctx, websocket.MessageBinary, frame)
}

func authResultError(result AuthResultFrame) error {
	switch result.Status {
	case AuthOK:
		return nil
	case AuthBadSig:
		return errors.New("rtkconsole: authentication failed: bad signature")
	case AuthExpired:
		return errors.New("rtkconsole: authentication failed: challenge expired")
	case AuthThrottled:
		return fmt.Errorf("rtkconsole: authentication throttled, retry after %ds", result.RetryAfterSeconds)
	case AuthDisabled:
		return errors.New("rtkconsole: maintenance authentication is disabled")
	default:
		return fmt.Errorf("rtkconsole: authentication failed with status %d", result.Status)
	}
}

func BusyReason(reason byte) string {
	switch reason {
	case BusySession:
		return "maintenance session busy"
	case BusyInflight:
		return "command already in flight"
	case BusyBadFrame:
		return "bad frame"
	case BusyUnauth:
		return "not authenticated"
	case BusyOTAPaused:
		return "OTA is active and log streaming is paused"
	default:
		return fmt.Sprintf("reason %d", reason)
	}
}

func mapCloseError(err error) error {
	if err == nil {
		return nil
	}
	var closeErr websocket.CloseError
	if errors.As(err, &closeErr) {
		switch closeErr.Code {
		case 4401:
			return errors.New("rtkconsole: device closed connection: authentication expired or failed (4401)")
		case 4403:
			return errors.New("rtkconsole: device closed connection: maintenance authentication unavailable (4403)")
		case 4409:
			return errors.New("rtkconsole: device closed connection: another maintenance session is active (4409)")
		case 4429:
			return errors.New("rtkconsole: device closed connection: authentication rate limited (4429)")
		case 1001:
			return errors.New("rtkconsole: device is leaving Wi-Fi mode or restarting (1001)")
		}
	}
	return err
}
