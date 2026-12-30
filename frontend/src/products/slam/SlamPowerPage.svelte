<script lang="ts">
  import { hex } from '../../display';
  import { t } from '../../i18n';
  import AppGate from '../../pages/AppGate.svelte';
  import TelemetryBar from '../../pages/TelemetryBar.svelte';
  import Icon from '../../shell/Icon.svelte';
  import type { PageProps } from '../../shell/pageRegistry';
  import { adcScaled, chargeModeName, chargeStageName, junctionTempC, type BatteryStatus, type SlamTelemetryView } from './types';

  let { state: snapshot, busy, active = true, ontoApp, onaction, onopenPage }: PageProps = $props();
  const tel = $derived(snapshot.Telemetry?.Product as SlamTelemetryView | null | undefined);
  const charger = $derived(tel?.Charger);
  const control = $derived(tel?.ChargeControl);
  const packs = $derived([
    // MP2762A 只给手柄电池包（0x0C）充电；SLAM 主板电池包（0x0B）仅监测。
    { title: 'powerHandlePack' as const, battery: tel?.Battery0C },
    { title: 'powerSlamPack' as const, battery: tel?.Battery0B },
  ]);

  function volts(mv: number | string): string {
    return `${(Number(mv) / 1000).toFixed(2)} V`;
  }

  function current(battery: BatteryStatus): string {
    return `${battery.CurrentMa > 0 ? '+' : ''}${battery.CurrentMa} mA`;
  }
</script>

<AppGate state={snapshot} {busy} {ontoApp}>
  <TelemetryBar state={snapshot} {busy} {active} {onaction}>
    <button class="small-btn" onclick={() => onopenPage('settings')}>
      <Icon name="tune" size={15} />
      {$t('debugOpenSettings')}
    </button>
  </TelemetryBar>

  <div class="kpi-grid">
    <div class="kpi-card" class:warning={!!charger?.Fault}>
      <div class="kpi-head"><div class="kpi-label">{$t('powerCharging')}</div><Icon name={charger?.Fault ? 'warn' : 'bolt'} size={16} /></div>
      <div class="kpi-value">{charger ? chargeStageName(charger.Status, $t) : '—'}</div>
      <div class="kpi-sub">{control ? $t(control.Allowed ? 'debugChargeAllowed' : 'debugChargeBlocked') : '—'}</div>
    </div>
    <div class="kpi-card">
      <div class="kpi-head"><div class="kpi-label">{$t('powerInput')}</div><Icon name="usb" size={16} /></div>
      <div class="kpi-value mono">{charger ? volts(adcScaled(charger.InputVoltage, 25)) : '—'}</div>
      <div class="kpi-sub mono">{charger ? $t('powerInputLimit', { current: adcScaled(charger.InputCurrent, 6.25), limit: control?.SourceLimitMa ?? '—' }) : tel ? $t('powerChargerMissing') : '—'}</div>
    </div>
    {#each packs as { title, battery } (title)}
      <div class="kpi-card">
        <div class="kpi-head"><div class="kpi-label">{$t(title)}</div><Icon name="battery" size={16} /></div>
        <div class="kpi-value mono">{battery ? `${battery.RelativeSocPercent}%` : '—'}</div>
        <div class="kpi-sub mono">{battery ? `${volts(battery.VoltageMv)} · ${current(battery)}` : tel ? $t('powerPackMissing') : '—'}</div>
      </div>
    {/each}
  </div>

  <div class="two-col">
    <section class="panel">
      <h3><Icon name="bolt" size={18} />{$t('powerCharger')}</h3>
      {#if charger}
        <dl>
          <dt>{$t('powerBatteryVoltage')}</dt><dd>{adcScaled(charger.BatteryVoltage, 12.5)} mV</dd>
          <dt>{$t('powerSystemVoltage')}</dt><dd>{adcScaled(charger.SystemVoltage, 12.5)} mV</dd>
          <dt>{$t('powerChargeCurrent')}</dt><dd>{adcScaled(charger.ChargeCurrent, 12.5)} mA</dd>
          {#if tel?.ChargerConfig}<dt>{$t('powerChargerTemperature')}</dt><dd>{junctionTempC(tel.ChargerConfig.JunctionTemp)} °C</dd>{/if}
          <dt>{$t('powerFault')}</dt><dd class:warn={charger.Fault !== 0}>{charger.Fault ? hex(charger.Fault, 2) : $t('uiNone')}</dd>
        </dl>
      {:else}
        <p class="muted">{$t(tel ? 'debugChargerNoTelemetry' : 'debugTelemetryNotFetched')}</p>
      {/if}
    </section>

    <section class="panel">
      <h3><Icon name="tune" size={18} />{$t('powerDecision')}</h3>
      {#if control}
        <dl>
          <dt>{$t('powerPermission')}</dt><dd><strong class:ok={control.Allowed} class:warn={!control.Allowed}>{$t(control.Allowed ? 'debugChargeAllowed' : 'debugChargeBlocked')}</strong></dd>
          <dt>{$t('powerMode')}</dt><dd>{chargeModeName(control.Mode, $t)}</dd>
          <dt>{$t('debugChargeTarget')}</dt><dd>{control.TargetMv} mV / {control.TargetMa} mA</dd>
          <dt>{$t('debugChargeLimits')}</dt><dd>{control.InputLimitMa} mA / {control.SourceLimitMa} mA</dd>
        </dl>
      {:else}
        <p class="muted">{$t(tel ? 'debugChargeNoTelemetry' : 'debugTelemetryNotFetched')}</p>
      {/if}
    </section>

    {#each packs as { title, battery } (title)}
      <section class="panel">
        <h3><Icon name="battery" size={18} />{$t(title)}</h3>
        {#if battery}
          <dl>
            <dt>{$t('debugPackVoltageCurrent')}</dt><dd>{battery.VoltageMv} mV / {current(battery)}</dd>
            <dt>{$t('debugPackCapacity')}</dt><dd>{battery.RemainingCapacity} / {battery.FullChargeCapacity} {(battery.BatteryMode & 0x8000) ? '×10 mWh' : 'mAh'}</dd>
            <dt>{$t('debugPackTemperature')}</dt><dd>{(battery.TemperatureDk / 10 - 273.15).toFixed(1)} °C</dd>
            <dt>{$t('debugPackCycles')}</dt><dd>{battery.CycleCount}</dd>
            <dt>{$t('debugPackRequestedCharge')}</dt><dd>{battery.ChargingVoltageMv} mV / {battery.ChargingCurrentMa} mA</dd>
          </dl>
        {:else}
          <p class="muted">{$t(tel ? 'debugPackUnavailableHint' : 'debugTelemetryNotFetched')}</p>
        {/if}
      </section>
    {/each}
  </div>
</AppGate>
