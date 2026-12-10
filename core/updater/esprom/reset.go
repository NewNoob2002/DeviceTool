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
	return reset(ctx, mc, true, sleep)
}

func HardReset(ctx context.Context, mc transport.ModemController) error {
	return reset(ctx, mc, false, sleep)
}

func reset(ctx context.Context, mc transport.ModemController, bootloader bool, wait sleeper) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, mc.SetDTR(false), mc.SetRTS(false))
		}
	}()
	if err := mc.SetDTR(false); err != nil {
		return err
	}
	if err := mc.SetRTS(true); err != nil {
		return err
	}
	if err := wait(ctx, 100*time.Millisecond); err != nil {
		return err
	}
	if bootloader {
		if err := mc.SetDTR(true); err != nil {
			return err
		}
	}
	if err := mc.SetRTS(false); err != nil {
		return err
	}
	if !bootloader {
		return nil
	}
	if err := wait(ctx, 50*time.Millisecond); err != nil {
		return err
	}
	return mc.SetDTR(false)
}
