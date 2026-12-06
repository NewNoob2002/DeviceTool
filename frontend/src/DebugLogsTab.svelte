<script lang="ts">
  import { tick } from 'svelte';
  import type { LogEntry, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { formatUptime } from './display';

  let {
    state: snapshot,
    entries,
    dropped,
    exporting,
    onclear,
    onexport,
  }: {
    state: State;
    entries: LogEntry[];
    dropped: number;
    exporting: boolean;
    onclear: () => void;
    onexport: () => void;
  } = $props();

  const allLevels = ['ASSERT', 'ERROR', 'WARN', 'INFO', 'DEBUG', 'VERBOSE'];
  let activeLevels = $state<Record<string, boolean>>({
    ASSERT: true, ERROR: true, WARN: true, INFO: true, DEBUG: true, VERBOSE: true,
  });
  let keyword = $state('');
  let sourceFilter = $state<'all' | 'device' | 'tool'>('all');
  let frozen = $state<LogEntry[] | null>(null);
  let frozenAt = $state(0);
  let terminal: HTMLDivElement;

  const baseEntries = $derived(frozen ?? entries);
  const pending = $derived(frozen ? Math.max(0, (entries.at(-1)?.Sequence ?? 0) - frozenAt) : 0);
  const filtered = $derived.by(() => {
    const q = keyword.trim().toLowerCase();
    return baseEntries.filter(entry => {
      if (activeLevels[entry.Level] === false) return false;
      if (sourceFilter === 'device' && entry.Source === 'DeviceTool') return false;
      if (sourceFilter === 'tool' && entry.Source !== 'DeviceTool') return false;
      if (q && !entry.Text.toLowerCase().includes(q) && !entry.Source.toLowerCase().includes(q)) return false;
      return true;
    });
  });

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
    const seq = filtered.at(-1)?.Sequence;
    if (seq !== undefined && !frozen && terminal) {
      void tick().then(() => { terminal.scrollTop = terminal.scrollHeight; });
    }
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
        title="来自遥测 TLV 0x40：EasyLogger IN 事件丢弃与日志环形缓冲溢出之和"
      >
        本次连接丢弃 {snapshot.Debug.HasFirmwareDropped ? snapshot.Debug.FirmwareEventsDroppedSinceConnect : '—'}
        {#if snapshot.Debug.HasFirmwareDropped}<small class="muted">开机累计 {snapshot.Debug.FirmwareEventsDropped}</small>{/if}
      </span>
    </div>
  </div>

  <div class="debug-toolbar" style="margin-bottom: 10px;">
    <div class="toolbar-group" style="flex: 1;">
      <input
        type="search"
        aria-label="Debug 日志关键字过滤"
        placeholder="关键字过滤（正文 / 来源）…"
        bind:value={keyword}
        style="flex: 1; min-width: 180px;"
      />
      <select bind:value={sourceFilter} aria-label="来源过滤">
        <option value="all">全部来源</option>
        <option value="device">仅设备日志</option>
        <option value="tool">仅工具日志</option>
      </select>
    </div>
    <div class="toolbar-group">
      <button onclick={pauseOrResume} aria-pressed={!!frozen}>
        {frozen ? `恢复滚动 (+${pending})` : '暂停滚动'}
      </button>
      <button onclick={onclear} disabled={entries.length === 0} title={entries.length === 0 ? '当前没有可清空的日志' : undefined}>清空视图</button>
      <button onclick={onexport} disabled={exporting || entries.length === 0} title={entries.length === 0 ? '当前没有可导出的日志' : undefined}>
        {exporting ? '导出中…' : '导出 .log'}
      </button>
    </div>
  </div>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="terminal debug-terminal" bind:this={terminal} tabindex="0" role="region" aria-label="Debug 过滤日志">
    {#if filtered.length === 0}
      <p class="empty-log">{entries.length === 0 ? '暂无日志记录。开启上方「日志流 (bit1)」以接收设备 EVT_LOG。' : '当前过滤条件下没有匹配的日志条目。'}</p>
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
        <div class="log-text">{entry.Text}</div>
      </article>
    {/each}
  </div>

  <div class="log-footer" style="padding: 8px 2px 0;">
    <span>显示 {filtered.length} / {baseEntries.length} 条{frozen ? ` · 已暂停（待合并 ${pending} 条）` : ''}</span>
    {#if dropped > 0}
      <span class="warn">主机侧未保留 {dropped} 条（订阅背压或本地缓存上限）</span>
    {/if}
  </div>
</section>
