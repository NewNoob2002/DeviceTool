<script lang="ts">
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { PowerStatus } from './types';

  let { power }: { power?: PowerStatus | null } = $props();
</script>

{#if power}
  <dl>
    <dt>{$t('speakerBattery')}</dt>
    <dd>
      <span class="inline-metric" class:ok={power.BatteryPct >= 20} class:warn={power.BatteryPct < 20}>
        <Icon name="battery" size={15} />
        {power.BatteryPct}% · {power.BatteryMv} mV
      </span>
    </dd>
    <dt>{$t('speakerUSBPower')}</dt>
    <dd>
      <span class="inline-metric" class:ok={power.USBPresent}>
        <Icon name="usb" size={15} />
        {$t(power.USBPresent ? 'speakerUSBPresent' : 'speakerUSBAbsent')}
      </span>
    </dd>
    <dt>{$t('speakerCharging')}</dt>
    <dd>
      <span class="inline-metric" class:ok={power.Charging}>
        <Icon name="bolt" size={15} />
        {$t(power.Charging ? 'speakerChargingActive' : 'speakerChargingInactive')}
      </span>
    </dd>
  </dl>
{:else}
  <p class="muted">{$t('debugTelemetryNotFetched')}</p>
{/if}
