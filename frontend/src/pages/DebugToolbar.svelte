<script lang="ts">
  import * as Service from '../../bindings/devicetool/app/service';
  import type { State } from '../../bindings/devicetool/app/models';
  import { hasFeature } from '../display';
  import { t } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import type { RunAction } from '../shell/pageRegistry';
  import MaintenanceLock from './MaintenanceLock.svelte';
  import TelemetryBar from './TelemetryBar.svelte';
  import { createUnlockClock } from './unlock.svelte';

  let { state: snapshot, busy, active, onaction }: {
    state: State;
    busy: boolean;
    active: boolean;
    onaction: RunAction;
  } = $props();

  const canDebugReboot = $derived(hasFeature(snapshot.Device, 'debug_reboot'));
  const lock = createUnlockClock(() => snapshot.Debug, () => active);
  let confirmingReboot = $state(false);

  function debugReboot() {
    confirmingReboot = false;
    void onaction(() => Service.DebugReboot());
  }
</script>

<TelemetryBar state={snapshot} {busy} {active} showLogs {onaction}>
  <MaintenanceLock state={snapshot} {busy} seconds={lock.seconds} {onaction} />
  {#if canDebugReboot}
    {#if !confirmingReboot}
      <button
        class="danger small-btn"
        disabled={busy || !lock.unlocked}
        title={!lock.unlocked ? $t('debugRebootRequiresUnlock') : $t('debugRebootTooltip')}
        onclick={() => { confirmingReboot = true; }}
      >
        <Icon name="boot" size={15} />
        {$t('debugReboot')}
      </button>
    {:else}
      <span class="inline-confirm">
        <span>{$t('debugConfirmReboot')}</span>
        <button class="small-btn" onclick={() => { confirmingReboot = false; }}>{$t('debugCancel')}</button>
        <button class="danger small-btn" onclick={debugReboot} disabled={busy}>{$t('debugConfirm')}</button>
      </span>
    {/if}
  {/if}
</TelemetryBar>
