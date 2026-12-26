<script lang="ts">
  import * as Service from '../../bindings/devicetool/app/service';
  import type { State } from '../../bindings/devicetool/app/models';
  import { t } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import type { RunAction } from '../shell/pageRegistry';

  let { state: snapshot, busy, seconds, onaction }: {
    state: State;
    busy: boolean;
    seconds: number;
    onaction: RunAction;
  } = $props();
  const serial = $derived(snapshot.Device?.SerialNumber || snapshot.Config?.DeviceSerial || '');
</script>

{#if seconds > 0}
  <span class="badge badge-ok">
    <Icon name="lock_open" size={14} />
    {$t('debugMaintenanceUnlocked', { seconds })}
  </span>
{:else if !serial}
  <span class="badge badge-warn" title={$t('debugSerialRequired')}>
    <Icon name="warn" size={14} />
    {$t('debugUnprovisioned')}
  </span>
{:else}
  <span class="badge badge-warn">
    <Icon name="lock" size={14} />
    {$t('debugMaintenanceLocked')}
  </span>
  <button class="primary small-btn" onclick={() => onaction(() => Service.UnlockDebug(serial))} disabled={busy}>
    <Icon name="lock_open" size={15} />
    {$t('debugUnlockMaintenance')}
  </button>
{/if}
