package core

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"devicetool/core/image"
	"devicetool/core/product"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/protocol/fwup"
	"devicetool/core/rtcm"
	"devicetool/core/session"
	"devicetool/core/transport"
)

var (
	// ErrRecordingActive 表示已有正在进行的 RTCM 原始流录制。
	ErrRecordingActive = errors.New("core: RTCM recording already active")
	// ErrRecordingInactive 表示当前未在录制 RTCM 原始流。
	ErrRecordingInactive = errors.New("core: RTCM recording not active")
)

// RTCMRecordingStats 描述当前或刚刚结束的 RTCM 原始流录制状态。
type RTCMRecordingStats struct {
	Active       bool
	BytesWritten uint64
	StartedAt    time.Time
	Error        string
}

// TelemetryState 记录最近一次从遥测（TLV 0x01 / 0x40）或日志事件观测到的设备运行时间与固件事件丢弃计数。
type TelemetryState struct {
	UptimeMs                       uint32
	HasUptime                      bool
	DebugEventsDropped             uint32
	DebugEventsDroppedSinceConnect uint32
	HasDebugEventsDropped          bool
	UpdatedAt                      time.Time
}

// Event 承载设备 DBG1 事件、安装进度或被动接收状态变化。数据按只读使用。
type Event struct {
	Debug          *dbg1.Event
	Upgrade        *session.InstallProgress
	PassiveReceive *bool // nil 表示该事件与被动接收无关
	ReceiveError   string
}

// Subscription 提供有界事件队列。慢消费者可以调用 Dropped 查看丢弃数量。
type Subscription struct {
	Events  <-chan Event
	ch      chan Event
	stop    func() bool
	cancel  func()
	dropped atomic.Uint64
}

func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }
func (s *Subscription) Close()          { s.cancel() }

// Connection 持有活跃设备会话、事件订阅、遥测摘要及 RTCM 统计与录制状态。
type Connection struct {
	device     Device
	profile    product.Product
	descriptor product.Descriptor
	tags       *dbg1.TagTable
	fw         *session.Session
	debug      *session.Session
	rtcm       rtcm.Monitor
	passive    atomic.Bool

	recMu        sync.Mutex
	recWriter    io.Writer
	recActive    bool
	recBytes     uint64
	recStartedAt time.Time
	recErr       error

	telMu              sync.Mutex
	tel                TelemetryState
	dropBaseline       uint32
	telemetryUptime    uint32
	hasTelemetryUptime bool

	mu        sync.Mutex
	closed    bool
	busy      bool
	subs      map[*Subscription]struct{}
	closeOnce sync.Once
	closeErr  error
}

func newConnection() *Connection {
	return &Connection{subs: make(map[*Subscription]struct{})}
}

func (c *Connection) sessionOptions() session.Options {
	return session.Options{
		TagTable: c.tags,
		OnBypass: c.handleBypass,
		OnIdle:   c.rtcm.Flush,
		OnDBG1Event: func(ev dbg1.Event) {
			switch ev.Kind {
			case dbg1.EventTelemetry:
				c.recordTelemetryFields(ev.Fields)
			case dbg1.EventLog:
				c.recordLogUptime(ev.UptimeMs)
			}
			c.publish(Event{Debug: &ev})
		},
		OnDBG1Response: func(cmd dbg1.Command, body []byte) {
			switch cmd {
			case dbg1.CmdTelemetryGet, dbg1.CmdStats:
				if fields, err := c.DecodeTLVs(body); err == nil {
					c.recordTelemetryFields(fields)
				}
			case dbg1.CmdClearStats:
				c.telMu.Lock()
				c.dropBaseline = 0
				c.tel.DebugEventsDropped = 0
				c.tel.DebugEventsDroppedSinceConnect = 0
				c.tel.UpdatedAt = time.Now()
				c.telMu.Unlock()
			}
		},
		OnPassiveReceiveChanged: func(enabled bool, err error) {
			c.passive.Store(enabled)
			ev := Event{PassiveReceive: &enabled}
			if err != nil {
				c.rtcm.Flush()
				ev.ReceiveError = err.Error()
			}
			c.publish(ev)
		},
	}
}

func (c *Connection) handleBypass(data []byte) {
	c.rtcm.Feed(data)
	c.writeRecording(data)
}

