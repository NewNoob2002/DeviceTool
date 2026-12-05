<script lang="ts">
  import { tick } from 'svelte';
  import type { LogEntry } from '../bindings/github.com/hc32-proj/devicetool/app/models';

  let { entries, dropped, supported, exporting, onexport }: {
    entries: LogEntry[];
    dropped: number;
    supported: boolean;
    exporting: boolean;
    onexport: () => void;
  } = $props();

  let frozen = $state<LogEntry[] | null>(null);
  let frozenAt = $state(0);
  let terminal: HTMLDivElement;
  const visible = $derived(frozen ?? entries);
  const pending = $derived(frozen ? Math.max(0, (entries.at(-1)?.Sequence ?? 0) - frozenAt) : 0);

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
    if (count !== undefined && !frozen) {
      void tick().then(() => { terminal.scrollTop = terminal.scrollHeight; });
    }
  });
</script>

<aside class="logs" aria-label="日志面板">
  <div class="rail-header"><h2>日志</h2><span class="badge" class:boot-mode={!!frozen} class:app-mode={!frozen && supported}>{frozen ? '已暂停' : supported ? '接收中' : '工具日志'}</span></div>
  <div class="log-actions">
    <button onclick={pauseOrResume} aria-pressed={!!frozen}>{frozen ? '继续滚动' : '暂停滚动'}</button>
    <button onclick={onexport} disabled={exporting || entries.length === 0}>{exporting ? '正在导出…' : '导出 .log'}</button>
  </div>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (允许键盘用户聚焦并滚动日志区域) -->
  <div class="terminal" bind:this={terminal} tabindex="0" role="region" aria-label="日志条目">
    {#if visible.length === 0}
      <p class="empty-log">{frozen ? '日志视图已暂停。' : supported ? '等待设备日志…' : '连接支持日志的 App 设备后，可在此查看设备输出。'}</p>
    {/if}
    {#each visible as entry (entry.Sequence)}
      <article class="log-entry">
        <div class="log-meta"><time>{entry.Time}</time><span class:error={entry.Level === 'ERROR' || entry.Level === 'ASSERT'} class:warn={entry.Level === 'WARN'}>{entry.Level}</span><span>{entry.Source}</span></div>
        <div class="log-text">{entry.Text}</div>
      </article>
    {/each}
  </div>
  <div class="log-footer"><span>{visible.length} 条{frozen ? ` · 待合并 ${pending} 条` : ''}</span>{#if dropped}<span class="warn" title="包含 core 订阅丢弃及本地缓冲淘汰">未保留 {dropped} 条</span>{/if}</div>
</aside>
