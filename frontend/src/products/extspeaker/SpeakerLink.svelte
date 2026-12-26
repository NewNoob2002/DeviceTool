<script lang="ts">
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import { reconnectState, type BTLinkStatus } from './types';

  let { link }: { link?: BTLinkStatus | null } = $props();
</script>

{#if link}
  <dl>
    <dt>{$t('speakerPairedTarget')}</dt><dd class="mono">{link.HasTarget ? link.TargetMAC : $t('speakerNoTarget')}</dd>
    <dt>{$t('speakerSPP')}</dt>
    <dd>
      <span class="badge" class:badge-ok={link.SPPConnected}>
        <Icon name={link.SPPConnected ? 'check' : 'dot'} size={14} />
        {$t(link.SPPConnected ? 'speakerConnected' : 'speakerDisconnected')}
      </span>
    </dd>
    <dt>{$t('speakerReconnect')}</dt><dd>{reconnectState(link, $t)}</dd>
    <dt>{$t('speakerNextAttempt')}</dt><dd>{link.HasTarget && !link.SPPConnected ? `${link.NextAttemptMs} ms` : '—'}</dd>
  </dl>
{:else}
  <p class="muted">{$t('debugTelemetryNotFetched')}</p>
{/if}
