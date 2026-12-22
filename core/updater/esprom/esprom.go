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
	"time"

	"devicetool/core/transport"
	"devicetool/core/updater"
)

const (
	OpFlashBegin     byte = 0x02
	OpFlashData      byte = 0x03
	OpFlashEnd       byte = 0x04
	OpSync           byte = 0x08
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
	deflDataTimeout  = 10 * time.Second
	syncTimeout      = 250 * time.Millisecond
	syncTriesPerBoot = 5
)

type client struct {
	tr          transport.Transport
	decoder     SLIPDecoder
	pending     [][]byte
	statusBytes int
}

type romError struct {
	op, code byte
}

func (e *romError) Error() string {
	return fmt.Sprintf("esprom: command 0x%02x failed, ROM error 0x%02x", e.op, e.code)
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

func (c *client) writeRegion(ctx context.Context, raw, data []byte, offset uint32, verifyMD5 bool, onChunk func(sent int)) error {
	size := uint32(len(raw))
	params := words((size+blockSize-1)/blockSize*blockSize, uint32((len(data)+blockSize-1)/blockSize), blockSize, offset)
	if _, err := c.command(ctx, 60*time.Second, OpFlashDeflBegin, params, 0, 0); err != nil {
		return err
	}
	for start := 0; start < len(data); start += blockSize {
		end := min(start+blockSize, len(data))
		chunk := data[start:end]
		checksum := byte(0xef)
		for _, b := range chunk {
			checksum ^= b
		}
		payload := append(words(uint32(len(chunk)), uint32(start/blockSize), 0, 0), chunk...)
		if _, err := c.command(ctx, deflDataTimeout, OpFlashDeflData, payload, checksum, 0); err != nil {
			return err
		}
		if onChunk != nil {
			onChunk(int(int64(end) * int64(len(raw)) / int64(len(data))))
		}
	}
	// The ESP32 ROM exits on FLASH_DEFL_END, so leave it pending until after MD5.
	if c.statusBytes == 2 {
		if _, err := c.command(ctx, commandTimeout, OpFlashDeflEnd, words(1), 0, 0); err != nil {
			return err
		}
	}
	if verifyMD5 {
		hash, err := c.command(ctx, 30*time.Second, OpSPIFlashMD5, words(offset, size, 0, 0), 0, 32)
		if err != nil {
			return err
		}
		if string(hash) != fmt.Sprintf("%x", md5.Sum(raw)) {
			return fmt.Errorf("esprom: flash MD5 mismatch (received %q)", hash)
		}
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
	return nil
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
	extraCompressed := make([][]byte, len(opts.ExtraWrites))
	for i, extra := range opts.ExtraWrites {
		extraCompressed[i], err = compressRegion(extra.Data)
		if err != nil {
			return err
		}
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
		for range 3 {
			if err := ctx.Err(); err != nil {
				return err
			}
			c.decoder, c.pending = SLIPDecoder{}, nil
			if mc != nil {
				progress(updater.StageReset, 0, "")
				if err := reset(ctx, mc, true, wait); err != nil {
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
			}
		}
		return err
	}
	if err := enter(); err != nil {
		return err
	}
	if bc, ok := tr.(transport.BaudController); ok && opts.BaudRate > 0 && opts.BaudRate != BootBaud {
		if err := c.changeBaud(ctx, bc, opts.BaudRate, wait); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			progress(updater.StageSync, 0, "Using 115200 baud")
			var rejected *romError
			if !errors.As(err, &rejected) {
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
	progress(updater.StageErase, 0, "")
	if err := c.writeRegion(ctx, rawImage, data, opts.Offset, false, func(sent int) {
		progress(updater.StageTransferring, sent, "")
	}); err != nil {
		return err
	}
	if verifyMD5 {
		progress(updater.StageVerifying, len(rawImage), "")
		hash, err := c.command(ctx, 30*time.Second, OpSPIFlashMD5, words(opts.Offset, uint32(len(rawImage)), 0, 0), 0, 32)
		if err != nil {
			return err
		}
		if string(hash) != fmt.Sprintf("%x", md5.Sum(rawImage)) {
			return fmt.Errorf("esprom: flash MD5 mismatch (received %q)", hash)
		}
	}
	for i, extra := range opts.ExtraWrites {
		if err := c.writeRegion(ctx, extra.Data, extraCompressed[i], extra.Offset, verifyMD5, nil); err != nil {
			return err
		}
	}
	progress(updater.StageRebooting, len(rawImage), "")
	if mc != nil {
		if err := reset(ctx, mc, false, wait); err != nil {
			return fmt.Errorf("esprom: reboot: %w", err)
		}
		return nil
	}
	_, err = c.command(ctx, commandTimeout, OpFlashDeflEnd, words(0), 0, 0)
	return err
}
