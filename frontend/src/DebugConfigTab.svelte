<script lang="ts">
  import type { ConfigWriteResult, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import type { ConfigEntry } from '../bindings/github.com/hc32-proj/devicetool/core/protocol/dbg1/models';
  import { t, type Translate } from './i18n';
  import {
    configUnitText,
    isNumericConfigInput,
    validateConfigDraft,
    validateNumericConfigInput,
    validatePortSelectVidPid,
  } from './configValidation';

  let {
    state: snapshot,
    entries,
    loading,
    busy,
    unlocked,
    onreload,
    onsaveAll,
    onresetDefaults,
    onreboot,
  }: {
    state: State;
    entries: ConfigEntry[];
    loading: boolean;
    busy: boolean;
    unlocked: boolean;
    onreload: () => void;
    onsaveAll: (changes: { key: number; value: number }[]) => Promise<ConfigWriteResult[]>;
    onresetDefaults: () => Promise<void>;
    onreboot: () => void;
  } = $props();

  const isUSBHost = $derived(snapshot.Device?.Candidate.Product === 'usbhost');
  const driverBits = [
    { bit: 1 << 0, name: 'ch34x' },
    { bit: 1 << 1, name: 'cp210x' },
    { bit: 1 << 2, name: 'ftdi' },
    { bit: 1 << 3, name: 'pl2303' },
    { bit: 1 << 4, name: 'cdc_acm' },
    { bit: 1 << 5, name: 'ch9102' },
  ];
  const usbBaudPresets = [9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600];
  const uartBaudPresets = [9600, 19200, 38400, 57600, 115200, 230400];

  let draft = $state<Record<number, number>>({});
  let rawText = $state<Record<number, string>>({});
  let portMode = $state<'first' | 'hub' | 'vidpid'>('first');
  let portHubNum = $state(1);
  let portVidHex = $state('1A86');
  let portPidHex = $state('7523');

  let baudReceiptWarning = $state(false);
  let uartBaudSavedNotice = $state(false);
  let confirmingReset = $state(false);
  let saveNotice = $state<number | 'reset' | null>(null);

  const byKey = $derived.by(() => {
    const map: Record<number, ConfigEntry> = {};
    for (const e of entries) map[e.Key] = e;
    return map;
  });

  function initPortSelectFromValue(ps: number) {
    if (ps === 0) {
      portMode = 'first';
    } else if (ps >= 1 && ps <= 4) {
      portMode = 'hub';
      portHubNum = ps;
    } else {
      portMode = 'vidpid';
      const u = ps >>> 0;
      portVidHex = ((u >>> 16) & 0xffff).toString(16).toUpperCase().padStart(4, '0');
      portPidHex = (u & 0xffff).toString(16).toUpperCase().padStart(4, '0');
    }
  }

  $effect(() => {
    // 仅在加载到新配置表时初始化草稿与数字输入原文。
    const next: Record<number, number> = {};
    const nextRaw: Record<number, string> = {};
    for (const e of entries) {
      next[e.Key] = e.Current;
      nextRaw[e.Key] = String(e.Current);
    }
    draft = next;
    rawText = nextRaw;
    initPortSelectFromValue(next[9] ?? 0);
  });

  function setDraft(key: number, value: number) {
    draft = { ...draft, [key]: value };
    rawText = { ...rawText, [key]: String(value) };
  }

  function setNumericInput(entry: ConfigEntry, text: string) {
    rawText = { ...rawText, [entry.Key]: text };
    const res = validateNumericConfigInput(text, entry, configUnitText(entry, isUSBHost));
    if (res.value !== null) {
      draft = { ...draft, [entry.Key]: res.value };
    }
  }

  function syncPortSelect(mode: 'first' | 'hub' | 'vidpid', hubNum: number, vidHex: string, pidHex: string) {
    portMode = mode;
    portHubNum = hubNum;
    portVidHex = vidHex;
    portPidHex = pidHex;
    if (mode === 'first') {
      setDraft(9, 0);
    } else if (mode === 'hub') {
      setDraft(9, Math.min(4, Math.max(1, hubNum)));
    } else {
      const vp = validatePortSelectVidPid(vidHex, pidHex);
      if (vp.valid && vp.packed !== null) {
        setDraft(9, vp.packed);
      }
    }
  }

  const validation = $derived(
    validateConfigDraft(entries, rawText, draft, {
      isUSBHost,
      portMode,
      portVidHex,
      portPidHex,
    }),
  );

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
      if (isNumericConfigInput(e, isUSBHost) && rawText[e.Key] !== undefined && rawText[e.Key].trim() !== String(e.Current)) {
        return true;
      }
    }
    return false;
  });

  const usbExceedsUart = $derived(
    isUSBHost && !validation.errors[2] && !validation.errors[10] && (draft[2] ?? 0) > (draft[10] ?? 115200),
  );

  function discard() {
    const next: Record<number, number> = {};
    const nextRaw: Record<number, string> = {};
    for (const e of entries) {
      next[e.Key] = e.Current;
      nextRaw[e.Key] = String(e.Current);
    }
    draft = next;
    rawText = nextRaw;
    initPortSelectFromValue(next[9] ?? 0);
    saveNotice = null;
  }

  async function saveAll() {
    if (dirtyChanges.length === 0 || validation.hasErrors || !unlocked || busy) return;
    const touchedUart = dirtyChanges.some(c => c.key === 10);
    baudReceiptWarning = false;
    uartBaudSavedNotice = false;
    saveNotice = null;
    const results = await onsaveAll(dirtyChanges);
    if (results.length > 0) {
      baudReceiptWarning = results.some(r => r.BaudWarningUSBExceedsUART);
      uartBaudSavedNotice = isUSBHost && touchedUart;
      saveNotice = results.length;
    }
  }

  async function confirmReset() {
    confirmingReset = false;
    baudReceiptWarning = false;
    uartBaudSavedNotice = false;
    saveNotice = null;
    await onresetDefaults();
    saveNotice = 'reset';
  }

  function timingBadge(key: number, translate: Translate): { text: string; warn?: boolean } {
    if (isUSBHost) {
      if (key === 10) return { text: translate('debugApplyNextReset'), warn: true };
      if (key === 8) return { text: translate('debugApplyNextEnumeration') };
      if (key === 11 || key === 12) return { text: translate('debugApplyNextStartup') };
      return { text: translate('debugApplyNextUsbSession') };
    }
    if (key === 6) return { text: translate('debugApplyRuntimeOnly'), warn: true };
    return { text: translate('debugApplyPersisted') };
  }

  function unitLabel(unit: number): string {
    switch (unit) {
      case 1: return 'mA';
      case 2: return 'mV';
      case 3: return 'ms';
      case 4: return '0.1 °C';
      default: return '';
    }
  }

  function slamHint(entry: ConfigEntry, translate: Translate): string {
    switch (entry.Name) {
      case 'charge_current_limit':
        return translate('debugChargeCurrentLimitHint');
      case 'led_override':
        return translate('debugLedOverrideHint');
      default: {
        const unit = unitLabel(entry.Unit);
        return translate('debugConfigRangeAndDefault', { range: `${entry.Min}..${entry.Max}${unit ? ` ${unit}` : ''}`, value: entry.Default });
      }
    }
  }

  const usbHostGroups = [
    { titleKey: 'debugUsbSerialSettings', keys: [1, 2, 3, 4, 5, 6, 7] },
    { titleKey: 'debugDriverPortSettings', keys: [8, 9] },
    { titleKey: 'debugUartSettings', keys: [10] },
    { titleKey: 'debugMonitorLogSettings', keys: [11, 12] },
  ] as const;