func (c *Connection) writeRecording(data []byte) {
	if len(data) == 0 {
		return
	}
	c.recMu.Lock()
	defer c.recMu.Unlock()
	if !c.recActive || c.recWriter == nil {
		return
	}
	n, err := c.recWriter.Write(data)
	c.recBytes += uint64(n)
	if err != nil {
		c.recErr = err
		c.recActive = false
		c.recWriter = nil
	}
}

func (c *Connection) recordTelemetryFields(fields []dbg1.TLV) {
	meta := dbg1.ExtractTelemetryMeta(fields)
	if !meta.HasUptime && !meta.HasDebugEventsDropped {
		return
	}
	c.telMu.Lock()
	defer c.telMu.Unlock()
	if meta.HasUptime {
		// 日志入队时间可能早于已收到的遥测，只比较遥测中的 uptime。
		if c.hasTelemetryUptime && meta.UptimeMs < c.telemetryUptime {
			c.tel.HasDebugEventsDropped = false
			c.tel.DebugEventsDropped = 0
			c.tel.DebugEventsDroppedSinceConnect = 0
		}
		c.telemetryUptime = meta.UptimeMs
		c.hasTelemetryUptime = true
		c.tel.UptimeMs = meta.UptimeMs
		c.tel.HasUptime = true
	}
	if meta.HasDebugEventsDropped {
		if !c.tel.HasDebugEventsDropped || meta.DebugEventsDropped < c.tel.DebugEventsDropped {
			c.dropBaseline = meta.DebugEventsDropped
		}
		c.tel.DebugEventsDropped = meta.DebugEventsDropped
		c.tel.DebugEventsDroppedSinceConnect = meta.DebugEventsDropped - c.dropBaseline
		c.tel.HasDebugEventsDropped = true
	}
	c.tel.UpdatedAt = time.Now()
}

func (c *Connection) recordLogUptime(uptimeMs uint32) {
	c.telMu.Lock()
	defer c.telMu.Unlock()
	c.tel.UptimeMs = uptimeMs
	c.tel.HasUptime = true
	c.tel.UpdatedAt = time.Now()
}

// Product 返回连接时匹配的产品实现。
func (c *Connection) Product() product.Product { return c.profile }

// Descriptor 返回连接所使用的产品描述副本。
func (c *Connection) Descriptor() product.Descriptor {
	return cloneDescriptor(c.descriptor)
}

func cloneDescriptor(d product.Descriptor) product.Descriptor {
	d.Features = slices.Clone(d.Features)
	d.Transport.USBBridges = slices.Clone(d.Transport.USBBridges)
	d.Transport.Protocols = slices.Clone(d.Transport.Protocols)
	return d
}

func (c *Connection) Device() Device {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := c.device
	d.Candidate.PossibleProducts = slices.Clone(d.Candidate.PossibleProducts)
	return d
}

func (c *Connection) RTCMStats() []rtcm.TypeStats { return c.rtcm.Snapshot() }

// RTCMSummary 返回指定滑窗秒数（1..10，默认 5）的 RTCM 详细汇总统计。
func (c *Connection) RTCMSummary(windowSeconds int) rtcm.Summary {
	return c.rtcm.Summary(windowSeconds)
}

// RTCMEnabled 返回 RTCM 监视解析是否启用。
func (c *Connection) RTCMEnabled() bool { return c.rtcm.Enabled() }

// SetRTCMEnabled 启停 RTCM 旁路解析统计（停用时保留当前统计，不关闭底层连接）。
func (c *Connection) SetRTCMEnabled(enabled bool) { c.rtcm.SetEnabled(enabled) }

// ResetRTCMStats 清零 RTCM 统计计数与速率桶。
func (c *Connection) ResetRTCMStats() { c.rtcm.Reset() }

// StartRTCMRecording 将剥离维护帧后的旁路原始字节流写入 w。调用方负责管理 w 的打开与关闭。
func (c *Connection) StartRTCMRecording(w io.Writer) error {
	if w == nil {
		return errors.New("core: nil RTCM recording writer")
	}
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return session.ErrClosed
	}
	c.recMu.Lock()
	defer c.recMu.Unlock()
	if c.recActive {
		return ErrRecordingActive
	}
	c.recWriter = w
	c.recActive = true
	c.recBytes = 0
	c.recStartedAt = time.Now()
	c.recErr = nil
	return nil
}

