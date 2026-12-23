<script lang="ts">
  import { untrack, type Snippet } from 'svelte';
  import * as Service from '../../bindings/devicetool/app/service';
  import type { State } from '../../bindings/devicetool/app/models';
  import { hasFeature } from '../display';
  import { createFirstLoad } from '../firstLoad';
  import { locale, t } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import type { RunAction } from '../shell/pageRegistry';

  let { state: snapshot, busy, active = true, showLogs = false, onaction, children }: {
    state: State;
    busy: boolean;
    active?: boolean;
    showLogs?: boolean;
    onaction: RunAction;
    children?: Snippet;
  } = $props();

  const telemetryCapability = 1 << 0;
  const dbg = $derived(snapshot.Debug);
  const canTelemetry = $derived(((snapshot.Device?.DBG1.Capabilities ?? 0) & telemetryCapability) !== 0);
  const canLogs = $derived(showLogs && hasFeature(snapshot.Device, 'logs'));
  const updatedAt = $derived(snapshot.Telemetry?.UpdatedAtUnixMs);
  let periodMs = $state(1000);
  const firstLoad = createFirstLoad();

  $effect(() => {
    if (dbg.StreamPeriodMs >= 100) periodMs = dbg.StreamPeriodMs;
  });

  // 首次打开页面时读一次数据。设备忙时等待空闲，失败后由用户点击刷新重试。
  $effect(() => {
    if (!active || !canTelemetry || snapshot.Telemetry || !firstLoad('telemetry', !busy)) return;
    untrack(() => { void fetchTelemetry(); });
  });

  function fetchTelemetry() {
    return onaction(() => Service.FetchTelemetry());
  }

  async function updateStream(period: number, telemetry: boolean, logs: boolean) {
    const saved = await onaction(async () => {
      await Service.SetDebugStream(period, telemetry, logs);
      return true;
    });
    if (saved) periodMs = period;
  }
</script>

<section class="panel telemetry-bar">
  <div class="debug-toolbar">
    <div class="toolbar-group">
      <button class="small-btn" onclick={fetchTelemetry} disabled={busy || !canTelemetry}>
        <Icon name="refresh" size={15} />
        {$t('debugFetchTelemetry')}
      </button>
      <label class="confirm">
        <input
          type="checkbox"
          checked={dbg.TelemetryStreaming}
          disabled={busy || !canTelemetry}
          onchange={e => {
            const next = e.currentTarget.checked;
            e.currentTarget.checked = dbg.TelemetryStreaming;
            void updateStream(periodMs, next, dbg.LogStreaming);
          }}
        />
        <span>{$t('debugTelemetryStream')}</span>
      </label>
      {#if showLogs}
        <label class="confirm">
          <input
            type="checkbox"
            checked={dbg.LogStreaming}
            disabled={busy || !canLogs}
            onchange={e => {
              const next = e.currentTarget.checked;
              e.currentTarget.checked = dbg.LogStreaming;
              void updateStream(periodMs, dbg.TelemetryStreaming, next);
            }}
          />
          <span>{$t('debugLogStream')}</span>
        </label>
      {/if}
      <select
        class="small-btn"
        aria-label={$t('debugTelemetryPeriod')}
        title={$t('debugTelemetryPeriod')}
        value={String(periodMs)}
        disabled={busy || (!canTelemetry && !canLogs)}
        onchange={e => {
          const next = Number(e.currentTarget.value);
          if (dbg.TelemetryStreaming || dbg.LogStreaming) {
            e.currentTarget.value = String(periodMs);
            void updateStream(next, dbg.TelemetryStreaming, dbg.LogStreaming);
          } else {
            periodMs = next;
          }
        }}
      >
        {#each [100, 250, 500, 1000, 2000, 5000] as ms (ms)}
          <option value={String(ms)}>{ms} ms</option>
        {/each}
      </select>
      {#if updatedAt}
        <span class="subtle">{$t('debugUpdatedAt', { time: new Date(updatedAt).toLocaleTimeString($locale) })}</span>
      {/if}
    </div>
    {#if children}<div class="toolbar-group">{@render children()}</div>{/if}
  </div>
</section>

<style>
  .telemetry-bar { margin-bottom: 10px; }
  .telemetry-bar .debug-toolbar { margin-bottom: 0; }
  .telemetry-bar .confirm { margin-top: 0; }
</style>
