<script lang="ts">
  import * as Service from '../../../bindings/devicetool/app/service';
  import { markConfigChanged } from '../../configRevision';
  import { failure, hasFeature } from '../../display';
  import { messageCode, t } from '../../i18n';
  import AppGate from '../../pages/AppGate.svelte';
  import MaintenanceLock from '../../pages/MaintenanceLock.svelte';
  import TelemetryBar from '../../pages/TelemetryBar.svelte';
  import { createUnlockClock } from '../../pages/unlock.svelte';
  import Icon from '../../shell/Icon.svelte';
  import type { PageProps } from '../../shell/pageRegistry';
  import SpeakerPower from './SpeakerPower.svelte';
  import SpeakerLink from './SpeakerLink.svelte';
  import SpeakerStatus from './SpeakerStatus.svelte';
  import { speakerAudioNotice, speakerModeNotice, tones, validMAC, type ExtSpeakerTelemetryView, type ScanResults } from './types';

  let { state: snapshot, busy, active = true, ontoApp, onaction, onerror }: PageProps = $props();
  const telemetry = $derived(snapshot.Telemetry?.Product as ExtSpeakerTelemetryView | null | undefined);
  const speaker = $derived(telemetry?.Speaker);
  const audioNotice = $derived(speakerAudioNotice(speaker));
  const normalModeBlocked = $derived(!!speakerModeNotice(speaker?.Mode));
  const canControl = $derived(hasFeature(snapshot.Device, 'speaker_control'));
  const canVolume = $derived(hasFeature(snapshot.Device, 'config'));
  const canReboot = $derived(hasFeature(snapshot.Device, 'debug_reboot'));
  let working = $state(false);
  const disabled = $derived(busy || working);
  const lock = createUnlockClock(() => snapshot.Debug, () => active);
  let draft = $state<number | null>(null);
  const volume = $derived(draft ?? speaker?.Volume);
  let scan = $state<ScanResults | null>(null);
  const scanning = $derived(scan?.Scanning ?? telemetry?.Scan?.Scanning ?? false);
  let mac = $state('');
  let confirmingPowerOff = $state(false);

  $effect(() => {
    if (!active || !canControl || normalModeBlocked || !scanning) return;
    const timer = setInterval(() => {
      if (!disabled) void pollScan();
    }, 1000);
    return () => clearInterval(timer);
  });

  async function run(action: () => Promise<void>) {
    if (disabled) return;
    working = true;
    onerror('');
    try {
      await action();
    } catch (err) {
      onerror(failure(err));
    } finally {
      working = false;
    }
  }

  function action(name: string, args: Record<string, unknown> = {}, fetchTelemetry = true) {
    return run(async () => {
      await Service.InvokeProductAction(name, args);
      if (fetchTelemetry) await Service.FetchTelemetry();
    });
  }

  function saveVolume() {
    if (draft === null) return;
    const value = draft;
    return run(async () => {
      await Service.InvokeProductAction('set_volume', { volume: value });
      markConfigChanged();
      draft = null;
      await Service.FetchTelemetry();
    });
  }

  async function readScan() {
    scan = await Service.InvokeProductAction('bt_scan_results', {}) as ScanResults;
  }

  function pollScan() {
    return run(async () => {
      try {
        await readScan();
      } catch (err) {
        scan = { Scanning: false, Devices: scan?.Devices ?? [] };
        throw err;
      }
    });
  }

  function startScan() {
    return run(async () => {
      await Service.InvokeProductAction('bt_scan_start', {});
      scan = { Scanning: true, Devices: [] };
    });
  }

  function stopScan() {
    return run(async () => {
      await Service.InvokeProductAction('bt_scan_stop', {});
      scan = { Scanning: false, Devices: scan?.Devices ?? [] };
      await readScan();
    });
  }

  function pair(value: string) {
    if (!validMAC(value)) {
      onerror(messageCode('backend.debug.actionMAC'));
      return;
    }
    return action('bt_pair', { mac: value.trim() });
  }
</script>

