// Package esprom 实现 ESP32 ROM 串口烧录。
package esprom

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"

	"devicetool/core/transport"
	"devicetool/core/updater"
)

const (
	OpFlashBegin     byte = 0x02
	OpFlashData      byte = 0x03
	OpFlashEnd       byte = 0x04
	OpSync           byte = 0x08
	OpWriteReg       byte = 0x09
	OpReadReg        byte = 0x0a
	OpSPISetParams   byte = 0x0b
	OpSPIAttach      byte = 0x0d
	OpChangeBaud     byte = 0x0f
	OpFlashDeflBegin byte = 0x10
	OpFlashDeflData  byte = 0x11
	OpFlashDeflEnd   byte = 0x12
	OpSPIFlashMD5    byte = 0x13

	BootBaud         = 115200
	FlashSize        = 4 * 1024 * 1024
	blockSize        = 1024
	commandTimeout   = 3 * time.Second
	dataTimeout      = 10 * time.Second
	syncTimeout      = 250 * time.Millisecond
	syncTriesPerBoot = 8 // ESP32 ROM 常在第 2–3 次 SYNC 才应答，留出余量
	bootLogLimit     = 4096
	blockAttempts    = 3

	romErrChecksum byte = 0x07

	// ROM 擦写和校验的最长耗时随数据量增长，每 MB 取值与 esptool、espflash 一致。
	erasePerMB = 40 * time.Second
	writePerMB = 40 * time.Second
	md5PerMB   = 8 * time.Second
)

// 部分底板的 EN 电容较大，复位释放较慢，因此交替使用较长的 GPIO0 保持时间。
var bootHolds = [...]time.Duration{50 * time.Millisecond, 550 * time.Millisecond, 50 * time.Millisecond, 550 * time.Millisecond}

func timeoutFor(perMB time.Duration, size int, least time.Duration) time.Duration {
	return max(least, time.Duration(int64(perMB)*int64(size)/1e6))
}

// ErrAppBooted 表示复位后芯片启动了 Flash 中的应用，没有进入 ROM 下载模式。
var ErrAppBooted = errors.New("esprom: device booted from flash instead of entering download mode")

type client struct {
	tr          transport.Transport
	decoder     SLIPDecoder
	pending     [][]byte
	statusBytes int
	value       uint32 // 最近一次成功应答头中的数值，READ_REG 用它返回结果
	bootLog     []byte // 最近一次复位后收到的原始数据
}

type romError struct {
	op, code byte
}

func (e *romError) Error() string {
	return fmt.Sprintf("esprom: command 0x%02x failed, ROM error 0x%02x", e.op, e.code)
}

// appBooted 根据 ROM 启动日志判断启动模式。打开串口也可能触发复位，因此以最后一条为准。
func (c *client) appBooted() bool {
	return bytes.LastIndex(c.bootLog, []byte("FLASH_BOOT")) > bytes.LastIndex(c.bootLog, []byte("DOWNLOAD_BOOT"))
}

func words(values ...uint32) []byte {
	data := make([]byte, 0, 4*len(values))
	for _, v := range values {
		data = binary.LittleEndian.AppendUint32(data, v)
	}
	return data
}

func (c *client) command(ctx context.Context, timeout time.Duration, op byte, data []byte, checksum byte, respDataLen int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	packet := binary.LittleEndian.AppendUint16([]byte{0, op}, uint16(len(data)))
	packet = binary.LittleEndian.AppendUint32(packet, uint32(checksum))
	if err := c.tr.Send(ctx, EncodeSLIP(append(packet, data...))); err != nil {
		return nil, fmt.Errorf("esprom: send command 0x%02x: %w", op, err)
	}
	body, err := c.receive(ctx, op, respDataLen)
	if err != nil {
		return nil, fmt.Errorf("esprom: receive command 0x%02x: %w", op, err)
	}
	return body, nil
}

