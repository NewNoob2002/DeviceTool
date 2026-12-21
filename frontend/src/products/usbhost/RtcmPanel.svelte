<script lang="ts">
  import { untrack } from 'svelte';
  import * as Service from '../../../bindings/devicetool/app/service';
  import type { RTCMSnapshot } from '../../../bindings/devicetool/app/models';
  import { failure, formatBytes } from '../../display';
  import { locale, t, translateMessage } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';

  import type { PageProps } from '../../shell/pageRegistry';
  import { probeStateName, rtcmMessageName, type UsbHostTelemetryView } from './types';

  type RecordingSummary = Awaited<ReturnType<typeof Service.StopRTCMRecording>>;

  let {
    state: snapshot,
    busy,
    active = true,
    onopenDebug,
    ontoApp,
    onerror,
  }: PageProps = $props();

  const device = $derived(snapshot.Device);
  const appReady = $derived(device?.Mode === 'app');
  const baudProbe = $derived((snapshot.Telemetry?.Product as UsbHostTelemetryView | null)?.BaudProbe ?? null);

  let windowSec = $state(5);
  let rtcm = $state<RTCMSnapshot>({
    Connected: false, Enabled: true, WindowSeconds: 5, TotalFrames: 0, TotalBytes: 0,
    CRCErrorCount: 0, NonRTCMBytes: 0, MaintenanceFrames: 0, FramingErrors: 0,
    TotalHz: 0, TotalBytesPerSec: 0, Recording: false, RecordingPath: '',
    RecordingBytes: 0, RecordingSec: 0, RecordingError: '', Types: [],
  });
  let selectedType = $state<number | null>(null);
  let rateHistory = $state<number[]>([]);
  let recNotice = $state<RecordingSummary | null>(null);
  let pollJob: Promise<void> | undefined;
  let pollAgain = false;

  const types = $derived(rtcm.Types ?? []);
  const selectedRow = $derived(types.find(r => r.Type === selectedType) ?? null);
  const crcPassRate = $derived.by(() => {
    const total = rtcm.TotalFrames + rtcm.CRCErrorCount;
    if (total === 0) return 100;
    return (rtcm.TotalFrames / total) * 100;
  });
  const uartMaxBytesPerSec = $derived((device?.BaudRate || 115200) / 10);
  const uartUtilization = $derived(Math.min(100, (rtcm.TotalBytesPerSec / Math.max(1, uartMaxBytesPerSec)) * 100));
  const maxTypeHz = $derived(Math.max(1, ...types.map(t => t.Hz)));

  function poll(force = false): Promise<void> {
    if (!appReady) return Promise.resolve();
    if (pollJob) {
      if (force) pollAgain = true;
      return pollJob;
    }
    const run = async () => {
      try {
        const next = await Service.GetRTCMSnapshot(windowSec);
        rtcm = next;
        rateHistory = [...rateHistory.slice(-59), next.TotalBytesPerSec];
      } catch (reason) {
        onerror(failure(reason));
      } finally {
        pollJob = undefined;
        if (pollAgain) {
          pollAgain = false;
          void poll();
        }
      }
    };
    pollJob = run();
    return pollJob;
  }

  async function toggleEnabled() {
    try {
      await Service.SetRTCMMonitorEnabled(!rtcm.Enabled);
      await poll(true);
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function resetStats() {
    try {
      await Service.ResetRTCMStats();
      rateHistory = [];
      selectedType = null;
      await poll(true);
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function startRecording() {
    try {
      const started = await Service.StartRTCMRecording();
      if (started) {
        recNotice = null;
        await poll(true);
      }
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function stopRecording() {
    try {
      recNotice = await Service.StopRTCMRecording();
      await poll(true);
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  const sparklineMax = $derived(Math.max(100, ...rateHistory));
  const sparklinePath = $derived.by(() => {
    if (rateHistory.length < 2) return '';
    const maxVal = sparklineMax;
    const w = 600;
    const h = 86;
    return rateHistory
      .map((v, i) => {
        const x = (i / Math.max(1, rateHistory.length - 1)) * w;
        const y = h - (v / maxVal) * (h - 8) - 4;
        return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
  });

  $effect(() => {
    if (!active || !appReady) return;
    untrack(() => { void poll(); });
    const timer = setInterval(() => { void poll(); }, 250);
    return () => clearInterval(timer);
  });
</script>

{#if !device}
  <section class="panel"><p class="muted">{$t('rtcmConnect')}</p></section>
{:else if device.Mode !== 'app'}
  <section class="panel placeholder">
    <h3><Icon name="boot" size={18} />{$t('rtcmRequiresApp')}</h3>
    <p class="muted">{$t('rtcmBootDescription')}</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? $t('rtcmNoReboot') : !device.SerialNumber ? $t('rtcmManualReboot') : undefined}
        onclick={ontoApp}
      ><Icon name="boot" size={16} />{$t('shellToApp')}</button>
    </div>
  </section>
{:else}
  <section class="panel">
    <div class="debug-toolbar" style="margin-bottom: 0;">
      <div class="toolbar-group">
        <button class:primary={!rtcm.Enabled} onclick={toggleEnabled} disabled={busy}>
          <Icon name={rtcm.Enabled ? 'pause' : 'play'} size={16} />
          {$t(rtcm.Enabled ? 'rtcmPause' : 'rtcmStart')}
        </button>
        <div class="segmented" role="group" aria-label={$t('rtcmWindow')}>
          {#each [1, 5, 10] as w (w)}
            <button class:active={windowSec === w} aria-pressed={windowSec === w} onclick={() => { windowSec = w; void poll(true); }}>{w} s</button>
          {/each}
        </div>
        <button onclick={resetStats} disabled={busy}>
          <Icon name="refresh" size={16} />
          {$t('rtcmReset')}
        </button>
      </div>
      <div class="toolbar-group">
        {#if rtcm.Recording}
          <span class="badge badge-err">
            <Icon name="record" size={14} />
            {$t('rtcmRecording', { seconds: rtcm.RecordingSec.toFixed(1), bytes: formatBytes(rtcm.RecordingBytes) })}
          </span>
          <button class="danger" onclick={stopRecording}>
            <Icon name="close" size={16} />
            {$t('rtcmStopRecording')}
          </button>
        {:else}
          <button onclick={startRecording} disabled={busy}>
            <Icon name="record" size={16} />
            {$t('rtcmStartRecording')}
          </button>
        {/if}
      </div>
    </div>

    {#if rtcm.RecordingError}
      <p class="inline-error">{$t('rtcmRecordingError', { detail: translateMessage(rtcm.RecordingError, $t) })}</p>
    {/if}
    {#if recNotice}
      <div class="notice ok-panel" style="margin-top: 8px; margin-bottom: 0;">
        <Icon name="check" size={20} />
        <span class="mono">{$t('rtcmRecorded', { path: recNotice.Path, bytes: recNotice.BytesWritten.toLocaleString($locale), seconds: recNotice.DurationSec.toFixed(1) })}</span>
        <button class="small-btn" onclick={() => { recNotice = null; }}>{$t('uiClose')}</button>
      </div>
    {/if}

    <div class="chip-row" style="margin-top: 10px;">
      <span class="badge badge-ok"><Icon name="check" size={14} />{$t('rtcmValid', { count: rtcm.TotalFrames.toLocaleString($locale) })}</span>
      <span class="badge badge-info"><Icon name="dot" size={14} />{$t('rtcmMaintenance', { count: rtcm.MaintenanceFrames.toLocaleString($locale) })}</span>
      <span class="badge" class:badge-err={rtcm.CRCErrorCount > 0}><Icon name={rtcm.CRCErrorCount > 0 ? 'error' : 'dot'} size={14} />{$t('rtcmCrcErrors', { count: rtcm.CRCErrorCount.toLocaleString($locale) })}</span>
      <span class="badge"><Icon name="dot" size={14} />{$t('rtcmNonRtcm', { count: rtcm.NonRTCMBytes.toLocaleString($locale) })}</span>
    </div>
  </section>

  <div class="kpi-grid" style="margin-top: 10px;">
    <div class="kpi-card">
      <div class="kpi-head">
        <div class="kpi-label">{$t('rtcmRate', { seconds: windowSec })}</div>
        <Icon name="speed" size={16} />
      </div>
      <div class="kpi-value mono">{rtcm.TotalHz.toFixed(2)} <span class="subtle">msg/s</span></div>
      <div class="kpi-sub">{$t(rtcm.Enabled ? 'rtcmRunning' : 'rtcmPaused')}</div>
    </div>
    <div class="kpi-card" class:warning={uartUtilization > 70}>
      <div class="kpi-head">
        <div class="kpi-label">{$t('rtcmThroughput')}</div>
        <Icon name={uartUtilization > 70 ? 'warn' : 'chart'} size={16} />
      </div>
      <div class="kpi-value mono">{Math.round(rtcm.TotalBytesPerSec).toLocaleString($locale)} <span class="subtle">B/s</span></div>
      <div class="kpi-sub mono">{$t('rtcmUtilization', { bps: Math.round(rtcm.TotalBytesPerSec * 10).toLocaleString($locale), share: uartUtilization.toFixed(1) })}</div>
      <div class="bar-track"><div class="bar-fill" class:warn={uartUtilization > 70} style="width:{uartUtilization}%"></div></div>
    </div>
    <div class="kpi-card">
      <div class="kpi-head">
        <div class="kpi-label">{$t('rtcmActiveTypes')}</div>
        <Icon name="sensors" size={16} />
      </div>
      <div class="kpi-value mono">{types.length}</div>
      <div class="kpi-sub mono">{$t('rtcmAccumulated', { bytes: formatBytes(rtcm.TotalBytes) })}</div>
    </div>
    <div class="kpi-card" class:alert={rtcm.CRCErrorCount > 0}>
      <div class="kpi-head">
        <div class="kpi-label">{$t('rtcmPassRate')}</div>
        <Icon name={rtcm.CRCErrorCount > 0 ? 'error' : 'check'} size={16} />
      </div>
      <div class="kpi-value mono">{crcPassRate.toFixed(2)}%</div>
      <div class="kpi-sub">{$t('rtcmBadFrames', { count: rtcm.CRCErrorCount.toLocaleString($locale) })}</div>
    </div>
  </div>

  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="sensors" size={18} />{$t('rtcmByType')}</h3>
      <span class="subtle">{$t('rtcmPreviewHint')}</span>
    </div>

    {#if types.length === 0}
      <div style="margin-top: 10px;">
        {#if baudProbe && baudProbe.State !== 1}
          <div class="notice warn-panel" style="margin-bottom: 0;">
            <Icon name="warn" size={20} />
            <span>
              {$t('rtcmDownstreamStatus', { status: probeStateName(baudProbe.State, $t) })}
            </span>
            <button class="small-btn" onclick={() => onopenDebug('link')}>{$t('rtcmOpenLink')}</button>
          </div>
        {:else}
          <p class="muted">{$t('rtcmEmpty')}</p>
        {/if}
      </div>
    {:else}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>{$t('rtcmType')}</th>
              <th>{$t('rtcmDescription')}</th>
              <th>{$t('rtcmFrequency')}</th>
              <th class="num-col">{$t('rtcmByteRate')}</th>
              <th class="num-col">{$t('rtcmFrameLength')}</th>
              <th class="num-col">{$t('rtcmFrames')}</th>
              <th class="num-col">{$t('rtcmLastSeen')}</th>
            </tr>
          </thead>
          <tbody>
            {#each types as row (row.Type)}
              {@const stale = row.AgeMs > 5000}
              {@const share = rtcm.TotalBytesPerSec > 0 ? (row.BytesPerSec / rtcm.TotalBytesPerSec) * 100 : 0}
              <tr
                class="clickable"
                class:selected-row={selectedType === row.Type}
                class:dimmed={stale}
                tabindex="0"
                aria-expanded={selectedType === row.Type}
                onclick={() => { selectedType = selectedType === row.Type ? null : row.Type; }}
                onkeydown={e => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    selectedType = selectedType === row.Type ? null : row.Type;
                  }
                }}
              >
                <td class="mono nowrap"><strong>{row.Type}</strong></td>
                <td>{rtcmMessageName(row.Type, $t)}</td>
                <td class="mono nowrap">
                  {row.Hz.toFixed(2)} Hz
                  <div class="bar-track" style="width: 72px;"><div class="bar-fill ok" style="width:{Math.min(100, (row.Hz / maxTypeHz) * 100)}%"></div></div>
                </td>
                <td class="mono num-col">{Math.round(row.BytesPerSec).toLocaleString($locale)} B/s <span class="subtle">({share.toFixed(1)}%)</span></td>
                <td class="mono num-col">{row.LastBytes} B</td>
                <td class="mono num-col">{row.Count.toLocaleString($locale)}</td>
                <td class="mono num-col">{stale ? $t('rtcmStale', { seconds: (row.AgeMs / 1000).toFixed(1) }) : $t('rtcmAge', { ms: row.AgeMs })}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>

      {#if selectedRow}
        <div style="margin-top: 10px;">
          <div class="panel-header">
            <span class="field-label">{$t('rtcmPreview', { type: selectedRow.Type, name: rtcmMessageName(selectedRow.Type, $t), bytes: selectedRow.LastBytes })}</span>
            <button class="small-btn" onclick={() => { selectedType = null; }}>{$t('uiCollapse')}</button>
          </div>
          <div class="code-box">{selectedRow.LastFrameHex || '—'}</div>
        </div>
      {/if}
    {/if}
  </section>

  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="chart" size={18} />{$t('rtcmTrend')}</h3>
      <span class="mono subtle">{$t('rtcmCurrent', { rate: Math.round(rtcm.TotalBytesPerSec).toLocaleString($locale) })}</span>
    </div>
    <div class="sparkline-wrap">
      <svg class="sparkline-svg" viewBox="0 0 600 86" preserveAspectRatio="none" role="img" aria-label={$t('rtcmChart')}>
        {#if sparklinePath}
          <line x1="0" y1="82" x2="600" y2="82" stroke="var(--md-sys-color-outline-variant)" stroke-width="1" />
          <line x1="0" y1="4" x2="600" y2="4" stroke="var(--md-sys-color-outline-variant)" stroke-width="1" stroke-dasharray="4 4" />
          <path d={sparklinePath} fill="none" stroke="var(--md-sys-color-primary)" stroke-width="2" />
        {:else}
          <text x="12" y="48" fill="var(--md-sys-color-on-surface-variant)" font-size="12">{$t('rtcmAwaitingSamples')}</text>
        {/if}
      </svg>
      {#if sparklinePath}
        <div class="log-footer" style="padding: 4px 2px 0;">
          <span class="mono">0 B/s</span>
          <span class="mono">{$t('rtcmPeak', { rate: Math.round(sparklineMax).toLocaleString($locale) })}</span>
        </div>
      {/if}
    </div>
  </section>
{/if}
