<script lang="ts">
  import { runDebugFirstLoad } from './debugInit';
  import { onMount } from 'svelte';
  import * as Service from '../bindings/devicetool/app/service';
  import type { ConfigWriteResult, LogEntry, RegisterReadResult, State } from '../bindings/devicetool/app/models';
  import type { ConfigEntry } from '../bindings/devicetool/core/protocol/dbg1/models';
  import type { DriverInfo } from '../bindings/devicetool/products/usbhost/models';
  import DebugConfigTab from './DebugConfigTab.svelte';
  import DebugLogsTab from './DebugLogsTab.svelte';
  import { messageCode, t, translateMessage } from './i18n';
  import { usbSerialChip } from './usbSerialChip';
  import {
    chargeModeName,
    chargeStageName,
    decodeResetCause,
    failure,
    formatI2cFault,
    formatUptime,
    hasFeature,
    hex,
    probeResultName,
    probeStateName,
  } from './display';

  let {
    state: snapshot,
    logs,
    dropped,
    busy: deviceBusy,
    exporting,
    initialSubtab = '',
    onrefreshState,
    onclearLogs,
    onexportLogs,
    ontoApp,
    onerror,
  }: {
    state: State;
    logs: LogEntry[];
    dropped: number;
    busy: boolean;
    exporting: boolean;
    initialSubtab?: string;
    onrefreshState: () => Promise<void>;
    onclearLogs: () => void;
    onexportLogs: () => void;
    ontoApp: () => void;
    onerror: (msg: string) => void;
  } = $props();

  let initializing = $state(false);
  const busy = $derived(deviceBusy || initializing);

  const device = $derived(snapshot.Device);
  const isUSBHost = $derived(device?.Candidate.Product === 'usbhost');
  const tel = $derived(snapshot.Telemetry);
  const dbg = $derived(snapshot.Debug);

  const canTelemetry = $derived(hasFeature(device, 'telemetry') || hasFeature(device, 'link'));
  const canLogs = $derived(hasFeature(device, 'logs'));
  const canConfig = $derived(hasFeature(device, 'config'));
  const canRegisters = $derived(hasFeature(device, 'registers'));
  const canDrivers = $derived(hasFeature(device, 'drivers'));
  const canClearStats = $derived(hasFeature(device, 'clear_stats'));
  const canReprobe = $derived(hasFeature(device, 'reprobe'));
  const canDebugReboot = $derived(hasFeature(device, 'debug_reboot'));

  const subtabs = $derived(
    isUSBHost
      ? [
          { id: 'link', label: $t('debugLinkTab'), enabled: canTelemetry },
          { id: 'stats', label: $t('debugStatsTab'), enabled: hasFeature(device, 'stats') || canTelemetry },
          { id: 'config', label: $t('debugConfigTab'), enabled: canConfig },
          { id: 'logs', label: $t('debugLogsTab'), enabled: canLogs },
        ]
      : [
          { id: 'telemetry', label: $t('debugTelemetryTab'), enabled: canTelemetry },
          { id: 'config', label: $t('debugConfigTab'), enabled: canConfig },
          ...(device?.Features?.some(f => f.id === 'registers') ? [{ id: 'registers', label: $t('debugRegistersTab'), enabled: canRegisters }] : []),
          { id: 'logs', label: $t('debugLogsTab'), enabled: canLogs },
        ],
  );

  let activeSubtab = $state('');
  let consumedInitialSubtab = $state('');
  let nowMs = $state(Date.now());
  let periodMs = $state(1000);
  let drivers = $state<DriverInfo[]>([]);
  let configEntries = $state<ConfigEntry[]>([]);
  let loadingConfig = $state(false);
  let loadingDrivers = $state(false);
  let confirmingReboot = $state(false);
  let confirmingClearStats = $state(false);
  let confirmingSetFixed = $state(false);

  // SLAM 寄存器读取表单
  let regChip = $state(0);
  let regStartHex = $state('00');
  let regLen = $state(16);
  let regResult = $state<RegisterReadResult | null>(null);

  // USBHost 实时速率与近 60 点趋势
  let prevStats = $state<{ at: number; rx: number; tx: number; overflow: number } | null>(null);
  let rxRateBps = $state(0);
  let txRateBps = $state(0);
  let rateSeries = $state<{ rx: number; tx: number; overflowed: boolean }[]>([]);

  const remainingUnlockSec = $derived.by(() => {
    if (!dbg.Unlocked || !dbg.UnlockExpiresAtUnixMs) return 0;
    return Math.max(0, Math.ceil((dbg.UnlockExpiresAtUnixMs - nowMs) / 1000));
  });
  const effectivelyUnlocked = $derived(dbg.Unlocked && remainingUnlockSec > 0);
  const canReprobeNow = $derived(
    canReprobe && effectivelyUnlocked && !!tel?.BaudProbe && tel.BaudProbe.Mode === 0 && tel.BaudProbe.State !== 3,
  );
  const canSetFixedNow = $derived(
    canConfig && effectivelyUnlocked && !!tel?.BaudProbe && tel.BaudProbe.State === 1 && tel.BaudProbe.Baud >= 1200,
  );

  $effect(() => {
    if (initialSubtab && initialSubtab !== consumedInitialSubtab && subtabs.some(t => t.id === initialSubtab)) {
      consumedInitialSubtab = initialSubtab;
      activeSubtab = initialSubtab;
    } else if (!subtabs.some(t => t.id === activeSubtab)) {
      activeSubtab = subtabs[0]?.id ?? '';
    }
  });

  $effect(() => {
    if (dbg.StreamPeriodMs >= 100) {
      periodMs = dbg.StreamPeriodMs;
    }
  });

  // 跟踪 USBHost 转发速率变化以绘制迷你图。
  $effect(() => {
    if (!isUSBHost || !tel?.HasForwardStats) return;
    const at = tel.UpdatedAtUnixMs;
    if (prevStats && at > prevStats.at) {
      const dt = (at - prevStats.at) / 1000;
      const dRx = tel.RxToRingBytes >= prevStats.rx ? tel.RxToRingBytes - prevStats.rx : 0;
      const dTx = tel.TxSentBytes >= prevStats.tx ? tel.TxSentBytes - prevStats.tx : 0;
      const ov = tel.OverflowCount > prevStats.overflow;
      rxRateBps = dRx / dt;
      txRateBps = dTx / dt;
      rateSeries = [...rateSeries.slice(-59), { rx: rxRateBps, tx: txRateBps, overflowed: ov }];
    }
    if (!prevStats || at !== prevStats.at) {
      prevStats = { at, rx: tel.RxToRingBytes, tx: tel.TxSentBytes, overflow: tel.OverflowCount };
    }
  });

  async function runAction<T>(fn: () => Promise<T>): Promise<T | undefined> {
    try {
      const res = await fn();
      await onrefreshState();
      return res;
    } catch (reason) {
      onerror(failure(reason));
      return undefined;
    }
  }

  async function fetchTelemetry() {
    await runAction(() => Service.FetchTelemetry());
  }

  async function loadDrivers() {
    if (!canDrivers) return;
    loadingDrivers = true;
    try {
      const list = await Service.GetDriverList();
      drivers = list ?? [];
    } catch (reason) {
      onerror(failure(reason));
    } finally {
      loadingDrivers = false;
    }
  }

  async function loadConfig() {
    if (!canConfig) return;
    loadingConfig = true;
    try {
      const list = await Service.ListDebugConfig();
      configEntries = list ?? [];
    } catch (reason) {
      onerror(failure(reason));
    } finally {
      loadingConfig = false;
    }
  }

  async function updateStream(nextPeriod: number, nextTel: boolean, nextLogs: boolean) {
    const saved = await runAction(async () => {
      await Service.SetDebugStream(nextPeriod, nextTel, nextLogs);
      return true;
    });
    if (saved) periodMs = nextPeriod;
  }

  async function unlock() {
    const serial = device?.SerialNumber || snapshot.Config?.DeviceSerial || '';
    await runAction(() => Service.UnlockDebug(serial));
  }

  async function saveConfigs(changes: { key: number; value: number }[]): Promise<ConfigWriteResult[]> {
    const out: ConfigWriteResult[] = [];
    for (const c of changes) {
      const r = await runAction(() => Service.SetDebugConfig(c.key, c.value));
      if (!r) break;
      out.push(r);
    }
    await loadConfig();
    return out;
  }

  async function resetConfigs() {
    await runAction(() => Service.ResetDebugConfig());
    await loadConfig();
  }

  async function clearStats() {
    confirmingClearStats = false;
    await runAction(() => Service.ClearDebugStats());
    prevStats = null;
    rateSeries = [];
    rxRateBps = 0;
    txRateBps = 0;
    await fetchTelemetry();
  }

  async function reprobe() {
    await runAction(() => Service.TriggerUSBReprobe());
    await fetchTelemetry();
  }

  async function setLockedBaudAsFixed() {
    if (!tel?.BaudProbe) return;
    confirmingSetFixed = false;
    const lockedBaud = tel.BaudProbe.Baud;
    const r1 = await runAction(() => Service.SetDebugConfig(2, lockedBaud));
    if (!r1) return;
    await runAction(() => Service.SetDebugConfig(1, 1));
    await loadConfig();
    await fetchTelemetry();
  }

  async function readRegisters() {
    const start = parseInt(regStartHex.trim().replace(/^0x/i, ''), 16);
    if (!Number.isInteger(start) || start < 0 || start > 0xff) {
      onerror(messageCode('debugRegisterStartAddressInvalid'));
      return;
    }
    const len = Math.min(32, Math.max(1, Math.trunc(regLen)));
    const res = await runAction(() => Service.ReadDebugRegisters(regChip, start, len));
    if (res) regResult = res;
  }

  async function debugReboot() {
    confirmingReboot = false;
    await runAction(() => Service.DebugReboot());
  }

  function bitArray(byte: number): number[] {
    return [7, 6, 5, 4, 3, 2, 1, 0].map(bit => (byte >> bit) & 1);
  }

  function asciiChar(byte: number): string {
    return byte >= 0x20 && byte <= 0x7e ? String.fromCharCode(byte) : '·';
  }

  function adcScaled(raw: number, step: number): string {
    return (((raw >>> 6) & 0x3ff) * step).toFixed(1);
  }

  function junctionTempC(raw: number): string {
    const code = (raw >>> 6) & 0x3ff;
    return ((903 - code) / 2.578).toFixed(1);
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

  onMount(() => {
    const clock = setInterval(() => { nowMs = Date.now(); }, 1000);
    let mounted = true;
    if (device?.Mode === 'app' && !device.DebugError) {
      initializing = true;
      void (async () => {
        await runDebugFirstLoad(
          [
            canTelemetry && !tel ? fetchTelemetry : undefined,
            isUSBHost && canDrivers ? loadDrivers : undefined,
            canConfig ? loadConfig : undefined,
          ],
          () => mounted,
        );
        if (mounted) initializing = false;
      })();
    }
    return () => {
      mounted = false;
      clearInterval(clock);
    };
  });
</script>

{#if !device}
  <section class="panel"><p class="muted">{$t('debugConnectFirst')}</p></section>
{:else if device.Mode !== 'app'}
  <section class="panel placeholder">
    <h3>{$t('debugAppOnly')}</h3>
    <p class="muted">{$t('debugRecoveryNoDebug')}</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? $t('debugRecoveryNoReboot') : !device.SerialNumber ? $t('debugRecoveryRebootManual') : undefined}
        onclick={ontoApp}
      >{$t('debugRebootToApp')}</button>
    </div>
  </section>
{:else if device.DebugError}
  <section class="panel error-panel">
    <h3>{$t('debugChannelUnavailable')}</h3>
    <p>{translateMessage(device.DebugError, $t)}</p>
    <p class="subtle" style="margin-top: 6px;">{$t('debugFwupAvailable')}</p>
  </section>
{:else}
  <!-- Debug 公共顶栏 -->
  <section class="panel" style="margin-bottom: 10px;">
    <div class="debug-toolbar" style="margin-bottom: 8px;">
      <div class="toolbar-group">
        <label class="confirm" style="margin-top: 0;">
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
        <label class="confirm" style="margin-top: 0;">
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
        <select
          class="small-btn"
          aria-label={$t('debugTelemetryPeriod')}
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
        <button class="small-btn" onclick={fetchTelemetry} disabled={busy || !canTelemetry}>{$t('debugFetchTelemetry')}</button>
      </div>

      <div class="toolbar-group">
        {#if effectivelyUnlocked}
          <span class="badge badge-ok">{$t('debugMaintenanceUnlocked', { seconds: remainingUnlockSec })}</span>
        {:else if !device.SerialNumber && !snapshot.Config?.DeviceSerial}
          <span class="badge badge-warn" title={$t('debugSerialRequired')}>{$t('debugUnprovisioned')}</span>
        {:else}
          <span class="badge badge-warn">{$t('debugMaintenanceLocked')}</span>
          <button class="primary small-btn" onclick={unlock} disabled={busy}>{$t('debugUnlockMaintenance')}</button>
        {/if}

        {#if canDebugReboot}
          {#if !confirmingReboot}
            <button
              class="danger small-btn"
              disabled={busy || !effectivelyUnlocked}
              title={!effectivelyUnlocked ? $t('debugRebootRequiresUnlock') : $t('debugRebootTooltip')}
              onclick={() => { confirmingReboot = true; }}
            >{$t('debugReboot')}</button>
          {:else}
            <span class="inline-confirm">
              <span>{$t('debugConfirmReboot')}</span>
              <button class="small-btn" onclick={() => { confirmingReboot = false; }}>{$t('debugCancel')}</button>
              <button class="danger small-btn" onclick={debugReboot} disabled={busy}>{$t('debugConfirm')}</button>
            </span>
          {/if}
        {/if}
      </div>
    </div>

    <div class="chip-row" style="margin-top: 0;">
      <span class="badge badge-info">
        {$t('debugUptimeBadge', { uptime: dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—' })}
      </span>
      <span class="badge" class:badge-warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
        {$t('debugFirmwareDrops', { count: dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—' })}
        {#if dbg.HasFirmwareDropped}<small class="muted">{$t('debugFirmwareDropsTotal', { count: dbg.FirmwareEventsDropped })}</small>{/if}
      </span>
      {#if tel?.HasLastResetCause}
        <span class="badge">{$t('debugResetCauseBadge', { cause: hex(tel.LastResetCause, 4) })}</span>
      {/if}
    </div>
  </section>

  <!-- 三级分段子页导航 -->
  <div class="subtabs" role="tablist" aria-label={$t('debugTabList')}>
    {#each subtabs as tab (tab.id)}
      <button
        role="tab"
        aria-selected={activeSubtab === tab.id}
        class:active={activeSubtab === tab.id}
        disabled={!tab.enabled}
        title={!tab.enabled ? $t('debugTabUnavailable') : undefined}
        onclick={e => {
          activeSubtab = tab.id;
          const scroller = e.currentTarget.closest('.body-scroll');
          if (scroller && scroller.scrollTop > 0) scroller.scrollTop = 0;
          if (busy) return;
          if (tab.id === 'config' && configEntries.length === 0) void loadConfig();
          if (tab.id === 'link' && isUSBHost && canDrivers && drivers.length === 0) void loadDrivers();
        }}
      >{tab.label}</button>
    {/each}
  </div>

  <!-- USBHost 子页 A：链路 -->
  {#if isUSBHost && activeSubtab === 'link'}
    <div class="two-col">
      <section class="panel">
        <div class="panel-header">
          <h3>{$t('debugUsbSerialDevice')}</h3>
          <span class="badge" class:badge-ok={!!tel?.USBPort} class:badge-warn={!tel?.USBPort}>
            {tel?.USBPort ? $t('debugDownstreamConnected') : $t('debugNoDownstreamDevice')}
          </span>
        </div>
        {#if tel?.USBPort}
          {@const p = tel.USBPort}
          {@const chip = usbSerialChip(p.VID, p.PID)}
          <dl>
            <dt>{$t('debugHubTopology')}</dt><dd>{p.HubPort === 0 ? $t('debugRootPort') : $t('debugExternalHubPort', { port: p.HubPort })}</dd>
            <dt>VID : PID</dt><dd>{hex(p.VID, 4).slice(2)}:{hex(p.PID, 4).slice(2)}</dd>
            <dt>bcdDevice</dt><dd>{hex(p.DeviceVersion, 4)}</dd>
            <dt>{$t('debugMatchedDriver')}</dt><dd>{chip ? $t('debugChipWithDriver', { chip, driver: p.DriverName }) : p.DriverName}</dd>
            <dt>{$t('debugChipVersion')}</dt><dd>{p.ChipVersion ? hex(p.ChipVersion, 2) : $t('debugChipVersionMissing')}</dd>
            <dt>Bulk IN MPS</dt><dd>{p.BulkInMaxPacket} B</dd>
            <dt>{$t('debugManufacturer')}</dt><dd>{p.Manufacturer || '—'}</dd>
            <dt>{$t('debugProduct')}</dt><dd>{p.Product || '—'}</dd>
            <dt>{$t('debugSerialNumber')}</dt><dd>{p.Serial || '—'}</dd>
          </dl>
        {:else}
          <p class="muted" style="margin-top: 8px;">
            {$t('debugDownstreamPowerHint')}
          </p>
        {/if}
      </section>

      <section class="panel">
        <div class="panel-header">
          <h3>{$t('debugBaudProbe')}</h3>
          {#if tel?.BaudProbe}
            <span
              class="badge"
              class:badge-ok={tel.BaudProbe.State === 1}
              class:badge-info={tel.BaudProbe.State === 0}
              class:badge-warn={tel.BaudProbe.State === 2}
            >{probeStateName(tel.BaudProbe.State, $t)}</span>
          {/if}
        </div>
        {#if tel?.BaudProbe}
          {@const bp = tel.BaudProbe}
          <div style="margin-top: 8px; display: flex; align-items: baseline; justify-content: space-between; gap: 10px; flex-wrap: wrap;">
            <div class="mono" style="font-size: 20px; font-weight: 700;">{bp.Baud.toLocaleString()} bps <span class="subtle">8N1</span></div>
            <span class="badge">{bp.Mode === 0 ? $t('debugBaudAuto') : $t('debugBaudFixed')}</span>
          </div>

          <div class="actions">
            {#if canReprobe}
              <button
                class="small-btn"
                disabled={busy || !canReprobeNow}
                title={canReprobeNow ? $t('debugReprobeTooltip') : $t('debugReprobeUnavailable')}
                onclick={reprobe}
              >{$t('debugReprobe')}</button>
            {/if}
            {#if canConfig}
              {#if !confirmingSetFixed}
                <button
                  class="small-btn"
                  disabled={busy || !canSetFixedNow}
                  title={canSetFixedNow ? $t('debugSetFixedTooltip') : $t('debugSetFixedUnavailable')}
                  onclick={() => { confirmingSetFixed = true; }}
                >{$t('debugSetFixed')}</button>
              {:else}
                <span class="inline-confirm">
                  <span>{$t('debugSetFixedPrompt', { baud: bp.Baud })}</span>
                  <button class="small-btn" onclick={() => { confirmingSetFixed = false; }}>{$t('debugCancel')}</button>
                  <button class="primary small-btn" onclick={setLockedBaudAsFixed} disabled={busy}>{$t('debugConfirm')}</button>
                </span>
              {/if}
            {/if}
          </div>

          {#if bp.Candidates?.length}
            <div class="chip-row">
              {#each bp.Candidates as cand, idx (`${cand.Baud}-${idx}`)}
                <span
                  class="probe-chip mono"
                  class:locked={cand.Result === 1}
                  class:no-data={cand.Result === 2 || cand.Result === 5}
                  class:bad={cand.Result === 3 || cand.Result === 4}
                >
                  <strong>{cand.Baud}</strong>
                  <span>{probeResultName(cand.Result, $t)}</span>
                </span>
              {/each}
            </div>
          {/if}
          <p class="subtle" style="margin-top: 8px;">{$t('debugBaudProbeHint')}</p>
        {:else}
          <p class="muted" style="margin-top: 8px;">{$t('debugBaudProbeWaiting')}</p>
        {/if}
      </section>
    </div>

    {#if canDrivers}
      <section class="panel" style="margin-top: 10px;">
        <div class="panel-header">
          <h3>{$t('debugDriverList')}</h3>
          <button class="small-btn" onclick={loadDrivers} disabled={busy || loadingDrivers}>{loadingDrivers ? $t('debugReading') : $t('debugRefreshDrivers')}</button>
        </div>
        {#if drivers.length === 0}
          <p class="muted" style="margin-top: 8px;">{$t('debugNoDriverList')}</p>
        {:else}
          <div class="table-wrap">
            <table class="data-table">
              <thead><tr><th>{$t('debugDriverIndex')}</th><th>{$t('debugDriverName')}</th><th>{$t('debugDriverStatus')}</th><th>{$t('debugDriverSupportedIds')}</th></tr></thead>
              <tbody>
                {#each drivers as drv (drv.Index)}
                  <tr>
                    <td class="mono">{drv.Index}</td>
                    <td class="mono"><strong>{drv.Name}</strong></td>
                    <td><span class="badge" class:badge-ok={drv.Enabled} class:badge-warn={!drv.Enabled}>{drv.Enabled ? $t('debugDriverEnabled') : $t('debugDriverDisabled')}</span></td>
                    <td class="mono">
                      {#if drv.IDs?.length}
                        {drv.IDs.map(id => `${hex(id.VID, 4).slice(2)}:${hex(id.PID, 4).slice(2)}`).join(', ')}
                      {:else}
                        {$t('debugDriverCdcMatch')}
                      {/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    {/if}

  <!-- USBHost 子页 B：统计 -->
  {:else if isUSBHost && activeSubtab === 'stats'}
    <div class="kpi-grid-3">
      <div class="kpi-card">
        <div class="kpi-label">{$t('debugBytesQueued')}</div>
        <div class="kpi-value mono">{(tel?.RxToRingBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
        <div class="kpi-sub mono">{rxRateBps.toFixed(0)} B/s</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">{$t('debugBytesForwarded')}</div>
        <div class="kpi-value mono">{(tel?.TxSentBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
        <div class="kpi-sub mono">{txRateBps.toFixed(0)} B/s</div>
      </div>
      <div class="kpi-card" class:warning={(tel?.DropBytes ?? 0) > 0}>
        <div class="kpi-label">{$t('debugBytesDropped')}</div>
        <div class="kpi-value mono">{(tel?.DropBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
        <div class="kpi-sub">{(tel?.DropBytes ?? 0) > 0 ? $t('debugDropsPresent') : $t('debugStatsNormal')}</div>
      </div>
      <div class="kpi-card" class:alert={(tel?.OverflowCount ?? 0) > 0}>
        <div class="kpi-label">{$t('debugBufferOverflow')}</div>
        <div class="kpi-value mono">{(tel?.OverflowCount ?? 0).toLocaleString()}</div>
        <div class="kpi-sub">{(tel?.OverflowCount ?? 0) > 0 ? $t('debugOverflowWarning') : $t('debugNoOverflow')}</div>
      </div>
      <div class="kpi-card" class:warning={(tel?.USBErrors ?? 0) > 0}>
        <div class="kpi-label">{$t('debugUsbErrors')}</div>
        <div class="kpi-value mono">{(tel?.USBErrors ?? 0).toLocaleString()}</div>
        <div class="kpi-sub">{$t('debugUsbErrorKinds')}</div>
      </div>
      <div class="kpi-card" class:warning={dbg.FirmwareEventsDroppedSinceConnect > 0}>
        <div class="kpi-label">{$t('debugFirmwareDropsTlv')}</div>
        <div class="kpi-value mono">{dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect.toLocaleString() : '—'}</div>
        <div class="kpi-sub">{$t('debugFirmwareDropsTotal', { count: dbg.HasFirmwareDropped ? dbg.FirmwareEventsDropped.toLocaleString() : '—' })}</div>
      </div>
    </div>

    <section class="panel">
      <div class="panel-header">
        <h3>{$t('debugSystemRuntime')}</h3>
        {#if canClearStats}
          {#if !confirmingClearStats}
            <button
              class="danger small-btn"
              disabled={busy || !effectivelyUnlocked}
              title={!effectivelyUnlocked ? $t('debugClearStatsRequiresUnlock') : $t('debugClearStatsTooltip')}
              onclick={() => { confirmingClearStats = true; }}
            >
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
      <dl>
        <dt>{$t('debugUptimeStats')}</dt>
        <dd>{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs.toLocaleString()} ms)` : '—'}</dd>
        <dt>{$t('debugResetCauseStats')}</dt>
        <dd>
          {#if tel?.HasLastResetCause}
            <span class="mono">{hex(tel.LastResetCause, 4)}</span>
            <div class="chip-row" style="margin-top: 4px;">
              {#each decodeResetCause(tel.LastResetCause, $t) as flag (flag)}
                <span class="badge">{flag}</span>
              {/each}
            </div>
          {:else}
            —
          {/if}
        </dd>
      </dl>
    </section>

    <section class="panel">
      <div class="panel-header">
        <h3>{$t('debugForwardingTrend')}</h3>
        <span class="subtle mono">{$t('debugForwardingLegend')}</span>
      </div>
      <div class="sparkline-wrap">
        <svg class="sparkline-svg" viewBox="0 0 600 86" preserveAspectRatio="none" role="img" aria-label={$t('debugForwardingChart')}>
          {#if statsPathRx}
            <line x1="0" y1="82" x2="600" y2="82" stroke="var(--border-subtle)" stroke-width="1" />
            <line x1="0" y1="8" x2="600" y2="8" stroke="var(--border-subtle)" stroke-width="1" stroke-dasharray="4 4" />
            {#each rateSeries as p, i (i)}
              {#if p.overflowed}
                <line x1={(i / Math.max(1, rateSeries.length - 1)) * 600} y1="0" x2={(i / Math.max(1, rateSeries.length - 1)) * 600} y2="86" stroke="var(--status-err)" stroke-width="1.5" stroke-dasharray="3 2" />
              {/if}
            {/each}
            <path d={statsPathRx} fill="none" stroke="var(--accent-fg)" stroke-width="2" />
            <path d={statsPathTx} fill="none" stroke="var(--status-ok)" stroke-width="1.5" />
          {:else}
            <text x="12" y="48" fill="var(--text-muted)" font-size="12">{$t('debugForwardingAwaitingSamples')}</text>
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

  <!-- SLAM 子页 A：遥测 -->
  {:else if !isUSBHost && activeSubtab === 'telemetry'}
    <section class="panel">
      <div class="panel-header">
        <h3>{$t('debugPowerProbe')}</h3>
        <span class="subtle mono">{tel?.HasPowerProbeMask ? hex(tel.PowerProbeMask, 2) : $t('debugTelemetryNotFetched')}</span>
      </div>
      <div class="chip-row">
        {#each [
          { bit: 1 << 0, label: 'MP2762A (0x5C)' },
          { bit: 1 << 1, label: $t('debugChargePack') },
          { bit: 1 << 2, label: $t('debugOutputPack') },
          { bit: 1 << 3, label: 'HUSB238 PD (0x08)' },
        ] as chip (chip.bit)}
          {@const online = !!tel?.HasPowerProbeMask && (tel.PowerProbeMask & chip.bit) !== 0}
          <span class="badge" class:badge-ok={online} class:badge-warn={tel?.HasPowerProbeMask && !online}>
            {online ? $t('debugChipOnline') : $t('debugChipOffline')} · {chip.label}
          </span>
        {/each}
      </div>
    </section>

    <div class="two-col" style="margin-top: 10px;">
      {#each [
        { titleKey: 'debugChargePackTlv' as const, bat: tel?.Battery0B },
        { titleKey: 'debugOutputPackTlv' as const, bat: tel?.Battery0C },
      ] as pack (pack.titleKey)}
        <section class="panel">
          <div class="panel-header">
            <h3>{$t(pack.titleKey)}</h3>
            <span class="badge" class:badge-ok={!!pack.bat} class:badge-warn={!pack.bat}>{pack.bat ? `${pack.bat.RelativeSocPercent}% SoC` : $t('debugPackUnavailable')}</span>
          </div>
          {#if pack.bat}
            {@const b = pack.bat}
            <dl>
              <dt>{$t('debugPackVoltageCurrent')}</dt><dd>{b.VoltageMv} mV / {b.CurrentMa >= 0 ? `+${b.CurrentMa}` : b.CurrentMa} mA</dd>
              <dt>{$t('debugPackTemperature')}</dt><dd>{(b.TemperatureDk / 10 - 273.15).toFixed(1)} °C</dd>
              <dt>{$t('debugPackCapacity')}</dt><dd>{b.RemainingCapacity} / {b.FullChargeCapacity} {(b.BatteryMode & 0x8000) ? '×10 mWh' : 'mAh'}</dd>
              <dt>{$t('debugPackCycles')}</dt><dd>{b.CycleCount}</dd>
              <dt>{$t('debugPackRequestedCharge')}</dt><dd>{b.ChargingVoltageMv} mV / {b.ChargingCurrentMa} mA</dd>
              <dt>BatteryStatus / Mode</dt><dd>{hex(b.BatteryStatus, 4)} / {hex(b.BatteryMode, 4)}</dd>
            </dl>
          {:else}
            <p class="muted" style="margin-top: 8px;">{$t('debugPackUnavailableHint')}</p>
          {/if}
        </section>
      {/each}
    </div>

    <div class="two-col" style="margin-top: 10px;">
      <section class="panel">
        <div class="panel-header">
          <h3>{$t('debugChargerTelemetry')}</h3>
          {#if tel?.Charger}
            <span class="badge badge-info">{chargeStageName(tel.Charger.Status, $t)}</span>
          {/if}
        </div>
        {#if tel?.Charger}
          <dl>
            <dt>{$t('debugChargerStatusFault')}</dt><dd>{hex(tel.Charger.Status, 2)} / <span class:inline-error={tel.Charger.Fault !== 0}>{hex(tel.Charger.Fault, 2)}</span></dd>
            <dt>VBAT / VSYS</dt><dd>{adcScaled(tel.Charger.BatteryVoltage, 12.5)} mV / {adcScaled(tel.Charger.SystemVoltage, 12.5)} mV</dd>
            <dt>ICHG / VIN / IIN</dt><dd>{adcScaled(tel.Charger.ChargeCurrent, 12.5)} mA / {adcScaled(tel.Charger.InputVoltage, 25)} mV / {adcScaled(tel.Charger.InputCurrent, 6.25)} mA</dd>
            {#if tel.ChargerConfig}
              <dt>{$t('debugChargerJunctionTemperature')}</dt><dd>{junctionTempC(tel.ChargerConfig.JunctionTemp)} °C</dd>
              <dt>{$t('debugChargerReadback')}</dt>
              <dd>{[tel.ChargerConfig.InputLimit, tel.ChargerConfig.InputLimit2, tel.ChargerConfig.ChargeCurrent, tel.ChargerConfig.ChargeVoltage, tel.ChargerConfig.Control].map(v => hex(v, 2).slice(2)).join(' ')}</dd>
            {/if}
            {#if tel.HasChargerPG || tel.HasChargerInt}
              <dt>{$t('debugChargerChanges')}</dt><dd>{tel.ChargerPG} / {tel.ChargerInt} / {tel.ChargerChangeCount}</dd>
            {/if}
          </dl>
        {:else}
          <p class="muted" style="margin-top: 8px;">{$t('debugChargerNoTelemetry')}</p>
        {/if}
      </section>

      <section class="panel">
        <h3>{$t('debugChargeControl')}</h3>
        {#if tel?.ChargeControl}
          {@const cc = tel.ChargeControl}
          <dl>
            <dt>{$t('debugChargeModePermission')}</dt><dd>{chargeModeName(cc.Mode, $t)} · <strong class:ok={cc.Allowed} class:warn={!cc.Allowed}>{cc.Allowed ? $t('debugChargeAllowed') : $t('debugChargeBlocked')}</strong></dd>
            <dt>{$t('debugChargeTarget')}</dt><dd>{cc.TargetMv} mV / {cc.TargetMa} mA</dd>
            <dt>{$t('debugChargeLimits')}</dt><dd>{cc.InputLimitMa} mA / {cc.SourceLimitMa} mA</dd>
            <dt>{$t('debugChargeResultCode')}</dt><dd>{cc.Result}</dd>
            {#if tel.PdStatus}
              <dt>HUSB238 PD_STATUS0 / 1</dt><dd>{hex(tel.PdStatus.Status0, 2)} / {hex(tel.PdStatus.Status1, 2)}</dd>
            {/if}
            {#if tel.BqIdentity}
              <dt>{$t('debugBqIdentity')}</dt><dd>{$t('debugBqIdentityValue', { type: hex(tel.BqIdentity.DeviceType, 4), chem: hex(tel.BqIdentity.ChemistryID, 4), firmware: hex(tel.BqIdentity.FirmwareVersion, 4) })}</dd>
            {/if}
          </dl>
        {:else}
          <p class="muted" style="margin-top: 8px;">{$t('debugChargeNoTelemetry')}</p>
        {/if}
      </section>
    </div>

    <section class="panel" style="margin-top: 10px;">
      <h3>{$t('debugSystemHealth')}</h3>
      <dl>
        <dt>{$t('debugUptimeTlv')}</dt><dd>{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—'}</dd>
        <dt>{$t('debugLoopCount')}</dt><dd>{tel?.HasLoopCount ? tel.LoopCount.toLocaleString() : '—'}</dd>
        <dt>{$t('debugI2cRecoveries')}</dt><dd>{tel?.HasI2CRecoveries ? tel.I2CRecoveries : '—'}</dd>
        <dt>{$t('debugI2cFaultTrigger')}</dt><dd>{tel?.HasI2CFaultTrigger ? formatI2cFault(tel.I2CFaultTrigger, $t) : '—'}</dd>
        <dt>{$t('debugUsbUpdateStats')}</dt><dd>{tel?.HasUSBUpdateErrors ? tel.USBUpdateErrors : '—'} / {tel?.HasUpdateState ? tel.UpdateManagerState : '—'}</dd>
        <dt>{$t('debugFirmwareDropsTlv')}</dt>
        <dd class:warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
          {dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—'}
          {#if dbg.HasFirmwareDropped}<small class="muted">{$t('debugFirmwareDropsTotal', { count: dbg.FirmwareEventsDropped })}</small>{/if}
        </dd>
        <dt>{$t('debugResetCauseTlv')}</dt>
        <dd>{tel?.HasLastResetCause ? `${hex(tel.LastResetCause, 4)} · ${decodeResetCause(tel.LastResetCause, $t).join(', ')}` : '—'}</dd>
      </dl>
    </section>

  <!-- 公共配置子页 -->
  {:else if activeSubtab === 'config'}
    <DebugConfigTab
      state={snapshot}
      entries={configEntries}
      loading={loadingConfig}
      {busy}
      unlocked={effectivelyUnlocked}
      onreload={loadConfig}
      onsaveAll={saveConfigs}
      onresetDefaults={resetConfigs}
      onreboot={debugReboot}
    />

  <!-- SLAM 寄存器子页（只读） -->
  {:else if !isUSBHost && activeSubtab === 'registers'}
    <section class="panel">
      <div class="panel-header">
        <h3>{$t('debugRegisterInspector')}</h3>
        <span class="badge badge-info">{$t('debugRegisterAllowlist')}</span>
      </div>
      <div class="toolbar-group" style="margin-top: 10px;">
        <select bind:value={regChip} aria-label={$t('debugRegisterTarget')}>
          <option value={0}>0 · MP2762A (0x5C)</option>
          <option value={1}>1 · {$t('debugChargePack')}</option>
          <option value={2}>2 · {$t('debugOutputPack')}</option>
          <option value={3}>3 · HUSB238 PD (0x08)</option>
        </select>
        <label class="toolbar-group">
          <span class="field-label">{$t('debugRegisterStartAddress')}</span>
          <input class="mono" style="width: 64px;" maxlength="2" bind:value={regStartHex} />
        </label>
        <label class="toolbar-group">
          <span class="field-label">{$t('debugRegisterLength')}</span>
          <input class="mono" type="number" min="1" max="32" style="width: 72px;" bind:value={regLen} />
        </label>
        <button class="primary" onclick={readRegisters} disabled={busy || !canRegisters}>{$t('debugRegisterRead')}</button>
      </div>

      {#if regResult?.Bytes?.length}
        <div class="table-wrap" style="margin-top: 12px;">
          <table class="data-table">
            <thead>
              <tr><th>{$t('debugRegister')}</th><th>{$t('debugRegisterHex')}</th><th>{$t('debugRegisterDecimal')}</th><th>ASCII</th><th>{$t('debugRegisterBits')}</th></tr>
            </thead>
            <tbody>
              {#each regResult.Bytes as byteVal, idx (idx)}
                <tr>
                  <td class="mono">{hex((regResult.StartReg + idx) & 0xff, 2)}</td>
                  <td class="mono"><strong>{hex(byteVal, 2)}</strong></td>
                  <td class="mono">{byteVal}</td>
                  <td class="mono">{asciiChar(byteVal)}</td>
                  <td>
                    <span class="bit-row">
                      {#each bitArray(byteVal) as bit, bi (bi)}
                        <span class="bit-cell" class:one={bit === 1} title={$t('debugRegisterBit', { bit: 7 - bi })}>{bit}</span>
                      {/each}
                    </span>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>

  <!-- 公共日志子页 -->
  {:else if activeSubtab === 'logs'}
    <DebugLogsTab
      state={snapshot}
      entries={logs}
      {dropped}
      {exporting}
      onclear={onclearLogs}
      onexport={onexportLogs}
    />
  {/if}
{/if}
