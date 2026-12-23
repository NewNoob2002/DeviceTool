<script lang="ts">
  import { hex } from '../../display';
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';
  import type { DriverInfo } from './types';

  let { busy, data, loading: loadingDrivers, onreload: loadDrivers }: Pick<DebugTabProps, 'busy' | 'data' | 'loading' | 'onreload'> = $props();
  const drivers = $derived((data as DriverInfo[] | undefined) ?? []);
</script>

<section class="panel">
  <div class="panel-header">
    <h3><Icon name="grid" size={18} />{$t('debugDriverList')}</h3>
    <button class="small-btn" onclick={loadDrivers} disabled={busy || loadingDrivers}>
      <Icon name="refresh" size={15} />
      {loadingDrivers ? $t('debugReading') : $t('debugRefreshDrivers')}
    </button>
  </div>
  {#if drivers.length === 0}
    <p class="muted" style="margin-top: 8px;">{$t('debugNoDriverList')}</p>
  {:else}
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>{$t('debugDriverIndex')}</th><th>{$t('debugDriverName')}</th><th>{$t('debugDriverStatus')}</th><th>{$t('debugDriverSupportedIds')}</th></tr></thead>
        <tbody>
          {#each drivers as drv (drv.Index)}
            <tr>
              <td class="mono">{drv.Index}</td>
              <td class="mono"><strong>{drv.Name}</strong></td>
              <td>
                <span class="badge" class:badge-ok={drv.Enabled} class:badge-warn={!drv.Enabled}>
                  <Icon name={drv.Enabled ? 'check' : 'warn'} size={14} />
                  {drv.Enabled ? $t('debugDriverEnabled') : $t('debugDriverDisabled')}
                </span>
              </td>
              <td class="mono">
                {#if drv.IDs?.length}
                  {drv.IDs.map(id => `${hex(id.VID, 4).slice(2)}:${hex(id.PID, 4).slice(2)}`).join(', ')}
                {:else}
                  {$t('debugDriverCdcMatch')}
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
