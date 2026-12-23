<script lang="ts">
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import { speakerMode, speakerTone, type ExtSpeakerTelemetryView } from './types';

  let { telemetry }: { telemetry?: ExtSpeakerTelemetryView | null } = $props();
  const speaker = $derived(telemetry?.Speaker);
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
  </dl>
{:else}
  <p class="muted">{$t('debugTelemetryNotFetched')}</p>
{/if}
