<script lang="ts">
  import { formatUptime, hex } from '../../display';
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';
  import SpeakerLink from './SpeakerLink.svelte';
  import SpeakerStatus from './SpeakerStatus.svelte';
  import { speakerTone, type ExtSpeakerTelemetryView } from './types';

  let { state }: Pick<DebugTabProps, 'state'> = $props();
  const common = $derived(state.Telemetry);
  const telemetry = $derived(common?.Product as ExtSpeakerTelemetryView | null | undefined);
</script>

<div class="two-col">
  <section class="panel">
    <h3><Icon name="speaker" size={18} />{$t('speakerOverview')}</h3>
    <SpeakerStatus {telemetry} />
    {#if telemetry?.Speaker}
      <dl>
        <dt>{$t('speakerVolume')}</dt><dd>{telemetry.Speaker.Volume}%</dd>
        <dt>{$t('speakerTestTone')}</dt><dd>{speakerTone(telemetry.Speaker.TestTone, $t)}</dd>
      </dl>
    {/if}
  </section>
  <section class="panel">
    <h3><Icon name="bluetooth" size={18} />{$t('speakerBluetooth')}</h3>
    <SpeakerLink link={telemetry?.Link} />
    {#if telemetry?.Scan}
      <dl>
        <dt>{$t('speakerScanMatches')}</dt><dd>{telemetry.Scan.ResultCount}</dd>
      </dl>
    {/if}
  </section>
  <section class="panel full-width">
    <h3><Icon name="heart" size={18} />{$t('debugSystemHealth')}</h3>
    <dl>
      <dt>{$t('debugUptimeTlv')}</dt><dd>{state.Debug.HasDeviceUptime ? formatUptime(state.Debug.DeviceUptimeMs) : '—'}</dd>
      <dt>{$t('debugLoopCount')}</dt><dd>{common?.HasLoopCount ? common.LoopCount.toLocaleString() : '—'}</dd>
      <dt>{$t('debugI2cRecoveries')}</dt><dd>{common?.HasI2CRecoveries ? common.I2CRecoveries : '—'}</dd>
      <dt>{$t('debugFirmwareDropsTlv')}</dt><dd>{state.Debug.HasFirmwareDropped ? state.Debug.FirmwareEventsDroppedSinceConnect : '—'}</dd>
      <dt>{$t('speakerResetCause')}</dt><dd>{common?.HasLastResetCause ? hex(common.LastResetCause) : '—'}</dd>
    </dl>
  </section>
</div>