// StopRTCMRecording 停止原始流录制并返回已写字节及写入期错误。
func (c *Connection) StopRTCMRecording() (RTCMRecordingStats, error) {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	if !c.recActive && c.recErr == nil && c.recStartedAt.IsZero() {
		return RTCMRecordingStats{}, ErrRecordingInactive
	}
	stats := c.recordingStatsLocked()
	err := c.recErr
	c.recActive = false
	c.recWriter = nil
	c.recErr = nil
	c.recStartedAt = time.Time{}
	stats.Active = false
	return stats, err
}

// RTCMRecordingStats 返回当前 RTCM 原始流录制状态快照。
func (c *Connection) RTCMRecordingStats() RTCMRecordingStats {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	return c.recordingStatsLocked()
}

func (c *Connection) recordingStatsLocked() RTCMRecordingStats {
	stats := RTCMRecordingStats{
		Active:       c.recActive,
		BytesWritten: c.recBytes,
		StartedAt:    c.recStartedAt,
	}
	if c.recErr != nil {
		stats.Error = c.recErr.Error()
	}
	return stats
}

// TelemetryState 返回最近观测到的设备运行时间（TLV 0x01 / 日志）与固件事件丢弃计数（TLV 0x40）。
func (c *Connection) TelemetryState() TelemetryState {
	c.telMu.Lock()
	defer c.telMu.Unlock()
	return c.tel
}

// SessionStats 返回底层 FWUP/DBG1 会话的分帧错误、旁路字节与已剥离维护帧计数。
func (c *Connection) SessionStats() session.Stats {
	var stats session.Stats
	if c.fw != nil {
		stats = c.fw.Stats()
	}
	if c.debug != nil && c.debug != c.fw {
		ds := c.debug.Stats()
		stats.FramingErrors += ds.FramingErrors
		stats.BypassBytes += ds.BypassBytes
		stats.MaintenanceFrames += ds.MaintenanceFrames
		stats.Retries += ds.Retries
	}
	return stats
}

// PassiveReceive 返回当前空闲接收状态。
func (c *Connection) PassiveReceive() bool { return c.passive.Load() }

// SetPassiveReceive 切换空闲接收，或在空闲读失败后重新启用。
func (c *Connection) SetPassiveReceive(ctx context.Context, enabled bool) error {
	if err := c.begin(); err != nil {
		return err
	}
	defer c.end()
	link := c.debug
	if c.descriptor.SerialLink() && c.fw != nil {
		link = c.fw
	}
	if link == nil {
		return session.ErrCapability
	}
	return link.SetPassiveReceive(ctx, enabled)
}

// Subscribe 订阅未来的事件。容量小于 1 时使用 32；关闭订阅、ctx 或连接时关闭事件通道。
func (c *Connection) Subscribe(ctx context.Context, capacity int) *Subscription {
	if capacity < 1 {
		capacity = 32
	}
	ch := make(chan Event, capacity)
	sub := &Subscription{Events: ch, ch: ch}
	sub.cancel = func() { c.unsubscribe(sub) }
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || ctx.Err() != nil {
		close(ch)
		return sub
	}
	c.subs[sub] = struct{}{}
	sub.stop = context.AfterFunc(ctx, sub.cancel)
	return sub
}

func (c *Connection) unsubscribe(sub *Subscription) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.subs[sub]; exists {
		delete(c.subs, sub)
		sub.stop()
		close(sub.ch)
	}
}

func (c *Connection) publish(ev Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for sub := range c.subs {
		select {
		case sub.ch <- ev:
		default:
			sub.dropped.Add(1)
		}
	}
}

// Close 停止订阅、取消在途操作，并在释放传输前为 FWUP 清理保留最多 1 s。
func (c *Connection) Close() error {
	return c.close(true)
}

