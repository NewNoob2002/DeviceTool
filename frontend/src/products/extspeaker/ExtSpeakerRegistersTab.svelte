<script lang="ts">
  import * as Service from '../../../bindings/devicetool/app/service';
  import type { RegisterReadResult } from '../../../bindings/devicetool/app/models';
  import { hasFeature, hex } from '../../display';
  import { t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';

  let { state: snapshot, busy, onaction }: Pick<DebugTabProps, 'state' | 'busy' | 'onaction'> = $props();
  let result = $state<RegisterReadResult>();
  async function read() {
    const next = await onaction(() => Service.ReadDebugRegisters(0, 0x00, 0x0c));
    if (next) result = next;
  }
</script>

<section class="panel">
  <div class="panel-header">
    <h3><Icon name="grid" size={18} />{$t('speakerChargerRegisters')}</h3>
    <button class="primary" onclick={read} disabled={busy || !hasFeature(snapshot.Device, 'registers')}>
      <Icon name="refresh" size={16} />
      {$t('debugRegisterRead')}
    </button>
  </div>
  {#if result?.Bytes?.length}
    <div class="table-wrap">
      <table class="data-table">
        <thead><tr><th>{$t('debugRegister')}</th><th>{$t('debugRegisterHex')}</th><th>{$t('debugRegisterDecimal')}</th><th>{$t('debugRegisterBits')}</th></tr></thead>
        <tbody>
          {#each result.Bytes as value, i (i)}
            <tr><td class="mono">{hex(result.StartReg + i, 2)}</td><td class="mono">{hex(value, 2)}</td><td>{value}</td>
              <td class="mono">{value.toString(2).padStart(8, '0')}</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
