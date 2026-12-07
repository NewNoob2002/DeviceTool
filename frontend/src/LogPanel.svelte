<script lang="ts">
  import { tick } from 'svelte';
  import type { LogEntry } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { formatUptime } from './display';
  import { t, translateMessage } from './i18n';

  let {
    entries,
    dropped,
    firmwareDropped = 0,
    firmwareDroppedSinceConnect = 0,
    hasFirmwareDropped = false,
    supported,
    exporting,
    open = true,
    oncollapse,
    onclear,
    onexport,
  }: {
    entries: LogEntry[];
    dropped: number;
    firmwareDropped?: number;
    firmwareDroppedSinceConnect?: number;
    hasFirmwareDropped?: boolean;
    supported: boolean;
    exporting: boolean;
    open?: boolean;
    oncollapse?: () => void;
    onclear: () => void;
    onexport: () => void;
  } = $props();

  let frozen = $state<LogEntry[] | null>(null);
  let frozenAt = $state(0);
  let keyword = $state('');
  let minLevel = $state<'ALL' | 'WARN' | 'ERROR'>('ALL');
  let terminal: HTMLDivElement;

  const base = $derived(frozen ?? entries);
  const pending = $derived(frozen ? Math.max(0, (entries.at(-1)?.Sequence ?? 0) - frozenAt) : 0);
  const visible = $derived.by(() => {
    const q = keyword.trim().toLowerCase();
    const translate = $t;
    return base.filter(entry => {
      if (minLevel === 'ERROR' && entry.Level !== 'ERROR' && entry.Level !== 'ASSERT') return false;
      if (minLevel === 'WARN' && entry.Level !== 'WARN' && entry.Level !== 'ERROR' && entry.Level !== 'ASSERT') return false;
      if (q && !translateMessage(entry.Text, translate).toLowerCase().includes(q) && !entry.Source.toLowerCase().includes(q)) return false;
      return true;
    });
  });

  function pauseOrResume() {
    if (frozen) {
      frozen = null;
    } else {
      frozen = entries;
      frozenAt = entries.at(-1)?.Sequence ?? 0;
    }
  }

  $effect(() => {
    const count = visible.at(-1)?.Sequence;
    if (count !== undefined && !frozen && terminal) {
      void tick().then(() => { terminal.scrollTop = terminal.scrollHeight; });
    }
  });
</script>

<aside id="log-panel" class="logs" aria-label={$t('logPanel')} hidden={!open}>
  <div class="rail-header">
    <div class="rail-header-title">
      <h2>{$t('logTitle')}</h2>
      <span class="badge" class:boot-mode={!!frozen} class:app-mode={!frozen && supported}>
        {$t(frozen ? 'logPaused' : supported ? 'logReceiving' : 'logTool')}
      </span>
    </div>
    {#if oncollapse}
      <button
        type="button"
        class="small-btn"
        onclick={oncollapse}
        aria-expanded={open}
        aria-controls="log-panel"
        title={$t('shellHideLogRail')}
      >{$t('uiCollapse')}</button>
    {/if}
  </div>
  <div class="log-actions">
    <button onclick={pauseOrResume} aria-pressed={!!frozen}>{$t(frozen ? 'logResume' : 'logPause')}</button>
    <button onclick={onclear} disabled={entries.length === 0} title={entries.length === 0 ? $t('logNoClear') : undefined}>{$t('logClear')}</button>
    <button onclick={onexport} disabled={exporting || entries.length === 0} title={entries.length === 0 ? $t('logNoExport') : undefined}>{$t(exporting ? 'logExporting' : 'logExport')}</button>
  </div>
  <div class="log-filter-bar">
    <input type="search" placeholder={$t('logSearch')} bind:value={keyword} aria-label={$t('logKeyword')} />
    <select bind:value={minLevel} aria-label={$t('logLevel')}>
      <option value="ALL">{$t('logAll')}</option>
      <option value="WARN">W+</option>
      <option value="ERROR">E+</option>
    </select>
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (允许键盘用户聚焦并滚动日志区域) -->
  <div class="terminal" bind:this={terminal} tabindex="0" role="region" aria-label={$t('logEntries')}>
    {#if visible.length === 0}
      <p class="empty-log">{$t(frozen ? 'logEmptyPaused' : entries.length > 0 ? 'logEmptyFilter' : supported ? 'logWaiting' : 'logUnavailable')}</p>
    {/if}
    {#each visible as entry (entry.Sequence)}
      <article class="log-entry">
        <div class="log-meta">
          {#if entry.HasUptime}<span class="info" title={$t('logUptime', { ms: entry.UptimeMs })}>+{formatUptime(entry.UptimeMs)}</span>{/if}
          <time>{entry.Time}</time>
          <span class:error={entry.Level === 'ERROR' || entry.Level === 'ASSERT'} class:warn={entry.Level === 'WARN'}>{entry.Level}</span>
          <span>{entry.Source}</span>
        </div>
        <div class="log-text">{translateMessage(entry.Text, $t)}</div>
      </article>
    {/each}
  </div>
  <div class="log-footer">
    <span>{$t('logCount', { count: visible.length })}{frozen ? ` · ${$t('logPending', { count: pending })}` : ''}</span>
    {#if hasFirmwareDropped}
      <span class:warn={firmwareDroppedSinceConnect > 0}>
        {$t('shellDropped', { count: firmwareDroppedSinceConnect })} <small class="muted">{$t('shellDroppedTotal', { count: firmwareDropped })}</small>
      </span>
    {/if}
    {#if dropped > 0}
      <span class="warn" title={$t('logDroppedHint')}>{$t('logDropped', { count: dropped })}</span>
    {/if}
  </div>
</aside>
