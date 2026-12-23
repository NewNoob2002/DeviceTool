<script lang="ts">
  import { untrack } from 'svelte';
  import * as Service from '../../../bindings/devicetool/app/service';
  import { hasFeature } from '../../display';
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { PageProps } from '../../shell/pageRegistry';
  import type { UsbHostTelemetryView } from './types';

  let {
    state: snapshot, busy, unlocked: effectivelyUnlocked, onaction,
  }: Pick<PageProps, 'state' | 'busy' | 'onaction'> & { unlocked: boolean } = $props();

  const common = $derived(snapshot.Telemetry);
  const tel = $derived(common?.Product as UsbHostTelemetryView | null | undefined);
  const canClearStats = $derived(hasFeature(snapshot.Device, 'clear_stats'));
  let confirmingClearStats = $state(false);

  let prevStats = $state<{ at: number; rx: number; tx: number; overflow: number } | null>(null);
  let rxRateBps = $state(0);
  let txRateBps = $state(0);
  let rateSeries = $state<{ rx: number; tx: number; overflowed: boolean }[]>([]);

  // 只在遥测更新时追加采样，清零操作可独立重建速率基线。
  $effect(() => {
    const sample = tel;
    const at = common?.UpdatedAtUnixMs;
    if (!sample?.HasForwardStats || at === undefined) return;
    untrack(() => {
      if (prevStats && at > prevStats.at) {
        const elapsed = (at - prevStats.at) / 1000;
        rxRateBps = Math.max(0, sample.RxToRingBytes - prevStats.rx) / elapsed;
        txRateBps = Math.max(0, sample.TxSentBytes - prevStats.tx) / elapsed;
        rateSeries = [...rateSeries.slice(-59), { rx: rxRateBps, tx: txRateBps, overflowed: sample.OverflowCount > prevStats.overflow }];
      }
      if (at !== prevStats?.at) {
        prevStats = { at, rx: sample.RxToRingBytes, tx: sample.TxSentBytes, overflow: sample.OverflowCount };
      }
    });
  });

  async function clearStats() {
    confirmingClearStats = false;
    const cleared = await onaction(async () => {
      await Service.ClearDebugStats();
      return true;
    });
    if (!cleared) return;
    prevStats = null;
    rateSeries = [];
    rxRateBps = 0;
    txRateBps = 0;
    await onaction(() => Service.FetchTelemetry());
  }

  const statsMaxRate = $derived(Math.max(100, ...rateSeries.flatMap(p => [p.rx, p.tx])));
  const statsPathRx = $derived.by(() => {
    if (rateSeries.length < 2) return '';
    const maxV = statsMaxRate;
    return rateSeries
      .map((p, i) => `${i === 0 ? 'M' : 'L'}${((i / (rateSeries.length - 1)) * 600).toFixed(1)},${(82 - (p.rx / maxV) * 74).toFixed(1)}`)
      .join(' ');
  });
  const statsPathTx = $derived.by(() => {
    if (rateSeries.length < 2) return '';
    const maxV = statsMaxRate;
    return rateSeries
      .map((p, i) => `${i === 0 ? 'M' : 'L'}${((i / (rateSeries.length - 1)) * 600).toFixed(1)},${(82 - (p.tx / maxV) * 74).toFixed(1)}`)
      .join(' ');
  });
</script>

