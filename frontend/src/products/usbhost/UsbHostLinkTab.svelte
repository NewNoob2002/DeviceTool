<script lang="ts">
  import * as Service from '../../../bindings/devicetool/app/service';
  import { hasFeature, hex } from '../../display';
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';
  import { probeResultName, probeStateName, type DriverInfo, type UsbHostTelemetryView } from './types';
  import { usbSerialChip } from './usbSerialChip';

  let {
    state: snapshot, busy, unlocked: effectivelyUnlocked, data, loading: loadingDrivers,
    onreload: loadDrivers, onaction, onfetchTelemetry, onreloadConfig,
  }: Pick<DebugTabProps,
    'state' | 'busy' | 'unlocked' | 'data' | 'loading' | 'onreload' | 'onaction' | 'onfetchTelemetry' | 'onreloadConfig'
  > = $props();

  const tel = $derived(snapshot.Telemetry?.Product as UsbHostTelemetryView | null | undefined);
  const drivers = $derived((data as DriverInfo[] | undefined) ?? []);
  const canDrivers = $derived(hasFeature(snapshot.Device, 'drivers'));
  const canReprobe = $derived(hasFeature(snapshot.Device, 'reprobe'));
  const canConfig = $derived(hasFeature(snapshot.Device, 'config'));
  let confirmingSetFixed = $state(false);

  const canReprobeNow = $derived(
    canReprobe && effectivelyUnlocked && !!tel?.BaudProbe && tel.BaudProbe.Mode === 0 && tel.BaudProbe.State !== 3,
  );
  const canSetFixedNow = $derived(
    canConfig && effectivelyUnlocked && !!tel?.BaudProbe && tel.BaudProbe.State === 1 && tel.BaudProbe.Baud >= 1200,
  );

  async function reprobe() {
    await onaction(() => Service.TriggerUSBReprobe());
    await onfetchTelemetry();
  }

  async function setLockedBaudAsFixed() {
    if (!tel?.BaudProbe) return;
    confirmingSetFixed = false;
    const lockedBaud = tel.BaudProbe.Baud;
    const r1 = await onaction(() => Service.SetDebugConfig(2, lockedBaud));
    if (!r1) return;
    await onaction(() => Service.SetDebugConfig(1, 1));
    await onreloadConfig();
    await onfetchTelemetry();
  }
</script>

<div class="two-col">
  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="usb" size={18} />{$t('debugUsbSerialDevice')}</h3>
      <span class="badge" class:badge-ok={!!tel?.USBPort} class:badge-warn={!tel?.USBPort}>
        <Icon name={tel?.USBPort ? 'check' : 'warn'} size={14} />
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
      <h3><Icon name="speed" size={18} />{$t('debugBaudProbe')}</h3>
      {#if tel?.BaudProbe}
        <span
          class="badge"
          class:badge-ok={tel.BaudProbe.State === 1}
          class:badge-info={tel.BaudProbe.State === 0}
          class:badge-warn={tel.BaudProbe.State === 2}
        >
          <Icon name={tel.BaudProbe.State === 1 ? 'check' : tel.BaudProbe.State === 2 ? 'warn' : 'dot'} size={14} />
          {probeStateName(tel.BaudProbe.State, $t)}
        </span>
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
          ><Icon name="refresh" size={15} />{$t('debugReprobe')}</button>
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
              <Icon
                name={cand.Result === 1 ? 'check'
                  : cand.Result === 3 || cand.Result === 4 ? 'error'
                  : cand.Result === 2 || cand.Result === 5 ? 'warn'
                  : 'dot'}
                size={14}
              />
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
      <h3><Icon name="grid" size={18} />{$t('debugDriverList')}</h3>
      <button class="small-btn" onclick={loadDrivers} disabled={busy || loadingDrivers}>
        <Icon name="refresh" size={15} />
        {loadingDrivers ? $t('debugReading') : $t('debugRefreshDrivers')}
      </button>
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
                <td>
                  <span class="badge" class:badge-ok={drv.Enabled} class:badge-warn={!drv.Enabled}>
                    <Icon name={drv.Enabled ? 'check' : 'warn'} size={14} />
                    {drv.Enabled ? $t('debugDriverEnabled') : $t('debugDriverDisabled')}
                  </span>
                </td>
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
