<script lang="ts">
  import type { SlotView, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { formatBytes, hasFeature, swapMagicName } from './display';

  let {
    state: snapshot,
    busy,
    loading,
    onrefresh,
    ontoBootAndRead,
    ongoUpgrade,
  }: {
    state: State;
    busy: boolean;
    loading: boolean;
    onrefresh: () => void;
    ontoBootAndRead: () => void;
    ongoUpgrade: () => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const slots = $derived(snapshot.Slots);
  const capacity = $derived(snapshot.Info?.ImageCapacity || 204800);
  const supported = $derived(hasFeature(device, 'slot_info'));

  function bootValid(s: SlotView): boolean {
    return s.State === 1 && (s.ValidFlags & 0x03) === 0x03;
  }

  const summary = $derived.by(() => {
    if (!slots) return null;
    const p = slots.Primary;
    const sec = slots.Secondary;
    const pValid = bootValid(p);
    const sValid = bootValid(sec);
    if (!pValid && !sValid) {
      return { tone: 'error', text: '两槽均无效或为空，设备停留在 Boot Recovery 等待恢复固件。' };
    }
    if (!pValid) {
      return { tone: 'warn', text: 'Primary 槽无效；建议立即前往固件升级页刷入已签名镜像。' };
    }
    if (sec.State === 1 && sec.SwapMagic === 1 && sec.ImageOK === 0) {
      return { tone: 'info', text: 'Secondary 槽存在待交换试运行镜像（swap_magic=good, image_ok=0），下次正常启动将触发 MCUboot 镜像交换。' };
    }
    if (p.ImageOK === 1 && sec.State === 0) {
      return { tone: 'ok', text: 'Primary 已确认正常运行，Secondary 为空。' };
    }
    if (p.ImageOK === 0) {
      return { tone: 'warn', text: 'Primary 处于未确认试运行态（image_ok=0），未自确认前重启可能回滚。' };
    }
    return { tone: 'ok', text: '双槽状态已校验完成。' };
  });

  const needsRecovery = $derived(!!slots && !bootValid(slots.Primary));

  function slotOccupancy(size: number): number {
    if (!capacity || size <= 0) return 0;
    return Math.min(100, Math.round((size / capacity) * 100));
  }
</script>

{#if !device}
  <section class="panel"><p class="muted">请先连接设备。</p></section>
{:else if device.Mode !== 'boot'}
  <section class="panel placeholder">
    <h3>需要在 Boot Recovery 下读取槽信息</h3>
    <p class="muted">槽信息由 Bootloader 直接校验 Primary/Secondary 双槽镜像头与签名（App 返回 UNSUPPORTED_COMMAND）。</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? '当前固件未声明 REBOOT 能力' : !device.SerialNumber ? '缺少设备序列号，无法重连核对' : undefined}
        onclick={ontoBootAndRead}
      >重启进入 Boot Recovery 并读取槽信息</button>
    </div>
    {#if !device.CanReboot || !device.SerialNumber}
      <p class="inline-warning warn">{device.CanReboot ? '缺少设备序列号，请先完成产测或手动进入 Boot Recovery。' : '当前固件未声明 REBOOT 能力，请手动进入 Boot Recovery。'}</p>
    {/if}
  </section>
{:else if !supported}
  <section class="panel error-panel">
    <h3>当前 Boot 固件不支持 SLOT_INFO</h3>
    <p>设备未在 FWUP HELLO 中声明能力位 6（<code>0x40</code>），无法读取双槽校验状态。</p>
  </section>
{:else}
  <div class="panel">
    <div class="panel-header">
      <div>
        <h3>双槽引导与签名校验</h3>
        <p class="subtle">
          {#if loading}
            正在由 Boot 执行双槽签名校验，Secondary 满时可能耗时约 2–3 s…
          {:else if slots}
            最近校验时间：<span class="mono">{slots.FetchedAt}</span>
          {:else}
            点击「刷新槽信息」触发 Boot 实时校验（单次超时 3 s）。
          {/if}
        </p>
      </div>
      <div class="actions" style="margin-top: 0;">
        {#if slots?.HashMatch}<span class="badge badge-ok">双槽哈希一致</span>{/if}
        <button class="primary" onclick={onrefresh} disabled={busy || loading}>{loading ? '校验中…' : '刷新槽信息'}</button>
      </div>
    </div>

    {#if snapshot.SlotsError}
      <p class="inline-error">{snapshot.SlotsError}</p>
    {/if}
  </div>

  {#if summary}
    <div
      class="notice"
      class:ok-panel={summary.tone === 'ok'}
      class:warn-panel={summary.tone === 'warn'}
      class:error-panel={summary.tone === 'error'}
      class:info-panel={summary.tone === 'info'}
      style="margin-top: 10px;"
    >
      <span>{summary.text}</span>
      {#if needsRecovery}
        <button class="primary small-btn" onclick={ongoUpgrade}>前往固件升级恢复</button>
      {/if}
    </div>
  {/if}

  {#if slots}
    <div class="two-col" style="margin-top: 10px;">
      {#each [
        { title: 'Primary 槽', addr: '0x00010000 · 200 KiB', slot: slots.Primary },
        { title: 'Secondary 槽', addr: '0x00042000 · 200 KiB', slot: slots.Secondary },
      ] as item (item.title)}
        {@const s = item.slot}
        {@const hdrOk = (s.ValidFlags & 0x01) !== 0}
        {@const sigOk = (s.ValidFlags & 0x02) !== 0}
        {@const compatOk = (s.ValidFlags & 0x04) !== 0}
        {@const pct = slotOccupancy(s.ImageSize)}
        <section class="panel">
          <div class="panel-header">
            <div>
              <h3>{item.title}</h3>
              <span class="subtle mono">{item.addr}</span>
            </div>
            <span class="badge" class:badge-ok={s.State === 1} class:badge-warn={s.State === 0}>
              {s.State === 1 ? '有镜像 (1)' : '空 (0)'}
            </span>
          </div>

          <div class="chip-row">
            <span class="badge" class:badge-ok={hdrOk} class:badge-err={s.State === 1 && !hdrOk}>
              {s.State === 0 ? '— 头部 (bit0)' : hdrOk ? '✓ 头部有效 (bit0)' : '× 头部无效 (bit0)'}
            </span>
            <span class="badge" class:badge-ok={sigOk} class:badge-err={s.State === 1 && !sigOk}>
              {s.State === 0 ? '— 签名 (bit1)' : sigOk ? '✓ 签名有效 (bit1)' : '× 签名无效 (bit1)'}
            </span>
            <span class="badge" class:badge-ok={compatOk} class:badge-warn={s.State === 1 && !compatOk}>
              {s.State === 0 ? '— 兼容 TLV (bit2)' : compatOk ? '✓ 兼容 TLV 匹配 (bit2)' : '! 兼容 TLV 不匹配 (bit2)'}
            </span>
          </div>

          {#if s.State === 1 && hdrOk && sigOk && !compatOk}
            <p class="inline-warning warn">提示：头部与签名有效（MCUboot 可引导），但保护兼容性 TLV 0x00A0 与当前板型不匹配。</p>
          {/if}

          <dl>
            <dt>swap_magic</dt>
            <dd>
              <span class="badge" class:badge-ok={s.SwapMagic === 1} class:badge-err={s.SwapMagic === 2}>
                {swapMagicName(s.SwapMagic)}
              </span>
            </dd>
            <dt>image_ok</dt>
            <dd>
              <span class="badge" class:badge-ok={s.ImageOK === 1} class:badge-warn={s.State === 1 && s.ImageOK === 0}>
                {s.ImageOK === 1 ? '已确认 (1)' : '未确认·试运行 (0)'}
              </span>
            </dd>
            <dt>copy_done</dt>
            <dd>{s.CopyDone === 1 ? '已复制 (1)' : '未复制 (0)'}</dd>
            <dt>镜像版本</dt><dd>{s.State === 1 ? s.Version : '—'}</dd>
            <dt>镜像大小</dt>
            <dd>
              {s.State === 1 ? `${s.ImageSize.toLocaleString()} B (${formatBytes(s.ImageSize)}, ${pct}%)` : '—'}
              {#if s.State === 1}
                <div class="bar-track"><div class="bar-fill" class:warn={pct > 85} class:err={pct > 100} style="width:{pct}%"></div></div>
              {/if}
            </dd>
            <dt>头部 + 保护 TLV</dt><dd>{s.State === 1 ? `${s.HeaderAndProtTLVSize} B` : '—'}</dd>
            <dt>SHA-256 前缀</dt><dd>{s.State === 1 ? s.HashPrefixHex : '—'}</dd>
          </dl>
        </section>
      {/each}
    </div>
  {/if}
{/if}