</script>

<section class="panel">
  <div class="panel-header">
    <div>
      <h3>{isUSBHost ? $t('debugUsbHostConfig') : $t('debugSlamConfig')}</h3>
      {#if unlocked}
        <span class="subtle">{$t('debugConfigUnlocked')}</span>
      {/if}
    </div>
    <div class="actions" style="margin-top: 0;">
      <button class="small-btn" onclick={onreload} disabled={busy || loading}>{loading ? $t('debugReading') : $t('debugReloadConfig')}</button>
      <button class="small-btn" onclick={discard} disabled={busy || !hasUnsavedEdits} title={!hasUnsavedEdits ? $t('debugConfigNoUnsavedChanges') : undefined}>{$t('debugDiscardConfig')}</button>
      <button
        class="primary small-btn"
        onclick={saveAll}
        disabled={busy || !unlocked || dirtyChanges.length === 0 || validation.hasErrors}
        title={!unlocked ? $t('debugConfigRequiresUnlock') : validation.hasErrors ? $t('debugConfigCorrectInvalid', { count: validation.errorCount }) : dirtyChanges.length === 0 ? $t('debugConfigNoUnsavedChanges') : undefined}
      >
        {$t('debugSaveConfig', { count: dirtyChanges.length ? ` (${dirtyChanges.length})` : '' })}
      </button>
      <button class="danger small-btn" onclick={() => { confirmingReset = true; }} disabled={busy || !unlocked} title={!unlocked ? $t('debugConfigRequiresUnlock') : undefined}>{$t('debugResetConfig')}</button>
    </div>
  </div>

  {#if !unlocked}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>{$t('debugConfigLocked')}</span>
    </div>
  {/if}

  {#if usbExceedsUart}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>
        {$t('debugConfigBaudWarning', { usbBaud: draft[2], uartBaud: draft[10] })}
      </span>
    </div>
  {/if}

  {#if baudReceiptWarning}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>
        {$t('debugConfigBaudWarningReceipt')}
      </span>
      <button class="small-btn" onclick={() => { baudReceiptWarning = false; }}>{$t('debugDismiss')}</button>
    </div>
  {/if}

  {#if uartBaudSavedNotice}
    <div class="notice info-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>{$t('debugConfigUartBaudSaved')}</span>
      <button class="primary small-btn" onclick={onreboot} disabled={busy || !unlocked}>{$t('debugRebootApplyConfig')}</button>
    </div>
  {/if}

  {#if saveNotice !== null && !baudReceiptWarning && !uartBaudSavedNotice}
    <div class="notice ok-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>{saveNotice === 'reset' ? $t('debugConfigRestored') : $t('debugConfigSaved', { count: saveNotice })}</span>
      <button class="small-btn" onclick={() => { saveNotice = null; }}>{$t('debugDismiss')}</button>
    </div>
  {/if}

  {#if confirmingReset}
    <div class="panel warn-panel" style="margin-top: 10px;">
      <strong>{$t('debugResetConfigPrompt')}</strong>
      <p class="subtle" style="margin-top: 4px;">
        {isUSBHost
          ? $t('debugResetUsbHostConfigDetails')
          : $t('debugResetSlamConfigDetails')}
      </p>
      <div class="actions">
        <button onclick={() => { confirmingReset = false; }} disabled={busy}>{$t('debugCancel')}</button>
        <button class="danger" onclick={confirmReset} disabled={busy || !unlocked}>{$t('debugConfirmResetConfig')}</button>
      </div>
    </div>
  {/if}
</section>

{#if entries.length === 0}
  <section class="panel"><p class="muted">{loading ? $t('debugReadingConfig') : $t('debugConfigEmpty')}</p></section>
{:else if isUSBHost}
  {#each usbHostGroups as grp (grp.titleKey)}
    <section class="panel cfg-group">
      <h4>{$t(grp.titleKey)}</h4>
      {#each grp.keys as k (k)}
        {@const entry = byKey[k]}
        {#if entry}
          {@const val = draft[k] ?? entry.Current}
          {@const dirty = val !== entry.Current}
          {@const badge = timingBadge(k, $t)}
          {@const error = validation.errors[k]}
          <div class="cfg-row">
            <div>
              <div>
                <strong class="mono">{entry.Name}</strong>
                <span class="subtle mono">#{k}</span>
                {#if dirty}<span class="dirty-dot" title={$t('debugConfigUnsaved')}></span>{/if}
              </div>
              <div class="field-hint">{$t('debugConfigDefaultValue', { value: entry.Default })}{k === 3 && (draft[1] ?? 0) === 0 ? ` · ${$t('debugConfigFixedOnly')}` : ''}{k === 10 ? ` · ${$t('debugConfigUartLimit')}` : ''}</div>
            </div>

            <div>
              {#if k === 1}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(1, 0)}>{$t('debugConfigBaudAuto')}</button>
                  <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(1, 1)}>{$t('debugConfigBaudFixed')}</button>
                </div>
              {:else if k === 2 || k === 10}
                <div class="cfg-input-stack">
                  <div class="toolbar-group">
                    <input
                      class="mono"
                      class:input-invalid={!!validation.errors[k]}
                      type="number"
                      aria-label={entry.Name}
                      aria-invalid={!!validation.errors[k]}
                      min={entry.Min}
                      max={entry.Max}
                      value={rawText[k] ?? String(val)}
                      disabled={!unlocked || busy}
                      oninput={e => setNumericInput(entry, (e.currentTarget as HTMLInputElement).value)}
                      style="width: 112px;"
                    />
                    <span class="subtle mono">bps</span>
                    <select
                      aria-label={$t('debugBaudPresetsFor', { name: entry.Name })}
                      disabled={!unlocked || busy}
                      value={!validation.errors[k] && (k === 2 ? usbBaudPresets : uartBaudPresets).includes(val) ? String(val) : ''}
                      onchange={e => { const v = Number((e.currentTarget as HTMLSelectElement).value); if (v) setDraft(k, v); }}
                    >
                      <option value="">{$t('debugBaudPresets')}</option>
                      {#each (k === 2 ? usbBaudPresets : uartBaudPresets) as b (b)}
                        <option value={String(b)}>{b}</option>
                      {/each}
                    </select>
                  </div>
                  {#if error}
                    <span class="field-err">{$t(error.key, error.params)}</span>
                  {/if}
                </div>
              {:else if k === 3}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  {#each [5, 6, 7, 8] as bits (bits)}
                    <button class:active={val === bits} aria-pressed={val === bits} disabled={!unlocked || busy} onclick={() => setDraft(3, bits)}>{bits}</button>
                  {/each}
                </div>
              {:else if k === 4}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  {#each [[0, $t('debugParityNone')], [1, $t('debugParityOdd')], [2, $t('debugParityEven')]] as [pv, pl] (pv)}
                    <button class:active={val === pv} aria-pressed={val === pv} disabled={!unlocked || busy} onclick={() => setDraft(4, Number(pv))}>{pl}</button>
                  {/each}
                </div>
              {:else if k === 5}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(5, 1)}>1</button>
                  <button class:active={val === 2} aria-pressed={val === 2} disabled={!unlocked || busy} onclick={() => setDraft(5, 2)}>2</button>
                </div>
              {:else if k === 6 || k === 7}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(k, 0)}>{$t('debugConfigOff')}</button>
                  <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(k, 1)}>{$t('debugConfigOn')}</button>
                </div>
              {:else if k === 8}
                <div class="chip-row" style="margin-top: 0;">
                  {#each driverBits as d (d.bit)}
                    <label class="confirm" style="margin-top: 0;">
                      <input
                        type="checkbox"
                        checked={(val & d.bit) !== 0}
                        disabled={!unlocked || busy}
                        onchange={e => {
                          const on = (e.currentTarget as HTMLInputElement).checked;
                          setDraft(8, on ? (val | d.bit) : (val & ~d.bit));
                        }}
                      />
                      <span class="mono">{d.name}</span>
                    </label>
                  {/each}
                </div>
              {:else if k === 9}
                <div class="cfg-input-stack">
                  <div class="toolbar-group">
                    <select
                      aria-label={$t('debugPortSelectionMode')}
                      disabled={!unlocked || busy}
                      value={portMode}
                      onchange={e => syncPortSelect((e.currentTarget as HTMLSelectElement).value as 'first' | 'hub' | 'vidpid', portHubNum, portVidHex, portPidHex)}
                    >
                      <option value="first">{$t('debugPortSelectionFirst')}</option>
                      <option value="hub">{$t('debugPortSelectionHub')}</option>
                      <option value="vidpid">{$t('debugPortSelectionIds')}</option>
                    </select>
                    {#if portMode === 'hub'}
                      <select
                        aria-label={$t('debugPortSelectionHubPort')}
                        disabled={!unlocked || busy}
                        value={String(portHubNum)}
                        onchange={e => syncPortSelect('hub', Number((e.currentTarget as HTMLSelectElement).value), portVidHex, portPidHex)}
                      >
                        {#each [1, 2, 3, 4] as p (p)}<option value={String(p)}>{$t('debugPortSelectionPort', { port: p })}</option>{/each}
                      </select>
                    {:else if portMode === 'vidpid'}
                      <input class="mono" class:input-invalid={!!validation.errors[9]} aria-invalid={!!validation.errors[9]} aria-label={$t('debugPortSelectionVid')} style="width: 68px;" maxlength="4" value={portVidHex} disabled={!unlocked || busy} oninput={e => syncPortSelect('vidpid', portHubNum, (e.currentTarget as HTMLInputElement).value, portPidHex)} placeholder="VID" />
                      <span>:</span>
                      <input class="mono" class:input-invalid={!!validation.errors[9]} aria-invalid={!!validation.errors[9]} aria-label={$t('debugPortSelectionPid')} style="width: 68px;" maxlength="4" value={portPidHex} disabled={!unlocked || busy} oninput={e => syncPortSelect('vidpid', portHubNum, portVidHex, (e.currentTarget as HTMLInputElement).value)} placeholder="PID" />
                    {/if}
                  </div>
                  {#if error}
                    <span class="field-err">{$t(error.key, error.params)}</span>
                  {/if}
                </div>
              {:else if k === 11}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  {#each [[1, 'error'], [2, 'warn'], [3, 'info'], [4, 'debug']] as [lv, ll] (lv)}
                    <button class:active={val === lv} aria-pressed={val === lv} disabled={!unlocked || busy} onclick={() => setDraft(11, Number(lv))}>{ll}</button>
                  {/each}
                </div>
              {:else}
                <div class="cfg-input-stack">
                  <div class="toolbar-group">
                    <input
                      class="mono"
                      class:input-invalid={!!validation.errors[k]}
                      type="number"
                      aria-label={entry.Name}
                      aria-invalid={!!validation.errors[k]}
                      min={entry.Min}
                      max={entry.Max}
                      value={rawText[k] ?? String(val)}
                      disabled={!unlocked || busy}
                      oninput={e => setNumericInput(entry, (e.currentTarget as HTMLInputElement).value)}
                      style="width: 120px;"
                    />
                    {#if unitLabel(entry.Unit) || k === 12}<span class="subtle mono">{unitLabel(entry.Unit) || 'ms'}</span>{/if}
                  </div>
                  {#if error}
                    <span class="field-err">{$t(error.key, error.params)}</span>
                  {/if}
                </div>
              {/if}
            </div>

            <div>
              <span class="badge" class:badge-warn={badge.warn}>{badge.text}</span>
            </div>
          </div>
        {/if}
      {/each}
    </section>
  {/each}
  <p class="subtle" style="margin-top: 10px;">
    {$t('debugUsbHostFirmwareLockedConfig')}
  </p>
{:else}
  <section class="panel cfg-group">
    <h4>{$t('debugSlamPowerConfig')}</h4>
    {#each entries as entry (entry.Key)}
      {@const val = draft[entry.Key] ?? entry.Current}
      {@const dirty = val !== entry.Current}
      {@const badge = timingBadge(entry.Key, $t)}
      {@const error = validation.errors[entry.Key]}
      <div class="cfg-row">
        <div>
          <div>
            <strong class="mono">{entry.Name}</strong>
            <span class="subtle mono">#{entry.Key}</span>
            {#if dirty}<span class="dirty-dot" title={$t('debugConfigUnsaved')}></span>{/if}
          </div>
          <div class="field-hint">{slamHint(entry, $t)}</div>
        </div>
        <div>
          {#if entry.ValueType === 1}
            <div class="segmented" role="group" aria-label={entry.Name}>
              <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, 0)}>{$t('debugConfigDisabled')}</button>
              <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, 1)}>{$t('debugConfigEnabled')}</button>
            </div>
          {:else if entry.Name === 'led_override'}
            <div class="segmented" role="group" aria-label={entry.Name}>
              {#each [[0, $t('debugLedNormal')], [1, $t('debugLedOff')], [2, $t('debugLedRed')], [3, $t('debugLedBlue')], [4, $t('debugLedRedBlue')]] as [lv, ll] (lv)}
                <button class:active={val === lv} aria-pressed={val === lv} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, Number(lv))}>{ll}</button>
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
                {#if unitLabel(entry.Unit)}<span class="subtle mono">{unitLabel(entry.Unit)}</span>{/if}
              </div>
              {#if error}
                <span class="field-err">{$t(error.key, error.params)}</span>
              {/if}
            </div>
          {/if}
        </div>
        <div>
          <span class="badge" class:badge-warn={badge.warn}>{badge.text}</span>
        </div>
      </div>
    {/each}
  </section>
{/if}