func (c *Connection) close(graceful bool) error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		for sub := range c.subs {
			sub.stop()
			close(sub.ch)
			delete(c.subs, sub)
		}
		c.mu.Unlock()

		if c.fw != nil {
			if graceful {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				c.closeErr = c.fw.CloseGracefully(ctx)
			} else {
				c.closeErr = c.fw.Close()
			}
		}
		if c.debug != nil && c.debug != c.fw {
			c.closeErr = errors.Join(c.closeErr, c.debug.Close())
		}
		c.recMu.Lock()
		c.recActive = false
		c.recWriter = nil
		c.recMu.Unlock()
		c.passive.Store(false)
	})
	return c.closeErr
}

func (c *Connection) begin() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return session.ErrClosed
	}
	if c.busy {
		return ErrBusy
	}
	c.busy = true
	return nil
}

func (c *Connection) end() {
	c.mu.Lock()
	c.busy = false
	c.mu.Unlock()
}

func (c *Connection) beginFWUP() error {
	if err := c.begin(); err != nil {
		return err
	}
	if c.fw == nil {
		c.end()
		return session.ErrCapability
	}
	return nil
}

func (c *Connection) DeviceInfo(ctx context.Context) (fwup.DeviceInfoResponse, error) {
	if err := c.beginFWUP(); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	defer c.end()
	return c.fw.DeviceInfo(ctx)
}

// ProbeDevice 读取设备状态。USB 串口的模式和产品序列号可以在端口仍打开时变化。
func (c *Connection) ProbeDevice(ctx context.Context) (Device, error) {
	if err := c.beginFWUP(); err != nil {
		return Device{}, err
	}
	defer c.end()
	if _, err := c.fw.DeviceInfo(ctx); err != nil {
		return Device{}, err
	}
	d := c.device
	if c.descriptor.ModeSource == product.ModeFromHELLO {
		hello, err := c.fw.Hello(ctx)
		if err != nil {
			return Device{}, err
		}
		d.FWUP = hello
		d.Mode = c.descriptor.ModeFor(transport.Info{}, hello)
	}
	if c.descriptor.IdentitySource == product.IdentityFromProductConfig && d.FWUP.HasCapability(fwup.CapProductConfig) {
		cfg, err := c.fw.ProductConfigGet(ctx)
		if err != nil {
			return Device{}, err
		}
		d.SerialNumber = cfg.DeviceSerial
	}
	return d, nil
}

func (c *Connection) ProductConfig(ctx context.Context) (fwup.ProductConfig, error) {
	if err := c.beginFWUP(); err != nil {
		return fwup.ProductConfig{}, err
	}
	defer c.end()
	return c.fw.ProductConfigGet(ctx)
}

// Provision 在 Recovery 中写一次性产品配置。重新连接后可读取新身份。
func (c *Connection) Provision(ctx context.Context, config fwup.ProductConfig) (fwup.ProductConfig, error) {
	if err := c.beginFWUP(); err != nil {
		return fwup.ProductConfig{}, err
	}
	defer c.end()
	if c.device.Mode != product.ModeBoot {
		return fwup.ProductConfig{}, session.ErrCapability
	}
	result, err := c.fw.ProductConfigSet(ctx, config)
	if err == nil && c.descriptor.IdentitySource == product.IdentityFromProductConfig {
		c.mu.Lock()
		c.device.SerialNumber = result.DeviceSerial
		c.mu.Unlock()
	}
	return result, err
}

func (c *Connection) SlotInfo(ctx context.Context) (fwup.SlotInfoResponse, error) {
	if err := c.beginFWUP(); err != nil {
		return fwup.SlotInfoResponse{}, err
	}
	defer c.end()
	return c.fw.SlotInfo(ctx)
}

// Reboot 请求复位。调用方应关闭并重新发现、连接，随后核对产品序列号。
func (c *Connection) Reboot(ctx context.Context, target fwup.RebootTarget) error {
	if err := c.beginFWUP(); err != nil {
		return err
	}
	defer c.end()
	return c.fw.Reboot(ctx, target)
}

// AdminChallenge 获取 Boot 管理员 TRNG 32 字节挑战（需要 Boot Recovery 且声明 FWUP CapAdmin）。
func (c *Connection) AdminChallenge(ctx context.Context) ([fwup.AdminChallengeSize]byte, error) {
	var zero [fwup.AdminChallengeSize]byte
	if err := c.beginFWUP(); err != nil {
		return zero, err
	}
	defer c.end()
	if c.device.Mode != product.ModeBoot || !c.device.FWUP.HasCapability(fwup.CapAdmin) {
		return zero, session.ErrCapability
	}
	return c.fw.AdminChallenge(ctx)
}

