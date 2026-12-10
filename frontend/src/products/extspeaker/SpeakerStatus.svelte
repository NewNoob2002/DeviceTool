<script lang="ts">
  import { t } from '../../i18n';
  import { speakerMode, speakerTone, type ExtSpeakerTelemetryView } from './types';

  let { telemetry }: { telemetry?: ExtSpeakerTelemetryView | null } = $props();
  const speaker = $derived(telemetry?.Speaker);
  const power = $derived(telemetry?.Power);
</script>

{#if telemetry}
  <dl>
    <dt>{$t('speakerMode')}</dt><dd>{speaker ? speakerMode(speaker.Mode, $t) : '—'}</dd>
    <dt>{$t('speakerCurrentTone')}</dt><dd>{speaker ? speakerTone(speaker.Tone, $t) : '—'}</dd>
    <dt>{$t('speakerAudio')}</dt><dd>{speaker ? $t(speaker.AudioReady ? 'speakerAudioReady' : 'speakerAudioNotReady') : '—'}</dd>
    <dt>{$t('speakerFirmware')}</dt><dd>{telemetry.FirmwareVersion || '—'}</dd>
    <dt>{$t('speakerBluetoothName')}</dt><dd>{telemetry.Identity?.Name || '—'}</dd>
    <dt>{$t('speakerLocalMAC')}</dt><dd class="mono">{telemetry.Identity?.LocalMAC || '—'}</dd>
    <dt>{$t('speakerBattery')}</dt><dd>{power ? `${power.BatteryPct}% · ${power.BatteryMv} mV` : '—'}</dd>
    <dt>{$t('speakerUSBPower')}</dt><dd>{power ? $t(power.USBPresent ? 'speakerUSBPresent' : 'speakerUSBAbsent') : '—'}</dd>
    <dt>{$t('speakerCharging')}</dt><dd>{power ? $t(power.Charging ? 'speakerChargingActive' : 'speakerChargingInactive') : '—'}</dd>
    <dt>{$t('speakerOnVoltage')}</dt><dd>{power ? `${power.OnMv} mV` : '—'}</dd>
  </dl>
{:else}
  <p class="muted">{$t('debugTelemetryNotFetched')}</p>
{/if}