<div class="kpi-grid" style="margin-top: 10px;">
  <div class="kpi-card">
    <div class="kpi-head">
      <div class="kpi-label">{$t('debugBytesQueued')}</div>
      <Icon name="download" size={16} />
    </div>
    <div class="kpi-value mono">{(tel?.RxToRingBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
    <div class="kpi-sub mono">{rxRateBps.toFixed(0)} B/s</div>
  </div>
  <div class="kpi-card">
    <div class="kpi-head">
      <div class="kpi-label">{$t('debugBytesForwarded')}</div>
      <Icon name="swap" size={16} />
    </div>
    <div class="kpi-value mono">{(tel?.TxSentBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
    <div class="kpi-sub mono">{txRateBps.toFixed(0)} B/s</div>
  </div>
  <div class="kpi-card" class:warning={(tel?.DropBytes ?? 0) > 0}>
    <div class="kpi-head">
      <div class="kpi-label">{$t('debugBytesDropped')}</div>
      <Icon name={(tel?.DropBytes ?? 0) > 0 ? 'warn' : 'check'} size={16} />
    </div>
    <div class="kpi-value mono">{(tel?.DropBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
    <div class="kpi-sub">{(tel?.DropBytes ?? 0) > 0 ? $t('debugDropsPresent') : $t('debugStatsNormal')}</div>
  </div>
  <div class="kpi-card" class:alert={(tel?.OverflowCount ?? 0) > 0}>
    <div class="kpi-head">
      <div class="kpi-label">{$t('debugBufferOverflow')}</div>
      <Icon name={(tel?.OverflowCount ?? 0) > 0 ? 'error' : 'check'} size={16} />
    </div>
    <div class="kpi-value mono">{(tel?.OverflowCount ?? 0).toLocaleString()}</div>
    <div class="kpi-sub">{(tel?.OverflowCount ?? 0) > 0 ? $t('debugOverflowWarning') : $t('debugNoOverflow')}</div>
  </div>
</div>

<section class="panel">
  <div class="panel-header">
    <h3><Icon name="chart" size={18} />{$t('debugForwardingTrend')}</h3>
    {#if canClearStats}
      {#if !confirmingClearStats}
        <button
          class="danger small-btn"
          disabled={busy || !effectivelyUnlocked}
          title={!effectivelyUnlocked ? $t('debugClearStatsRequiresUnlock') : $t('debugClearStatsTooltip')}
          onclick={() => { confirmingClearStats = true; }}
        >
          <Icon name="trash" size={15} />
          {$t('debugClearStats')}
        </button>
      {:else}
        <span class="inline-confirm">
          <span>{$t('debugClearStatsPrompt')}</span>
          <button class="small-btn" onclick={() => { confirmingClearStats = false; }}>{$t('debugCancel')}</button>
          <button class="danger small-btn" onclick={clearStats} disabled={busy}>{$t('debugConfirmClearStats')}</button>
        </span>
      {/if}
    {/if}
  </div>
  <p class="subtle">{$t('debugForwardingLegend')}</p>
  <div class="sparkline-wrap">
    <svg class="sparkline-svg" viewBox="0 0 600 86" preserveAspectRatio="none" role="img" aria-label={$t('debugForwardingChart')}>
      {#if statsPathRx}
        <line x1="0" y1="82" x2="600" y2="82" stroke="var(--md-sys-color-outline-variant)" stroke-width="1" />
        <line x1="0" y1="8" x2="600" y2="8" stroke="var(--md-sys-color-outline-variant)" stroke-width="1" stroke-dasharray="4 4" />
        {#each rateSeries as p, i (i)}
          {#if p.overflowed}
            <line x1={(i / Math.max(1, rateSeries.length - 1)) * 600} y1="0" x2={(i / Math.max(1, rateSeries.length - 1)) * 600} y2="86" stroke="var(--md-sys-color-error)" stroke-width="1.5" stroke-dasharray="3 2" />
          {/if}
        {/each}
        <path d={statsPathRx} fill="none" stroke="var(--md-sys-color-primary)" stroke-width="2" />
        <path d={statsPathTx} fill="none" stroke="var(--md-sys-color-success)" stroke-width="1.5" />
      {:else}
        <text x="12" y="48" fill="var(--md-sys-color-on-surface-variant)" font-size="12">{$t('debugForwardingAwaitingSamples')}</text>
      {/if}
    </svg>
    {#if statsPathRx}
      <div class="log-footer" style="padding: 4px 2px 0;">
        <span class="mono">0 B/s</span>
        <span class="mono">{$t('debugForwardingChartScale', { rate: Math.round(statsMaxRate).toLocaleString() })}</span>
      </div>
    {/if}
  </div>
</section>
