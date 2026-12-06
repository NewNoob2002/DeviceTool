// Debug 页首次加载回归：后端设备锁不允许并发调用。运行：npm test
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { runDebugFirstLoad } from '../src/debugInit.ts';

/** 模拟后端设备操作锁：被占用时再次调用直接失败，与真机现象一致。 */
function fakeDevice() {
  let busy = false;
  const calls: string[] = [];
  const op = (name: string) => async () => {
    if (busy) throw new Error(`${name}: device busy`);
    busy = true;
    calls.push(name);
    await new Promise((r) => setTimeout(r, 5));
    busy = false;
  };
  return { op, calls };
}

test('首次加载串行执行，不触发设备锁争用', async () => {
  const dev = fakeDevice();
  await runDebugFirstLoad([dev.op('telemetry'), dev.op('drivers'), dev.op('config')], () => true);
  assert.deepEqual(dev.calls, ['telemetry', 'drivers', 'config']);
});

test('并发发起会争用设备锁（证明替身能复现原缺陷）', async () => {
  const dev = fakeDevice();
  const results = await Promise.allSettled([dev.op('telemetry')(), dev.op('drivers')(), dev.op('config')()]);
  assert.equal(results.filter((r) => r.status === 'rejected').length, 2);
});

test('跳过不具备的能力', async () => {
  const dev = fakeDevice();
  await runDebugFirstLoad([undefined, dev.op('drivers'), undefined], () => true);
  assert.deepEqual(dev.calls, ['drivers']);
});

test('卸载后不再发起后续读取', async () => {
  const dev = fakeDevice();
  let mounted = true;
  const first = dev.op('telemetry');
  await runDebugFirstLoad([async () => { await first(); mounted = false; }, dev.op('drivers')], () => mounted);
  assert.deepEqual(dev.calls, ['telemetry']);
});
