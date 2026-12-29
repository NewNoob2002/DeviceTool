import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { blankFlashProducts } from '../src/shell/blankFlash.ts';

const load = (id: string) => JSON.parse(readFileSync(new URL(`../../products/${id}/descriptor.json`, import.meta.url), 'utf8'));
const products = ['slam', 'usbhost', 'extspeaker'].map(load);
const ids = (candidate: Parameters<typeof blankFlashProducts>[0]) => blankFlashProducts(candidate, products).map(p => p.id);

test('blank flashing is offered only on serial ports that can host an ESP32 product', () => {
  assert.deepEqual(ids(undefined), []);
  assert.deepEqual(ids({ Port: '', Product: '', PossibleProducts: null }), []);
  assert.deepEqual(ids({ Port: '/dev/ttyUSB0', Product: '', PossibleProducts: null }), ['extspeaker']);
  assert.deepEqual(ids({ Port: '/dev/ttyUSB0', Product: '', PossibleProducts: ['usbhost', 'extspeaker'] }), ['extspeaker']);
  assert.deepEqual(ids({ Port: '/dev/ttyUSB0', Product: 'extspeaker', PossibleProducts: null }), ['extspeaker']);
  assert.deepEqual(ids({ Port: '/dev/ttyUSB0', Product: 'usbhost', PossibleProducts: null }), []);
});