<AppGate state={snapshot} {busy} {ontoApp}>
  <TelemetryBar state={snapshot} busy={disabled} {active} {onaction}>
    <MaintenanceLock state={snapshot} busy={disabled} seconds={lock.seconds} {onaction} />
  </TelemetryBar>

  <div class="two-col speaker-panels">
    <section class="panel">
      <h3><Icon name="speaker" size={18} />{$t('speakerOverview')}</h3>
      <SpeakerStatus {telemetry} />
    </section>

    <section class="panel">
      <h3><Icon name="battery" size={18} />{$t('speakerMaintenance')}</h3>
      <SpeakerPower power={telemetry?.Power} />
      <div class="actions">
        <button onclick={() => run(Service.DebugReboot)} disabled={disabled || !canReboot}>
          <Icon name="boot" size={16} />
          {$t('debugReboot')}
        </button>
        {#if confirmingPowerOff}
          <span class="inline-confirm">
            <span>{$t('speakerPowerConfirm')}</span>
            <button class="small-btn" onclick={() => { confirmingPowerOff = false; }}>{$t('uiCancel')}</button>
            <button class="danger small-btn" disabled={disabled || !canControl}
              onclick={() => { confirmingPowerOff = false; void action('power_off', {}, false); }}>
              <Icon name="boot" size={15} />
              {$t('speakerPowerOff')}
            </button>
          </span>
        {:else}
          <button class="danger" onclick={() => { confirmingPowerOff = true; }} disabled={disabled || !canControl}>
            <Icon name="boot" size={16} />
            {$t('speakerPowerOff')}
          </button>
        {/if}
      </div>
    </section>

    <section class="panel full-width">
      <h3><Icon name="tune" size={18} />{$t('speakerAudioControls')}</h3>
      {#if audioNotice}
        <p class="muted" role="status">{$t(audioNotice)}</p>
      {/if}
      <div class="actions">
        <label class="field volume-input">
          <span>{$t('speakerVolume')} <strong>{volume === undefined ? '—' : `${volume}%`}</strong></span>
          <input type="range" min="0" max="100" value={volume ?? 0}
            oninput={event => { draft = event.currentTarget.valueAsNumber; }} disabled={disabled || !canVolume || normalModeBlocked} />
        </label>
        <button class="primary" onclick={saveVolume} disabled={disabled || !canVolume || normalModeBlocked || draft === null}>
          <Icon name="save" size={16} />
          {$t('speakerSaveVolume')}
        </button>
      </div>
      <p>{$t('speakerTestTone')}</p>
      <div class="segmented" role="group" aria-label={$t('speakerTestTone')}>
        {#each tones as tone, id (tone)}
          <button class:active={speaker?.TestTone === id} aria-pressed={speaker?.TestTone === id}
            onclick={() => action('test_tone', { tone: id })}
            disabled={disabled || !canControl || normalModeBlocked || (id !== 0 && !!audioNotice)}>{$t(tone)}</button>
        {/each}
      </div>
    </section>

    <section class="panel full-width">
      <h3><Icon name="bluetooth" size={18} />{$t('speakerBluetooth')}</h3>
      <dl>
        <dt>{$t('speakerBluetoothName')}</dt><dd>{telemetry?.Identity?.Name || '—'}</dd>
        <dt>{$t('speakerLocalMAC')}</dt><dd class="mono">{telemetry?.Identity?.LocalMAC || '—'}</dd>
      </dl>
      <SpeakerLink link={telemetry?.Link} />
      <div class="actions">
        {#if scanning}
          <button onclick={stopScan} disabled={disabled || !canControl || normalModeBlocked}>
            <Icon name="close" size={16} />
            {$t('speakerStopScan')}
          </button>
          <span role="status" class="badge badge-info"><Icon name="search" size={14} />{$t('speakerScanning')}</span>
        {:else}
          <button class="primary" onclick={startScan} disabled={disabled || !canControl || normalModeBlocked}>
            <Icon name="search" size={16} />
            {$t('speakerStartScan')}
          </button>
        {/if}
        <button onclick={() => action('bt_unpair')} disabled={disabled || !canControl || normalModeBlocked || !telemetry?.Link?.HasTarget}>{$t('speakerUnpair')}</button>
      </div>
      {#if scan?.Devices.length}
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr><th>{$t('speakerBluetoothName')}</th><th>MAC</th><th>RSSI</th><th>{$t('speakerPair')}</th></tr>
            </thead>
            <tbody>
              {#each scan.Devices as device, index (index)}
                <tr>
                  <td>{device.Name || '—'}</td><td class="mono">{device.MAC}</td><td>{device.RSSI} dBm</td>
                  <td><button class="small-btn" onclick={() => pair(device.MAC)} disabled={disabled || !canControl || normalModeBlocked}>{$t('speakerPair')}</button></td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {:else if scan && !scanning}
        <p class="muted" role="status">{$t('speakerScanEmpty')}</p>
      {/if}
      <form class="actions" onsubmit={event => { event.preventDefault(); void pair(mac); }}>
        <label class="field">
          <span>{$t('speakerManualMAC')}</span>
          <input type="text" placeholder="AA:BB:CC:DD:EE:FF" maxlength="17" autocomplete="off" spellcheck={false}
            class="mono" bind:value={mac} disabled={disabled || !canControl || normalModeBlocked}
            aria-invalid={mac.length > 0 && !validMAC(mac)} />
        </label>
        <button type="submit" disabled={disabled || !canControl || normalModeBlocked || !validMAC(mac)}>{$t('speakerPair')}</button>
      </form>
    </section>
  </div>
</AppGate>

<style>
  .speaker-panels .actions { align-items: end; }
  .volume-input { flex: 1 1 10rem; }
  .volume-input input { width: 100%; }
</style>
