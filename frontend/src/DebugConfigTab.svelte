<script lang="ts">
  import type { ConfigWriteResult, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import type { ConfigEntry } from '../bindings/github.com/hc32-proj/devicetool/core/protocol/dbg1/models';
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
  let saveMessage = $state('');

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
    saveMessage = '';
  }

  async function saveAll() {
    if (dirtyChanges.length === 0 || validation.hasErrors || !unlocked || busy) return;
    const touchedUart = dirtyChanges.some(c => c.key === 10);
    baudReceiptWarning = false;
    uartBaudSavedNotice = false;
    saveMessage = '';
    const results = await onsaveAll(dirtyChanges);
    if (results.length > 0) {
      baudReceiptWarning = results.some(r => r.BaudWarningUSBExceedsUART);
      uartBaudSavedNotice = isUSBHost && touchedUart;
      saveMessage = `已保存 ${results.length} 项配置。`;
    }
  }

  async function confirmReset() {
    confirmingReset = false;
    baudReceiptWarning = false;
    uartBaudSavedNotice = false;
    saveMessage = '';
    await onresetDefaults();
    saveMessage = '已恢复默认配置。';
  }

  function timingBadge(key: number): { text: string; warn?: boolean } {
    if (isUSBHost) {
      if (key === 10) return { text: '下次复位生效', warn: true };
      if (key === 8) return { text: '下次 USB 枚举' };
      if (key === 11 || key === 12) return { text: '启动/下次会话' };
      return { text: '下次 USB 会话' };
    }
    if (key === 6) return { text: '仅运行时（不入 Flash）', warn: true };
    return { text: '持久化 (app_kv)' };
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

  function slamHint(entry: ConfigEntry): string {
    switch (entry.Name) {
      case 'charge_current_limit':
        return '100–179 mA 因 MP2762A 硬件限制等同禁用充电';
      case 'led_override':
        return '仅运行时生效，复位后归零：0 正常 / 1 熄灭 / 2 红 / 3 蓝 / 4 红+蓝';
      default:
        return `范围 ${entry.Min}..${entry.Max}${unitLabel(entry.Unit) ? ' ' + unitLabel(entry.Unit) : ''}，默认 ${entry.Default}`;
    }
  }

  const usbHostGroups = [
    { title: 'USB 串口参数', keys: [1, 2, 3, 4, 5, 6, 7] },
    { title: '驱动与端口选择', keys: [8, 9] },
    { title: 'USART3 维护与输出', keys: [10] },
    { title: '监控日志', keys: [11, 12] },
  ];
</script>

<section class="panel">
  <div class="panel-header">
    <div>
      <h3>{isUSBHost ? 'USBHost 运行时配置 (Key 1–12)' : 'SLAM 运行时配置'}</h3>
      {#if unlocked}
        <span class="subtle">维护模式已解锁，可提交非幂等写操作。</span>
      {/if}
    </div>
    <div class="actions" style="margin-top: 0;">
      <button class="small-btn" onclick={onreload} disabled={busy || loading}>{loading ? '读取中…' : '重新读取'}</button>
      <button class="small-btn" onclick={discard} disabled={busy || !hasUnsavedEdits} title={!hasUnsavedEdits ? '当前没有未保存修改' : undefined}>放弃修改</button>
      <button
        class="primary small-btn"
        onclick={saveAll}
        disabled={busy || !unlocked || dirtyChanges.length === 0 || validation.hasErrors}
        title={!unlocked ? '请先在上方解锁维护模式' : validation.hasErrors ? `请先修正 ${validation.errorCount} 项标红的非法输入` : dirtyChanges.length === 0 ? '当前没有未保存修改' : undefined}
      >
        保存修改{dirtyChanges.length ? ` (${dirtyChanges.length})` : ''}
      </button>
      <button class="danger small-btn" onclick={() => { confirmingReset = true; }} disabled={busy || !unlocked} title={!unlocked ? '请先在上方解锁维护模式' : undefined}>恢复默认…</button>
    </div>
  </div>

  {#if !unlocked}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>当前维护模式处于锁定态，所有配置控件保持只读；请在上方点击「解锁维护模式」后修改。</span>
    </div>
  {/if}

  {#if usbExceedsUart}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>
        吞吐前置预警：当前 USB 波特率（<strong class="mono">{draft[2]}</strong>）高于 USART3 波特率（<strong class="mono">{draft[10]}</strong>），持续高流量输入会导致转发环溢出；RTCM 平均速率较低时仍可保存。
      </span>
    </div>
  {/if}

  {#if baudReceiptWarning}
    <div class="notice warn-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>
        配置已保存，设备返回吞吐告警（<strong>TLV 0x67 = 01</strong>）：持续流量可能超过串口吞吐，请在「统计」页关注 <code>overflow</code> 计数。
      </span>
      <button class="small-btn" onclick={() => { baudReceiptWarning = false; }}>关闭</button>
    </div>
  {/if}

  {#if uartBaudSavedNotice}
    <div class="notice info-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span><code>uart.baud</code> 已写入 Flash，当前会话继续保持旧波特率不断开；下次复位后生效，上位机将自动重新匹配新波特率。</span>
      <button class="primary small-btn" onclick={onreboot} disabled={busy || !unlocked}>立即复位生效</button>
    </div>
  {/if}

  {#if saveMessage && !baudReceiptWarning && !uartBaudSavedNotice}
    <div class="notice ok-panel" style="margin-top: 10px; margin-bottom: 0;">
      <span>{saveMessage}</span>
      <button class="small-btn" onclick={() => { saveMessage = ''; }}>关闭</button>
    </div>
  {/if}

  {#if confirmingReset}
    <div class="panel warn-panel" style="margin-top: 10px;">
      <strong>确认恢复默认配置（CONFIG_RESET）？</strong>
      <p class="subtle" style="margin-top: 4px;">
        {isUSBHost
          ? '仅恢复 12 项运行配置为默认值，已学习的 usb.learned_baud（最多 4 条 VID:PID）将保留。非幂等命令，超时后不会自动重发。'
          : '将所有持久化配置项恢复为默认值，并清除运行时 led_override。非幂等命令，超时后不会自动重发。'}
      </p>
      <div class="actions">
        <button onclick={() => { confirmingReset = false; }} disabled={busy}>取消</button>
        <button class="danger" onclick={confirmReset} disabled={busy || !unlocked}>确认恢复默认</button>
      </div>
    </div>
  {/if}
</section>

{#if entries.length === 0}
  <section class="panel"><p class="muted">{loading ? '正在通过 CONFIG_LIST 分页读取设备配置…' : '暂无配置条目，请点击「重新读取」。'}</p></section>
{:else if isUSBHost}
  {#each usbHostGroups as grp (grp.title)}
    <section class="panel cfg-group">
      <h4>{grp.title}</h4>
      {#each grp.keys as k (k)}
        {@const entry = byKey[k]}
        {#if entry}
          {@const val = draft[k] ?? entry.Current}
          {@const dirty = val !== entry.Current}
          {@const badge = timingBadge(k)}
          <div class="cfg-row">
            <div>
              <div>
                <strong class="mono">{entry.Name}</strong>
                <span class="subtle mono">#{k}</span>
                {#if dirty}<span class="dirty-dot" title="已修改未保存"></span>{/if}
              </div>
              <div class="field-hint">默认 {entry.Default}{k === 3 && (draft[1] ?? 0) === 0 ? ' · auto 模式下仅 fixed 生效' : ''}{k === 10 ? ' · MAX3232 上限 250 kbps' : ''}</div>
            </div>

            <div>
              {#if k === 1}
                <div class="segmented" role="group" aria-label={entry.Name}>
                  <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(1, 0)}>auto (0)</button>
                  <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(1, 1)}>fixed (1)</button>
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
                      aria-label={`${entry.Name} 快捷档位`}
                      disabled={!unlocked || busy}
                      value={!validation.errors[k] && (k === 2 ? usbBaudPresets : uartBaudPresets).includes(val) ? String(val) : ''}
                      onchange={e => { const v = Number((e.currentTarget as HTMLSelectElement).value); if (v) setDraft(k, v); }}
                    >
                      <option value="">快捷档位</option>
                      {#each (k === 2 ? usbBaudPresets : uartBaudPresets) as b (b)}
                        <option value={String(b)}>{b}</option>
                      {/each}
                    </select>
                  </div>
                  {#if validation.errors[k]}
                    <span class="field-err">{validation.errors[k]}</span>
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
                  {#each [[0, 'none'], [1, 'odd'], [2, 'even']] as [pv, pl] (pv)}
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
                  <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(k, 0)}>off (0)</button>
                  <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(k, 1)}>on (1)</button>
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
                      aria-label="usb.port_select 模式"
                      disabled={!unlocked || busy}
                      value={portMode}
                      onchange={e => syncPortSelect((e.currentTarget as HTMLSelectElement).value as 'first' | 'hub' | 'vidpid', portHubNum, portVidHex, portPidHex)}
                    >
                      <option value="first">first (0)</option>
                      <option value="hub">hub_port (1..4)</option>
                      <option value="vidpid">vid_pid (XXXX:YYYY)</option>
                    </select>
                    {#if portMode === 'hub'}
                      <select
                        aria-label="usb.port_select Hub 端口号"
                        disabled={!unlocked || busy}
                        value={String(portHubNum)}
                        onchange={e => syncPortSelect('hub', Number((e.currentTarget as HTMLSelectElement).value), portVidHex, portPidHex)}
                      >
                        {#each [1, 2, 3, 4] as p (p)}<option value={String(p)}>Port {p}</option>{/each}
                      </select>
                    {:else if portMode === 'vidpid'}
                      <input class="mono" class:input-invalid={!!validation.errors[9]} aria-invalid={!!validation.errors[9]} aria-label="usb.port_select VID" style="width: 68px;" maxlength="4" value={portVidHex} disabled={!unlocked || busy} oninput={e => syncPortSelect('vidpid', portHubNum, (e.currentTarget as HTMLInputElement).value, portPidHex)} placeholder="VID" />
                      <span>:</span>
                      <input class="mono" class:input-invalid={!!validation.errors[9]} aria-invalid={!!validation.errors[9]} aria-label="usb.port_select PID" style="width: 68px;" maxlength="4" value={portPidHex} disabled={!unlocked || busy} oninput={e => syncPortSelect('vidpid', portHubNum, portVidHex, (e.currentTarget as HTMLInputElement).value)} placeholder="PID" />
                    {/if}
                  </div>
                  {#if validation.errors[9]}
                    <span class="field-err">{validation.errors[9]}</span>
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
                  {#if validation.errors[k]}
                    <span class="field-err">{validation.errors[k]}</span>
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
    固件锁定参数（不开放配置）：看门狗喂狗周期与截止时间、BulkTimeoutMs、4096 B 转发缓冲容量与 FreeRTOS 任务优先级。
  </p>
{:else}
  <section class="panel cfg-group">
    <h4>SLAM 电源与调试配置</h4>
    {#each entries as entry (entry.Key)}
      {@const val = draft[entry.Key] ?? entry.Current}
      {@const dirty = val !== entry.Current}
      {@const badge = timingBadge(entry.Key)}
      <div class="cfg-row">
        <div>
          <div>
            <strong class="mono">{entry.Name}</strong>
            <span class="subtle mono">#{entry.Key}</span>
            {#if dirty}<span class="dirty-dot" title="已修改未保存"></span>{/if}
          </div>
          <div class="field-hint">{slamHint(entry)}</div>
        </div>
        <div>
          {#if entry.ValueType === 1}
            <div class="segmented" role="group" aria-label={entry.Name}>
              <button class:active={val === 0} aria-pressed={val === 0} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, 0)}>禁用 (0)</button>
              <button class:active={val === 1} aria-pressed={val === 1} disabled={!unlocked || busy} onclick={() => setDraft(entry.Key, 1)}>启用 (1)</button>
            </div>
          {:else if entry.Name === 'led_override'}
            <div class="segmented" role="group" aria-label={entry.Name}>
              {#each [[0, '正常'], [1, '熄灭'], [2, '红'], [3, '蓝'], [4, '红+蓝']] as [lv, ll] (lv)}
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
              {#if validation.errors[entry.Key]}
                <span class="field-err">{validation.errors[entry.Key]}</span>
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
