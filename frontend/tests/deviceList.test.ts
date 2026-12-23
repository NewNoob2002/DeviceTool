import assert from 'node:assert/strict';
import { test } from 'node:test';
import { staleListToken } from '../src/shell/deviceList.ts';

test('device list is rescanned only when it no longer matches the connected device', () => {
  const app = { Key: 'usb:SN1', Mode: 'app' };
  const serial = { Key: 'serial:/dev/ttyUSB0', Mode: '' };
  assert.equal(staleListToken(null, [serial]), '');
  assert.equal(staleListToken(app, [serial, app]), '');
  // 首次写号升级：列表里仍是以芯片 UID 枚举的 Boot。
  assert.equal(staleListToken(app, [{ Key: 'usb:HC32F460-00', Mode: 'boot' }]), 'usb:SN1|app');
  assert.equal(staleListToken(app, [{ Key: 'usb:SN1', Mode: 'boot' }]), 'usb:SN1|app');
  assert.equal(staleListToken({ ...serial, Mode: 'app' }, [serial]), '');
});
