<script lang="ts">
  import { decodeResetCause, hex } from '../../display';
  import { t } from '../../i18n';
  import SystemHealth from '../../pages/SystemHealth.svelte';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';
  import { formatI2cFault, type SlamTelemetryView } from './types';

  let { state: snapshot }: Pick<DebugTabProps, 'state'> = $props();
  const tel = $derived(snapshot.Telemetry?.Product as SlamTelemetryView | null | undefined);
</script>

<SystemHealth state={snapshot} decodeReset={value => decodeResetCause(value, $t)}>
  <dt>{$t('debugI2cFaultTrigger')}</dt><dd>{tel?.HasI2CFaultTrigger ? formatI2cFault(tel.I2CFaultTrigger, $t) : '—'}</dd>
</SystemHealth>

<section class="panel" style="margin-top: 10px;">
  <div class="panel-header">
    <h3><Icon name="bolt" size={18} />{$t('debugPowerDiagnostics')}</h3>
    {#if !tel}<span class="subtle">{$t('debugTelemetryNotFetched')}</span>{/if}
  </div>
  {#if tel}
    <p class="subtle">{$t('debugPowerProbe')} <span class="mono">{tel.HasPowerProbeMask ? hex(tel.PowerProbeMask, 2) : '—'}</span></p>
    <div class="chip-row">
      {#each [
        { bit: 1 << 0, label: 'MP2762A (0x5C)' },
        { bit: 1 << 1, label: $t('debugChargePack') },
        { bit: 1 << 2, label: $t('debugOutputPack') },
        { bit: 1 << 3, label: 'HUSB238 PD (0x08)' },
      ] as chip (chip.bit)}
        {@const online = tel.HasPowerProbeMask && (tel.PowerProbeMask & chip.bit) !== 0}
        <span class="badge" class:badge-ok={online} class:badge-warn={tel.HasPowerProbeMask && !online}>
          <Icon name={online ? 'check' : tel.HasPowerProbeMask ? 'warn' : 'dot'} size={14} />
          {$t(online ? 'debugChipOnline' : 'debugChipOffline')} · {chip.label}
        </span>
      {/each}
    </div>
    <dl style="margin-top: 10px;">
      {#if tel.Charger}
        <dt>{$t('debugChargerStatusFault')}</dt><dd>{hex(tel.Charger.Status, 2)} / <span class:inline-error={tel.Charger.Fault !== 0}>{hex(tel.Charger.Fault, 2)}</span></dd>
      {/if}
      {#if tel.ChargerConfig}
        {@const c = tel.ChargerConfig}
        <dt>{$t('debugChargerReadback')}</dt>
        <dd>{[c.InputLimit, c.InputLimit2, c.ChargeCurrent, c.ChargeVoltage, c.Control].map(v => hex(v, 2).slice(2)).join(' ')}</dd>
      {/if}
      {#if tel.HasChargerPG || tel.HasChargerInt}
        <dt>{$t('debugChargerChanges')}</dt><dd>{tel.ChargerPG} / {tel.ChargerInt} / {tel.ChargerChangeCount}</dd>
      {/if}
      {#if tel.ChargeControl}<dt>{$t('debugChargeResultCode')}</dt><dd>{tel.ChargeControl.Result}</dd>{/if}
      {#if tel.PdStatus}
        <dt>HUSB238 PD_STATUS0 / 1</dt><dd>{hex(tel.PdStatus.Status0, 2)} / {hex(tel.PdStatus.Status1, 2)}</dd>
      {/if}
      {#if tel.BqIdentity}
        <dt>{$t('debugBqIdentity')}</dt><dd>{$t('debugBqIdentityValue', { type: hex(tel.BqIdentity.DeviceType, 4), chem: hex(tel.BqIdentity.ChemistryID, 4), firmware: hex(tel.BqIdentity.FirmwareVersion, 4) })}</dd>
      {/if}
      {#each [{ name: '0x0B', battery: tel.Battery0B }, { name: '0x0C', battery: tel.Battery0C }] as { name, battery } (name)}
        {#if battery}<dt>{$t('debugBatteryStatusMode', { pack: name })}</dt><dd>{hex(battery.BatteryStatus, 4)} / {hex(battery.BatteryMode, 4)}</dd>{/if}
      {/each}
    </dl>
  {/if}
</section>
