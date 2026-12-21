<script lang="ts">
  import type { LogEntry, State } from '../../bindings/devicetool/app/models';
  import { formatUptime } from '../display';
  import { t, translateMessage } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  let {
    state: snapshot,
    logs: entries,
    dropped,
    exporting,
    active = true,
    onclearLogs: onclear,
    onexportLogs: onexport,
  }: {
    state: State;
    logs: LogEntry[];
    dropped: number;
    exporting: boolean;
    active?: boolean;
    onclearLogs: () => void;
    onexportLogs: () => void;
  } = $props();

  const allLevels = ['ASSERT', 'ERROR', 'WARN', 'INFO', 'DEBUG', 'VERBOSE'];
  let activeLevels = $state<Record<string, boolean>>({
    ASSERT: true, ERROR: true, WARN: true, INFO: true, DEBUG: true, VERBOSE: true,
  });
  let keyword = $state('');
  let sourceFilter = $state<'all' | 'device' | 'tool'>('all');
  let frozen = $state<LogEntry[] | null>(null);
  let frozenAt = $state(0);
  let terminal = $state<HTMLDivElement>();

  const baseEntries = $derived(frozen ?? entries);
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
  const allLevelsEnabled = $derived(allLevels.every(lvl => activeLevels[lvl]));
  const filtered = $derived.by(() => {
    const q = keyword.trim().toLowerCase();
    if (allLevelsEnabled && sourceFilter === 'all' && !q) return baseEntries;
    const text = q ? entryText : undefined;
    return baseEntries.filter(entry => {
      if (activeLevels[entry.Level] === false) return false;
      if (sourceFilter === 'device' && entry.Source === 'DeviceTool') return false;
      if (sourceFilter === 'tool' && entry.Source !== 'DeviceTool') return false;
      if (text && !entry.Source.toLowerCase().includes(q) && !text(entry).toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  });
  const lastVisible = $derived(filtered.at(-1)?.Sequence);

  function toggleLevel(lvl: string) {
    activeLevels = { ...activeLevels, [lvl]: !activeLevels[lvl] };
  }

  function pauseOrResume() {
    if (frozen) {
      frozen = null;
    } else {
      frozen = entries;
      frozenAt = entries.at(-1)?.Sequence ?? 0;
    }
  }

  $effect(() => {
    if (!active || frozen || lastVisible === undefined || !terminal) return;
    const region = terminal;
    const frame = requestAnimationFrame(() => { region.scrollTop = region.scrollHeight; });
    return () => cancelAnimationFrame(frame);
  });
</script>

<section class="panel">
  <div class="debug-toolbar">
    <div class="toolbar-group">
      {#each allLevels as lvl (lvl)}
        <button
          class="lvl-btn"
          class:active={activeLevels[lvl]}
          class:error={lvl === 'ASSERT' || lvl === 'ERROR'}
          class:warn={lvl === 'WARN'}
          onclick={() => toggleLevel(lvl)}
          aria-pressed={activeLevels[lvl]}
        >{lvl[0]}/{lvl}</button>
      {/each}
    </div>
    <div class="toolbar-group">
      <span
        class="badge"
        class:badge-warn={snapshot.Debug.FirmwareEventsDroppedSinceConnect > 0}
        title={$t('debugLogFirmwareDroppedTooltip')}
      >
        <Icon name={snapshot.Debug.FirmwareEventsDroppedSinceConnect > 0 ? 'warn' : 'dot'} size={14} />
        {$t('debugFirmwareDrops', { count: snapshot.Debug.HasFirmwareDropped ? snapshot.Debug.FirmwareEventsDroppedSinceConnect : '—' })}
        {#if snapshot.Debug.HasFirmwareDropped}<small class="muted">{$t('debugFirmwareDropsTotal', { count: snapshot.Debug.FirmwareEventsDropped })}</small>{/if}
      </span>
    </div>
  </div>

  <div class="debug-toolbar" style="margin-bottom: 10px;">
    <div class="toolbar-group" style="flex: 1;">
      <input
        type="search"
        aria-label={$t('debugLogKeyword')}
        placeholder={$t('debugLogKeywordPlaceholder')}
        bind:value={keyword}
        style="flex: 1; min-width: 180px;"
      />
      <select bind:value={sourceFilter} aria-label={$t('debugLogSourceFilter')}>
        <option value="all">{$t('debugLogAllSources')}</option>
        <option value="device">{$t('debugLogDeviceSource')}</option>
        <option value="tool">{$t('debugLogToolSource')}</option>
      </select>
    </div>
    <div class="toolbar-group">
      <button onclick={pauseOrResume} aria-pressed={!!frozen}>
        <Icon name={frozen ? 'play' : 'pause'} size={15} />
        {frozen ? $t('debugLogResume', { count: pending }) : $t('debugLogPause')}
      </button>
      <button onclick={onclear} disabled={entries.length === 0} title={entries.length === 0 ? $t('debugLogNothingToClear') : undefined}>
        <Icon name="trash" size={15} />
        {$t('debugLogClearView')}
      </button>
      <button onclick={onexport} disabled={exporting || entries.length === 0} title={entries.length === 0 ? $t('debugLogNothingToExport') : undefined}>
        <Icon name="download" size={15} />
        {exporting ? $t('debugLogExporting') : $t('debugLogExport')}
      </button>
    </div>
  </div>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="terminal debug-terminal" bind:this={terminal} tabindex="0" role="region" aria-label={$t('debugLogFilteredRegion')}>
    {#if filtered.length === 0}
      <p class="empty-log">{entries.length === 0 ? $t('debugLogEmpty') : $t('debugLogNoMatches')}</p>
    {/if}
    {#each filtered as entry (entry.Sequence)}
      <article class="log-entry">
        <div class="log-meta">
          {#if entry.HasUptime}
            <span class="info">[+{entry.UptimeMs} ms · {formatUptime(entry.UptimeMs)}]</span>
          {/if}
          <time>{entry.Time}</time>
          <span class:error={entry.Level === 'ERROR' || entry.Level === 'ASSERT'} class:warn={entry.Level === 'WARN'}>[{entry.Level}]</span>
          <span>{entry.Source}</span>
        </div>
        <div class="log-text">{entryText(entry)}</div>
      </article>
    {/each}
  </div>

  <div class="log-footer" style="padding: 8px 2px 0;">
    <span>{$t('debugLogVisibleCount', { filtered: filtered.length, total: baseEntries.length })}{frozen ? ` · ${$t('debugLogPaused', { count: pending })}` : ''}</span>
    {#if dropped > 0}
      <span class="warn">{$t('debugLogHostDropped', { count: dropped })}</span>
    {/if}
  </div>
</section>
