// 历史缺陷的性质测试。映射见 docs/invariants.md。
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { Transport } from '../bindings/devicetool/core/product/models.ts';
import { createFirstLoad } from '../src/firstLoad.ts';
import { translator } from '../src/i18n.ts';
import { speakerAudioNotice, speakerModeNotice } from '../src/products/extspeaker/types.ts';
import { connectionHelp } from '../src/shell/connectionHelp.ts';
import { forAll } from './proptest.ts';

test('267c928：任意页面组合、耗时和卸载时机下，首次读取不并发且各执行一次', () => forAll(200, async (rng) => {
  const firstLoad = createFirstLoad();
  const pages = Array.from({ length: rng.int(7) }, (_, i) => String(i));
  const calls: string[] = [];
  let running = 0;
  let busy = rng.bool();
  let mounted = true;
  // 与界面一致：每次状态变化后所有页面重新判断，读取同步置忙，结束后解除。
  const settle = async () => {
    for (const id of rng.bool() ? pages : [...pages].reverse()) {
      if (!mounted || !firstLoad(id, !busy)) continue;
      busy = true;
      assert.equal(running++, 0, `load ${id} overlapped`);
      calls.push(id);
      for (let ticks = rng.int(6); ticks > 0; ticks--) await Promise.resolve();
      running--;
      if (rng.int(10) === 0) mounted = false;
      busy = false;
    }
  };
  await Promise.all([settle(), settle()]);
  busy = false;
  while (mounted && calls.length < pages.length) await Promise.all([settle(), settle()]);
  assert.equal(new Set(calls).size, calls.length);
  if (mounted) assert.deepEqual([...calls].sort(), pages);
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
