<script lang="ts">
  import * as Service from '../../bindings/devicetool/app/service';
  import { formatUptime, hasFeature, hex } from '../display';
  import { t } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import type { DebugTabProps } from '../shell/pageRegistry';

  let {
    state: snapshot, busy, unlocked: effectivelyUnlocked, canTelemetry, remainingUnlockSec,
    onfetchTelemetry: fetchTelemetry, onaction: runAction, onreboot: reboot,
  }: Pick<DebugTabProps, 'state' | 'busy' | 'unlocked' | 'onfetchTelemetry' | 'onaction' | 'onreboot'> & {
    canTelemetry: boolean;
    remainingUnlockSec: number;
  } = $props();

  const device = $derived(snapshot.Device);
  const dbg = $derived(snapshot.Debug);
  const tel = $derived(snapshot.Telemetry);
  const canLogs = $derived(hasFeature(device, 'logs'));
  const canDebugReboot = $derived(hasFeature(device, 'debug_reboot'));
  let periodMs = $state(1000);
  let confirmingReboot = $state(false);

  $effect(() => {
    if (dbg.StreamPeriodMs >= 100) {
      periodMs = dbg.StreamPeriodMs;
    }
  });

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

  async function debugReboot() {
    confirmingReboot = false;
    await reboot();
  }
</script>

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
      <button class="small-btn" onclick={fetchTelemetry} disabled={busy || !canTelemetry}>
        <Icon name="refresh" size={15} />
        {$t('debugFetchTelemetry')}
      </button>
    </div>

    <div class="toolbar-group">
      {#if effectivelyUnlocked}
        <span class="badge badge-ok">
          <Icon name="lock_open" size={14} />
          {$t('debugMaintenanceUnlocked', { seconds: remainingUnlockSec })}
        </span>
      {:else if !device?.SerialNumber && !snapshot.Config?.DeviceSerial}
        <span class="badge badge-warn" title={$t('debugSerialRequired')}>
          <Icon name="warn" size={14} />
          {$t('debugUnprovisioned')}
        </span>
      {:else}
        <span class="badge badge-warn">
          <Icon name="lock" size={14} />
          {$t('debugMaintenanceLocked')}
        </span>
        <button class="primary small-btn" onclick={unlock} disabled={busy}>
          <Icon name="lock_open" size={15} />
          {$t('debugUnlockMaintenance')}
        </button>
      {/if}

      {#if canDebugReboot}
        {#if !confirmingReboot}
          <button
            class="danger small-btn"
            disabled={busy || !effectivelyUnlocked}
            title={!effectivelyUnlocked ? $t('debugRebootRequiresUnlock') : $t('debugRebootTooltip')}
            onclick={() => { confirmingReboot = true; }}
          >
            <Icon name="boot" size={15} />
            {$t('debugReboot')}
          </button>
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
      <Icon name="clock" size={14} />
      {$t('debugUptimeBadge', { uptime: dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—' })}
    </span>
    <span class="badge" class:badge-warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
      <Icon name={dbg.FirmwareEventsDroppedSinceConnect > 0 ? 'warn' : 'dot'} size={14} />
      {$t('debugFirmwareDrops', { count: dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—' })}
      {#if dbg.HasFirmwareDropped}<small class="muted">{$t('debugFirmwareDropsTotal', { count: dbg.FirmwareEventsDropped })}</small>{/if}
    </span>
    {#if tel?.HasLastResetCause}
      <span class="badge">
        <Icon name="boot" size={14} />
        {$t('debugResetCauseBadge', { cause: hex(tel.LastResetCause, 4) })}
      </span>
    {/if}
  </div>
</section>