func (c *client) receive(ctx context.Context, op byte, respDataLen int) ([]byte, error) {
	var buf [2048]byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(c.pending) == 0 {
			n, err := c.tr.Recv(ctx, buf[:])
			if err != nil {
				return nil, err
			}
			c.bootLog = append(c.bootLog, buf[:n]...)
			if extra := len(c.bootLog) - bootLogLimit; extra > 0 {
				c.bootLog = c.bootLog[extra:]
			}
			c.pending = c.decoder.Feed(buf[:n])
			continue
		}
		packet := c.pending[0]
		c.pending = c.pending[1:]
		if len(packet) < 8 || packet[0] != 1 || packet[1] != op || int(binary.LittleEndian.Uint16(packet[2:])) != len(packet)-8 {
			continue
		}
		data := packet[8:]
		if op == OpSync {
			// ESP32 ROM appends two reserved bytes after the status/error pair (4 total); stubs return 2.
			if len(data) != 2 && len(data) != 4 {
				return nil, errors.New("invalid sync status length")
			}
			c.statusBytes = len(data)
		}
		if len(data) < respDataLen+2 {
			if len(data) >= 2 && data[0] != 0 {
				return nil, &romError{op, data[1]}
			}
			return nil, errors.New("truncated status")
		}
		result := data[respDataLen : respDataLen+2]
		if result[0] != 0 {
			return nil, &romError{op, result[1]}
		}
		c.value = binary.LittleEndian.Uint32(packet[4:])
		return data[:respDataLen], nil
	}
}

func (c *client) sync(ctx context.Context) error {
	data := append([]byte{7, 7, 0x12, 0x20}, bytes.Repeat([]byte{0x55}, 32)...)
	if _, err := c.command(ctx, syncTimeout, OpSync, data, 0, 0); err != nil {
		return err
	}
	// A SYNC burst can contain up to eight responses, including the one above.
	drain, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	for range 7 {
		if _, err := c.receive(drain, OpSync, 0); err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return nil
			}
			return err
		}
	}
	return nil
}

func (c *client) configure(ctx context.Context, flashSize uint32) error {
	if _, err := c.command(ctx, commandTimeout, OpSPIAttach, words(0, 0), 0, 0); err != nil {
		return err
	}
	_, err := c.command(ctx, commandTimeout, OpSPISetParams, words(0, flashSize, 65536, 4096, 256, 0xffff), 0, 0)
	return err
}

func compressRegion(raw []byte) ([]byte, error) {
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write(raw); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return compressed.Bytes(), nil
}

// writeCompressed 写入压缩后的主镜像。ESP32 ROM 收尾时会写出整个 32 KiB 解压窗口，
// 镜像末尾之后最多 32 KiB 可能被残留数据改写，因此只能用于其后没有其他分区数据的主镜像。
func (c *client) writeCompressed(ctx context.Context, rawSize int, data []byte, offset uint32, onChunk func(sent int)) error {
	size := uint32(rawSize)
	params := words((size+blockSize-1)/blockSize*blockSize, uint32((len(data)+blockSize-1)/blockSize), blockSize, offset)
	inflated, err := inflatedBlockSizes(data)
	if err != nil {
		return err
	}
	// ROM 在应答前完成整段擦除。
	if _, err := c.command(ctx, timeoutFor(erasePerMB, rawSize, 60*time.Second), OpFlashDeflBegin, params, 0, 0); err != nil {
		return err
	}
	for start := 0; start < len(data); start += blockSize {
		end := min(start+blockSize, len(data))
		if err := c.writeBlock(ctx, OpFlashDeflData, uint32(start/blockSize), data[start:end], inflated[start/blockSize]); err != nil {
			return err
		}
		onChunk(int(int64(end) * int64(rawSize) / int64(len(data))))
	}
	// The ESP32 ROM exits on FLASH_DEFL_END, so leave it pending until after MD5.
	if c.statusBytes == 2 {
		if _, err := c.command(ctx, commandTimeout, OpFlashDeflEnd, words(1), 0, 0); err != nil {
			return err
		}
	}
	return nil
}

// writeRaw 不经解压窗口写入小块附加区域，不会改写区域之外的数据。
func (c *client) writeRaw(ctx context.Context, raw []byte, offset uint32) error {
	blocks := (len(raw) + blockSize - 1) / blockSize
	params := words(uint32(blocks*blockSize), uint32(blocks), blockSize, offset)
	if _, err := c.command(ctx, 60*time.Second, OpFlashBegin, params, 0, 0); err != nil {
		return err
	}
	for i := range blocks {
		// ROM 要求每块都是完整长度，末块用擦除值补齐。
		block := bytes.Repeat([]byte{0xff}, blockSize)
		copy(block, raw[i*blockSize:])
		if err := c.writeBlock(ctx, OpFlashData, uint32(i), block, blockSize); err != nil {
			return err
		}
	}
	return nil
}

