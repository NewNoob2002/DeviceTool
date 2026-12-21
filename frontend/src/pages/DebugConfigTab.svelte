<script lang="ts">
  import * as Service from '../../bindings/devicetool/app/service';
  import type { ConfigWriteResult } from '../../bindings/devicetool/app/models';
  import { configUnitText, isNumericConfigInput, type ConfigEntryMeta } from '../configValidation';
  import { t, type Translate } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import { getConfigEditor, type ConfigEditorProps, type DebugTabProps } from '../shell/pageRegistry';
  import DebugConfigForm from './DebugConfigForm.svelte';

  let {
    state: snapshot, configEntries: entries, loadingConfig: loading, busy, unlocked,
    onreloadConfig: onreload, onaction, onreboot,
  }: Pick<DebugTabProps,
    'state' | 'configEntries' | 'loadingConfig' | 'busy' | 'unlocked' | 'onreloadConfig' | 'onaction' | 'onreboot'
  > = $props();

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

  async function onsaveAll(changes: { key: number; value: number }[]): Promise<ConfigWriteResult[]> {
    const results: ConfigWriteResult[] = [];
    for (const { key, value } of changes) {
      const result = await onaction(() => Service.SetDebugConfig(key, value));
      if (!result) break;
      results.push(result);
    }
    await onreload();
    return results;
  }

  async function onresetDefaults() {
    await onaction(() => Service.ResetDebugConfig());
    await onreload();
  }
</script>

{#if editor?.component}
  <editor.component {...editorProps} />
{:else}
  <DebugConfigForm {...editorProps} title={editor?.title ?? 'debugConfigTab'} resetDetails={editor?.resetDetails} {options}>
    {#snippet fields(form)}
      {@const { draft, validation, rawText, setDraft, setNumericInput } = form}
      <section class="panel cfg-group">
        {#if editor?.groupTitle}<h4><Icon name="tune" size={16} />{$t(editor.groupTitle)}</h4>{/if}
        {#each entries as entry (entry.Key)}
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
    {/snippet}
  </DebugConfigForm>
{/if}
