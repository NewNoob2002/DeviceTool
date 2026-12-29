package esprom

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"time"
)

// 寄存器地址取自《ESP32 技术参考手册》，读取 Flash ID 的步骤与 espflash（MIT/Apache-2.0）一致。
const (
	regChipMagic   = 0x40001000
	esp32ChipMagic = 0x00f01d83

	regEfuseData0       = 0x3ff5a000
	efuseCryptCountMask = 0x7f << 20
	regEfuseData6       = 0x3ff5a018
	efuseSecureBootV1   = 1 << 4

	regSPICmd      = 0x3ff42000
	regSPIUser     = 0x3ff4201c
	regSPIUser2    = 0x3ff42024
	regSPIMISOBits = 0x3ff4202c
	regSPIData0    = 0x3ff42080
	spiCmdUser     = 1 << 18
	spiUserCommand = 1 << 31
	spiUserMISO    = 1 << 28
	flashReadID    = 0x9f
)

// ErrUnsupportedDevice 表示芯片或 Flash 与固件不符。此时尚未擦写，重试也不会改变结果。
var ErrUnsupportedDevice = errors.New("esprom: device does not match this firmware")

func unsupported(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnsupportedDevice, fmt.Sprintf(format, args...))
}

func (c *client) readReg(ctx context.Context, address uint32) (uint32, error) {
	if _, err := c.command(ctx, commandTimeout, OpReadReg, words(address), 0, 0); err != nil {
		return 0, err
	}
	return c.value, nil
}

func (c *client) writeReg(ctx context.Context, address, value uint32) error {
	_, err := c.command(ctx, commandTimeout, OpWriteReg, words(address, value, 0xffffffff, 0), 0, 0)
	return err
}

// checkDevice 在擦除前核对芯片型号、安全熔丝和 Flash 实际容量。
func (c *client) checkDevice(ctx context.Context, offset, flashSize uint32, wait sleeper) error {
	magic, err := c.readReg(ctx, regChipMagic)
	if err != nil {
		return err
	}
	if magic != esp32ChipMagic {
		return unsupported("chip is not an ESP32 (magic 0x%08x)", magic)
	}
	data0, err := c.readReg(ctx, regEfuseData0)
	if err != nil {
		return err
	}
	// 计数器中置位个数为奇数时启用 Flash 加密，写入明文后无法启动。
	if bits.OnesCount32(data0&efuseCryptCountMask)%2 == 1 {
		return unsupported("flash encryption is enabled")
	}
	data6, err := c.readReg(ctx, regEfuseData6)
	if err != nil {
		return err
	}
	if data6&efuseSecureBootV1 != 0 && offset < partitionTableAddress {
		return unsupported("Secure Boot V1 is enabled and the bootloader must not be replaced")
	}
	id, err := c.flashID(ctx, wait)
	if err != nil {
		return err
	}
	if id == 0 || id == 0xffffff {
		return unsupported("SPI flash is not responding (ID 0x%06x)", id)
	}
	// JEDEC ID 第三字节通常是容量的 2 次幂指数；少数厂商编码不同，无法识别时不拦截。
	if exponent := id >> 16 & 0xff; exponent >= 0x12 && exponent <= 0x1c {
		if size := uint32(1) << exponent; size < flashSize {
			return unsupported("flash is %d KB, firmware needs %d KB (ID 0x%06x)", size>>10, flashSize>>10, id)
		}
	}
	return nil
}

func (c *client) flashID(ctx context.Context, wait sleeper) (uint32, error) {
	user, err := c.readReg(ctx, regSPIUser)
	if err != nil {
		return 0, err
	}
	user2, err := c.readReg(ctx, regSPIUser2)
	if err != nil {
		return 0, err
	}
	for _, w := range [][2]uint32{
		{regSPIMISOBits, 24 - 1},
		{regSPIUser, spiUserCommand | spiUserMISO},
		{regSPIUser2, 7<<28 | flashReadID},
		{regSPIData0, 0},
		{regSPICmd, spiCmdUser},
	} {
		if err := c.writeReg(ctx, w[0], w[1]); err != nil {
			return 0, err
		}
	}
	for attempt := 0; ; attempt++ {
		status, err := c.readReg(ctx, regSPICmd)
		if err != nil {
			return 0, err
		}
		if status&spiCmdUser == 0 {
			break
		}
		if attempt == 10 {
			return 0, errors.New("esprom: reading the flash ID timed out")
		}
		if err := wait(ctx, time.Millisecond); err != nil {
			return 0, err
		}
	}
	id, err := c.readReg(ctx, regSPIData0)
	if err != nil {
		return 0, err
	}
	// 恢复 ROM 的 SPI 配置，后续擦写命令依赖它。
	if err := c.writeReg(ctx, regSPIUser, user); err != nil {
		return 0, err
	}
	return id & 0xffffff, c.writeReg(ctx, regSPIUser2, user2)
}
