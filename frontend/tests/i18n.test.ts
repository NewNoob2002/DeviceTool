import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import test from 'node:test';
import { dictionaries, initialLocale, translateMessage, translator } from '../src/i18n.ts';
import * as backend from '../src/messages/backend.ts';
import * as debug from '../src/messages/debug.ts';
import * as maintenance from '../src/messages/maintenance.ts';
import * as monitor from '../src/messages/monitor.ts';
import * as shell from '../src/messages/shell.ts';
import * as speaker from '../src/messages/speaker.ts';

function placeholders(text: string) {
  return [...new Set(Array.from(text.matchAll(/\{(\w+)\}/g), match => match[1]))].sort();
}

test('both dictionaries define every key and use the same parameters', () => {
  const keys = new Set<string>();
  for (const { zh, en } of [backend, debug, maintenance, monitor, shell, speaker]) {
    assert.deepEqual(Object.keys(en).sort(), Object.keys(zh).sort());
    for (const [key, text] of Object.entries(zh)) {
      assert(!keys.has(key), `duplicate key ${key}`);
      keys.add(key);
      const english = (en as Record<string, string>)[key];
      assert(text.trim() && english.trim(), `empty translation for ${key}`);
      assert.deepEqual(placeholders(english), placeholders(text), key);
    }
  }
  assert.deepEqual(Object.keys(dictionaries.en).sort(), [...keys].sort());
});

test('every backend message key has a frontend translation', () => {
  for (const folder of ['app', 'products']) {
    const directory = new URL(`../../${folder}/`, import.meta.url);
    const files = readdirSync(directory, { recursive: true, encoding: 'utf8' });
    for (const file of files.filter(name => name.endsWith('.go') && !name.endsWith('_test.go'))) {
      const source = readFileSync(new URL(file, directory), 'utf8');
      for (const [, key] of source.matchAll(/"(backend\.[\w.]*\w)"/g)) {
        assert(Object.hasOwn(backend.zh, key), `${file}: missing translation for ${key}`);
      }
    }
  }
});

test('startup prefers a saved locale and otherwise honors English browser variants', () => {
  assert.equal(initialLocale(), 'zh-CN');
  assert.equal(initialLocale(null, 'fr-FR'), 'zh-CN');
  assert.equal(initialLocale(null, 'en-GB'), 'en');
  assert.equal(initialLocale('zh-CN', 'en-US'), 'zh-CN');
  assert.equal(initialLocale('en', 'zh-CN'), 'en');
  assert.equal(initialLocale('invalid', 'en'), 'en');
});

test('nested backend diagnostics translate without losing raw device and system text', () => {
  const raw = 'open /dev/ttyACM0: permission denied';
  const nested = 'i18n:' + JSON.stringify(['backend.reconnect.sameDeviceTimeout', { error: raw }]);
  const joined = 'i18n:' + JSON.stringify(['backend.errors.joined', { first: nested, second: '原始固件日志' }]);
  const en = translator('en');
  const zh = translator('zh-CN');
  assert.equal(translateMessage(joined, en), `${en('backend.reconnect.sameDeviceTimeout', { error: raw })}\n原始固件日志`);
  assert.equal(translateMessage(joined, zh), `${zh('backend.reconnect.sameDeviceTimeout', { error: raw })}\n原始固件日志`);
  for (const unknown of [raw, 'i18n:[broken', 'i18n:["vendor.raw"]']) {
    assert.equal(translateMessage(unknown, en), unknown);
  }
});
