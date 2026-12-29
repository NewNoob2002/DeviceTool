package extspeaker

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"devicetool/core/framing"
	"devicetool/core/protocol/dbg1"
	"devicetool/core/transport"
	"devicetool/core/updater"
	"devicetool/core/updater/esprom"
)

const (
	CmdOTABegin dbg1.Command = 0x5A
	CmdOTAData  dbg1.Command = 0x5B
	CmdOTAEnd   dbg1.Command = 0x5C
	CmdOTAAbort dbg1.Command = 0x5D

	// CapOTA 表示运行中的固件支持串口 OTA；旧固件没有该位，只能用 ROM 烧录。
	CapOTA uint32 = 1 << 18

	otaFormat      = 1
	otaProject     = "external_speak"
	otaBaudDefault = 115200
	otaBaudFast    = 921600
	otaStalls      = 6 // 连续没有进展的重试上限
)

var (
	ErrOTAUnsupported = errors.New("extspeaker: running firmware does not support serial OTA")
	ErrOTARolledBack  = errors.New("extspeaker: device is still running the previous firmware")
)

// OTACapability 返回运行中的固件支持 OTA 时的能力位。
func (profile) OTACapability() uint32 { return CapOTA }

// UpdateFirmware 通过运行中的应用写入备用槽，并等待新固件启动、确认。
// 合并镜像只取其中的应用，引导程序、分区表和用户数据保持不变。
func (p profile) UpdateFirmware(ctx context.Context, tr transport.Transport, data []byte, opts updater.FlashOptions) error {
	info, err := p.InspectFirmware(data)
	if err != nil {
		return err
	}
	if info.ProjectName != otaProject {
		return fmt.Errorf("extspeaker: image is for project %q, not %q", info.ProjectName, otaProject)
	}
	app, err := esprom.ExtractApp(data)
	if err != nil {
		return err
	}
	baud := opts.BaudRate
	if baud == 0 {
		baud = otaBaudFast
	}
	if baud != otaBaudDefault && baud != otaBaudFast {
		return fmt.Errorf("extspeaker: OTA supports %d or %d baud, not %d", otaBaudDefault, otaBaudFast, baud)
	}
	c := otaClient{tr: tr, parser: framing.NewParser(framing.Options{EnableDBG1: true}), image: app, onProgress: opts.OnProgress}
	return c.run(ctx, baud)
}

type otaClient struct {
	tr         transport.Transport
	parser     *framing.Parser
	pending    []framing.Frame
	seq        uint32
	image      []byte
	maxData    int
	block      int
	onProgress func(updater.Progress)
}

func (c *otaClient) progress(stage string, sent int, message string) {
	if c.onProgress != nil {
		c.onProgress(updater.Progress{Stage: stage, SentBytes: sent, TotalBytes: len(c.image), Message: message})
	}
}

func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c *otaClient) encode(out []byte, cmd dbg1.Command, payload []byte) ([]byte, error) {
	c.seq++
	raw, err := dbg1.NewRequest(cmd, c.seq, payload).Encode()
	return append(out, raw...), err
}

// await 等待最近一次请求的应答，忽略遥测事件和更早请求的应答。
func (c *otaClient) await(ctx context.Context, cmd dbg1.Command) ([]byte, error) {
	var buf [2048]byte
	for {
		for len(c.pending) > 0 {
			ff := c.pending[0]
			c.pending = c.pending[1:]
			if ff.Kind != framing.KindDBG1 || ff.Sequence != c.seq || dbg1.Command(ff.Command) != cmd || ff.Flags&dbg1.FlagResponse == 0 {
				continue
			}
			frame, err := dbg1.FromFraming(ff)
			if err != nil {
				return nil, err
			}
			status, body, err := dbg1.DecodeResponse(frame)
			if err != nil {
				return nil, err
			}
			if status != dbg1.StatusOK {
				return nil, &dbg1.DeviceError{Command: cmd, Status: status}
			}
			return body, nil
		}
		n, err := c.tr.Recv(ctx, buf[:])
		c.pending = append(c.pending, c.parser.Feed(buf[:n])...)
		if err != nil && len(c.pending) == 0 {
			return nil, err
		}
	}
}

func (c *otaClient) call(ctx context.Context, timeout time.Duration, cmd dbg1.Command, payload []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	raw, err := c.encode(nil, cmd, payload)
	if err != nil {
		return nil, err
	}
	if err := c.tr.Send(ctx, raw); err != nil {
		return nil, err
	}
	return c.await(ctx, cmd)
}

