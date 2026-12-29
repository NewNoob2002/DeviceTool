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
	"math/rand"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"devicetool/core/transport"
	"devicetool/core/transport/fake"
	"devicetool/core/updater"
	"devicetool/internal/proptest"
)

func randomChunks(rng *rand.Rand, wire []byte) []fake.Step {
	var steps []fake.Step
	for len(wire) > 0 {
		n := min(rng.Intn(17)+1, len(wire))
		steps = append(steps, fake.Step{Data: wire[:n]})
		wire = wire[n:]
	}
	return steps
}

// 修复 24e17f2：状态字节位置只由应答正文长度决定，与 SYNC 协商出的状态长度无关。
// 曾按 SYNC 的状态长度从尾部截取，MD5 应答长度不同时会读错状态与正文。
func TestPropertyROMStatusFollowsBody(t *testing.T) {
	proptest.Run(t, 400, func(t *testing.T, rng *rand.Rand) {
		op := proptest.Pick(rng, OpSPIAttach, OpSPISetParams, OpChangeBaud, OpFlashDeflBegin, OpFlashDeflData, OpSPIFlashMD5)
		body := make([]byte, proptest.Pick(rng, 0, 32))
		rng.Read(body)
		// 前两字节为状态与错误码，其后是取值不受保证的保留字节。
		status := make([]byte, rng.Intn(3)+2)
		rng.Read(status)
		status[0] = 0
		outcome := rng.Intn(4)
		reply := append(slices.Clone(body), status...)
		switch outcome {
		case 1: // 完整正文后报告错误
			reply[len(body)] = 1
		case 2: // ROM 出错时只返回状态
			reply = slices.Clone(status)
			reply[0] = 1
		case 3: // 截断
			reply = reply[:rng.Intn(len(body)+2)]
		}

		var wire []byte
		for range rng.Intn(4) { // 其他命令的迟到应答必须忽略
			wire = append(wire, romResponse(op^0x40, nil, byte(rng.Intn(2)), 9)...)
		}
		wire = append(wire, romResponse(op, reply)...)
		tr := fake.New(transport.Info{}, randomChunks(rng, wire)...)
		c := client{tr: tr, statusBytes: proptest.Pick(rng, 2, 4)}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		got, err := c.receive(ctx, op, len(body))
		var failure *romError
		switch outcome {
		case 0:
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("body=%x err=%v, want %x (status %x, sync status %d)", got, err, body, status, c.statusBytes)
			}
		case 1, 2:
			if !errors.As(err, &failure) || failure.op != op || failure.code != status[1] {
				t.Fatalf("error = %v, want ROM error 0x%02x", err, status[1])
			}
		case 3:
			if err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("truncated reply %x: err = %v", reply, err)
			}
		}
	})
}

// 修复 24e17f2：前 k 次 SYNC 失败时，每次复位内最多重试 syncTriesPerBoot 次，共 len(bootHolds) 次复位；
// 只要其中一次成功就应完整烧录，全部失败则不得发出擦写命令。
func TestPropertyFlashToleratesSyncFailures(t *testing.T) {
	proptest.Run(t, 60, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			const maxSyncs = len(bootHolds) * syncTriesPerBoot
			failures := rng.Intn(maxSyncs + 1)
			raw := make([]byte, rng.Intn(6000)+1)
			rng.Read(raw)
			status := make([]byte, proptest.Pick(rng, 2, 4))
			var syncs int
			var compressed, written []byte
			var erased bool
			tr := fake.New(transport.Info{BaudRate: BootBaud})
			tr.SetResponder(func(frame []byte) []fake.Step {
				var d SLIPDecoder
				p := d.Feed(frame)[0]
				op, data := p[1], p[8:]
				var body []byte
				switch op {
				case OpSync:
					syncs++
					if syncs <= failures {
						switch rng.Intn(4) {
						case 0:
							return nil // 无应答
						case 1:
							return []fake.Step{{Err: errors.New("framing error")}}
						case 2:
							return []fake.Step{{Data: []byte{0xc0, 1, op, 4, 0, 0xdb}}} // 残帧
						default:
							return []fake.Step{{Data: romResponse(op, nil, 0, 0, 0)}} // 非法状态长度
						}
					}
					burst := bytes.Repeat(romResponse(op, nil, status...), rng.Intn(8)+1)
					return randomChunks(rng, burst)
				case OpFlashDeflBegin:
					erased = true
				case OpFlashDeflData:
					compressed = append(compressed, data[16:]...)
				case OpSPIFlashMD5:
					z, err := zlib.NewReader(bytes.NewReader(compressed))
					if err != nil {
						t.Error(err)
						return nil
					}
					if written, err = io.ReadAll(z); err != nil {
						t.Error(err)
					}
					body = fmt.Appendf(nil, "%x", md5.Sum(written))
				}
				return randomChunks(rng, romReply(op, data, body, status...))
			})
			err := flash(t.Context(), tr, raw, updater.FlashOptions{Offset: 0x10000}, noWait)
			boots := min(failures/syncTriesPerBoot+1, len(bootHolds))
			wantModem := slices.Repeat(classic, boots)
			if failures == maxSyncs {
				if err == nil || erased || syncs != maxSyncs || !slices.Equal(tr.ModemChanges(), wantModem) {
					t.Fatalf("err=%v erased=%t syncs=%d modem=%v", err, erased, syncs, tr.ModemChanges())
				}
				return
			}
			if err != nil || !bytes.Equal(written, raw) || syncs != failures+1 ||
				!slices.Equal(tr.ModemChanges(), slices.Concat(wantModem, hard)) {
				t.Fatalf("failures=%d err=%v written=%d/%d syncs=%d modem=%v",
					failures, err, len(written), len(raw), syncs, tr.ModemChanges())
			}
		})
	})
}

// 修复 24e17f2：单个数据块解压写入可能超过普通命令的 3 s，10 s 内的慢应答都应接受。
func TestPropertyFlashAcceptsSlowDataBlocks(t *testing.T) {
	proptest.Run(t, 40, func(t *testing.T, rng *rand.Rand) {
		synctest.Test(t, func(t *testing.T) {
			raw := make([]byte, rng.Intn(5000)+1)
			rng.Read(raw)
			tr := fake.New(transport.Info{BaudRate: BootBaud})
			tr.SetResponder(func(frame []byte) []fake.Step {
				var d SLIPDecoder
				p := d.Feed(frame)[0]
				step := fake.Step{Data: romReply(p[1], p[8:], nil, 0, 0, 0, 0)}
				if p[1] == OpFlashDeflData {
					if n := int(binary.LittleEndian.Uint32(p[8:])); n != len(p)-24 {
						t.Errorf("block length = %d, want %d", n, len(p)-24)
					}
					step.Delay = time.Duration(rng.Int63n(int64(dataTimeout) * 9 / 10))
				}
				return []fake.Step{step}
			})
			if err := flash(t.Context(), tr, raw, updater.FlashOptions{SkipMD5: true}, noWait); err != nil {
				t.Fatal(err)
			}
		})
	})
}
