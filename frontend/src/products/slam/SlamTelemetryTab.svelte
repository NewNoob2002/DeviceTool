<script lang="ts">
  import { decodeResetCause, formatUptime, hex } from '../../display';
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';
  import { adcScaled, chargeModeName, chargeStageName, formatI2cFault, junctionTempC, type SlamTelemetryView } from './types';

  let { state: snapshot }: Pick<DebugTabProps, 'state'> = $props();
  const common = $derived(snapshot.Telemetry);
  const tel = $derived(common?.Product as SlamTelemetryView | null | undefined);
  const dbg = $derived(snapshot.Debug);
</script>

<section class="panel">
  <div class="panel-header">
    <h3><Icon name="bolt" size={18} />{$t('debugPowerProbe')}</h3>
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
        <Icon name={online ? 'check' : tel?.HasPowerProbeMask ? 'warn' : 'dot'} size={14} />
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
        <h3><Icon name="battery" size={18} />{$t(pack.titleKey)}</h3>
        <span class="badge" class:badge-ok={!!pack.bat} class:badge-warn={!pack.bat}>
          <Icon name={pack.bat ? 'battery' : 'warn'} size={14} />
          {pack.bat ? `${pack.bat.RelativeSocPercent}% SoC` : $t('debugPackUnavailable')}
        </span>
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
      <h3><Icon name="bolt" size={18} />{$t('debugChargerTelemetry')}</h3>
      {#if tel?.Charger}
        <span class="badge badge-info"><Icon name="bolt" size={14} />{chargeStageName(tel.Charger.Status, $t)}</span>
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
    <h3><Icon name="tune" size={18} />{$t('debugChargeControl')}</h3>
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
  <h3><Icon name="heart" size={18} />{$t('debugSystemHealth')}</h3>
  <dl>
    <dt>{$t('debugUptimeTlv')}</dt><dd>{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—'}</dd>
    <dt>{$t('debugLoopCount')}</dt><dd>{common?.HasLoopCount ? common.LoopCount.toLocaleString() : '—'}</dd>
    <dt>{$t('debugI2cRecoveries')}</dt><dd>{common?.HasI2CRecoveries ? common.I2CRecoveries : '—'}</dd>
    <dt>{$t('debugI2cFaultTrigger')}</dt><dd>{tel?.HasI2CFaultTrigger ? formatI2cFault(tel.I2CFaultTrigger, $t) : '—'}</dd>
    <dt>{$t('debugUsbUpdateStats')}</dt><dd>{common?.HasUSBUpdateErrors ? common.USBUpdateErrors : '—'} / {common?.HasUpdateState ? common.UpdateManagerState : '—'}</dd>
    <dt>{$t('debugFirmwareDropsTlv')}</dt>
    <dd class:warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
      {dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—'}
      {#if dbg.HasFirmwareDropped}<small class="muted">{$t('debugFirmwareDropsTotal', { count: dbg.FirmwareEventsDropped })}</small>{/if}
    </dd>
    <dt>{$t('debugResetCauseTlv')}</dt>
    <dd>{common?.HasLastResetCause ? `${hex(common.LastResetCause, 4)} · ${decodeResetCause(common.LastResetCause, $t).join(', ')}` : '—'}</dd>
  </dl>
</section>
