<script lang="ts">
  import type { LogEntry } from '../../bindings/devicetool/app/models';
  import { formatUptime } from '../display';
  import { t, translateMessage } from '../i18n';
  import Icon from './Icon.svelte';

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

  let frozen = $state.raw<LogEntry[] | null>(null);
  let frozenAt = $state(0);
  let keyword = $state('');
  let minLevel = $state<'ALL' | 'WARN' | 'ERROR'>('ALL');
  let terminal = $state<HTMLDivElement>();
  let closing = $state(false);
  let wasOpen = false;

  $effect(() => {
    if (open) {
      wasOpen = true;
      closing = false;
      return;
    }
    if (!wasOpen) return;
    wasOpen = false;
    closing = true;
    const timer = window.setTimeout(() => { closing = false; }, 240);
    return () => window.clearTimeout(timer);
  });

  const renderEntries = $derived(open || closing);

  const base = $derived(frozen ?? entries);
  const logStatus = $derived(frozen ? 'logPaused' : supported ? 'logReceiving' : 'logTool');
  const pending = $derived(frozen ? Math.max(0, (entries.at(-1)?.Sequence ?? 0) - frozenAt) : 0);
  const entryText = $derived.by(() => {
    const translate = $t;
    const cache = new WeakMap<LogEntry, string>();
    return (entry: LogEntry) => {
      let text = cache.get(entry);
      if (text === undefined) {
        text = translateMessage(entry.Text, translate);
        cache.set(entry, text);
      }
      return text;
    };
  });
  const query = $derived(keyword.trim().toLowerCase());
  const visible = $derived.by(() => {
    if (!renderEntries) return [];
    const level = minLevel;
    const q = query;
    if (level === 'ALL' && !q) return base;
    const text = q ? entryText : undefined;
    return base.filter(entry => {
      if (level === 'ERROR' && entry.Level !== 'ERROR' && entry.Level !== 'ASSERT') return false;
      if (level === 'WARN' && entry.Level !== 'WARN' && entry.Level !== 'ERROR' && entry.Level !== 'ASSERT') return false;
      if (text && !entry.Source.toLowerCase().includes(q) && !text(entry).toLowerCase().includes(q)) return false;
      return true;
    });
  });
  const lastVisible = $derived(visible.at(-1)?.Sequence);

  function pauseOrResume() {
    if (frozen) {
      frozen = null;
    } else {
      frozen = entries;
      frozenAt = entries.at(-1)?.Sequence ?? 0;
    }
  }

  $effect(() => {
    if (!open || frozen || lastVisible === undefined || !terminal) return;
    const region = terminal;
    const frame = requestAnimationFrame(() => { region.scrollTop = region.scrollHeight; });
    return () => cancelAnimationFrame(frame);
  });
</script>

<aside id="log-panel" class="logs" aria-label={$t('logPanel')} aria-hidden={!open} inert={!open}>
  <div class="rail-header">
    <div class="rail-header-title">
      <h2>{$t('logTitle')}</h2>
      {#key logStatus}
        <span class="badge status-indicator" class:boot-mode={!!frozen} class:app-mode={!frozen && supported}>
          <Icon name={frozen ? 'boot' : supported ? 'check' : 'dot'} size={14} />
          {$t(logStatus)}
        </span>
      {/key}
    </div>
    {#if oncollapse}
      <button
        type="button"
        class="icon-btn"
        onclick={oncollapse}
        aria-expanded={open}
        aria-controls="log-panel"
        aria-label={$t('shellHideLogRail')}
        title={$t('shellHideLogRail')}
      ><Icon name="close" /></button>
    {/if}
  </div>
  <div class="log-actions">
    <button onclick={pauseOrResume} aria-pressed={!!frozen}>
      <Icon name={frozen ? 'play' : 'pause'} size={15} />
      {$t(frozen ? 'logResume' : 'logPause')}
    </button>
    <button onclick={onclear} disabled={entries.length === 0} title={entries.length === 0 ? $t('logNoClear') : undefined}>
      <Icon name="trash" size={15} />
      {$t('logClear')}
    </button>
    <button onclick={onexport} disabled={exporting || entries.length === 0} title={entries.length === 0 ? $t('logNoExport') : undefined}>
      <Icon name="download" size={15} />
      {$t(exporting ? 'logExporting' : 'logExport')}
    </button>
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
        <time class="log-ts">{entry.Time}</time>
        <span
          class="log-level"
          class:error={entry.Level === 'ERROR' || entry.Level === 'ASSERT'}
          class:warn={entry.Level === 'WARN'}
          class:info={entry.Level === 'INFO'}
        >{entry.Level}</span>
        <span class="log-text">{#if entry.Source}<span class="log-source" title={entry.Source}>{entry.Source}</span>{/if}{#if entry.HasUptime}<span class="log-uptime" title={$t('logUptime', { ms: entry.UptimeMs })}>+{formatUptime(entry.UptimeMs)}</span>{/if}{entryText(entry)}</span>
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
