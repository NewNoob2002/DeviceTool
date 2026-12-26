<script lang="ts">
  import { untrack } from 'svelte';
  import * as Service from '../../bindings/devicetool/app/service';
  import type { ConfigWriteResult } from '../../bindings/devicetool/app/models';
  import type { ConfigEntry } from '../../bindings/devicetool/core/protocol/dbg1/models';
  import { configRevision } from '../configRevision';
  import { configUnitText, isNumericConfigInput, type ConfigEntryMeta } from '../configValidation';
  import { hasFeature } from '../display';
  import { createFirstLoad } from '../firstLoad';
  import { t, type MessageKey, type Translate } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import { getConfigEditor, type ConfigEditorProps, type PageProps } from '../shell/pageRegistry';
  import AppGate from './AppGate.svelte';
  import DebugConfigForm from './DebugConfigForm.svelte';
  import MaintenanceLock from './MaintenanceLock.svelte';
  import { createUnlockClock } from './unlock.svelte';

  let { state: snapshot, busy, active = true, ontoApp, onaction }: PageProps = $props();

  let entries = $state.raw<ConfigEntry[]>([]);
  let loading = $state(false);
  const firstLoad = createFirstLoad();
  const canConfig = $derived(hasFeature(snapshot.Device, 'config'));
  const lock = createUnlockClock(() => snapshot.Debug, () => active);
  const unlocked = $derived(lock.unlocked);

  const editor = $derived(getConfigEditor(snapshot.Device?.Candidate.Product));
  const options = $derived({
    isNumeric: (entry: ConfigEntryMeta) => isNumericConfigInput(entry) && editor?.choices?.(entry, $t) === undefined,
  });
  const editorProps: ConfigEditorProps = $derived({
    entries, loading, busy, unlocked, onreload, onsaveAll, onresetDefaults, onreboot,
  });

  function configHint(entry: ConfigEntryMeta & { Default: number }, translate: Translate): string {
    const unit = configUnitText(entry);
    return translate('debugConfigRangeAndDefault', {
      range: `${entry.Min}..${entry.Max}${unit ? ` ${unit}` : ''}`, value: entry.Default,
    });
  }

  // 首次打开或其他页面改过参数时读取。设备忙时等待空闲，失败后由用户点击重新读取。
  $effect(() => {
    const revision = String($configRevision);
    if (!active || !canConfig || !firstLoad(revision, !busy)) return;
    untrack(() => { void onreload(); });
  });

  async function readEntries() {
    entries = await Service.ListDebugConfig() ?? [];
  }

  async function onreload() {
    loading = true;
    await onaction(async () => {
      // 写入限制提示依赖运行状态，从未读过时先读一次。
      if (editor?.notice && !snapshot.Telemetry) await Service.FetchTelemetry();
      await readEntries();
    });
    loading = false;
  }

  // 逐项写入，遇到失败即停止。无论成败都回读一次，让界面显示设备上的实际值。
  async function onsaveAll(changes: { key: number; value: number }[]): Promise<ConfigWriteResult[]> {
    const results: ConfigWriteResult[] = [];
    await onaction(async () => {
      try {
        for (const { key, value } of changes) results.push(await Service.SetDebugConfig(key, value));
      } finally {
        await readEntries();
      }
    });
    return results;
  }

  async function onresetDefaults() {
    await onaction(async () => {
      await Service.ResetDebugConfig();
      await readEntries();
    });
  }

  function onreboot() {
    void onaction(() => Service.DebugReboot());
  }

  const notice = $derived(editor?.notice?.(snapshot));
  const groups = $derived.by(() => {
    const result: { title?: MessageKey; entries: ConfigEntry[] }[] = [];
    for (const entry of entries) {
      const title = editor?.group?.(entry);
      const group = result.find(item => item.title === title);
      if (group) group.entries.push(entry);
      else result.push({ title, entries: [entry] });
    }
    return result;
  });
</script>

<AppGate state={snapshot} {busy} {ontoApp}>
  <section class="panel settings-lock">
    <div class="toolbar-group"><MaintenanceLock state={snapshot} {busy} seconds={lock.seconds} {onaction} /></div>
  </section>
  {#if notice}
    <div class="notice warn-panel" role="status">
      <Icon name="warn" size={20} />
      <span>{$t(notice)}</span>
    </div>
  {/if}
  {#if editor?.component}
    <editor.component {...editorProps} />
  {:else}
    <DebugConfigForm {...editorProps} title={editor?.title ?? 'debugConfigTab'} resetDetails={editor?.resetDetails} {options}>
      {#snippet fields(form)}
        {@const { draft, validation, rawText, setDraft, setNumericInput } = form}
        {#each groups as group (group.title)}
          <section class="panel cfg-group">
            {#if group.title}<h4><Icon name="tune" size={16} />{$t(group.title)}</h4>{/if}
            {#each group.entries as entry (entry.Key)}
              {@const val = draft[entry.Key] ?? entry.Current}
              {@const dirty = val !== entry.Current}
              {@const badge = editor?.timing?.(entry, $t)}
              {@const error = validation.errors[entry.Key]}
              {@const choices = editor?.choices?.(entry, $t)}
              <div class="cfg-row">
                <div>
                  <div>
                    <strong class="mono">{entry.Name}</strong>
                    <span class="subtle mono">#{entry.Key}</span>
                    {#if dirty}<span class="dirty-dot" title={$t('debugConfigUnsaved')}></span>{/if}
                  </div>
                  <div class="field-hint">{editor?.hint?.(entry, $t) ?? configHint(entry, $t)}</div>
                </div>
                <div>
                  {#if entry.ValueType === 1}
                    <div class="segmented" role="group" aria-label={entry.Name}>
                      <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, 0)}>{$t('debugConfigDisabled')}</button>
                      <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, 1)}>{$t('debugConfigEnabled')}</button>
                    </div>
                  {:else if choices}
                    <div class="segmented" role="group" aria-label={entry.Name}>
                      {#each choices as [lv, ll] (lv)}
                        <button class:active={val === lv} aria-pressed={val === lv} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, lv)}>{ll}</button>
                      {/each}
                    </div>
                  {:else}
                    <div class="cfg-input-stack">
                      <div class="toolbar-group">
                        <input
                          class="mono"
                          class:input-invalid={!!validation.errors[entry.Key]}
                          type="number"
                          aria-label={entry.Name}
                          aria-invalid={!!validation.errors[entry.Key]}
                          min={entry.Min}
                          max={entry.Max}
                          value={rawText[entry.Key] ?? String(val)}
                          disabled={!unlocked || busy}
                          oninput={e => setNumericInput(entry, (e.currentTarget as HTMLInputElement).value)}
                          style="width: 120px;"
                        />
                        {#if configUnitText(entry)}<span class="subtle mono">{configUnitText(entry)}</span>{/if}
                      </div>
                      {#if error}
                        <span class="field-err">{$t(error.key, error.params)}</span>
                      {/if}
                    </div>
                  {/if}
                </div>
                <div>
                  {#if badge}
                    <span class="badge" class:badge-warn={badge.warn}>
                      <Icon name={badge.warn ? 'warn' : 'dot'} size={14} />
                      {badge.text}
                    </span>
                  {/if}
                </div>
              </div>
            {/each}
          </section>
        {/each}
      {/snippet}
    </DebugConfigForm>
  {/if}
</AppGate>

<style>
  .settings-lock { margin-bottom: 10px; }
</style>
