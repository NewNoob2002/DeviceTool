import assert from 'node:assert/strict';
import test from 'node:test';
import { compareFirmwareVersion } from '../src/firmwareVersion.ts';

test('firmware versions are ordered only when their format defines an order', () => {
  for (const [image, current, want] of [
    ['V1.0.0-test2', 'V1.0.0-test1', 'newer'],
    ['V1.0.0-test10', 'V1.0.0-test9', 'newer'],
    ['V1.0.0-test1', 'V1.0.0-test2', 'older'],
    ['V1.0.0', 'V1.0.0-test2', 'newer'],
    ['V1.0.0-test2', 'V1.0.0', 'older'],
    ['V1.10.0', 'V1.9.9', 'newer'],
    ['V0.9.0', 'V1.0.0-test1', 'older'],
    ['V1.0.0', '1.0.0', 'same'],
    ['1.2', 'v1.2.0', 'same'],
    ['V1.0.0-rc1', 'V1.0.0-test2', 'unknown'],
    ['1.0.0-5-gabcdef0', '1.0.0', 'unknown'],
    ['1.0.0-dirty', '1.0.0', 'unknown'],
    ['V1.0.0-test1', 'idf-v6.1-stable-1', 'unknown'],
    ['idf-v6.1-stable-1', 'idf-v6.1-stable-1', 'same'],
    ['', 'V1.0.0', 'unknown'],
    ['V1.0.0', '', 'unknown'],
  ] as const) {
    assert.equal(compareFirmwareVersion(image, current), want, `${image} vs ${current}`);
  }
});
