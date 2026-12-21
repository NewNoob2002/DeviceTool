<script lang="ts">
  import type { SerialBaudProbeEvent } from '../../bindings/devicetool/app/models';
  import { baudEvidenceName } from '../display';
  import { t, translateMessage } from '../i18n';
  import Icon from './Icon.svelte';

  let { probe }: { probe: SerialBaudProbeEvent } = $props();

  const candidates = $derived(probe.candidates ?? []);

  const phases = {
    quick: ['probeQuick', 'probeQuickDesc'],
    passive: ['probePassive', 'probePassiveDesc'],
    active: ['probeActive', 'probeActiveDesc'],
    boot_window: ['probeBoot', 'probeBootDesc'],
  } as const;
  const phase = $derived(phases[probe.phase as keyof typeof phases]);
</script>

<section class="panel info-panel baud-probe-panel" role="status" aria-live="polite" aria-label={$t('probeProgress')}>
  <div class="panel-header">
    <div class="baud-probe-title">
      <span class="activity-dot" aria-hidden="true"></span>
      <h3>{$t('probeTitle')}</h3>
      {#if probe.port}<span class="badge mono">{probe.port}</span>{/if}
    </div>
    {#key phase}
      <span class="badge badge-info status-indicator">
        <Icon name="dot" size={14} />
        {$t(phase?.[0] ?? 'shellMatchingBaud')}
      </span>
    {/key}
  </div>

  <p class="subtle" style="margin-top: 6px;">{$t(phase?.[1] ?? 'probeDefaultDesc')}</p>

  {#if candidates.length > 0}
    <div class="baud-capsules" role="list" aria-label={$t('probeCandidates')}>
      {#each candidates as item (item.baud)}
        {@const reason = item.reason === 'no_reply' ? $t('probeNoReply')
          : item.reason === 'no_valid_frame' ? $t('probeNoValidFrame')
          : item.reason ? translateMessage(item.reason, $t) : undefined}
        <span
          role="listitem"
          class="baud-capsule mono"
          class:pending={item.status === 'pending'}
          class:probing={item.status === 'probing'}
          class:failed={item.status === 'failed'}
          class:matched={item.status === 'matched'}
          title={item.status === 'failed' && reason ? $t('probeFailure', { reason }) : item.status === 'matched' ? baudEvidenceName(item.evidence, $t) : reason}
        >
          {#if item.status === 'probing'}
            <span class="capsule-dot" aria-hidden="true"></span>
          {:else if item.status === 'matched'}
            <Icon name="check" size={14} />
          {:else if item.status === 'failed'}
            <Icon name="error" size={14} />
          {:else}
            <Icon name="dot" size={14} />
          {/if}
          <span>{item.baud}</span>
          {#if item.status === 'probing'}
            <span class="capsule-note">{$t('probeChecking')}</span>
          {:else if item.status === 'matched'}
            <span class="capsule-note">{baudEvidenceName(item.evidence, $t)}</span>
          {:else if item.status === 'no_data'}
            <span class="capsule-note">{$t('probeNoData')}</span>
          {:else if item.status === 'failed'}
            <span class="capsule-note">{$t('probeFailed')}</span>
          {/if}
        </span>
      {/each}
    </div>
  {/if}
</section>
