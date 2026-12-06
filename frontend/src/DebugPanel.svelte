<script lang="ts">
  import { runDebugFirstLoad } from './debugInit';
  import { onMount } from 'svelte';
  import * as Service from '../bindings/github.com/hc32-proj/devicetool/app/service';
  import type { ConfigWriteResult, LogEntry, RegisterReadResult, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import type { ConfigEntry, DriverInfo } from '../bindings/github.com/hc32-proj/devicetool/core/protocol/dbg1/models';
  import DebugConfigTab from './DebugConfigTab.svelte';
  import DebugLogsTab from './DebugLogsTab.svelte';
  import {
    chargeModeName,
    chargeStageName,
    decodeResetCause,
    failure,
    formatUptime,
    hasFeature,
    hex,
    probeResultName,
    probeStateName,
  } from './display';

  let {
    state: snapshot,
    logs,
    dropped,
    busy: deviceBusy,
    exporting,
    initialSubtab = '',
    onrefreshState,
    onclearLogs,
    onexportLogs,
    ontoApp,
    onerror,
  }: {
    state: State;
    logs: LogEntry[];
    dropped: number;
    busy: boolean;
    exporting: boolean;
    initialSubtab?: string;
    onrefreshState: () => Promise<void>;
    onclearLogs: () => void;
    onexportLogs: () => void;
    ontoApp: () => void;
    onerror: (msg: string) => void;
  } = $props();

  let initializing = $state(false);
  const busy = $derived(deviceBusy || initializing);

  const device = $derived(snapshot.Device);
  const isUSBHost = $derived(device?.Candidate.Product === 'usbhost');
  const tel = $derived(snapshot.Telemetry);
  const dbg = $derived(snapshot.Debug);

  const canTelemetry = $derived(hasFeature(device, 'telemetry') || hasFeature(device, 'link'));
  const canLogs = $derived(hasFeature(device, 'logs'));
  const canConfig = $derived(hasFeature(device, 'config'));
  const canRegisters = $derived(hasFeature(device, 'registers'));
  const canDrivers = $derived(hasFeature(device, 'drivers'));
  const canClearStats = $derived(hasFeature(device, 'clear_stats'));
  const canReprobe = $derived(hasFeature(device, 'reprobe'));
  const canDebugReboot = $derived(hasFeature(device, 'debug_reboot'));

  const subtabs = $derived(
    isUSBHost
      ? [
          { id: 'link', label: '链路', enabled: canTelemetry },
          { id: 'stats', label: '统计', enabled: hasFeature(device, 'stats') || canTelemetry },
          { id: 'config', label: '配置', enabled: canConfig },
          { id: 'logs', label: '日志', enabled: canLogs },
        ]
      : [
          { id: 'telemetry', label: '遥测', enabled: canTelemetry },
          { id: 'config', label: '配置', enabled: canConfig },
          ...(device?.Features?.some(f => f.id === 'registers') ? [{ id: 'registers', label: '寄存器', enabled: canRegisters }] : []),
          { id: 'logs', label: '日志', enabled: canLogs },
        ],
  );

  let activeSubtab = $state('');
  let consumedInitialSubtab = $state('');
  let nowMs = $state(Date.now());
  let periodMs = $state(1000);
  let drivers = $state<DriverInfo[]>([]);
  let configEntries = $state<ConfigEntry[]>([]);
  let loadingConfig = $state(false);
  let loadingDrivers = $state(false);
  let confirmingReboot = $state(false);
  let confirmingClearStats = $state(false);
  let confirmingSetFixed = $state(false);

  // SLAM 寄存器读取表单
  let regChip = $state(0);
  let regStartHex = $state('00');
  let regLen = $state(16);
  let regResult = $state<RegisterReadResult | null>(null);

  // USBHost 实时速率与近 60 点趋势
  let prevStats = $state<{ at: number; rx: number; tx: number; overflow: number } | null>(null);
  let rxRateBps = $state(0);
  let txRateBps = $state(0);
  let rateSeries = $state<{ rx: number; tx: number; overflowed: boolean }[]>([]);

  const remainingUnlockSec = $derived.by(() => {
    if (!dbg.Unlocked || !dbg.UnlockExpiresAtUnixMs) return 0;
    return Math.max(0, Math.ceil((dbg.UnlockExpiresAtUnixMs - nowMs) / 1000));
  });
  const effectivelyUnlocked = $derived(dbg.Unlocked && remainingUnlockSec > 0);
  const canReprobeNow = $derived(
    canReprobe && effectivelyUnlocked && !!tel?.BaudProbe && tel.BaudProbe.Mode === 0 && tel.BaudProbe.State !== 3,
  );
  const canSetFixedNow = $derived(
    canConfig && effectivelyUnlocked && !!tel?.BaudProbe && tel.BaudProbe.State === 1 && tel.BaudProbe.Baud >= 1200,
  );

  $effect(() => {
    if (initialSubtab && initialSubtab !== consumedInitialSubtab && subtabs.some(t => t.id === initialSubtab)) {
      consumedInitialSubtab = initialSubtab;
      activeSubtab = initialSubtab;
    } else if (!subtabs.some(t => t.id === activeSubtab)) {
      activeSubtab = subtabs[0]?.id ?? '';
    }
  });

  $effect(() => {
    if (dbg.StreamPeriodMs >= 100) {
      periodMs = dbg.StreamPeriodMs;
    }
  });

  // 跟踪 USBHost 转发速率变化以绘制迷你图。
  $effect(() => {
    if (!isUSBHost || !tel?.HasForwardStats) return;
    const at = tel.UpdatedAtUnixMs;
    if (prevStats && at > prevStats.at) {
      const dt = (at - prevStats.at) / 1000;
      const dRx = tel.RxToRingBytes >= prevStats.rx ? tel.RxToRingBytes - prevStats.rx : 0;
      const dTx = tel.TxSentBytes >= prevStats.tx ? tel.TxSentBytes - prevStats.tx : 0;
      const ov = tel.OverflowCount > prevStats.overflow;
      rxRateBps = dRx / dt;
      txRateBps = dTx / dt;
      rateSeries = [...rateSeries.slice(-59), { rx: rxRateBps, tx: txRateBps, overflowed: ov }];
    }
    if (!prevStats || at !== prevStats.at) {
      prevStats = { at, rx: tel.RxToRingBytes, tx: tel.TxSentBytes, overflow: tel.OverflowCount };
    }
  });

  async function runAction<T>(fn: () => Promise<T>): Promise<T | undefined> {
    try {
      const res = await fn();
      await onrefreshState();
      return res;
    } catch (reason) {
      onerror(failure(reason));
      return undefined;
    }
  }

  async function fetchTelemetry() {
    await runAction(() => Service.FetchTelemetry());
  }

  async function loadDrivers() {
    if (!canDrivers) return;
    loadingDrivers = true;
    try {
      const list = await Service.GetDriverList();
      drivers = list ?? [];
    } catch (reason) {
      onerror(failure(reason));
    } finally {
      loadingDrivers = false;
    }
  }

  async function loadConfig() {
    if (!canConfig) return;
    loadingConfig = true;
    try {
      const list = await Service.ListDebugConfig();
      configEntries = list ?? [];
    } catch (reason) {
      onerror(failure(reason));
    } finally {
      loadingConfig = false;
    }
  }

  async function updateStream(nextPeriod: number, nextTel: boolean, nextLogs: boolean) {
    const saved = await runAction(async () => {
      await Service.SetDebugStream(nextPeriod, nextTel, nextLogs);
      return true;
    });
    if (saved) periodMs = nextPeriod;
  }

  async function unlock() {
    const serial = device?.SerialNumber || snapshot.Config?.DeviceSerial || '';
    await runAction(() => Service.UnlockDebug(serial));
  }

  async function saveConfigs(changes: { key: number; value: number }[]): Promise<ConfigWriteResult[]> {
    const out: ConfigWriteResult[] = [];
    for (const c of changes) {
      const r = await runAction(() => Service.SetDebugConfig(c.key, c.value));
      if (!r) break;
      out.push(r);
    }
    await loadConfig();
    return out;
  }

  async function resetConfigs() {
    await runAction(() => Service.ResetDebugConfig());
    await loadConfig();
  }

  async function clearStats() {
    confirmingClearStats = false;
    await runAction(() => Service.ClearDebugStats());
    prevStats = null;
    rateSeries = [];
    rxRateBps = 0;
    txRateBps = 0;
    await fetchTelemetry();
  }

  async function reprobe() {
    await runAction(() => Service.TriggerUSBReprobe());
    await fetchTelemetry();
  }

  async function setLockedBaudAsFixed() {
    if (!tel?.BaudProbe) return;
    confirmingSetFixed = false;
    const lockedBaud = tel.BaudProbe.Baud;
    const r1 = await runAction(() => Service.SetDebugConfig(2, lockedBaud));
    if (!r1) return;
    await runAction(() => Service.SetDebugConfig(1, 1));
    await loadConfig();
    await fetchTelemetry();
  }

  async function readRegisters() {
    const start = parseInt(regStartHex.trim().replace(/^0x/i, ''), 16);
    if (!Number.isInteger(start) || start < 0 || start > 0xff) {
      onerror('起始寄存器地址必须为 0x00..0xFF 的十六进制值');
      return;
    }
    const len = Math.min(32, Math.max(1, Math.trunc(regLen)));
    const res = await runAction(() => Service.ReadDebugRegisters(regChip, start, len));
    if (res) regResult = res;
  }

  async function debugReboot() {
    confirmingReboot = false;
    await runAction(() => Service.DebugReboot());
  }

  function bitArray(byte: number): number[] {
    return [7, 6, 5, 4, 3, 2, 1, 0].map(bit => (byte >> bit) & 1);
  }

  function asciiChar(byte: number): string {
    return byte >= 0x20 && byte <= 0x7e ? String.fromCharCode(byte) : '·';
  }

  function adcScaled(raw: number, step: number): string {
    return (((raw >>> 6) & 0x3ff) * step).toFixed(1);
  }

  function junctionTempC(raw: number): string {
    const code = (raw >>> 6) & 0x3ff;
    return ((903 - code) / 2.578).toFixed(1);
  }

  const statsMaxRate = $derived(Math.max(100, ...rateSeries.flatMap(p => [p.rx, p.tx])));
  const statsPathRx = $derived.by(() => {
    if (rateSeries.length < 2) return '';
    const maxV = statsMaxRate;
    return rateSeries
      .map((p, i) => `${i === 0 ? 'M' : 'L'}${((i / (rateSeries.length - 1)) * 600).toFixed(1)},${(82 - (p.rx / maxV) * 74).toFixed(1)}`)
      .join(' ');
  });
  const statsPathTx = $derived.by(() => {
    if (rateSeries.length < 2) return '';
    const maxV = statsMaxRate;
    return rateSeries
      .map((p, i) => `${i === 0 ? 'M' : 'L'}${((i / (rateSeries.length - 1)) * 600).toFixed(1)},${(82 - (p.tx / maxV) * 74).toFixed(1)}`)
      .join(' ');
  });

  onMount(() => {
    const clock = setInterval(() => { nowMs = Date.now(); }, 1000);
    let mounted = true;
    if (device?.Mode === 'app' && !device.DebugError) {
      initializing = true;
      void (async () => {
        await runDebugFirstLoad(
          [
            canTelemetry && !tel ? fetchTelemetry : undefined,
            isUSBHost && canDrivers ? loadDrivers : undefined,
            canConfig ? loadConfig : undefined,
          ],
          () => mounted,
        );
        if (mounted) initializing = false;
      })();
    }
    return () => {
      mounted = false;
      clearInterval(clock);
    };
  });
</script>

{#if !device}
  <section class="panel"><p class="muted">请先连接设备。</p></section>
{:else if device.Mode !== 'app'}
  <section class="panel placeholder">
    <h3>Debug 功能仅在 App 运行态可用</h3>
    <p class="muted">Boot Recovery 不暴露 DBG1 调试接口。</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? '当前固件未声明 REBOOT 能力' : !device.SerialNumber ? '缺少设备序列号，请手动复位重启至 App' : undefined}
        onclick={ontoApp}
      >重启至 App</button>
    </div>
  </section>
{:else if device.DebugError}
  <section class="panel error-panel">
    <h3>DBG1 调试通道未就绪</h3>
    <p>{device.DebugError}</p>
    <p class="subtle" style="margin-top: 6px;">FWUP 通道仍可正常使用；请检查设备固件或重新连接。</p>
  </section>
{:else}
  <!-- Debug 公共顶栏 -->
  <section class="panel" style="margin-bottom: 10px;">
    <div class="debug-toolbar" style="margin-bottom: 8px;">
      <div class="toolbar-group">
        <label class="confirm" style="margin-top: 0;">
          <input
            type="checkbox"
            checked={dbg.TelemetryStreaming}
            disabled={busy || !canTelemetry}
            onchange={e => {
              const next = e.currentTarget.checked;
              e.currentTarget.checked = dbg.TelemetryStreaming;
              void updateStream(periodMs, next, dbg.LogStreaming);
            }}
          />
          <span>遥测流 (bit0)</span>
        </label>
        <label class="confirm" style="margin-top: 0;">
          <input
            type="checkbox"
            checked={dbg.LogStreaming}
            disabled={busy || !canLogs}
            onchange={e => {
              const next = e.currentTarget.checked;
              e.currentTarget.checked = dbg.LogStreaming;
              void updateStream(periodMs, dbg.TelemetryStreaming, next);
            }}
          />
          <span>日志流 (bit1)</span>
        </label>
        <select
          class="small-btn"
          aria-label="遥测推送周期"
          value={String(periodMs)}
          disabled={busy || (!canTelemetry && !canLogs)}
          onchange={e => {
            const next = Number(e.currentTarget.value);
            if (dbg.TelemetryStreaming || dbg.LogStreaming) {
              e.currentTarget.value = String(periodMs);
              void updateStream(next, dbg.TelemetryStreaming, dbg.LogStreaming);
            } else {
              periodMs = next;
            }
          }}
        >
          {#each [100, 250, 500, 1000, 2000, 5000] as ms (ms)}
            <option value={String(ms)}>{ms} ms</option>
          {/each}
        </select>
        <button class="small-btn" onclick={fetchTelemetry} disabled={busy || !canTelemetry}>拉取遥测 (0x02)</button>
      </div>

      <div class="toolbar-group">
        {#if effectivelyUnlocked}
          <span class="badge badge-ok">已解锁 · 剩余 {remainingUnlockSec} s</span>
        {:else if !device.SerialNumber && !snapshot.Config?.DeviceSerial}
          <span class="badge badge-warn" title="未配置序列号时仅支持只读查看，请先在 Boot Recovery 完成产测配置">未产测 · 只读</span>
        {:else}
          <span class="badge badge-warn">已锁定 (只读)</span>
          <button class="primary small-btn" onclick={unlock} disabled={busy}>解锁维护模式</button>
        {/if}

        {#if canDebugReboot}
          {#if !confirmingReboot}
            <button
              class="danger small-btn"
              disabled={busy || !effectivelyUnlocked}
              title={!effectivelyUnlocked ? '需先解锁维护模式后方可执行 DBG1 重启' : '发送 DBG1 REBOOT(0) 正常重启'}
              onclick={() => { confirmingReboot = true; }}
            >DBG1 重启…</button>
          {:else}
            <span class="inline-confirm">
              <span>确认正常重启？</span>
              <button class="small-btn" onclick={() => { confirmingReboot = false; }}>取消</button>
              <button class="danger small-btn" onclick={debugReboot} disabled={busy}>确认</button>
            </span>
          {/if}
        {/if}
      </div>
    </div>

    <div class="chip-row" style="margin-top: 0;">
      <span class="badge badge-info">
        设备 Uptime：{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—'}
      </span>
      <span class="badge" class:badge-warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
        本次连接丢弃 {dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—'}
        {#if dbg.HasFirmwareDropped}<small class="muted">开机累计 {dbg.FirmwareEventsDropped}</small>{/if}
      </span>
      {#if tel?.HasLastResetCause}
        <span class="badge">复位原因：{hex(tel.LastResetCause, 4)}</span>
      {/if}
    </div>
  </section>

  <!-- 三级分段子页导航 -->
  <div class="subtabs" role="tablist" aria-label="Debug 子页">
    {#each subtabs as t (t.id)}
      <button
        role="tab"
        aria-selected={activeSubtab === t.id}
        class:active={activeSubtab === t.id}
        disabled={!t.enabled}
        title={!t.enabled ? '当前固件未声明该子页对应的 DBG1 能力位' : undefined}
        onclick={e => {
          activeSubtab = t.id;
          const scroller = e.currentTarget.closest('.body-scroll');
          if (scroller && scroller.scrollTop > 0) scroller.scrollTop = 0;
          if (busy) return;
          if (t.id === 'config' && configEntries.length === 0) void loadConfig();
          if (t.id === 'link' && isUSBHost && canDrivers && drivers.length === 0) void loadDrivers();
        }}
      >{t.label}</button>
    {/each}
  </div>

  <!-- USBHost 子页 A：链路 -->
  {#if isUSBHost && activeSubtab === 'link'}
    <div class="two-col">
      <section class="panel">
        <div class="panel-header">
          <h3>下游 USB 串口设备 (TLV 0x60)</h3>
          <span class="badge" class:badge-ok={!!tel?.USBPort} class:badge-warn={!tel?.USBPort}>
            {tel?.USBPort ? '已连接' : '无下游设备'}
          </span>
        </div>
        {#if tel?.USBPort}
          {@const p = tel.USBPort}
          <dl>
            <dt>Hub 拓扑路径</dt><dd>{p.HubPort === 0 ? '根口直连 (hub_port=0)' : `外部 Hub · 下游口 ${p.HubPort}`}</dd>
            <dt>VID : PID</dt><dd>{hex(p.VID, 4).slice(2)}:{hex(p.PID, 4).slice(2)}</dd>
            <dt>bcdDevice</dt><dd>{hex(p.DeviceVersion, 4)}</dd>
            <dt>匹配驱动</dt><dd>{p.DriverName} (index={p.DriverIndex})</dd>
            <dt>芯片版本</dt><dd>{p.ChipVersion ? hex(p.ChipVersion, 2) : '未报告 (—)'}</dd>
            <dt>Bulk IN MPS</dt><dd>{p.BulkInMaxPacket} B</dd>
            <dt>厂商 (Manufacturer)</dt><dd>{p.Manufacturer || '—'}</dd>
            <dt>产品 (Product)</dt><dd>{p.Product || '—'}</dd>
            <dt>序列号 (Serial)</dt><dd>{p.Serial || '—'}</dd>
          </dl>
        {:else}
          <p class="muted" style="margin-top: 8px;">
            USBFS 根口/Hub 暂无活跃下游串口设备（V1.1 板不提供 VBUS，请确认外部 5V 供电已接通）。
          </p>
        {/if}
      </section>

      <section class="panel">
        <div class="panel-header">
          <h3>USB 侧波特率自适应 (TLV 0x61)</h3>
          {#if tel?.BaudProbe}
            <span
              class="badge"
              class:badge-ok={tel.BaudProbe.State === 1}
              class:badge-info={tel.BaudProbe.State === 0}
              class:badge-warn={tel.BaudProbe.State === 2}
            >{probeStateName(tel.BaudProbe.State)}</span>
          {/if}
        </div>
        {#if tel?.BaudProbe}
          {@const bp = tel.BaudProbe}
          <div style="margin-top: 8px; display: flex; align-items: baseline; justify-content: space-between; gap: 10px; flex-wrap: wrap;">
            <div class="mono" style="font-size: 20px; font-weight: 700;">{bp.Baud.toLocaleString()} bps <span class="subtle">8N1</span></div>
            <span class="badge">{bp.Mode === 0 ? '自动 (auto)' : '固定 (fixed)'}</span>
          </div>

          <div class="actions">
            {#if canReprobe}
              <button
                class="small-btn"
                disabled={busy || !canReprobeNow}
                title={canReprobeNow ? '触发固件重新探测下游波特率' : '需要维护模式解锁且处于 auto 活动端口'}
                onclick={reprobe}
              >重新探测 (0x44)</button>
            {/if}
            {#if canConfig}
              {#if !confirmingSetFixed}
                <button
                  class="small-btn"
                  disabled={busy || !canSetFixedNow}
                  title={canSetFixedNow ? '将当前锁定波特率写入 usb.baud 并切换为 fixed（下次 USB 会话生效）' : '需要维护模式解锁且下游波特率处于已锁定 (locked) 状态'}
                  onclick={() => { confirmingSetFixed = true; }}
                >设为固定值…</button>
              {:else}
                <span class="inline-confirm">
                  <span>写入 fixed {bp.Baud} bps（下次 USB 会话生效）？</span>
                  <button class="small-btn" onclick={() => { confirmingSetFixed = false; }}>取消</button>
                  <button class="primary small-btn" onclick={setLockedBaudAsFixed} disabled={busy}>确认</button>
                </span>
              {/if}
            {/if}
          </div>

          {#if bp.Candidates?.length}
            <div class="chip-row">
              {#each bp.Candidates as cand, idx (`${cand.Baud}-${idx}`)}
                <span
                  class="probe-chip mono"
                  class:locked={cand.Result === 1}
                  class:no-data={cand.Result === 2 || cand.Result === 5}
                  class:bad={cand.Result === 3 || cand.Result === 4}
                >
                  <strong>{cand.Baud}</strong>
                  <span>{probeResultName(cand.Result)}</span>
                </span>
              {/each}
            </div>
          {/if}
          <p class="subtle" style="margin-top: 8px;">提示：仅输出 1 Hz 单句 NMEA 的设备可能达不到 500 ms 连续 2 帧锁定判据，请改用 fixed 模式。</p>
        {:else}
          <p class="muted" style="margin-top: 8px;">尚未收到 TLV 0x61 数据，请点击上方「拉取遥测」或开启遥测流。</p>
        {/if}
      </section>
    </div>

    {#if canDrivers}
      <section class="panel" style="margin-top: 10px;">
        <div class="panel-header">
          <h3>固件已编入下游驱动列表 (0x43 DRIVER_LIST · 只读)</h3>
          <button class="small-btn" onclick={loadDrivers} disabled={busy || loadingDrivers}>{loadingDrivers ? '读取中…' : '刷新驱动表'}</button>
        </div>
        {#if drivers.length === 0}
          <p class="muted" style="margin-top: 8px;">暂无驱动列表数据。</p>
        {:else}
          <div class="table-wrap">
            <table class="data-table">
              <thead><tr><th>索引</th><th>驱动名</th><th>状态</th><th>支持的 VID:PID 列表</th></tr></thead>
              <tbody>
                {#each drivers as drv (drv.Index)}
                  <tr>
                    <td class="mono">{drv.Index}</td>
                    <td class="mono"><strong>{drv.Name}</strong></td>
                    <td><span class="badge" class:badge-ok={drv.Enabled} class:badge-warn={!drv.Enabled}>{drv.Enabled ? '已启用' : '已禁用'}</span></td>
                    <td class="mono">
                      {#if drv.IDs?.length}
                        {drv.IDs.map(id => `${hex(id.VID, 4).slice(2)}:${hex(id.PID, 4).slice(2)}`).join(', ')}
                      {:else}
                        按 USB CDC ACM 接口类匹配
                      {/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    {/if}

  <!-- USBHost 子页 B：统计 -->
  {:else if isUSBHost && activeSubtab === 'stats'}
    <div class="kpi-grid-3">
      <div class="kpi-card">
        <div class="kpi-label">送往转发环 (rx_to_ring · 0x62)</div>
        <div class="kpi-value mono">{(tel?.RxToRingBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
        <div class="kpi-sub mono">{rxRateBps.toFixed(0)} B/s</div>
      </div>
      <div class="kpi-card">
        <div class="kpi-label">已发送转发 (tx_sent · 0x63)</div>
        <div class="kpi-value mono">{(tel?.TxSentBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
        <div class="kpi-sub mono">{txRateBps.toFixed(0)} B/s</div>
      </div>
      <div class="kpi-card" class:warning={(tel?.DropBytes ?? 0) > 0}>
        <div class="kpi-label">转发环丢弃字节 (drop · 0x64)</div>
        <div class="kpi-value mono">{(tel?.DropBytes ?? 0).toLocaleString()} <span class="subtle">B</span></div>
        <div class="kpi-sub">{(tel?.DropBytes ?? 0) > 0 ? '存在数据丢弃' : '正常'}</div>
      </div>
      <div class="kpi-card" class:alert={(tel?.OverflowCount ?? 0) > 0}>
        <div class="kpi-label">转发环溢出次数 (overflow · 0x65)</div>
        <div class="kpi-value mono">{(tel?.OverflowCount ?? 0).toLocaleString()}</div>
        <div class="kpi-sub">{(tel?.OverflowCount ?? 0) > 0 ? '告警：请核对 usb.baud 与 uart.baud 速率匹配' : '零溢出'}</div>
      </div>
      <div class="kpi-card" class:warning={(tel?.USBErrors ?? 0) > 0}>
        <div class="kpi-label">USB 错误数 (usb_errors · 0x66)</div>
        <div class="kpi-value mono">{(tel?.USBErrors ?? 0).toLocaleString()}</div>
        <div class="kpi-sub">STALL / 控制请求拒绝累计</div>
      </div>
      <div class="kpi-card" class:warning={dbg.FirmwareEventsDroppedSinceConnect > 0}>
        <div class="kpi-label">本次连接丢弃 (0x40)</div>
        <div class="kpi-value mono">{dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect.toLocaleString() : '—'}</div>
        <div class="kpi-sub">开机累计 {dbg.HasFirmwareDropped ? dbg.FirmwareEventsDropped.toLocaleString() : '—'}</div>
      </div>
    </div>

    <section class="panel">
      <div class="panel-header">
        <h3>系统运行态与复位原因</h3>
        {#if canClearStats}
          {#if !confirmingClearStats}
            <button
              class="danger small-btn"
              disabled={busy || !effectivelyUnlocked}
              title={!effectivelyUnlocked ? '需先解锁维护模式后方可清零统计' : '清零转发/USB 错误/日志溢出计数'}
              onclick={() => { confirmingClearStats = true; }}
            >
              清零统计 (0x42)…
            </button>
          {:else}
            <span class="inline-confirm">
              <span>清零转发/USB错误/日志溢出计数？</span>
              <button class="small-btn" onclick={() => { confirmingClearStats = false; }}>取消</button>
              <button class="danger small-btn" onclick={clearStats} disabled={busy}>确认清零</button>
            </span>
          {/if}
        {/if}
      </div>
      <dl>
        <dt>设备运行时间 (uptime_ms · 0x01)</dt>
        <dd>{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs.toLocaleString()} ms)` : '—'}</dd>
        <dt>上次复位原因 (RMU_RSTF0 · 0x41)</dt>
        <dd>
          {#if tel?.HasLastResetCause}
            <span class="mono">{hex(tel.LastResetCause, 4)}</span>
            <div class="chip-row" style="margin-top: 4px;">
              {#each decodeResetCause(tel.LastResetCause) as flag (flag)}
                <span class="badge">{flag}</span>
              {/each}
            </div>
          {:else}
            —
          {/if}
        </dd>
      </dl>
    </section>

    <section class="panel">
      <div class="panel-header">
        <h3>实时转发速率趋势（近 60 次遥测 · B/s）</h3>
        <span class="subtle mono">蓝：rx_to_ring · 绿：tx_sent · 红竖线：overflow</span>
      </div>
      <div class="sparkline-wrap">
        <svg class="sparkline-svg" viewBox="0 0 600 86" preserveAspectRatio="none" role="img" aria-label="转发速率趋势图">
          {#if statsPathRx}
            <line x1="0" y1="82" x2="600" y2="82" stroke="var(--border-subtle)" stroke-width="1" />
            <line x1="0" y1="8" x2="600" y2="8" stroke="var(--border-subtle)" stroke-width="1" stroke-dasharray="4 4" />
            {#each rateSeries as p, i (i)}
              {#if p.overflowed}
                <line x1={(i / Math.max(1, rateSeries.length - 1)) * 600} y1="0" x2={(i / Math.max(1, rateSeries.length - 1)) * 600} y2="86" stroke="var(--status-err)" stroke-width="1.5" stroke-dasharray="3 2" />
              {/if}
            {/each}
            <path d={statsPathRx} fill="none" stroke="var(--accent-fg)" stroke-width="2" />
            <path d={statsPathTx} fill="none" stroke="var(--status-ok)" stroke-width="1.5" />
          {:else}
            <text x="12" y="48" fill="var(--text-muted)" font-size="12">开启遥测流或连续拉取遥测后绘制转发速率曲线…</text>
          {/if}
        </svg>
        {#if statsPathRx}
          <div class="log-footer" style="padding: 4px 2px 0;">
            <span class="mono">0 B/s</span>
            <span class="mono">峰值刻度 {Math.round(statsMaxRate).toLocaleString()} B/s</span>
          </div>
        {/if}
      </div>
    </section>

  <!-- SLAM 子页 A：遥测 -->
  {:else if !isUSBHost && activeSubtab === 'telemetry'}
    <section class="panel">
      <div class="panel-header">
        <h3>电源总线探测状态 (TLV 0x10)</h3>
        <span class="subtle mono">{tel?.HasPowerProbeMask ? hex(tel.PowerProbeMask, 2) : '未拉取'}</span>
      </div>
      <div class="chip-row">
        {#each [
          { bit: 1 << 0, label: 'MP2762A (0x5C)' },
          { bit: 1 << 1, label: 'BQ40Z50 J2 充电包 (0x0B)' },
          { bit: 1 << 2, label: 'BQ40Z50 输出包 (0x0C)' },
          { bit: 1 << 3, label: 'HUSB238 PD (0x08)' },
        ] as chip (chip.bit)}
          {@const online = !!tel?.HasPowerProbeMask && (tel.PowerProbeMask & chip.bit) !== 0}
          <span class="badge" class:badge-ok={online} class:badge-warn={tel?.HasPowerProbeMask && !online}>
            {online ? '● 在线' : '○ 离线'} · {chip.label}
          </span>
        {/each}
      </div>
    </section>

    <div class="two-col" style="margin-top: 10px;">
      {#each [
        { title: 'BQ40Z50 充电包 (0x0B · TLV 0x50)', bat: tel?.Battery0B },
        { title: 'BQ40Z50 输出包 (0x0C · TLV 0x51)', bat: tel?.Battery0C },
      ] as pack (pack.title)}
        <section class="panel">
          <div class="panel-header">
            <h3>{pack.title}</h3>
            <span class="badge" class:badge-ok={!!pack.bat} class:badge-warn={!pack.bat}>{pack.bat ? `${pack.bat.RelativeSocPercent}% SoC` : '未响应/未接入'}</span>
          </div>
          {#if pack.bat}
            {@const b = pack.bat}
            <dl>
              <dt>电压 / 电流</dt><dd>{b.VoltageMv} mV / {b.CurrentMa >= 0 ? `+${b.CurrentMa}` : b.CurrentMa} mA</dd>
              <dt>温度</dt><dd>{(b.TemperatureDk / 10 - 273.15).toFixed(1)} °C</dd>
              <dt>剩余 / 满充容量</dt><dd>{b.RemainingCapacity} / {b.FullChargeCapacity} {(b.BatteryMode & 0x8000) ? '×10 mWh' : 'mAh'}</dd>
              <dt>循环次数</dt><dd>{b.CycleCount}</dd>
              <dt>请求充电电压 / 电流</dt><dd>{b.ChargingVoltageMv} mV / {b.ChargingCurrentMa} mA</dd>
              <dt>BatteryStatus / Mode</dt><dd>{hex(b.BatteryStatus, 4)} / {hex(b.BatteryMode, 4)}</dd>
            </dl>
          {:else}
            <p class="muted" style="margin-top: 8px;">未响应或未接入电池包。</p>
          {/if}
        </section>
      {/each}
    </div>

    <div class="two-col" style="margin-top: 10px;">
      <section class="panel">
        <div class="panel-header">
          <h3>MP2762A 充电器 (TLV 0x12 / 0x13)</h3>
          {#if tel?.Charger}
            <span class="badge badge-info">{chargeStageName(tel.Charger.Status)}</span>
          {/if}
        </div>
        {#if tel?.Charger}
          <dl>
            <dt>状态 / 故障字节</dt><dd>{hex(tel.Charger.Status, 2)} / <span class:inline-error={tel.Charger.Fault !== 0}>{hex(tel.Charger.Fault, 2)}</span></dd>
            <dt>VBAT / VSYS</dt><dd>{adcScaled(tel.Charger.BatteryVoltage, 12.5)} mV / {adcScaled(tel.Charger.SystemVoltage, 12.5)} mV</dd>
            <dt>ICHG / VIN / IIN</dt><dd>{adcScaled(tel.Charger.ChargeCurrent, 12.5)} mA / {adcScaled(tel.Charger.InputVoltage, 25)} mV / {adcScaled(tel.Charger.InputCurrent, 6.25)} mA</dd>
            {#if tel.ChargerConfig}
              <dt>结温 (REG24..25H)</dt><dd>{junctionTempC(tel.ChargerConfig.JunctionTemp)} °C</dd>
              <dt>控制回读 (00/0F/02/04/08)</dt>
              <dd>{[tel.ChargerConfig.InputLimit, tel.ChargerConfig.InputLimit2, tel.ChargerConfig.ChargeCurrent, tel.ChargerConfig.ChargeVoltage, tel.ChargerConfig.Control].map(v => hex(v, 2).slice(2)).join(' ')}</dd>
            {/if}
            {#if tel.HasChargerPG || tel.HasChargerInt}
              <dt>PG / INT# / 变化计数</dt><dd>{tel.ChargerPG} / {tel.ChargerInt} / {tel.ChargerChangeCount}</dd>
            {/if}
          </dl>
        {:else}
          <p class="muted" style="margin-top: 8px;">未收到 MP2762A 遥测。</p>
        {/if}
      </section>

      <section class="panel">
        <h3>充电控制决策 (0x14) 与 HUSB238 PD (0x15)</h3>
        {#if tel?.ChargeControl}
          {@const cc = tel.ChargeControl}
          <dl>
            <dt>决策模式 / 允许充电</dt><dd>{chargeModeName(cc.Mode)} · <strong class:ok={cc.Allowed} class:warn={!cc.Allowed}>{cc.Allowed ? '允许' : '禁止'}</strong></dd>
            <dt>目标电压 / 电流</dt><dd>{cc.TargetMv} mV / {cc.TargetMa} mA</dd>
            <dt>输入限流 / 电源上限</dt><dd>{cc.InputLimitMa} mA / {cc.SourceLimitMa} mA</dd>
            <dt>执行结果码</dt><dd>{cc.Result}</dd>
            {#if tel.PdStatus}
              <dt>HUSB238 PD_STATUS0 / 1</dt><dd>{hex(tel.PdStatus.Status0, 2)} / {hex(tel.PdStatus.Status1, 2)}</dd>
            {/if}
            {#if tel.BqIdentity}
              <dt>BQ 身份 (0x11)</dt><dd>Type {hex(tel.BqIdentity.DeviceType, 4)} · Chem {hex(tel.BqIdentity.ChemistryID, 4)} · FW {hex(tel.BqIdentity.FirmwareVersion, 4)}</dd>
            {/if}
          </dl>
        {:else}
          <p class="muted" style="margin-top: 8px;">未收到充电决策遥测。</p>
        {/if}
      </section>
    </div>

    <section class="panel" style="margin-top: 10px;">
      <h3>系统健康与复位原因</h3>
      <dl>
        <dt>设备运行时间 (0x01)</dt><dd>{dbg.HasDeviceUptime ? `${formatUptime(dbg.DeviceUptimeMs)} (${dbg.DeviceUptimeMs} ms)` : '—'}</dd>
        <dt>主循环计数 (0x02)</dt><dd>{tel?.HasLoopCount ? tel.LoopCount.toLocaleString() : '—'}</dd>
        <dt>I2C 总线恢复 (0x42)</dt><dd>{tel?.HasI2CRecoveries ? tel.I2CRecoveries : '—'}</dd>
        <dt>USB 更新错误 (0x31) / 状态 (0x30)</dt><dd>{tel?.HasUSBUpdateErrors ? tel.USBUpdateErrors : '—'} / {tel?.HasUpdateState ? tel.UpdateManagerState : '—'}</dd>
        <dt>本次连接丢弃 (0x40)</dt>
        <dd class:warn={dbg.FirmwareEventsDroppedSinceConnect > 0}>
          {dbg.HasFirmwareDropped ? dbg.FirmwareEventsDroppedSinceConnect : '—'}
          {#if dbg.HasFirmwareDropped}<small class="muted">开机累计 {dbg.FirmwareEventsDropped}</small>{/if}
        </dd>
        <dt>上次复位原因 (0x41)</dt>
        <dd>{tel?.HasLastResetCause ? `${hex(tel.LastResetCause, 4)} · ${decodeResetCause(tel.LastResetCause).join(', ')}` : '—'}</dd>
      </dl>
    </section>

  <!-- 公共配置子页 -->
  {:else if activeSubtab === 'config'}
    <DebugConfigTab
      state={snapshot}
      entries={configEntries}
      loading={loadingConfig}
      {busy}
      unlocked={effectivelyUnlocked}
      onreload={loadConfig}
      onsaveAll={saveConfigs}
      onresetDefaults={resetConfigs}
      onreboot={debugReboot}
    />

  <!-- SLAM 寄存器子页（只读） -->
  {:else if !isUSBHost && activeSubtab === 'registers'}
    <section class="panel">
      <div class="panel-header">
        <h3>电源芯片只读寄存器检查器 (DBG1 0x30)</h3>
        <span class="badge badge-info">白名单只读 · 无写入接口</span>
      </div>
      <div class="toolbar-group" style="margin-top: 10px;">
        <select bind:value={regChip} aria-label="目标芯片">
          <option value={0}>0 · MP2762A (0x5C)</option>
          <option value={1}>1 · BQ40Z50 J2 充电包 (0x0B)</option>
          <option value={2}>2 · BQ40Z50 输出包 (0x0C)</option>
          <option value={3}>3 · HUSB238 PD (0x08)</option>
        </select>
        <label class="toolbar-group">
          <span class="field-label">起始地址 0x</span>
          <input class="mono" style="width: 64px;" maxlength="2" bind:value={regStartHex} />
        </label>
        <label class="toolbar-group">
          <span class="field-label">长度 (1–32)</span>
          <input class="mono" type="number" min="1" max="32" style="width: 72px;" bind:value={regLen} />
        </label>
        <button class="primary" onclick={readRegisters} disabled={busy || !canRegisters}>读取寄存器</button>
      </div>

      {#if regResult?.Bytes?.length}
        <div class="table-wrap" style="margin-top: 12px;">
          <table class="data-table">
            <thead>
              <tr><th>寄存器</th><th>Hex</th><th>Dec</th><th>ASCII</th><th>Bit 7 … Bit 0</th></tr>
            </thead>
            <tbody>
              {#each regResult.Bytes as byteVal, idx (idx)}
                <tr>
                  <td class="mono">{hex((regResult.StartReg + idx) & 0xff, 2)}</td>
                  <td class="mono"><strong>{hex(byteVal, 2)}</strong></td>
                  <td class="mono">{byteVal}</td>
                  <td class="mono">{asciiChar(byteVal)}</td>
                  <td>
                    <span class="bit-row">
                      {#each bitArray(byteVal) as bit, bi (bi)}
                        <span class="bit-cell" class:one={bit === 1} title={`Bit ${7 - bi}`}>{bit}</span>
                      {/each}
                    </span>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>

  <!-- 公共日志子页 -->
  {:else if activeSubtab === 'logs'}
    <DebugLogsTab
      state={snapshot}
      entries={logs}
      {dropped}
      {exporting}
      onclear={onclearLogs}
      onexport={onexportLogs}
    />
  {/if}
{/if}
