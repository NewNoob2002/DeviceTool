import assert from 'node:assert/strict';
import test from 'node:test';
import { usbSerialChip } from '../src/products/usbhost/usbSerialChip.ts';

test('USB serial chip names distinguish the two IDs handled by ch9102', () => {
  assert.equal(usbSerialChip(0x1a86, 0x55d3), 'CH343P');
  assert.equal(usbSerialChip(0x1a86, 0x55d4), 'CH9102');
});

test('CherryUSB serial hardware is identified by the full VID/PID pair', () => {
  assert.equal(usbSerialChip(0x1a86, 0x5523), 'CH341');
  assert.equal(usbSerialChip(0x4348, 0x5523), 'CH340');
  assert.equal(usbSerialChip(0x10c4, 0xea60), 'CP210x');
  assert.equal(usbSerialChip(0x0403, 0x6014), 'FT232H');
  assert.equal(usbSerialChip(0x067b, 0x23a3), 'PL2303HXN GC');
  assert.equal(usbSerialChip(0x2c7c, 0x0125), 'Quectel EC25');
  assert.equal(usbSerialChip(0x0000, 0x55d3), undefined);
  assert.equal(usbSerialChip(0x1a86, 0xffff), undefined);
});
