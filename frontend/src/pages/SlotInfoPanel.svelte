<script lang="ts">
  import type { SlotView, State } from '../../bindings/devicetool/app/models';
  import { formatBytes, hasFeature, swapMagicName } from '../display';
  import { t, translateMessage } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  let {
    state: snapshot,
    busy,
    loading,
    onrefresh,
    ontoBootAndRead,
    ongoUpgrade,
  }: {
    state: State;
    busy: boolean;
    loading: boolean;
    onrefresh: () => void;
    ontoBootAndRead: () => void;
    ongoUpgrade: () => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const slots = $derived(snapshot.Slots);
  const capacity = $derived(snapshot.Info?.ImageCapacity || 204800);
  const supported = $derived(hasFeature(device, 'slot_info'));

  function bootValid(s: SlotView): boolean {
    return s.State === 1 && (s.ValidFlags & 0x03) === 0x03;
  }

  const summary = $derived.by(() => {
    if (!slots) return null;
    const p = slots.Primary;
    const sec = slots.Secondary;
    const pValid = bootValid(p);
    const sValid = bootValid(sec);
    if (!pValid && !sValid) {
      return { tone: 'error', text: $t('slotsBothInvalid') };
    }
    if (!pValid) {
      return { tone: 'warn', text: $t('slotsPrimaryInvalid') };
    }
    if (sec.State === 1 && sec.SwapMagic === 1 && sec.ImageOK === 0) {
      return { tone: 'info', text: $t('slotsSwapPending') };
    }
    if (p.ImageOK === 1 && sec.State === 0) {
      return { tone: 'ok', text: $t('slotsPrimaryConfirmed') };
    }
    if (p.ImageOK === 0) {
      return { tone: 'warn', text: $t('slotsPrimaryUnconfirmed') };
    }
    return { tone: 'ok', text: $t('slotsVerified') };
  });

  const needsRecovery = $derived(!!slots && !bootValid(slots.Primary));

  function slotOccupancy(size: number): number {
    if (!capacity || size <= 0) return 0;
    return Math.min(100, Math.round((size / capacity) * 100));
  }
</script>

{#if !device}
  <section class="panel"><p class="muted">{$t('slotsConnectDevice')}</p></section>
{:else if device.Mode !== 'boot'}
  <section class="panel placeholder">
    <h3><Icon name="boot" size={18} />{$t('slotsRequiresBoot')}</h3>
    <p class="muted">{$t('slotsBootValidation')}</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? $t('slotsRebootUnsupported') : !device.SerialNumber ? $t('slotsSerialRequired') : undefined}
        onclick={ontoBootAndRead}
      ><Icon name="boot" size={16} />{$t('slotsEnterBootAndRead')}</button>
    </div>
    {#if !device.CanReboot || !device.SerialNumber}
      <p class="inline-warning warn">{device.CanReboot ? $t('slotsManualBootWithoutSerial') : $t('slotsManualBootWithoutReboot')}</p>
    {/if}
  </section>
{:else if !supported}
  <section class="panel error-panel">
    <h3><Icon name="error" size={18} />{$t('slotsUnsupported')}</h3>
    <p>{$t('slotsCapabilityMissing')} <code>0x40</code></p>
  </section>
{:else}
  <div class="panel">
    <div class="panel-header">
      <div>
        <h3><Icon name="layers" size={18} />{$t('slotsValidationTitle')}</h3>
        <p class="subtle">
          {#if loading}
            {$t('slotsValidationInProgress')}
          {:else if slots}
            {$t('slotsLastChecked')} <span class="mono">{slots.FetchedAt}</span>
          {:else}
            {$t('slotsRefreshInstructions')}
          {/if}
        </p>
      </div>
      <div class="actions" style="margin-top: 0;">
        {#if slots?.HashMatch}
          <span class="badge badge-ok"><Icon name="check" size={14} />{$t('slotsHashesMatch')}</span>
        {/if}
        <button class="primary" onclick={onrefresh} disabled={busy || loading}>
          <Icon name="refresh" size={16} />
          {loading ? $t('slotsChecking') : $t('slotsRefresh')}
        </button>
      </div>
    </div>

    {#if snapshot.SlotsError}
      <p class="inline-error">{translateMessage(snapshot.SlotsError, $t)}</p>
    {/if}
  </div>

  {#if summary}
    <div
      class="notice"
      class:ok-panel={summary.tone === 'ok'}
      class:warn-panel={summary.tone === 'warn'}
      class:error-panel={summary.tone === 'error'}
      class:info-panel={summary.tone === 'info'}
      style="margin-top: 10px;"
    >
      <Icon
        name={summary.tone === 'ok' ? 'check' : summary.tone === 'error' ? 'error' : summary.tone === 'info' ? 'dot' : 'warn'}
        size={20}
      />
      <span>{summary.text}</span>
      {#if needsRecovery}
        <button class="primary small-btn" onclick={ongoUpgrade}>{$t('slotsRecoverWithUpgrade')}</button>
      {/if}
    </div>
  {/if}

  {#if slots}
    <div class="two-col" style="margin-top: 10px;">
      {#each [
        { title: $t('slotsPrimary'), addr: '0x00010000 · 200 KiB', slot: slots.Primary },
        { title: $t('slotsSecondary'), addr: '0x00042000 · 200 KiB', slot: slots.Secondary },
      ] as item (item.addr)}
        {@const s = item.slot}
        {@const hdrOk = (s.ValidFlags & 0x01) !== 0}
        {@const sigOk = (s.ValidFlags & 0x02) !== 0}
        {@const compatOk = (s.ValidFlags & 0x04) !== 0}
        {@const pct = slotOccupancy(s.ImageSize)}
        <section class="panel">
          <div class="panel-header">
            <div>
              <h3><Icon name="layers" size={18} />{item.title}</h3>
              <span class="subtle mono">{item.addr}</span>
            </div>
            <span class="badge" class:badge-ok={s.State === 1} class:badge-warn={s.State === 0}>
              <Icon name={s.State === 1 ? 'check' : 'dot'} size={14} />
              {s.State === 1 ? $t('slotsHasImage') : $t('slotsEmpty')}
            </span>
          </div>

          <div class="chip-row">
            <span class="badge" class:badge-ok={hdrOk} class:badge-err={s.State === 1 && !hdrOk}>
              <Icon name={s.State === 0 ? 'dot' : hdrOk ? 'check' : 'error'} size={14} />
              {s.State === 0 ? $t('slotsHeaderEmpty') : hdrOk ? $t('slotsHeaderValid') : $t('slotsHeaderInvalid')}
            </span>
            <span class="badge" class:badge-ok={sigOk} class:badge-err={s.State === 1 && !sigOk}>
              <Icon name={s.State === 0 ? 'dot' : sigOk ? 'check' : 'error'} size={14} />
              {s.State === 0 ? $t('slotsSignatureEmpty') : sigOk ? $t('slotsSignatureValid') : $t('slotsSignatureInvalid')}
            </span>
            <span class="badge" class:badge-ok={compatOk} class:badge-warn={s.State === 1 && !compatOk}>
              <Icon name={s.State === 0 ? 'dot' : compatOk ? 'check' : 'warn'} size={14} />
              {s.State === 0 ? $t('slotsTLVEmpty') : compatOk ? $t('slotsTLVMatches') : $t('slotsTLVMismatch')}
            </span>
          </div>

          {#if s.State === 1 && hdrOk && sigOk && !compatOk}
            <p class="inline-warning warn">{$t('slotsBootableButIncompatible')}</p>
          {/if}

          <dl>
            <dt>swap_magic</dt>
            <dd>
              <span class="badge" class:badge-ok={s.SwapMagic === 1} class:badge-err={s.SwapMagic === 2}>
                <Icon name={s.SwapMagic === 1 ? 'check' : s.SwapMagic === 2 ? 'error' : 'dot'} size={14} />
                {swapMagicName(s.SwapMagic, $t)}
              </span>
            </dd>
            <dt>image_ok</dt>
            <dd>
              <span class="badge" class:badge-ok={s.ImageOK === 1} class:badge-warn={s.State === 1 && s.ImageOK === 0}>
                <Icon name={s.ImageOK === 1 ? 'check' : s.State === 1 ? 'warn' : 'dot'} size={14} />
                {s.ImageOK === 1 ? $t('slotsImageConfirmed') : $t('slotsImageUnconfirmed')}
              </span>
            </dd>
            <dt>copy_done</dt>
            <dd>{s.CopyDone === 1 ? $t('slotsCopyDone') : $t('slotsCopyPending')}</dd>
            <dt>{$t('slotsImageVersion')}</dt><dd>{s.State === 1 ? s.Version : '—'}</dd>
            <dt>{$t('slotsImageSize')}</dt>
            <dd>
              {s.State === 1 ? `${s.ImageSize.toLocaleString()} B (${formatBytes(s.ImageSize)}, ${pct}%)` : '—'}
              {#if s.State === 1}
                <div class="bar-track"><div class="bar-fill" class:warn={pct > 85} class:err={pct > 100} style="width:{pct}%"></div></div>
              {/if}
            </dd>
            <dt>{$t('slotsHeaderAndTLV')}</dt><dd>{s.State === 1 ? `${s.HeaderAndProtTLVSize} B` : '—'}</dd>
            <dt>{$t('slotsHashPrefix')}</dt><dd>{s.State === 1 ? s.HashPrefixHex : '—'}</dd>
          </dl>
        </section>
      {/each}
    </div>
  {/if}
{/if}
