package core

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hc32-proj/devicetool/core/image"
	"github.com/hc32-proj/devicetool/core/product"
	"github.com/hc32-proj/devicetool/core/protocol/dbg1"
	"github.com/hc32-proj/devicetool/core/protocol/fwup"
	"github.com/hc32-proj/devicetool/core/rtcm"
	"github.com/hc32-proj/devicetool/core/session"
)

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

// Connection 持有活跃设备会话、事件订阅及 RTCM 统计。
type Connection struct {
	device  Device
	fw      *session.Session
	debug   *session.Session
	rtcm    rtcm.Monitor
	passive atomic.Bool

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
		OnBypass:    c.rtcm.Feed,
		OnIdle:      c.rtcm.Flush,
		OnDBG1Event: func(ev dbg1.Event) { c.publish(Event{Debug: &ev}) },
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

func (c *Connection) Device() Device              { return c.device }
func (c *Connection) RTCMStats() []rtcm.TypeStats { return c.rtcm.Snapshot() }

// PassiveReceive 返回当前空闲接收状态。
func (c *Connection) PassiveReceive() bool { return c.passive.Load() }

// SetPassiveReceive 切换空闲接收，或在空闲读失败后重新启用。
func (c *Connection) SetPassiveReceive(ctx context.Context, enabled bool) error {
	if err := c.begin(); err != nil {
		return err
	}
	defer c.end()
	link := c.debug
	if c.device.Candidate.Product == product.USBHost {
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

		if graceful {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			c.closeErr = c.fw.CloseGracefully(ctx)
		} else {
			c.closeErr = c.fw.Close()
		}
		if c.debug != nil && c.debug != c.fw {
			c.closeErr = errors.Join(c.closeErr, c.debug.Close())
		}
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

func (c *Connection) DeviceInfo(ctx context.Context) (fwup.DeviceInfoResponse, error) {
	if err := c.begin(); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	defer c.end()
	return c.fw.DeviceInfo(ctx)
}

func (c *Connection) ProductConfig(ctx context.Context) (fwup.ProductConfig, error) {
	if err := c.begin(); err != nil {
		return fwup.ProductConfig{}, err
	}
	defer c.end()
	return c.fw.ProductConfigGet(ctx)
}

// Provision 在 Recovery 中写一次性产品配置。重新连接后可读取新身份。
func (c *Connection) Provision(ctx context.Context, config fwup.ProductConfig) (fwup.ProductConfig, error) {
	if err := c.begin(); err != nil {
		return fwup.ProductConfig{}, err
	}
	defer c.end()
	if c.device.Mode != product.ModeBoot {
		return fwup.ProductConfig{}, session.ErrCapability
	}
	return c.fw.ProductConfigSet(ctx, config)
}

func (c *Connection) SlotInfo(ctx context.Context) (fwup.SlotInfoResponse, error) {
	if err := c.begin(); err != nil {
		return fwup.SlotInfoResponse{}, err
	}
	defer c.end()
	return c.fw.SlotInfo(ctx)
}

// Reboot 请求复位。调用方应关闭并重新发现、连接，随后核对产品序列号。
func (c *Connection) Reboot(ctx context.Context, target fwup.RebootTarget) error {
	if err := c.begin(); err != nil {
		return err
	}
	defer c.end()
	return c.fw.Reboot(ctx, target)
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

// Install 在 Boot Recovery 安装 MCUboot 镜像，并向订阅发送进度。
// COMMIT 应答无法确认时，返回可用 errors.Is 匹配的 session.ErrCommitOutcomeUnknown。
func (c *Connection) Install(ctx context.Context, data []byte) (fwup.DeviceInfoResponse, error) {
	if err := c.begin(); err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	defer c.end()
	img, err := image.Parse(data)
	if err != nil {
		return fwup.DeviceInfoResponse{}, err
	}
	return c.fw.Install(ctx, img.Bytes, img.Meta, session.InstallOptions{
		OnProgress: func(p session.InstallProgress) {
			if p.DeviceInfo != nil {
				copy := *p.DeviceInfo
				p.DeviceInfo = &copy
			}
			c.publish(Event{Upgrade: &p})
		},
	})
}
