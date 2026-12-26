<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { State } from '../../bindings/devicetool/app/models';
  import { t, translateMessage } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  // DBG1 页面的统一前置条件：设备处于 App 模式，且 DBG1 通道可用。
  let { state: snapshot, busy, ontoApp, children }: {
    state: State;
    busy: boolean;
    ontoApp: () => void;
    children: Snippet;
  } = $props();
  const device = $derived(snapshot.Device);
</script>

{#if device && device.Mode !== 'app'}
  <section class="panel placeholder">
    <h3><Icon name="boot" size={18} />{$t('debugAppOnly')}</h3>
    <p class="muted">{$t('debugRecoveryNoDebug')}</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? $t('debugRecoveryNoReboot') : !device.SerialNumber ? $t('debugRecoveryRebootManual') : undefined}
        onclick={ontoApp}
      ><Icon name="boot" size={16} />{$t('debugRebootToApp')}</button>
    </div>
  </section>
{:else if device?.DebugError}
  <section class="panel error-panel">
    <h3><Icon name="error" size={18} />{$t('debugChannelUnavailable')}</h3>
    <p>{translateMessage(device.DebugError, $t)}</p>
    <p class="subtle" style="margin-top: 6px;">{$t('debugFwupAvailable')}</p>
  </section>
{:else if device}
  {@render children()}
{/if}
