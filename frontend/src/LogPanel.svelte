<script lang="ts">
  import { tick } from 'svelte';
  import type { LogEntry } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { formatUptime } from './display';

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
    return base.filter(entry => {
      if (minLevel === 'ERROR' && entry.Level !== 'ERROR' && entry.Level !== 'ASSERT') return false;
      if (minLevel === 'WARN' && entry.Level !== 'WARN' && entry.Level !== 'ERROR' && entry.Level !== 'ASSERT') return false;
      if (q && !entry.Text.toLowerCase().includes(q) && !entry.Source.toLowerCase().includes(q)) return false;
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

<aside id="log-panel" class="logs" aria-label="日志面板" hidden={!open}>
  <div class="rail-header">
    <div class="rail-header-title">
      <h2>实时日志</h2>
      <span class="badge" class:boot-mode={!!frozen} class:app-mode={!frozen && supported}>
        {frozen ? '已暂停' : supported ? '接收中' : '工具日志'}
      </span>
    </div>
    {#if oncollapse}
      <button
        type="button"
        class="small-btn"
        onclick={oncollapse}
        aria-expanded={open}
        aria-controls="log-panel"
        title="收起右侧实时日志栏"
      >收起</button>
    {/if}
  </div>
  <div class="log-actions">
    <button onclick={pauseOrResume} aria-pressed={!!frozen}>{frozen ? '继续滚动' : '暂停'}</button>
    <button onclick={onclear} disabled={entries.length === 0} title={entries.length === 0 ? '当前没有可清空的日志' : undefined}>清空</button>
    <button onclick={onexport} disabled={exporting || entries.length === 0} title={entries.length === 0 ? '当前没有可导出的日志' : undefined}>{exporting ? '导出中…' : '导出 .log'}</button>
  </div>
  <div class="log-filter-bar">
    <input type="search" placeholder="筛选关键字…" bind:value={keyword} aria-label="日志关键字过滤" />
    <select bind:value={minLevel} aria-label="日志级别过滤">
      <option value="ALL">全部</option>
      <option value="WARN">W+</option>
      <option value="ERROR">E+</option>
    </select>
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (允许键盘用户聚焦并滚动日志区域) -->
  <div class="terminal" bind:this={terminal} tabindex="0" role="region" aria-label="日志条目">
    {#if visible.length === 0}
      <p class="empty-log">{frozen ? '日志视图已暂停。' : entries.length > 0 ? '当前筛选条件无匹配条目。' : supported ? '等待设备日志…' : '连接支持日志的 App 设备后，可在此查看设备输出。'}</p>
    {/if}
    {#each visible as entry (entry.Sequence)}
      <article class="log-entry">
        <div class="log-meta">
          {#if entry.HasUptime}<span class="info" title={`uptime ${entry.UptimeMs} ms`}>+{formatUptime(entry.UptimeMs)}</span>{/if}
          <time>{entry.Time}</time>
          <span class:error={entry.Level === 'ERROR' || entry.Level === 'ASSERT'} class:warn={entry.Level === 'WARN'}>{entry.Level}</span>
          <span>{entry.Source}</span>
        </div>
        <div class="log-text">{entry.Text}</div>
      </article>
    {/each}
  </div>
  <div class="log-footer">
    <span>{visible.length} 条{frozen ? ` · 待合并 ${pending}` : ''}</span>
    {#if hasFirmwareDropped}
      <span class:warn={firmwareDroppedSinceConnect > 0}>
        本次连接丢弃 {firmwareDroppedSinceConnect} <small class="muted">开机累计 {firmwareDropped}</small>
      </span>
    {/if}
    {#if dropped > 0}
      <span class="warn" title="包含 core 订阅丢弃及本地缓冲淘汰">未保留 {dropped}</span>
    {/if}
  </div>
</aside>
