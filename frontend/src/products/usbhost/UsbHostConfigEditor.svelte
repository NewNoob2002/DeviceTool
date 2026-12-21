<script lang="ts">
  import type { ConfigEntry } from '../../../bindings/devicetool/core/protocol/dbg1/models';
  import type { ConfigWriteResult } from '../../../bindings/devicetool/app/models';
  import { t, type Translate } from '../../i18n';
  import Icon from '../../shell/Icon.svelte';
  import type { ConfigEditorProps } from '../../shell/pageRegistry';
  import DebugConfigForm from '../../pages/DebugConfigForm.svelte';
  import { configUnit, configValidator, validatePortSelectVidPid } from './configValidation';

  let props: ConfigEditorProps = $props();
  const { entries, busy, unlocked, onreboot } = $derived(props);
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

  let portMode = $state<'first' | 'hub' | 'vidpid'>('first');
  let portHubNum = $state(1);
  let portVidHex = $state('1A86');
  let portPidHex = $state('7523');

  let baudReceiptWarning = $state(false);
  let uartBaudSavedNotice = $state(false);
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

  function syncPortSelect(setDraft: (key: number, value: number) => void, mode: 'first' | 'hub' | 'vidpid', hubNum: number, vidHex: string, pidHex: string) {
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

  const options = $derived(configValidator(portMode === 'vidpid' ? { vid: portVidHex, pid: portPidHex } : undefined));

  function clearNotices() {
    baudReceiptWarning = false;
    uartBaudSavedNotice = false;
  }

  function saved(results: ConfigWriteResult[], changes: { key: number; value: number }[]) {
    baudReceiptWarning = results.some(result => result.Warnings?.includes('baud_usb_exceeds_uart'));
    uartBaudSavedNotice = changes.some(change => change.key === 10);
  }

  function timingBadge(key: number, translate: Translate): { text: string; warn?: boolean } {
    if (key === 10) return { text: translate('debugApplyNextReset'), warn: true };
    if (key === 8) return { text: translate('debugApplyNextEnumeration') };
    if (key === 11 || key === 12) return { text: translate('debugApplyNextStartup') };
    return { text: translate('debugApplyNextUsbSession') };
  }

  const usbHostGroups = [
    { titleKey: 'debugUsbSerialSettings', icon: 'usb', keys: [1, 2, 3, 4, 5, 6, 7] },
    { titleKey: 'debugDriverPortSettings', icon: 'grid', keys: [8, 9] },
    { titleKey: 'debugUartSettings', icon: 'cable', keys: [10] },
    { titleKey: 'debugMonitorLogSettings', icon: 'logs', keys: [11, 12] },
  ] as const;
</script>

<DebugConfigForm
  {...props}
  title="debugUsbHostConfig"
  resetDetails="debugResetUsbHostConfigDetails"
  {options}
  onseed={draft => initPortSelectFromValue(draft[9] ?? 0)}
  onclearnotices={clearNotices}
  onsaved={saved}
  hideSaveNotice={baudReceiptWarning || uartBaudSavedNotice}
>
  {#snippet notices(form)}
    {@const { draft, validation } = form}
    {#if !validation.errors[2] && !validation.errors[10] && (draft[2] ?? 0) > (draft[10] ?? 115200)}
      <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
        <Icon name="warn" size={20} />
        <span>
          {$t('debugConfigBaudWarning', { usbBaud: draft[2], uartBaud: draft[10] })}
        </span>
      </div>
    {/if}

    {#if baudReceiptWarning}
      <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
        <Icon name="warn" size={20} />
        <span>
          {$t('debugConfigBaudWarningReceipt')}
        </span>
        <button class="small-btn" onclick={() => { baudReceiptWarning = false; }}>{$t('debugDismiss')}</button>
      </div>
    {/if}

    {#if uartBaudSavedNotice}
      <div class="notice info-panel" style="margin-top: 10px; margin-bottom: 0;">
        <Icon name="dot" size={20} />
        <span>{$t('debugConfigUartBaudSaved')}</span>
        <button class="primary small-btn" onclick={onreboot} disabled={busy || !unlocked}>{$t('debugRebootApplyConfig')}</button>
      </div>
    {/if}
  {/snippet}

  {#snippet fields(form)}
    {@const { draft, rawText, validation, setDraft, setNumericInput } = form}
    {#each usbHostGroups as grp (grp.titleKey)}
      <section class="panel cfg-group">
        <h4><Icon name={grp.icon} size={16} />{$t(grp.titleKey)}</h4>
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
                        onchange={e => syncPortSelect(setDraft, (e.currentTarget as HTMLSelectElement).value as 'first' | 'hub' | 'vidpid', portHubNum, portVidHex, portPidHex)}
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
                          onchange={e => syncPortSelect(setDraft, 'hub', Number((e.currentTarget as HTMLSelectElement).value), portVidHex, portPidHex)}
                        >
                          {#each [1, 2, 3, 4] as p (p)}<option value={String(p)}>{$t('debugPortSelectionPort', { port: p })}</option>{/each}
                        </select>
                      {:else if portMode === 'vidpid'}
                        <input class="mono" class:input-invalid={!!validation.errors[9]} aria-invalid={!!validation.errors[9]} aria-label={$t('debugPortSelectionVid')} style="width: 68px;" maxlength="4" value={portVidHex} disabled={!unlocked || busy} oninput={e => syncPortSelect(setDraft, 'vidpid', portHubNum, (e.currentTarget as HTMLInputElement).value, portPidHex)} placeholder="VID" />
                        <span>:</span>
                        <input class="mono" class:input-invalid={!!validation.errors[9]} aria-invalid={!!validation.errors[9]} aria-label={$t('debugPortSelectionPid')} style="width: 68px;" maxlength="4" value={portPidHex} disabled={!unlocked || busy} oninput={e => syncPortSelect(setDraft, 'vidpid', portHubNum, portVidHex, (e.currentTarget as HTMLInputElement).value)} placeholder="PID" />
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
                      {#if configUnit(entry)}<span class="subtle mono">{configUnit(entry)}</span>{/if}
                    </div>
                    {#if error}
                      <span class="field-err">{$t(error.key, error.params)}</span>
                    {/if}
                  </div>
                {/if}
              </div>

              <div>
                <span class="badge" class:badge-warn={badge.warn}>
                  <Icon name={badge.warn ? 'warn' : 'dot'} size={14} />
                  {badge.text}
                </span>
              </div>
            </div>
          {/if}
        {/each}
      </section>
    {/each}
    <p class="subtle" style="margin-top: 10px;">
      {$t('debugUsbHostFirmwareLockedConfig')}
    </p>
  {/snippet}
</DebugConfigForm>
