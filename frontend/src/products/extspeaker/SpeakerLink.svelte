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
    <dt>{$t('speakerStatusAge')}</dt><dd>{link.SeenStatus ? `${link.LastStatusAgeMs} ms` : '—'}</dd>
  </dl>
  <div class="chip-row">
    <span class="badge">{$t('speakerAttempts', { count: link.Attempts })}</span>
    <span class="badge">{$t('speakerQueries', { count: link.SDPQueries })}</span>
    <span class="badge" class:badge-warn={link.Failures > 0}>{$t('speakerFailures', { count: link.Failures })}</span>
    <span class="badge">{$t('speakerConnects', { count: link.Connects })}</span>
    <span class="badge">{$t('speakerDisconnects', { count: link.Disconnects })}</span>
    <span class="badge" class:badge-warn={link.ControlDrops > 0}>{$t('speakerDrops', { count: link.ControlDrops })}</span>
  </div>
{:else}
  <p class="muted">{$t('debugTelemetryNotFetched')}</p>
{/if}
