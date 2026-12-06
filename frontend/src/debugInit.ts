/** Debug 页首次加载的一步；返回 Promise 时其 resolve 前一直占用设备操作锁。 */
export type DebugLoadStep = () => Promise<unknown>;

/**
 * 依次执行 Debug 页首次加载的读取。
 *
 * 后端每次设备调用在返回前都持有设备操作锁，并发发起遥测、驱动列表和配置读取会
 * 让后到的调用因锁被占而失败（USBHost 台架冒烟 2026-12-06）。因此必须串行；
 * 页面卸载后 `active()` 变为 false，不再发起后续步骤。
 *
 * @param steps 按顺序执行的步骤，`undefined` 表示设备不具备该能力而跳过。
 * @param active 页面仍挂载时返回 true。
 * @returns 全部步骤结束或页面卸载后 resolve。
 */
export async function runDebugFirstLoad(
  steps: ReadonlyArray<DebugLoadStep | undefined>,
  active: () => boolean,
): Promise<void> {
  for (const step of steps) {
    if (!active()) return;
    if (step) await step();
  }
}
