<script lang="ts">
  import { t } from '../../i18n';
  import SystemHealth from '../../pages/SystemHealth.svelte';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';
  import type { ExtSpeakerTelemetryView } from './types';

  let { state: snapshot }: Pick<DebugTabProps, 'state'> = $props();
  const telemetry = $derived(snapshot.Telemetry?.Product as ExtSpeakerTelemetryView | null | undefined);
  const link = $derived(telemetry?.Link);
</script>

<SystemHealth state={snapshot}>
  <dt>{$t('speakerOnVoltage')}</dt><dd>{telemetry?.Power ? `${telemetry.Power.OnMv} mV` : '—'}</dd>
</SystemHealth>

<section class="panel" style="margin-top: 10px;">
  <h3><Icon name="bluetooth" size={18} />{$t('speakerLinkCounters')}</h3>
  {#if link}
    <div class="chip-row">
      <span class="badge">{$t('speakerAttempts', { count: link.Attempts })}</span>
      <span class="badge">{$t('speakerQueries', { count: link.SDPQueries })}</span>
      <span class="badge" class:badge-warn={link.Failures > 0}>{$t('speakerFailures', { count: link.Failures })}</span>
      <span class="badge">{$t('speakerConnects', { count: link.Connects })}</span>
      <span class="badge">{$t('speakerDisconnects', { count: link.Disconnects })}</span>
      <span class="badge" class:badge-warn={link.ControlDrops > 0}>{$t('speakerDrops', { count: link.ControlDrops })}</span>
    </div>
    <dl style="margin-top: 10px;">
      <dt>{$t('speakerStatusAge')}</dt><dd>{link.SeenStatus ? `${link.LastStatusAgeMs} ms` : '—'}</dd>
      {#if telemetry?.Scan}<dt>{$t('speakerScanMatches')}</dt><dd>{telemetry.Scan.ResultCount}</dd>{/if}
    </dl>
  {:else}
    <p class="muted">{$t('debugTelemetryNotFetched')}</p>
  {/if}
</section>
