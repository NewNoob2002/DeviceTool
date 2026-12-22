import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { createPageRegistry } from '../src/shell/pageRegistry.ts';
import { registersTab, speakerPage, telemetryTab } from '../src/products/extspeaker/registration.ts';
import { validMAC } from '../src/products/extspeaker/types.ts';

type Feature = { page: string; id: string };
function features(product: string): Feature[] {
  return JSON.parse(readFileSync(new URL(`../../products/${product}/descriptor.json`, import.meta.url), 'utf8')).features;
}

test('main pages are ordered and filtered by declared features and product', () => {
  const registry = createPageRegistry();
  registry.registerPage(speakerPage);
  registry.registerPage({ id: 'rtcm', product: 'usbhost', title: 'shellRtcm', order: 70 });
  registry.registerPage({ id: 'debug', title: 'shellDebug', order: 60 });
  registry.registerPage({ id: 'slots', title: 'shellSlots', order: 30 });
  registry.registerPage({ id: 'upgrade', title: 'shellUpgrade', order: 20, always: true });
  registry.registerPage({ id: 'admin', title: 'shellAdmin', order: 50 });
  registry.registerPage({ id: 'production', title: 'shellProduction', order: 40 });
  registry.registerPage({ id: 'info', title: 'shellInfo', order: 10, always: true });

  const ids = (product: string | undefined, declared?: Feature[]) =>
    registry.resolvePages(product, declared).map(page => page.id);
  assert.deepEqual(ids(undefined), ['info', 'upgrade']);
  assert.deepEqual(ids('slam', features('slam')), ['info', 'upgrade', 'production', 'admin', 'debug']);
  assert.deepEqual(ids('usbhost', features('usbhost')), ['info', 'upgrade', 'slots', 'production', 'debug', 'rtcm']);
  assert.deepEqual(ids('usbhost', []), ['info', 'upgrade']);
  assert.deepEqual(ids('extspeaker', features('extspeaker')), ['info', 'speaker', 'upgrade', 'production', 'debug']);
});

test('debug subtabs preserve declaration, capability gating, and product-specific order', () => {
  const registry = createPageRegistry();
  const component = () => ({});
  registry.registerDebugSubtab({ id: 'logs', title: 'debugLogsTab', order: 40, component });
  registry.registerDebugSubtab({ id: 'link', product: 'usbhost', title: 'debugLinkTab', order: 10, component });
  registry.registerDebugSubtab({ ...telemetryTab, component });
  registry.registerDebugSubtab({ ...registersTab, component });
  registry.registerDebugSubtab({ id: 'config', title: 'debugConfigTab', order: 25, component });
  registry.registerDebugSubtab({ id: 'telemetry', product: 'slam', title: 'debugTelemetryTab', order: 10, component });
  registry.registerDebugSubtab({
    id: 'registers', product: 'slam', title: 'debugRegistersTab', order: 30, requiresDeclaration: true, component,
  });
  registry.registerDebugSubtab({
    id: 'stats', product: 'usbhost', title: 'debugStatsTab', order: 20, features: ['stats', 'link'], component,
  });

  const ids = (product: string, declared: Feature[]) =>
    registry.resolveDebugSubtabs(product, declared, declared).map(tab => tab.id);
  const slam = features('slam');
  const usbhost = features('usbhost');
  assert.deepEqual(ids('slam', slam), ['telemetry', 'config', 'registers', 'logs']);
  assert.deepEqual(ids('slam', slam.filter(f => f.id !== 'registers')), ['telemetry', 'config', 'logs']);
  assert.deepEqual(ids('usbhost', usbhost), ['link', 'stats', 'config', 'logs']);
  const speaker = features('extspeaker');
  assert.deepEqual(ids('extspeaker', speaker), ['telemetry', 'config', 'registers', 'logs']);
  assert.deepEqual(ids('extspeaker', speaker.filter(f => f.id !== 'registers')), ['telemetry', 'config', 'logs']);
  assert.deepEqual(
    registry.resolveDebugSubtabs('extspeaker', speaker, speaker).filter(tab => tab.enabled).map(tab => tab.id),
    ['telemetry', 'config', 'registers'],
  );

  const telemOnly = usbhost.filter(f => f.id === 'link');
  assert.deepEqual(
    registry.resolveDebugSubtabs('usbhost', usbhost, telemOnly).map(tab => [tab.id, tab.enabled]),
    [['link', true], ['stats', true], ['config', false], ['logs', false]],
  );
  assert(registry.resolveDebugSubtabs('slam', slam, []).every(tab => !tab.enabled));
});

test('config editors and hints are scoped to the registered product', () => {
  const registry = createPageRegistry();
  const slam = { hint: () => 'hint' };
  const usbhost = { component: () => ({}) };
  const extspeaker = { timing: () => ({ text: 'timing' }) };
  registry.registerConfigEditor('slam', slam);
  registry.registerConfigEditor('usbhost', usbhost);
  registry.registerConfigEditor('extspeaker', extspeaker);
  assert.equal(registry.getConfigEditor('slam'), slam);
  assert.equal(registry.getConfigEditor('usbhost'), usbhost);
  assert.equal(registry.getConfigEditor('extspeaker'), extspeaker);
  assert.equal(registry.getConfigEditor('unknown'), undefined);
});

test('duplicate registrations are rejected within their scope', () => {
  const registry = createPageRegistry();
  const page = { id: 'info', title: 'shellInfo', order: 10 } as const;
  const tab = { id: 'link', title: 'debugLinkTab', order: 10, component: () => ({}) } as const;
  registry.registerPage(page);
  assert.throws(() => registry.registerPage(page), /Duplicate/);
  registry.registerDebugSubtab({ ...tab, product: 'usbhost' });
  registry.registerDebugSubtab({ ...tab, product: 'extspeaker' });
  assert.throws(() => registry.registerDebugSubtab({ ...tab, product: 'usbhost' }), /Duplicate/);
  assert.throws(() => registry.registerDebugSubtab(tab), /Duplicate/);
  registry.registerConfigEditor('usbhost', {});
  assert.throws(() => registry.registerConfigEditor('usbhost', {}), /Duplicate/);
});

test('speaker MAC validation accepts six hex octets and rejects reserved addresses', () => {
  assert(validMAC('aa:bb:cc:dd:ee:ff'));
  for (const mac of ['00:00:00:00:00:00', 'FF:FF:FF:FF:FF:FF', 'aa:bb:cc:dd:ee', 'aa-bb-cc-dd-ee-ff']) {
    assert(!validMAC(mac), mac);
  }
});