func deviceStatus(err error) (dbg1.Status, bool) {
	var rejected *dbg1.DeviceError
	if errors.As(err, &rejected) {
		return rejected.Status, true
	}
	return 0, false
}

// probe 读取当前运行槽，以及该槽的固件是否尚待确认。
func (c *otaClient) probe(ctx context.Context) (slot string, pending bool, err error) {
	body, err := c.call(ctx, 400*time.Millisecond, dbg1.CmdHello, nil)
	if err != nil {
		return "", false, err
	}
	hello, err := dbg1.DecodeHelloInfo(body)
	if err != nil {
		return "", false, err
	}
	if hello.ProductID != string(ID) || hello.Capabilities&(CapOTA|CapFirmwareSlots) != CapOTA|CapFirmwareSlots {
		return "", false, ErrOTAUnsupported
	}
	if body, err = c.call(ctx, time.Second, CmdFirmwareSlotsGet, nil); err != nil {
		return "", false, err
	}
	slots, err := DecodeFirmwareSlots(body)
	if err != nil {
		return "", false, err
	}
	for _, s := range slots {
		if s.Running {
			return s.Name, s.Pending, nil
		}
	}
	return "", false, errors.New("extspeaker: device did not report its running slot")
}

// ready 等待应用应答且运行中的固件已确认，返回运行槽。新固件确认前复位会回滚，
// 因此升级全程不关闭串口，也不改变 DTR/RTS。previous 不为空时，仍在该槽运行即表示升级没有生效。
func (c *otaClient) ready(ctx context.Context, limit time.Duration, previous string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		slot, pending, err := c.probe(ctx)
		switch {
		case err == nil && previous != "" && slot == previous:
			return "", ErrOTARolledBack
		case err == nil && !pending:
			return slot, nil
		case err == nil:
			err = errors.New("firmware is not confirmed yet")
		case errors.Is(err, ErrOTAUnsupported) || errors.Is(err, transport.ErrClosed):
			return "", err
		}
		if stop := pause(ctx, 200*time.Millisecond); stop != nil {
			return "", fmt.Errorf("extspeaker: device application is not ready: %w (%w)", stop, err)
		}
	}
}

// nextOffset 用空数据帧查询设备期望的下一个偏移，直到时限。
func (c *otaClient) nextOffset(ctx context.Context, limit time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		body, err := c.call(ctx, 300*time.Millisecond, CmdOTAData, make([]byte, 4))
		if err == nil {
			return c.decodeOffset(body)
		}
		// 设备明确拒绝，说明会话已经结束。
		if _, rejected := deviceStatus(err); rejected || ctx.Err() != nil || errors.Is(err, transport.ErrClosed) {
			return 0, err
		}
	}
}

func (c *otaClient) decodeOffset(body []byte) (int, error) {
	if len(body) != 4 || uint64(binary.LittleEndian.Uint32(body)) > uint64(len(c.image)) {
		return 0, fmt.Errorf("%w: OTA offset", dbg1.ErrInvalidPayload)
	}
	return int(binary.LittleEndian.Uint32(body)), nil
}

func (c *otaClient) begin(ctx context.Context, baud int) error {
	payload := binary.LittleEndian.AppendUint32([]byte{otaFormat, 0, 0, 0}, uint32(len(c.image)))
	payload = binary.LittleEndian.AppendUint32(payload, uint32(baud))
	// 设备在应答前擦除整个写入区域，按 Flash 手册的最长时间等待。
	timeout := max(20*time.Second, time.Duration(len(c.image))*40*time.Second/1e6)
	body, err := c.call(ctx, timeout, CmdOTABegin, payload)
	if err != nil {
		return err
	}
	if len(body) != 8 || body[0] != otaFormat {
		return fmt.Errorf("%w: OTA begin reply", dbg1.ErrInvalidPayload)
	}
	c.maxData = int(binary.LittleEndian.Uint16(body[2:]))
	c.block = int(binary.LittleEndian.Uint16(body[4:]))
	if c.maxData == 0 || c.maxData > dbg1.MaxPayload-4 || c.block == 0 {
		return fmt.Errorf("%w: OTA begin limits", dbg1.ErrInvalidPayload)
	}
	return nil
}

