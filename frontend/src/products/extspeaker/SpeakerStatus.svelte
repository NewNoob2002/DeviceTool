<script lang="ts">
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import { speakerMode, speakerTone, type ExtSpeakerTelemetryView } from './types';

  let { telemetry }: { telemetry?: ExtSpeakerTelemetryView | null } = $props();
  const speaker = $derived(telemetry?.Speaker);
  const power = $derived(telemetry?.Power);
</script>

{#if telemetry}
  <dl>
    <dt>{$t('speakerMode')}</dt><dd>{speaker ? speakerMode(speaker.Mode, $t) : '—'}</dd>
    <dt>{$t('speakerCurrentTone')}</dt><dd>{speaker ? speakerTone(speaker.Tone, $t) : '—'}</dd>
    <dt>{$t('speakerAudio')}</dt>
    <dd>
      {#if speaker}
        <span class="badge" class:badge-ok={speaker.AudioReady} class:badge-warn={!speaker.AudioReady}>
          <Icon name={speaker.AudioReady ? 'check' : 'warn'} size={14} />
          {$t(speaker.AudioReady ? 'speakerAudioReady' : 'speakerAudioNotReady')}
        </span>
      {:else}
        —
      {/if}
    </dd>
    <dt>{$t('speakerFirmware')}</dt><dd>{telemetry.FirmwareVersion || '—'}</dd>
    <dt>{$t('speakerPartNumber')}</dt><dd class="mono">{telemetry.ProductConfig?.Provisioned ? telemetry.ProductConfig.PartNumber : '—'}</dd>
    <dt>{$t('speakerHardwareVersion')}</dt><dd class="mono">{telemetry.ProductConfig?.Provisioned ? telemetry.ProductConfig.HardwareVersion : '—'}</dd>
    <dt>{$t('speakerSerial')}</dt>
    <dd class="mono">
      {#if telemetry.ProductConfig?.Unavailable}
        {$t('speakerIdentUnavailable')}
      {:else if telemetry.ProductConfig?.Provisioned}
        {telemetry.ProductConfig.DeviceSerial}
      {:else}
        {$t('speakerIdentUnprovisioned')}
      {/if}
    </dd>
    <dt>{$t('speakerBluetoothName')}</dt><dd>{telemetry.Identity?.Name || '—'}</dd>
    <dt>{$t('speakerLocalMAC')}</dt><dd class="mono">{telemetry.Identity?.LocalMAC || '—'}</dd>
    <dt>{$t('speakerBattery')}</dt>
    <dd>
      {#if power}
        <span class="inline-metric" class:ok={power.BatteryPct >= 20} class:warn={power.BatteryPct < 20}>
          <Icon name="battery" size={15} />
          {power.BatteryPct}% · {power.BatteryMv} mV
        </span>
      {:else}
        —
      {/if}
    </dd>
    <dt>{$t('speakerUSBPower')}</dt>
    <dd>
      {#if power}
        <span class="inline-metric" class:ok={power.USBPresent}>
          <Icon name="usb" size={15} />
          {$t(power.USBPresent ? 'speakerUSBPresent' : 'speakerUSBAbsent')}
        </span>
      {:else}
        —
      {/if}
    </dd>
    <dt>{$t('speakerCharging')}</dt>
    <dd>
      {#if power}
        <span class="inline-metric" class:ok={power.Charging}>
          <Icon name="bolt" size={15} />
          {$t(power.Charging ? 'speakerChargingActive' : 'speakerChargingInactive')}
        </span>
      {:else}
        —
      {/if}
    </dd>
    <dt>{$t('speakerOnVoltage')}</dt><dd>{power ? `${power.OnMv} mV` : '—'}</dd>
  </dl>
{:else}
  <p class="muted">{$t('debugTelemetryNotFetched')}</p>
{/if}
