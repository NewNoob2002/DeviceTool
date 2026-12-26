/**
 * 页面首次打开时的读取门控：设备空闲时放行，每个标识只放行一次。
 *
 * 后端每次设备调用在返回前都持有设备操作锁，并发读取会让后到的调用失败
 * （USBHost 台架冒烟 2026-12-06）。调用方放行后须立即通过 `onaction` 发起读取，
 * 它会同步置忙，其余读取因此等到下一次空闲。设备忙时不消耗机会。
 */
export function createFirstLoad() {
  const requested = new Set<string>();
  return (id: string, idle: boolean): boolean => {
    if (!idle || requested.has(id)) return false;
    requested.add(id);
    return true;
  };
}