// AdminAuth 使用 64 字节 r||s ECDSA-P256 签名在同一会话内完成管理员认证。
func (c *Connection) AdminAuth(ctx context.Context, signature [fwup.AdminSignatureSize]byte) error {
	if err := c.beginFWUP(); err != nil {
		return err
	}
	defer c.end()
	if c.device.Mode != product.ModeBoot || !c.device.FWUP.HasCapability(fwup.CapAdmin) {
		return session.ErrCapability
	}
	return c.fw.AdminAuth(ctx, signature)
}

// FactoryErase 在已认证的 Boot 会话内触发出厂擦除（擦除双槽、Scratch 与 product_kv，保留 app_kv）。
func (c *Connection) FactoryErase(ctx context.Context) error {
	if err := c.beginFWUP(); err != nil {
		return err
	}
	defer c.end()
	if c.device.Mode != product.ModeBoot || !c.device.FWUP.HasCapability(fwup.CapAdmin) {
		return session.ErrCapability
	}
	return c.fw.FactoryErase(ctx)
}

// RequestDBG1 在产品对应的调试通道发送 DBG1 请求，返回除去状态码的成功体。
func (c *Connection) RequestDBG1(ctx context.Context, cmd dbg1.Command, payload []byte) ([]byte, error) {
	if err := c.begin(); err != nil {
		return nil, err
	}
	defer c.end()
	if c.debug == nil {
		return nil, session.ErrCapability
	}
	return c.debug.RequestDBG1(ctx, cmd, payload)
}

// DecodeTLVs 使用此连接的产品字段定义解码 DBG1 遥测。
func (c *Connection) DecodeTLVs(body []byte) ([]dbg1.TLV, error) {
	if c.tags == nil {
		return dbg1.DecodeTLVs(body)
	}
	return c.tags.DecodeTLVs(body)
}

// Telemetry 读取一次 DBG1 TELEMETRY_GET 遥测 TLV，并更新连接的设备运行时间与事件丢弃计数。
func (c *Connection) Telemetry(ctx context.Context) ([]dbg1.TLV, error) {
	body, err := c.RequestDBG1(ctx, dbg1.CmdTelemetryGet, nil)
	if err != nil {
		return nil, err
	}
	return c.DecodeTLVs(body)
}

// Stats 读取一次 DBG1 STATS 统计 TLV，并更新连接的设备运行时间与事件丢弃计数。
func (c *Connection) Stats(ctx context.Context) ([]dbg1.TLV, error) {
	body, err := c.RequestDBG1(ctx, dbg1.CmdStats, nil)
	if err != nil {
		return nil, err
	}
	return c.DecodeTLVs(body)
}

// Install 在 Boot Recovery 安装 MCUboot 镜像，并向订阅发送进度。
// COMMIT 应答无法确认时，返回可用 errors.Is 匹配的 session.ErrCommitOutcomeUnknown。
func (c *Connection) Install(ctx context.Context, data []byte) (fwup.DeviceInfoResponse, error) {
	return c.InstallWithProgress(ctx, data, nil)
}

// InstallWithProgress 在安装返回前同步报告进度，并继续向订阅发送事件。
// 回调需迅速返回且不能同步调用此连接。
func (c *Connection) InstallWithProgress(ctx context.Context, data []byte, onProgress func(session.InstallProgress)) (fwup.DeviceInfoResponse, error) {
	if err := c.beginFWUP(); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	defer c.end()
	img, err := image.Parse(data)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	return c.fw.Install(ctx, img.Bytes, img.Meta, session.InstallOptions{
		OnProgress: func(p session.InstallProgress) {
			if onProgress != nil {
				update := p
				if p.DeviceInfo != nil {
					info := *p.DeviceInfo
					update.DeviceInfo = &info
				}
				onProgress(update)
			}
			if p.DeviceInfo != nil {
				copy := *p.DeviceInfo
				p.DeviceInfo = &copy
			}
			c.publish(Event{Upgrade: &p})
		},
	})
}
