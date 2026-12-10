// Package fake 提供脚本化的内存传输实现，用于协议分帧、会话管理与 CLI 安装流程的离线测试。
package fake

import (
	"context"
	"errors"
	"sync"
	"time"

	"devicetool/core/transport"
)

// Step 定义一次预先脚本化或动态生成的接收行为。
type Step struct {
	Data  []byte
	Delay time.Duration
	Err   error
}

// Responder 根据主机发送的字节动态生成应答步骤（可选）。
type Responder func(tx []byte) []Step

// Transport 实现可脚本化的 transport.Transport，用于测试各种正常、噪声、截断、CRC 错和超时场景。
type Transport struct {
	mu        sync.Mutex
	info      transport.Info
	closed    bool
	steps     []Step
	readyAt   time.Time
	pending   []byte
	sent      [][]byte
	modem     []ModemChange
	responder Responder
	onSend    func(ctx context.Context, data []byte) error
	notifyCh  chan struct{}
}

// New 创建脚本化 fake 传输；默认 Info.Kind 为 KindFake。
func New(info transport.Info, initialSteps ...Step) *Transport {
	if info.Kind == "" {
		info.Kind = transport.KindFake
	}
	if info.Name == "" {
		info.Name = "fake"
	}
	stepsCopy := make([]Step, len(initialSteps))
	for i, s := range initialSteps {
		stepsCopy[i] = Step{
			Data:  append([]byte(nil), s.Data...),
			Delay: s.Delay,
			Err:   s.Err,
		}
	}
	return &Transport{
		info:     info,
		steps:    stepsCopy,
		notifyCh: make(chan struct{}, 1),
	}
}

// SetResponder 设置动态应答回调，每次 Send 后自动将返回步骤压入接收队列。
func (t *Transport) SetResponder(fn Responder) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.responder = fn
}

// SetOnSend 设置发送钩子，可用于注入发送超时或传输错误。
func (t *Transport) SetOnSend(fn func(ctx context.Context, data []byte) error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onSend = fn
}

// Enqueue 追加接收步骤并唤醒等待中的 Recv。
func (t *Transport) Enqueue(steps ...Step) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	for _, s := range steps {
		t.steps = append(t.steps, Step{
			Data:  append([]byte(nil), s.Data...),
			Delay: s.Delay,
			Err:   s.Err,
		})
	}
	t.signal()
}

// Sent 返回主机已发送的所有数据包副本。
func (t *Transport) Sent() [][]byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([][]byte, len(t.sent))
	for i, p := range t.sent {
		out[i] = append([]byte(nil), p...)
	}
	return out
}

// Info 返回模拟设备描述信息。
func (t *Transport) Info() transport.Info {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info
}

// SetBaudRate 实现 transport.BaudController，用于测试串口波特率切换。
func (t *Transport) SetBaudRate(baud int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return transport.ErrClosed
	}
	if baud <= 0 {
		return errors.New("fake: invalid baud rate")
	}
	t.info.BaudRate = baud
	t.clearInput()
	return nil
}

// ModemChange 记录一次串口控制信号设置。
type ModemChange struct {
	Line    string
	Enabled bool
}

func (t *Transport) SetDTR(enabled bool) error { return t.setModem("DTR", enabled) }
func (t *Transport) SetRTS(enabled bool) error { return t.setModem("RTS", enabled) }

func (t *Transport) setModem(line string, enabled bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return transport.ErrClosed
	}
	t.modem = append(t.modem, ModemChange{Line: line, Enabled: enabled})
	return nil
}

func (t *Transport) ModemChanges() []ModemChange {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]ModemChange(nil), t.modem...)
}

// ResetInputBuffer 丢弃已排队的输入，模拟串口打开时清理旧字节。
func (t *Transport) ResetInputBuffer() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return transport.ErrClosed
	}
	t.clearInput()
	return nil
}

func (t *Transport) clearInput() {
	t.steps = nil
	t.pending = nil
	t.readyAt = time.Time{}
	t.signal()
}

// Send 记录发送字节并触发可选的发送钩子或动态应答。
func (t *Transport) Send(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return transport.ErrClosed
	}
	onSend := t.onSend
	responder := t.responder
	cp := append([]byte(nil), data...)
	t.sent = append(t.sent, cp)
	t.mu.Unlock()

	if onSend != nil {
		if err := onSend(ctx, cp); err != nil {
			return err
		}
	}
	if responder != nil {
		if respSteps := responder(cp); len(respSteps) > 0 {
			t.Enqueue(respSteps...)
		}
	}
	return nil
}

// Recv 从脚本队列读取数据块，支持延时、错误注入以及上下文取消/超时。
func (t *Transport) Recv(ctx context.Context, buf []byte) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}

		t.mu.Lock()
		if t.closed {
			t.mu.Unlock()
			return 0, transport.ErrClosed
		}
		if len(t.pending) > 0 {
			n := copy(buf, t.pending)
			t.pending = t.pending[n:]
			t.mu.Unlock()
			return n, nil
		}
		if len(t.steps) > 0 {
			step := t.steps[0]
			if step.Delay > 0 {
				if t.readyAt.IsZero() {
					t.readyAt = time.Now().Add(step.Delay)
				}
				if remaining := time.Until(t.readyAt); remaining > 0 {
					t.mu.Unlock()
					timer := time.NewTimer(remaining)
					select {
					case <-ctx.Done():
						timer.Stop()
						return 0, ctx.Err()
					case <-t.notifyCh:
						timer.Stop()
					case <-timer.C:
					}
					continue
				}
			}
			// 读取消不消耗尚未送达的数据，也不重新计时。
			t.readyAt = time.Time{}
			t.steps = t.steps[1:]
			if step.Err != nil {
				t.mu.Unlock()
				return 0, step.Err
			}
			if len(step.Data) == 0 {
				t.mu.Unlock()
				continue
			}
			n := copy(buf, step.Data)
			t.pending = step.Data[n:]
			t.mu.Unlock()
			return n, nil
		}
		ch := t.notifyCh
		t.mu.Unlock()

		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-ch:
		}
	}
}

// Close 关闭传输并唤醒所有阻塞的读取方。
func (t *Transport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	t.signal()
	return nil
}

func (t *Transport) signal() {
	select {
	case t.notifyCh <- struct{}{}:
	default:
	}
}
