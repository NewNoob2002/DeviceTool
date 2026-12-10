// Debug 配置页数值与端口选择纯函数校验单测。运行：npm --prefix frontend test
import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  validateConfigDraft,
  validateNumericConfigInput,
  type ConfigEntryMeta,
} from '../src/configValidation.ts';
import { configValidator, validatePortSelectVidPid } from '../src/products/usbhost/configValidation.ts';

const usbBaudEntry: ConfigEntryMeta = { Key: 2, Name: 'usb.baud', Min: 1200, Max: 921600, Unit: 0 };
const uartBaudEntry: ConfigEntryMeta = { Key: 10, Name: 'uart.baud', Min: 9600, Max: 230400, Unit: 0 };
const logPeriodEntry: ConfigEntryMeta = { Key: 12, Name: 'log.period_ms', Min: 1000, Max: 60000, Unit: 3 };
const slamCurrentEntry: ConfigEntryMeta = { Key: 2, Name: 'charge_current_limit', Min: 100, Max: 2000, Unit: 1 };

test('合法边界值与中间值校验通过', () => {
  for (const val of ['1200', '115200', '921600', ' 230400 ']) {
    const res = validateNumericConfigInput(val, usbBaudEntry, 'bps');
    assert.equal(res.valid, true, `expected ${val} to be valid`);
    assert.equal(res.error, null);
    assert.equal(res.value, Number(val.trim()));
  }
});

test('低于下限或高于上限返回带范围和单位的红字提示', () => {
  const low = validateNumericConfigInput('1199', usbBaudEntry, 'bps');
  assert.equal(low.valid, false);
  assert.deepEqual(low.error, { key: 'debugValidationRange', params: { range: '1200..921600 bps' } });

  const high = validateNumericConfigInput('250000', uartBaudEntry, 'bps');
  assert.equal(high.valid, false);
  assert.deepEqual(high.error, { key: 'debugValidationRange', params: { range: '9600..230400 bps' } });

  const slamHigh = validateNumericConfigInput('2500', slamCurrentEntry, 'mA');
  assert.equal(slamHigh.valid, false);
  assert.deepEqual(slamHigh.error, { key: 'debugValidationRange', params: { range: '100..2000 mA' } });
});

test('空串、小数、非数字与 int32 溢出均被拒绝', () => {
  for (const [bad, key] of [
    ['', 'debugValidationIntegerMissing'],
    ['   ', 'debugValidationIntegerMissing'],
    ['115200.5', 'debugValidationIntegerOnly'],
    ['12e3', 'debugValidationIntegerOnly'],
    ['abc', 'debugValidationIntegerOnly'],
    ['999999999999', 'debugValidationInt32'],
  ]) {
    const res = validateNumericConfigInput(bad, logPeriodEntry, 'ms');
    assert.equal(res.valid, false, `expected "${bad}" to be invalid`);
    assert.equal(res.value, null);
    assert.deepEqual(res.error, { key, params: { range: '1000..60000 ms' } });
  }
});

test('USBHost usb.port_select vid_pid 校验与 int32 打包', () => {
  const ok = validatePortSelectVidPid('1A86', '7523');
  assert.equal(ok.valid, true);
  assert.equal(ok.packed, (0x1a86 << 16) | 0x7523);

  const zeroVid = validatePortSelectVidPid('0000', '7523');
  assert.equal(zeroVid.valid, false);
  assert.deepEqual(zeroVid.error, { key: 'debugValidationVidZero' });

  const badPid = validatePortSelectVidPid('1A86', 'ZZZZ');
  assert.equal(badPid.valid, false);
  assert.deepEqual(badPid.error, { key: 'debugValidationPidHex' });
});

test('validateConfigDraft 汇总多项非法输入并允许合法表单通过', () => {
  const entries: ConfigEntryMeta[] = [
    { Key: 1, Name: 'usb.baud_mode', Min: 0, Max: 1 },
    usbBaudEntry,
    { Key: 9, Name: 'usb.port_select', Min: -2147483648, Max: 2147483647 },
    uartBaudEntry,
    logPeriodEntry,
  ];
  const validSummary = validateConfigDraft(
    entries,
    { 2: '115200', 10: '115200', 12: '5000' },
    { 1: 0, 2: 115200, 9: 0, 10: 115200, 12: 5000 },
    configValidator(),
  );
  assert.equal(validSummary.hasErrors, false);
  assert.equal(validSummary.errorCount, 0);

  const invalidSummary = validateConfigDraft(
    entries,
    { 2: '9999999', 10: '115200', 12: '' },
    { 1: 0, 2: 9999999, 9: 0, 10: 115200, 12: 5000 },
    configValidator({ vid: '0000', pid: '7523' }),
  );
  assert.equal(invalidSummary.hasErrors, true);
  assert.equal(invalidSummary.errorCount, 3);
  assert.ok(invalidSummary.errors[2]);
  assert.ok(invalidSummary.errors[9]);
  assert.ok(invalidSummary.errors[12]);
  assert.equal(invalidSummary.errors[10], undefined);
});
