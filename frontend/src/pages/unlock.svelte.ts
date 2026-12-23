import type { DebugState } from '../../bindings/devicetool/app/models';

/** 维护模式解锁倒计时。到期后立即视为锁定，不等后端推送。须在组件初始化时调用。 */
export function createUnlockClock(debug: () => DebugState, active: () => boolean) {
  let now = $state(Date.now());
  const seconds = $derived.by(() => {
    const { Unlocked, UnlockExpiresAtUnixMs } = debug();
    return Unlocked && UnlockExpiresAtUnixMs ? Math.max(0, Math.ceil((UnlockExpiresAtUnixMs - now) / 1000)) : 0;
  });
  $effect(() => {
    if (!active() || !debug().Unlocked) return;
    now = Date.now();
    const clock = setInterval(() => { now = Date.now(); }, 1000);
    return () => clearInterval(clock);
  });
  return {
    get seconds() { return seconds; },
    get unlocked() { return seconds > 0; },
  };
}
