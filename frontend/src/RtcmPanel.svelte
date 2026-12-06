<script lang="ts">
  import { onMount } from 'svelte';
  import * as Service from '../bindings/github.com/hc32-proj/devicetool/app/service';
  import type { RTCMSnapshot, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { failure, formatBytes, probeStateName, rtcmMessageName } from './display';

  let {
    state: snapshot,
    busy,
    onopenLinkTab,
    ontoApp,
    onerror,
  }: {
    state: State;
    busy: boolean;
    onopenLinkTab: () => void;
    ontoApp: () => void;
    onerror: (msg: string) => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const baudProbe = $derived(snapshot.Telemetry?.BaudProbe ?? null);

  let windowSec = $state(5);
  let rtcm = $state<RTCMSnapshot>({
    Connected: false, Enabled: true, WindowSeconds: 5, TotalFrames: 0, TotalBytes: 0,
    CRCErrorCount: 0, NonRTCMBytes: 0, MaintenanceFrames: 0, FramingErrors: 0,
    TotalHz: 0, TotalBytesPerSec: 0, Recording: false, RecordingPath: '',
    RecordingBytes: 0, RecordingSec: 0, RecordingError: '', Types: [],
  });
  let selectedType = $state<number | null>(null);
  let rateHistory = $state<number[]>([]);
  let recNotice = $state('');

  const types = $derived(rtcm.Types ?? []);
  const selectedRow = $derived(types.find(r => r.Type === selectedType) ?? null);
  const crcPassRate = $derived.by(() => {
    const total = rtcm.TotalFrames + rtcm.CRCErrorCount;
    if (total === 0) return 100;
    return (rtcm.TotalFrames / total) * 100;
  });
  const uartMaxBytesPerSec = $derived((device?.BaudRate || 115200) / 10);
  const uartUtilization = $derived(Math.min(100, (rtcm.TotalBytesPerSec / Math.max(1, uartMaxBytesPerSec)) * 100));
  const maxTypeHz = $derived(Math.max(1, ...types.map(t => t.Hz)));

  async function poll() {
    if (!device || device.Mode !== 'app') return;
    try {
      const next = await Service.GetRTCMSnapshot(windowSec);
      rtcm = next;
      rateHistory = [...rateHistory.slice(-59), next.TotalBytesPerSec];
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function toggleEnabled() {
    try {
      await Service.SetRTCMMonitorEnabled(!rtcm.Enabled);
      await poll();
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function resetStats() {
    try {
      await Service.ResetRTCMStats();
      rateHistory = [];
      selectedType = null;
      await poll();
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function startRecording() {
    try {
      const started = await Service.StartRTCMRecording();
      if (started) {
        recNotice = '';
        await poll();
      }
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  async function stopRecording() {
    try {
      const res = await Service.StopRTCMRecording();
      recNotice = `录制已保存：${res.Path}（${res.BytesWritten.toLocaleString()} B，${res.DurationSec.toFixed(1)} s）`;
      await poll();
    } catch (reason) {
      onerror(failure(reason));
    }
  }

  const sparklineMax = $derived(Math.max(100, ...rateHistory));
  const sparklinePath = $derived.by(() => {
    if (rateHistory.length < 2) return '';
    const maxVal = sparklineMax;
    const w = 600;
    const h = 86;
    return rateHistory
      .map((v, i) => {
        const x = (i / Math.max(1, rateHistory.length - 1)) * w;
        const y = h - (v / maxVal) * (h - 8) - 4;
        return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
  });

  onMount(() => {
    void poll();
    const timer = setInterval(() => { void poll(); }, 250);
    return () => clearInterval(timer);
  });
</script>

{#if !device}
  <section class="panel"><p class="muted">请先连接 USBHost 设备。</p></section>
{:else if device.Mode !== 'app'}
  <section class="panel placeholder">
    <h3>RTCM 监视仅在 App 模式下可用</h3>
    <p class="muted">Boot Recovery 不转发下游 USB 串口的 RTCM 数据流。</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? '当前固件未声明 REBOOT 能力' : !device.SerialNumber ? '缺少设备序列号，请手动复位重启至 App' : undefined}
        onclick={ontoApp}
      >重启至 App</button>
    </div>
  </section>
{:else}
  <section class="panel">
    <div class="debug-toolbar" style="margin-bottom: 0;">
      <div class="toolbar-group">
        <button class:primary={!rtcm.Enabled} onclick={toggleEnabled} disabled={busy}>
          {rtcm.Enabled ? '暂停监视' : '启动监视'}
        </button>
        <div class="segmented" role="group" aria-label="统计滑窗">
          {#each [1, 5, 10] as w (w)}
            <button class:active={windowSec === w} aria-pressed={windowSec === w} onclick={() => { windowSec = w; void poll(); }}>{w} s</button>
          {/each}
        </div>
        <button onclick={resetStats} disabled={busy}>清零统计</button>
      </div>
      <div class="toolbar-group">
        {#if rtcm.Recording}
          <span class="badge badge-err">● 录制中 {rtcm.RecordingSec.toFixed(1)} s · {formatBytes(rtcm.RecordingBytes)}</span>
          <button class="danger" onclick={stopRecording}>停止录制</button>
        {:else}
          <button onclick={startRecording} disabled={busy}>录制原始 .rtcm3…</button>
        {/if}
      </div>
    </div>

    {#if rtcm.RecordingError}
      <p class="inline-error">录制写入错误：{rtcm.RecordingError}</p>
    {/if}
    {#if recNotice}
      <div class="notice ok-panel" style="margin-top: 8px; margin-bottom: 0;">
        <span class="mono">{recNotice}</span>
        <button class="small-btn" onclick={() => { recNotice = ''; }}>关闭</button>
      </div>
    {/if}

    <div class="chip-row" style="margin-top: 10px;">
      <span class="badge badge-ok">有效 RTCM 帧：{rtcm.TotalFrames.toLocaleString()}</span>
      <span class="badge badge-info">已剥离 FWUP/DBG1 维护帧：{rtcm.MaintenanceFrames.toLocaleString()}</span>
      <span class="badge" class:badge-err={rtcm.CRCErrorCount > 0}>CRC24Q 错误帧：{rtcm.CRCErrorCount.toLocaleString()}</span>
      <span class="badge">非 RTCM 旁路字节：{rtcm.NonRTCMBytes.toLocaleString()} B</span>
    </div>
  </section>

  <div class="kpi-grid" style="margin-top: 10px;">
    <div class="kpi-card">
      <div class="kpi-label">总消息速率（{windowSec} s 窗）</div>
      <div class="kpi-value mono">{rtcm.TotalHz.toFixed(2)} <span class="subtle">msg/s</span></div>
      <div class="kpi-sub">监视状态：{rtcm.Enabled ? '运行中' : '已暂停'}</div>
    </div>
    <div class="kpi-card" class:warning={uartUtilization > 70}>
      <div class="kpi-label">净数据吞吐</div>
      <div class="kpi-value mono">{Math.round(rtcm.TotalBytesPerSec).toLocaleString()} <span class="subtle">B/s</span></div>
      <div class="kpi-sub mono">{Math.round(rtcm.TotalBytesPerSec * 10).toLocaleString()} bps · 占串口 {uartUtilization.toFixed(1)}%</div>
      <div class="bar-track"><div class="bar-fill" class:warn={uartUtilization > 70} style="width:{uartUtilization}%"></div></div>
    </div>
    <div class="kpi-card">
      <div class="kpi-label">活跃消息类型</div>
      <div class="kpi-value mono">{types.length} <span class="subtle">种</span></div>
      <div class="kpi-sub mono">累计 {formatBytes(rtcm.TotalBytes)}</div>
    </div>
    <div class="kpi-card" class:alert={rtcm.CRCErrorCount > 0}>
      <div class="kpi-label">CRC24Q 通过率</div>
      <div class="kpi-value mono">{crcPassRate.toFixed(2)}%</div>
      <div class="kpi-sub">错误 {rtcm.CRCErrorCount.toLocaleString()} 帧</div>
    </div>
  </div>

  <section class="panel">
    <div class="panel-header">
      <h3>按 RTCM3 消息类型速率表</h3>
      <span class="subtle">点击任意行展开最近一帧十六进制预览</span>
    </div>

    {#if types.length === 0}
      <div style="margin-top: 10px;">
        {#if baudProbe && baudProbe.State !== 1}
          <div class="notice warn-panel" style="margin-bottom: 0;">
            <span>
              USBHost 下游当前处于「{probeStateName(baudProbe.State)}」状态，探测期间固件静默不转发数据，锁定后此处将自动出现 RTCM 流。
            </span>
            <button class="small-btn" onclick={onopenLinkTab}>前往 Debug → 链路</button>
          </div>
        {:else}
          <p class="muted">暂未收到校验通过的 RTCM3 帧。请确认下游 GNSS/RTCM 设备已接入且开始输出。</p>
        {/if}
      </div>
    {:else}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>消息类型</th>
              <th>语义说明</th>
              <th>实时频率</th>
              <th class="num-col">字节速率</th>
              <th class="num-col">最新帧长</th>
              <th class="num-col">累计帧数</th>
              <th class="num-col">最近到达</th>
            </tr>
          </thead>
          <tbody>
            {#each types as row (row.Type)}
              {@const stale = row.AgeMs > 5000}
              {@const share = rtcm.TotalBytesPerSec > 0 ? (row.BytesPerSec / rtcm.TotalBytesPerSec) * 100 : 0}
              <tr
                class="clickable"
                class:selected-row={selectedType === row.Type}
                class:dimmed={stale}
                tabindex="0"
                aria-expanded={selectedType === row.Type}
                onclick={() => { selectedType = selectedType === row.Type ? null : row.Type; }}
                onkeydown={e => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    selectedType = selectedType === row.Type ? null : row.Type;
                  }
                }}
              >
                <td class="mono nowrap"><strong>{row.Type}</strong></td>
                <td>{rtcmMessageName(row.Type)}</td>
                <td class="mono nowrap">
                  {row.Hz.toFixed(2)} Hz
                  <div class="bar-track" style="width: 72px;"><div class="bar-fill ok" style="width:{Math.min(100, (row.Hz / maxTypeHz) * 100)}%"></div></div>
                </td>
                <td class="mono num-col">{Math.round(row.BytesPerSec).toLocaleString()} B/s <span class="subtle">({share.toFixed(1)}%)</span></td>
                <td class="mono num-col">{row.LastBytes} B</td>
                <td class="mono num-col">{row.Count.toLocaleString()}</td>
                <td class="mono num-col">{stale ? `超时 (${(row.AgeMs / 1000).toFixed(1)} s)` : `${row.AgeMs} ms 前`}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>

      {#if selectedRow}
        <div style="margin-top: 10px;">
          <div class="panel-header">
            <span class="field-label">RTCM {selectedRow.Type}（{rtcmMessageName(selectedRow.Type)}）最近一帧前 64 B 预览（总长 {selectedRow.LastBytes} B）</span>
            <button class="small-btn" onclick={() => { selectedType = null; }}>收起</button>
          </div>
          <div class="code-box">{selectedRow.LastFrameHex || '—'}</div>
        </div>
      {/if}
    {/if}
  </section>

  <section class="panel">
    <div class="panel-header">
      <h3>实时总吞吐趋势 (近 60 采样 · B/s)</h3>
      <span class="mono subtle">当前 {Math.round(rtcm.TotalBytesPerSec).toLocaleString()} B/s</span>
    </div>
    <div class="sparkline-wrap">
      <svg class="sparkline-svg" viewBox="0 0 600 86" preserveAspectRatio="none" role="img" aria-label="RTCM 实时总速率折线图">
        {#if sparklinePath}
          <line x1="0" y1="82" x2="600" y2="82" stroke="var(--border-subtle)" stroke-width="1" />
          <line x1="0" y1="4" x2="600" y2="4" stroke="var(--border-subtle)" stroke-width="1" stroke-dasharray="4 4" />
          <path d={sparklinePath} fill="none" stroke="var(--accent-fg)" stroke-width="2" />
        {:else}
          <text x="12" y="48" fill="var(--text-muted)" font-size="12">等待采样数据…</text>
        {/if}
      </svg>
      {#if sparklinePath}
        <div class="log-footer" style="padding: 4px 2px 0;">
          <span class="mono">0 B/s</span>
          <span class="mono">峰值刻度 {Math.round(sparklineMax).toLocaleString()} B/s</span>
        </div>
      {/if}
    </div>
  </section>
{/if}