// inflatedBlockSizes 计算每个压缩块解压后的字节数。大段空白会让 1 KB 的块展开到约 1 MB，
// 固定超时不足以等待 ROM 写完。
func inflatedBlockSizes(data []byte) ([]int, error) {
	sizes := make([]int, (len(data)+blockSize-1)/blockSize)
	source := bytes.NewReader(data) // 实现 io.ByteReader，解压器不会提前多读
	reader, err := zlib.NewReader(source)
	if err != nil {
		return nil, err
	}
	var buf [4096]byte
	for {
		n, err := reader.Read(buf[:])
		sizes[max(len(data)-source.Len()-1, 0)/blockSize] += n
		if err == io.EOF {
			return sizes, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// writeBlock 只重发 ROM 因校验和错误而拒收的块；其他失败时无法确定块是否已写入，由整次重试处理。
func (c *client) writeBlock(ctx context.Context, op byte, seq uint32, block []byte, written int) error {
	checksum := byte(0xef)
	for _, b := range block {
		checksum ^= b
	}
	payload := append(words(uint32(len(block)), seq, 0, 0), block...)
	for attempt := 1; ; attempt++ {
		_, err := c.command(ctx, timeoutFor(writePerMB, written, dataTimeout), op, payload, checksum, 0)
		var rejected *romError
		if err == nil || attempt == blockAttempts || !errors.As(err, &rejected) || rejected.code != romErrChecksum {
			return err
		}
	}
}

func (c *client) verifyMD5(ctx context.Context, raw []byte, offset uint32) error {
	hash, err := c.command(ctx, timeoutFor(md5PerMB, len(raw), 30*time.Second), OpSPIFlashMD5, words(offset, uint32(len(raw)), 0, 0), 0, 32)
	if err != nil {
		return err
	}
	if string(hash) != fmt.Sprintf("%x", md5.Sum(raw)) {
		return fmt.Errorf("esprom: flash MD5 mismatch at 0x%x (received %q)", offset, hash)
	}
	return nil
}

func (c *client) changeBaud(ctx context.Context, bc transport.BaudController, baud int, wait sleeper) error {
	if _, err := c.command(ctx, commandTimeout, OpChangeBaud, words(uint32(baud), 0), 0, 0); err != nil {
		return err
	}
	if err := bc.SetBaudRate(baud); err != nil {
		return fmt.Errorf("esprom: set host baud rate: %w", err)
	}
	if err := wait(ctx, 50*time.Millisecond); err != nil {
		return err
	}
	c.decoder, c.pending = SLIPDecoder{}, nil
	// 转接器或线缆可能承受不了新波特率，先确认能通信，再开始擦除。
	magic, err := c.readReg(ctx, regChipMagic)
	if err == nil && magic != esp32ChipMagic {
		err = errors.New("esprom: corrupted reply after changing baud rate")
	}
	return err
}

// Flash 独占传输进行烧录；调用方负责打开和关闭传输。
func Flash(ctx context.Context, tr transport.Transport, rawImage []byte, opts updater.FlashOptions) error {
	return flash(ctx, tr, rawImage, opts, sleep)
}

func flash(ctx context.Context, tr transport.Transport, rawImage []byte, opts updater.FlashOptions, wait sleeper) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	flashSize := opts.FlashSize
	if flashSize == 0 {
		flashSize = FlashSize
	}
	if len(rawImage) == 0 || opts.Offset%4096 != 0 || uint64(opts.Offset)+uint64(len(rawImage)) > uint64(flashSize) {
		return errors.New("esprom: image range exceeds flash capacity or offset is not sector aligned")
	}
	for _, extra := range opts.ExtraWrites {
		if len(extra.Data) == 0 || extra.Offset%4096 != 0 || uint64(extra.Offset)+uint64(len(extra.Data)) > uint64(flashSize) {
			return errors.New("esprom: extra region exceeds flash capacity or offset is not sector aligned")
		}
	}
	if opts.BaudRate < 0 || uint64(opts.BaudRate) > 1<<32-1 {
		return errors.New("esprom: invalid baud rate")
	}
	data, err := compressRegion(rawImage)
	if err != nil {
		return err
	}
	progress := func(stage string, sent int, message string) {
		if opts.OnProgress != nil {
			opts.OnProgress(updater.Progress{Stage: stage, SentBytes: sent, TotalBytes: len(rawImage), Message: message})
		}
	}
	c := client{tr: tr}
	mc, _ := tr.(transport.ModemController)
	enter := func() error {
		var err error
		for _, hold := range bootHolds {
			if err := ctx.Err(); err != nil {
				return err
			}
			c.decoder, c.pending, c.bootLog = SLIPDecoder{}, nil, nil
			if mc != nil {
				progress(updater.StageReset, 0, "")
				if err := reset(ctx, mc, hold, wait); err != nil {
					return fmt.Errorf("esprom: reset into bootloader: %w", err)
				}
				if err := wait(ctx, 50*time.Millisecond); err != nil {
					return err
				}
			}
			progress(updater.StageSync, 0, "")
			for attempt := range syncTriesPerBoot {
				if attempt > 0 {
					if err := wait(ctx, 50*time.Millisecond); err != nil {
						return err
					}
					c.decoder, c.pending = SLIPDecoder{}, nil
				}
				if err = c.sync(ctx); err == nil {
					return c.configure(ctx, flashSize)
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if c.appBooted() {
					err = fmt.Errorf("%w: %w", ErrAppBooted, err)
					break
				}
			}
		}
		return err
	}
	if err := enter(); err != nil {
		return err
	}
	if err := c.checkDevice(ctx, opts.Offset, flashSize, wait); err != nil {
		if mc != nil && ctx.Err() == nil {
			// 尚未改动 Flash，恢复设备原有的应用。
			err = errors.Join(err, reset(ctx, mc, 0, wait))
		}
		return err
	}
	bc, hasBaud := tr.(transport.BaudController)
	if hasBaud && opts.BaudRate > 0 && opts.BaudRate != BootBaud {
		if err := c.changeBaud(ctx, bc, opts.BaudRate, wait); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			progress(updater.StageSync, 0, "Using 115200 baud")
			var rejected *romError
			if !errors.As(err, &rejected) || rejected.op != OpChangeBaud {
				// The ROM may already have switched speeds. Confirm communication before erasing.
				if restore := bc.SetBaudRate(BootBaud); restore != nil {
					return errors.Join(err, restore)
				}
				if restore := enter(); restore != nil {
					return errors.Join(err, restore)
				}
			}
		}
	}
	verifyMD5 := opts.VerifyMD5 || !opts.SkipMD5
	write := func() error {
		progress(updater.StageErase, 0, "")
		// 主镜像最后写入、最后校验，校验通过后不再写 Flash。
		for _, extra := range opts.ExtraWrites {
			if err := c.writeRaw(ctx, extra.Data, extra.Offset); err != nil {
				return err
			}
		}
		if err := c.writeCompressed(ctx, len(rawImage), data, opts.Offset, func(sent int) {
			progress(updater.StageTransferring, sent, "")
		}); err != nil {
			return err
		}
		if !verifyMD5 {
			return nil
		}
		progress(updater.StageVerifying, len(rawImage), "")
		for _, extra := range opts.ExtraWrites {
			if err := c.verifyMD5(ctx, extra.Data, extra.Offset); err != nil {
				return err
			}
		}
		return c.verifyMD5(ctx, rawImage, opts.Offset)
	}
	if err := write(); err != nil {
		if ctx.Err() != nil || mc == nil {
			return err
		}
		// 中途失败时设备已无法启动。重新进入下载模式，以最稳妥的波特率完整重写一次。
		progress(updater.StageSync, 0, "Transfer failed, retrying at 115200 baud: "+err.Error())
		if hasBaud {
			if restore := bc.SetBaudRate(BootBaud); restore != nil {
				return errors.Join(err, restore)
			}
		}
		if again := enter(); again != nil {
			return errors.Join(err, again)
		}
		if err := write(); err != nil {
			return err
		}
	}
	progress(updater.StageRebooting, len(rawImage), "")
	if mc != nil {
		if err := reset(ctx, mc, 0, wait); err != nil {
			return fmt.Errorf("esprom: reboot: %w", err)
		}
		return nil
	}
	_, err = c.command(ctx, commandTimeout, OpFlashDeflEnd, words(0), 0, 0)
	return err
}
