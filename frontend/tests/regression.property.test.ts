// 历史缺陷的性质测试。映射见 docs/invariants.md。
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Transport } from '../bindings/devicetool/core/product/models.ts';
import { runDebugFirstLoad } from '../src/debugInit.ts';
import { translator } from '../src/i18n.ts';
import { speakerAudioNotice, speakerModeNotice } from '../src/products/extspeaker/types.ts';
import { connectionHelp } from '../src/shell/connectionHelp.ts';
import { forAll } from './proptest.ts';

test('267c928：任意能力组合、耗时和卸载时机下，首次加载不并发且保持顺序', () => forAll(200, async (rng) => {
  let running = 0;
  let mounted = true;
  const calls: number[] = [];
  const total = rng.int(7);
  const enabled = Array.from({ length: total }, () => rng.bool());
  const unmountAt = rng.int(total + 2);
  const steps = enabled.map((on, i) => on ? async () => {
    assert.equal(running, 0, `step ${i} overlapped`);
    running++;
    calls.push(i);
    for (let ticks = rng.int(6); ticks > 0; ticks--) await Promise.resolve();
    if (i === unmountAt) mounted = false;
    running--;
  } : undefined);
  await runDebugFirstLoad(steps, () => mounted);
  const last = enabled[unmountAt] ? unmountAt : total;
  assert.deepEqual(calls, enabled.flatMap((on, i) => on && i <= last ? [i] : []));
}));

test('383dc3e：USB-Serial 桥片产品不会显示成 RS232 或原生 USB', () => forAll(300, (rng) => {
  const kind = rng.pick(['usb', 'serial'] as const);
  const bridges = rng.pick([undefined, null, [], [{ vid: 0x1a86, pid: 0x55d3 }]]);
  const boot = rng.pick([undefined, 0, 115200, 230400]);
  const auto = rng.pick([undefined, false, true]);
  const vid = rng.pick([undefined, 0, 0xcafe]);
  const help = connectionHelp({ kind, vid, usb_bridges: bridges, boot_baud: boot, auto_baud: auto } as Transport);
  const bridged = kind === 'serial' && !!bridges?.length;
  assert.equal(help.usb, kind === 'usb');
  assert.equal(help.message, kind === 'usb' ? 'shellUsbHelp' : bridged ? 'shellUsbSerialHelp' : 'shellSerialHelp');
  assert.equal(help.badge.startsWith('USB-Serial'), bridged);
  assert.equal(help.badge.startsWith('RS232'), kind === 'serial' && !bridged);
  // 只有固定波特率才显示数值，自动匹配的产品没有唯一波特率。
  assert.equal(/ · \d+$/.test(help.badge), bridged && !!boot && !auto);
  assert.doesNotMatch(help.badge, /undefined|null/);
  for (const locale of ['zh-CN', 'en'] as const) {
    assert.doesNotMatch(translator(locale)(help.message, { vid: help.vid }), /undefined|\{\w+\}/);
  }
}));

test('4088810：非正常模式的提示优先于音频未就绪和静音', () => forAll(300, (rng) => {
  const Mode = rng.int(5);
  const Volume = rng.pick([0, 1, 60, 100]);
  const AudioReady = rng.bool();
  const notice = speakerAudioNotice({ Mode, Volume, AudioReady, Tone: 0, TestTone: 0 });
  if (Mode === 1 || Mode === 2) {
    assert.equal(notice, speakerModeNotice(Mode));
    assert.ok(notice);
  } else {
    assert.equal(notice, !AudioReady ? 'speakerAudioUnavailable' : Volume === 0 ? 'speakerAudioMuted' : undefined);
  }
}));
