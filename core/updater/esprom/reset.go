package esprom

import (
	"context"
	"errors"
	"time"

	"devicetool/core/transport"
)

type sleeper func(context.Context, time.Duration) error

func sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func ClassicReset(ctx context.Context, mc transport.ModemController) error {
	return reset(ctx, mc, bootHolds[0], sleep)
}

func HardReset(ctx context.Context, mc transport.ModemController) error {
	return reset(ctx, mc, 0, sleep)
}

// reset 复位芯片。bootHold 大于 0 时在此期间拉低 GPIO0，使芯片进入下载模式。
func reset(ctx context.Context, mc transport.ModemController, bootHold time.Duration, wait sleeper) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, mc.SetModemLines(false, false))
		}
	}()
	// RTS 拉低 EN，DTR 拉低 GPIO0；两者同时有效时电路会释放 EN。
	if err := mc.SetModemLines(false, true); err != nil {
		return err
	}
	if err := wait(ctx, 100*time.Millisecond); err != nil {
		return err
	}
	if bootHold > 0 {
		// 释放 EN 与拉低 GPIO0 必须同时完成：实测间隔达到 8 ms 时芯片会直接启动应用。
		if err := mc.SetModemLines(true, false); err != nil {
			return err
		}
		if err := wait(ctx, bootHold); err != nil {
			return err
		}
	}
	return mc.SetModemLines(false, false)
}