// switchBaud 切换主机波特率并确认能通信。设备 2 秒内收不到有效帧会自行退回 115200，
// 因此新波特率不可用时，主机退回后仍能继续同一会话。
func (c *otaClient) switchBaud(ctx context.Context, bc transport.BaudController, baud int) error {
	if err := bc.SetBaudRate(baud); err != nil {
		return err
	}
	c.resetInput()
	if err := pause(ctx, 20*time.Millisecond); err != nil {
		return err
	}
	_, err := c.nextOffset(ctx, 1500*time.Millisecond)
	if err == nil || ctx.Err() != nil {
		return err
	}
	c.progress(updater.StageErase, 0, "Using 115200 baud")
	if err := bc.SetBaudRate(otaBaudDefault); err != nil {
		return err
	}
	c.resetInput()
	_, err = c.nextOffset(ctx, 4*time.Second)
	return err
}

func (c *otaClient) resetInput() {
	c.parser.Reset()
	c.pending = nil
}

// sendBlock 连续发送一段数据，只等待最后一帧的应答：设备收齐整段后才写 Flash，
// 写入期间主机不发送数据，不会因中断被屏蔽而丢字节。
func (c *otaClient) sendBlock(ctx context.Context, offset int) (int, error) {
	end := min(offset/c.block*c.block+c.block, len(c.image))
	var burst []byte
	for pos := offset; pos < end; {
		n := min(c.maxData, end-pos)
		payload := append(binary.LittleEndian.AppendUint32(nil, uint32(pos)), c.image[pos:pos+n]...)
		var err error
		if burst, err = c.encode(burst, CmdOTAData, payload); err != nil {
			return 0, err
		}
		pos += n
	}
	baud := max(c.tr.Info().BaudRate, otaBaudDefault)
	wire := time.Duration(len(burst)) * 10 * time.Second / time.Duration(baud)
	ctx, cancel := context.WithTimeout(ctx, 2*wire+1500*time.Millisecond)
	defer cancel()
	if err := c.tr.Send(ctx, burst); err != nil {
		return 0, err
	}
	body, err := c.await(ctx, CmdOTAData)
	if err != nil {
		return 0, err
	}
	return c.decodeOffset(body)
}

func (c *otaClient) transfer(ctx context.Context) error {
	offset, stalls := 0, 0
	for offset < len(c.image) {
		c.progress(updater.StageTransferring, offset, "")
		next, err := c.sendBlock(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if status, ok := deviceStatus(err); ok && status == dbg1.StatusStorageError {
				return err
			}
			// 有帧丢失或损坏：等线路安静后，从设备已收到的位置继续。
			if err := pause(ctx, 50*time.Millisecond); err != nil {
				return err
			}
			var resume error
			if next, resume = c.nextOffset(ctx, 5*time.Second); resume != nil {
				return errors.Join(err, resume)
			}
		}
		if next > offset {
			offset, stalls = next, 0
			continue
		}
		if stalls++; stalls == otaStalls {
			return errors.Join(fmt.Errorf("extspeaker: OTA stalled at offset %d", offset), err)
		}
		offset = next
	}
	c.progress(updater.StageTransferring, offset, "")
	return nil
}

func (c *otaClient) run(ctx context.Context, baud int) (err error) {
	c.progress(updater.StageSync, 0, "")
	previous, err := c.ready(ctx, 15*time.Second, "")
	if err != nil {
		return err
	}
	c.progress(updater.StageErase, 0, "")
	defer func() {
		if err == nil || errors.Is(err, ErrOTARolledBack) {
			return
		}
		// 尽快结束会话，让设备重启回原固件；发送失败时设备也会在 10 秒后自行重启。
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_, _ = c.call(cleanup, time.Second, CmdOTAAbort, nil)
	}()
	if err := c.begin(ctx, baud); err != nil {
		return err
	}
	bc, hasBaud := c.tr.(transport.BaudController)
	if baud != otaBaudDefault {
		if !hasBaud {
			return errors.New("extspeaker: transport cannot change baud rate")
		}
		if err := c.switchBaud(ctx, bc, baud); err != nil {
			return err
		}
	}
	if err := c.transfer(ctx); err != nil {
		return err
	}
	c.progress(updater.StageVerifying, len(c.image), "")
	if _, err := c.call(ctx, 20*time.Second, CmdOTAEnd, nil); err != nil {
		// 设备可能已切换启动槽，只是应答丢失；由重启后的运行槽判断结果。
		if _, rejected := deviceStatus(err); rejected || ctx.Err() != nil {
			return err
		}
	}
	c.progress(updater.StageRebooting, len(c.image), "")
	if hasBaud {
		if err := bc.SetBaudRate(otaBaudDefault); err != nil {
			return err
		}
	}
	c.resetInput()
	_, err = c.ready(ctx, 30*time.Second, previous)
	return err
}
