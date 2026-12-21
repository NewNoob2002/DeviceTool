<script module lang="ts">
  import type { ConfigEntry } from '../../bindings/devicetool/core/protocol/dbg1/models';
  import type { ConfigValidationSummary } from '../configValidation';

  export interface ConfigFormView {
    draft: Readonly<Record<number, number>>;
    rawText: Readonly<Record<number, string>>;
    validation: ConfigValidationSummary;
    setDraft: (key: number, value: number) => void;
    setNumericInput: (entry: ConfigEntry, text: string) => void;
  }
</script>

<script lang="ts">
  import { untrack, type Snippet } from 'svelte';
  import type { ConfigWriteResult } from '../../bindings/devicetool/app/models';
  import { t, type MessageKey } from '../i18n';
  import { configUnitText, isNumericConfigInput, validateConfigDraft, validateNumericConfigInput, type ConfigValidatorOptions } from '../configValidation';
  import Icon from '../shell/Icon.svelte';
  import type { ConfigEditorProps } from '../shell/pageRegistry';

  let {
    entries, loading, busy, unlocked, onreload, onsaveAll, onresetDefaults,
    title, resetDetails, options = {}, fields, notices, hideSaveNotice = false,
    onseed, onclearnotices, onsaved,
  }: ConfigEditorProps & {
    title: MessageKey;
    resetDetails?: MessageKey;
    options?: ConfigValidatorOptions;
    fields: Snippet<[ConfigFormView]>;
    notices?: Snippet<[ConfigFormView]>;
    hideSaveNotice?: boolean;
    onseed?: (draft: Readonly<Record<number, number>>) => void;
    onclearnotices?: () => void;
    onsaved?: (results: ConfigWriteResult[], changes: { key: number; value: number }[]) => void;
  } = $props();

  let draft = $state<Record<number, number>>({});
  let rawText = $state<Record<number, string>>({});
  let confirmingReset = $state(false);
  let saveNotice = $state<number | 'reset' | null>(null);
  let seededEntries: ConfigEntry[] | undefined;

  function seed() {
    const next: Record<number, number> = {};
    const nextRaw: Record<number, string> = {};
    for (const entry of entries) {
      next[entry.Key] = entry.Current;
      nextRaw[entry.Key] = String(entry.Current);
    }
    draft = next;
    rawText = nextRaw;
    untrack(() => onseed?.(next));
  }

  $effect(() => {
    if (entries === seededEntries) return;
    seededEntries = entries;
    seed();
  });

  function setDraft(key: number, value: number) {
    draft = { ...draft, [key]: value };
    rawText = { ...rawText, [key]: String(value) };
  }

  function setNumericInput(entry: ConfigEntry, text: string) {
    rawText = { ...rawText, [entry.Key]: text };
    const res = validateNumericConfigInput(text, entry, (options.unit ?? configUnitText)(entry));
    if (res.value !== null) {
      draft = { ...draft, [entry.Key]: res.value };
    }
  }

  const validation = $derived(validateConfigDraft(entries, rawText, draft, options));
  const form = $derived({ draft, rawText, validation, setDraft, setNumericInput });

  const dirtyChanges = $derived.by(() => {
    const list: { key: number; value: number }[] = [];
    for (const e of entries) {
      const val = draft[e.Key];
      if (val !== undefined && val !== e.Current) {
        list.push({ key: e.Key, value: val });
      }
    }
    return list;
  });

  const hasUnsavedEdits = $derived.by(() => {
    if (dirtyChanges.length > 0 || validation.hasErrors) return true;
    for (const e of entries) {
      if ((options.isNumeric ?? isNumericConfigInput)(e) && rawText[e.Key] !== undefined && rawText[e.Key].trim() !== String(e.Current)) {
        return true;
      }
    }
    return false;
  });

  function discard() {
    seed();
    saveNotice = null;
  }

  async function saveAll() {
    if (dirtyChanges.length === 0 || validation.hasErrors || !unlocked || busy) return;
    const changes = dirtyChanges;
    onclearnotices?.();
    saveNotice = null;
    const results = await onsaveAll(changes);
    if (results.length > 0) {
      onsaved?.(results, changes);
      saveNotice = results.length;
    }
  }

  async function confirmReset() {
    confirmingReset = false;
    onclearnotices?.();
    saveNotice = null;
    await onresetDefaults();
    saveNotice = 'reset';
  }
</script>

<section class="panel">
  <div class="panel-header">
    <div>
      <h3><Icon name="tune" size={18} />{$t(title)}</h3>
      {#if unlocked}
        <span class="subtle">{$t('debugConfigUnlocked')}</span>
      {/if}
    </div>
    <div class="actions" style="margin-top: 0;">
      <button class="small-btn" onclick={onreload} disabled={busy || loading}>
        <Icon name="refresh" size={15} />
        {loading ? $t('debugReading') : $t('debugReloadConfig')}
      </button>
      <button class="small-btn" onclick={discard} disabled={busy || !hasUnsavedEdits} title={!hasUnsavedEdits ? $t('debugConfigNoUnsavedChanges') : undefined}>{$t('debugDiscardConfig')}</button>
      <button
        class="primary small-btn"
        onclick={saveAll}
        disabled={busy || !unlocked || dirtyChanges.length === 0 || validation.hasErrors}
        title={!unlocked ? $t('debugConfigRequiresUnlock') : validation.hasErrors ? $t('debugConfigCorrectInvalid', { count: validation.errorCount }) : dirtyChanges.length === 0 ? $t('debugConfigNoUnsavedChanges') : undefined}
      >
        <Icon name="save" size={15} />
        {$t('debugSaveConfig', { count: dirtyChanges.length ? ` (${dirtyChanges.length})` : '' })}
      </button>
      <button class="danger small-btn" onclick={() => { confirmingReset = true; }} disabled={busy || !unlocked} title={!unlocked ? $t('debugConfigRequiresUnlock') : undefined}>
        <Icon name="trash" size={15} />
        {$t('debugResetConfig')}
      </button>
    </div>
  </div>

  {#if !unlocked}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <Icon name="lock" size={20} />
      <span>{$t('debugConfigLocked')}</span>
    </div>
  {/if}

  {@render notices?.(form)}

  {#if saveNotice !== null && !hideSaveNotice}
    <div class="notice ok-panel" style="margin-top: 10px; margin-bottom: 0;">
      <Icon name="check" size={20} />
      <span>{saveNotice === 'reset' ? $t('debugConfigRestored') : $t('debugConfigSaved', { count: saveNotice })}</span>
      <button class="small-btn" onclick={() => { saveNotice = null; }}>{$t('debugDismiss')}</button>
    </div>
  {/if}

  {#if confirmingReset}
    <div class="panel warn-panel" style="margin-top: 10px;">
      <strong>{$t('debugResetConfigPrompt')}</strong>
      {#if resetDetails}
        <p class="subtle" style="margin-top: 4px;">{$t(resetDetails)}</p>
      {/if}
      <div class="actions">
        <button onclick={() => { confirmingReset = false; }} disabled={busy}>{$t('debugCancel')}</button>
        <button class="danger" onclick={confirmReset} disabled={busy || !unlocked}>{$t('debugConfirmResetConfig')}</button>
      </div>
    </div>
  {/if}
</section>

{#if entries.length === 0}
  <section class="panel"><p class="muted">{loading ? $t('debugReadingConfig') : $t('debugConfigEmpty')}</p></section>
{:else}
  {@render fields(form)}
{/if}
