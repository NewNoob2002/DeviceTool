<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { State } from '../../bindings/devicetool/app/models';
  import { formatUptime, hex } from '../display';
  import { t } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  // 各产品共用的运行指标。产品未上报的计数不显示，复位原因的解码由产品提供。
  let { state: snapshot, decodeReset, children }: {
    state: State;
    decodeReset?: (value: number) => string[];
    children?: Snippet;
  } = $props();
  const common = $derived(snapshot.Telemetry);
  const dbg = $derived(snapshot.Debug);
</script>

<section class="panel">
  <h3><Icon name="heart" size={18} />{$t('debugSystemHealth')}</h3>
  <dl>
    <dt>{$t('debugUptimeTlv')}</dt><dd>{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—'}</dd>
    <dt>{$t('debugResetCauseTlv')}</dt>
    <dd>
      {#if common?.HasLastResetCause}
        {[hex(common.LastResetCause, 4), decodeReset?.(common.LastResetCause).join(', ')].filter(Boolean).join(' · ')}
      {:else}
        —
      {/if}
    </dd>
    {#if common?.HasLoopCount}<dt>{$t('debugLoopCount')}</dt><dd>{common.LoopCount.toLocaleString()}</dd>{/if}
    {#if common?.HasI2CRecoveries}<dt>{$t('debugI2cRecoveries')}</dt><dd>{common.I2CRecoveries}</dd>{/if}
    {#if common?.HasUSBUpdateErrors || common?.HasUpdateState}
      <dt>{$t('debugUsbUpdateStats')}</dt><dd>{common.HasUSBUpdateErrors ? common.USBUpdateErrors : '—'} / {common.HasUpdateState ? common.UpdateManagerState : '—'}</dd>
    {/if}
    <dt>{$t('debugFirmwareDropsTlv')}</dt>
    <dd class:warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
      {dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—'}
      {#if dbg.HasFirmwareDropped}<small class="muted">{$t('debugFirmwareDropsTotal', { count: dbg.FirmwareEventsDropped })}</small>{/if}
    </dd>
    {@render children?.()}
  </dl>
</section>
