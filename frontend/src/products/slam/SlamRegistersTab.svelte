<script lang="ts">
  import * as Service from '../../../bindings/devicetool/app/service';
  import type { RegisterReadResult } from '../../../bindings/devicetool/app/models';
  import { hasFeature, hex } from '../../display';
  import { messageCode, t } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';

  let { state: snapshot, busy, onaction, onerror }: Pick<DebugTabProps, 'state' | 'busy' | 'onaction' | 'onerror'> = $props();
  const canRegisters = $derived(hasFeature(snapshot.Device, 'registers'));

  let regChip = $state(0);
  let regStartHex = $state('00');
  let regLen = $state(16);
  let regResult = $state<RegisterReadResult | null>(null);

  async function readRegisters() {
    const start = parseInt(regStartHex.trim().replace(/^0x/i, ''), 16);
    if (!Number.isInteger(start) || start < 0 || start > 0xff) {
      onerror(messageCode('debugRegisterStartAddressInvalid'));
      return;
    }
    const len = Math.min(32, Math.max(1, Math.trunc(regLen)));
    const res = await onaction(() => Service.ReadDebugRegisters(regChip, start, len));
    if (res) regResult = res;
  }

  function bitArray(byte: number): number[] {
    return [7, 6, 5, 4, 3, 2, 1, 0].map(bit => (byte >> bit) & 1);
  }

  function asciiChar(byte: number): string {
    return byte >= 0x20 && byte <= 0x7e ? String.fromCharCode(byte) : '·';
  }
</script>

<section class="panel">
  <div class="panel-header">
    <h3><Icon name="grid" size={18} />{$t('debugRegisterInspector')}</h3>
    <span class="badge badge-info"><Icon name="shield" size={14} />{$t('debugRegisterAllowlist')}</span>
  </div>
  <div class="toolbar-group" style="margin-top: 10px;">
    <select bind:value={regChip} aria-label={$t('debugRegisterTarget')}>
      <option value={0}>0 · MP2762A (0x5C)</option>
      <option value={1}>1 · {$t('debugChargePack')}</option>
      <option value={2}>2 · {$t('debugOutputPack')}</option>
      <option value={3}>3 · HUSB238 PD (0x08)</option>
    </select>
    <label class="toolbar-group">
      <span class="field-label">{$t('debugRegisterStartAddress')}</span>
      <input class="mono" style="width: 64px;" maxlength="2" bind:value={regStartHex} />
    </label>
    <label class="toolbar-group">
      <span class="field-label">{$t('debugRegisterLength')}</span>
      <input class="mono" type="number" min="1" max="32" style="width: 72px;" bind:value={regLen} />
    </label>
    <button class="primary" onclick={readRegisters} disabled={busy || !canRegisters}>
      <Icon name="refresh" size={16} />
      {$t('debugRegisterRead')}
    </button>
  </div>

  {#if regResult?.Bytes?.length}
    <div class="table-wrap" style="margin-top: 12px;">
      <table class="data-table">
        <thead>
          <tr><th>{$t('debugRegister')}</th><th>{$t('debugRegisterHex')}</th><th>{$t('debugRegisterDecimal')}</th><th>ASCII</th><th>{$t('debugRegisterBits')}</th></tr>
        </thead>
        <tbody>
          {#each regResult.Bytes as byteVal, idx (idx)}
            <tr>
              <td class="mono">{hex((regResult.StartReg + idx) & 0xff, 2)}</td>
              <td class="mono"><strong>{hex(byteVal, 2)}</strong></td>
              <td class="mono">{byteVal}</td>
              <td class="mono">{asciiChar(byteVal)}</td>
              <td>
                <span class="bit-row">
                  {#each bitArray(byteVal) as bit, bi (bi)}
                    <span class="bit-cell" class:one={bit === 1} title={$t('debugRegisterBit', { bit: 7 - bi })}>{bit}</span>
                  {/each}
                </span>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</section>
