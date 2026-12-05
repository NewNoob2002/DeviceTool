<script lang="ts">
  import { onMount } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { DevicetoolChanged } from '../bindings/events';
  import * as Service from '../bindings/github.com/hc32-proj/devicetool/app/service';
  import type { Candidate, LogEntry, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { Mode } from '../bindings/github.com/hc32-proj/devicetool/core/product/models';
  import { InstallStage } from '../bindings/github.com/hc32-proj/devicetool/core/session/models';
  import DeviceInfo from './DeviceInfo.svelte';
  import LogPanel from './LogPanel.svelte';
  import UpgradePanel from './UpgradePanel.svelte';
  import { failure, modeName } from './display';

  const empty: State = {
    Device: null, Info: null, Config: null, InfoError: '', ConfigError: '', Busy: '', CanCancel: false,
    ReceiveError: '', LogStreaming: false, Image: null,
    Upgrade: { Status: '', Stage: InstallStage.$zero, Message: '', Serial: '', Before: '', Target: '', Observed: '', Sent: 0, Total: 0 },
  };
  const pages = [
    { id: 'info', title: '设备信息' },
    { id: 'upgrade', title: '固件升级' },
    { id: 'slots', title: '槽信息' },
    { id: 'production', title: '产测配置' },
    { id: 'admin', title: '管理员' },
    { id: 'debug', title: 'Debug' },
    { id: 'rtcm', title: 'RTCM 监视' },
  ];
  const featureNames: Record<string, string> = {
    slot_info: '槽状态', identity: '产品身份', provision: '产品配置写入', admin: '管理员操作',
    telemetry: '遥测', link: '转发链路', logs: '日志', config: '设备参数', registers: '寄存器',
    debug_reboot: '调试复位', stats: '统计', drivers: '下游驱动', clear_stats: '清零统计',
    reprobe: '重新探测', rtcm: 'RTCM 监视',
  };

  let snapshot = $state.raw<State>(empty);
  let devices = $state.raw<Candidate[]>([]);
  let logs = $state.raw<LogEntry[]>([]);
  let dropped = $state(0);
  let selectedKey = $state('');
  let page = $state('info');
  let baud = $state<number | undefined>(0);
  let scanning = $state(false);
  let acting = $state(false);
  let exporting = $state(false);
  let error = $state('');
  let warning = $state('');
  let exportMessage = $state('');
  let dark = $state(true);
  let refreshJob: Promise<void> | undefined;
  let refreshAgain = false;
  let mounted = false;

  const device = $derived(snapshot.Device);
  const selected = $derived(devices.find(item => item.Key === selectedKey));
  const busy = $derived(acting || !!snapshot.Busy);
  const blocked = $derived(['unknown', 'pending', 'submitted'].includes(snapshot.Upgrade.Status));
  const appLogs = $derived(snapshot.LogStreaming && !snapshot.ReceiveError);
  const showPages = $derived(pages.filter(tab => tab.id === 'info' || tab.id === 'upgrade' || device?.Features?.some(f => f.page === tab.id)));
  const tab = $derived(showPages.find(item => item.id === page) ?? showPages[0]);
  const features = $derived(device?.Features?.filter(f => f.page === tab.id) ?? []);
  const availableForMode = $derived(features.filter(f => !f.mode || f.mode === device?.Mode));
  const requiredMode = $derived(availableForMode.length ? undefined : features.find(f => f.mode)?.mode);

  function refresh(): Promise<void> {
    if (refreshJob) {
      refreshAgain = true;
      return refreshJob;
    }
    refreshJob = (async () => {
      do {
        refreshAgain = false;
        const after = logs.at(-1)?.Sequence ?? 0;
        const [next, batch] = await Promise.all([Service.Snapshot(), Service.ReadLogs(after)]);
        if (!mounted) return;
        snapshot = next;
        if (next.Device) selectedKey = next.Device.Key;
        if (batch.Entries?.length) logs = [...logs, ...batch.Entries].slice(-1000);
        dropped = batch.Dropped;
      } while (refreshAgain);
    })().finally(() => { refreshJob = undefined; });
    return refreshJob;
  }

  async function scan() {
    scanning = true;
    error = '';
    try {
      const result = await Service.Scan();
      devices = result.Devices ?? [];
      warning = result.Warning;
      if (!device && !devices.some(item => item.Key === selectedKey)) selectedKey = '';
    } catch (reason) {
      error = failure(reason);
    } finally {
      scanning = false;
    }
  }

  async function perform(action: () => Promise<unknown>) {
    if (acting) return;
    acting = true;
    error = '';
    try {
      await action();
    } catch (reason) {
      error = failure(reason);
    } finally {
      try { await refresh(); } catch (reason) { error ||= failure(reason); }
      acting = false;
    }
  }

  function connect(catchBoot: boolean) {
    if (!selected) return;
    void perform(() => Service.Connect(selected.Key, catchBoot ? 0 : (baud ?? 0), catchBoot));
  }

  async function exportLogs() {
    exporting = true;
    error = '';
    exportMessage = '';
    try {
      if (await Service.ExportLogs()) exportMessage = '日志已导出';
    } catch (reason) {
      error = failure(reason);
    } finally {
      exporting = false;
    }
  }

  function theme() {
    dark = !dark;
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    localStorage.setItem('devicetool-theme', dark ? 'dark' : 'light');
  }

  onMount(() => {
    mounted = true;
    dark = localStorage.getItem('devicetool-theme') !== 'light';
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    const off = Events.On(DevicetoolChanged, () => {
      void refresh().catch(reason => { error = failure(reason); });
    });
    void refresh().catch(reason => { error = failure(reason); });
    void scan();
    return () => { mounted = false; off(); };
  });
</script>

<header class="topbar">
  <div class="identity"><span class="brand-mark" aria-hidden="true">DT</span><strong>DeviceTool</strong><span class="top-divider"></span><span class="muted">HC32 设备维护</span></div>
  <div class="session" aria-live="polite">
    {#if snapshot.Busy}<span class="activity-dot"></span><span>{snapshot.Busy}</span>
    {:else if device}<span class="badge" class:app-mode={device.Mode === 'app'} class:boot-mode={device.Mode === 'boot'}>{modeName(device.Mode)}</span><span class="mono">{device.SerialNumber || device.Candidate.Name}</span>
    {:else}<span class="offline-dot"></span><span class="muted">未连接设备</span>{/if}
  </div>
  <button class="theme" onclick={theme} aria-label={dark ? '切换至浅色主题' : '切换至深色主题'}>{dark ? '浅色' : '深色'}</button>
</header>

<div class="workspace">
  <aside class="devices" aria-label="设备列表">
    <div class="rail-header"><h2>设备</h2><button onclick={scan} disabled={scanning || busy}>{scanning ? '扫描中…' : '重新扫描'}</button></div>
    <div class="device-list">
      {#if devices.length === 0}<p class="rail-hint">{scanning ? '正在枚举设备…' : '未发现可用设备或串口。'}</p>{/if}
      {#each devices as item (item.Key)}
        {@const active = item.Key === device?.Key}
        {@const mode = active ? device?.Mode : item.Mode}
        <button class="device-item" class:selected={item.Key === selectedKey} aria-pressed={item.Key === selectedKey} disabled={!!device || busy} onclick={() => { selectedKey = item.Key; baud = 0; }}>
          <span class="device-label"><strong>{item.Product === 'slam' ? 'SLAM' : 'USBHost'}</strong><span class="badge" class:app-mode={mode === 'app'} class:boot-mode={mode === 'boot'}>{!active && item.Port ? '串口' : modeName(mode)}</span></span>
          <span class="device-path mono">{item.Port || item.SerialNumber || item.Name}</span>
        </button>
      {/each}
    </div>
    <div class="connection">
      {#if !device && selected?.Port}
        <label for="baud">波特率（0 为自动匹配）</label>
        <input id="baud" type="number" min="0" max="2147483647" step="1" bind:value={baud} disabled={busy} />
      {/if}
      {#if device}
        <button onclick={() => perform(Service.Disconnect)} disabled={busy}>断开连接</button>
      {:else}
        <button class="primary" onclick={() => connect(false)} disabled={!selected || busy || scanning || (!!selected.Port && (!Number.isInteger(baud) || (baud ?? 0) < 0 || (baud ?? 0) > 2147483647))}>连接设备</button>
        {#if selected?.Port}<button onclick={() => connect(true)} disabled={busy || scanning}>捕获 Boot 窗口</button>{/if}
        <p class="rail-hint">{selected?.Port ? '捕获时请重启目标设备，按 115200 握手。' : '选择设备或串口后连接。'}</p>
      {/if}
    </div>
  </aside>

  <main>
    <nav class="tabs" aria-label="设备功能">
      {#each showPages as item (item.id)}
        {@const rules = device?.Features?.filter(f => f.page === item.id) ?? []}
        {@const modeGated = rules.length > 0 && rules.every(f => f.mode && f.mode !== device?.Mode)}
        {@const capable = device?.Available?.some(f => f.page === item.id)}
        <button class:current={tab.id === item.id} class:gated={modeGated || (rules.length > 0 && !capable)} aria-current={tab.id === item.id ? 'page' : undefined} onclick={() => { page = item.id; }}>{item.title}{#if modeGated}<span class="tab-mark" aria-label="需要切换模式">↔</span>{/if}</button>
      {/each}
    </nav>
    <div class="body-scroll">
      {#if error}<div role="alert" class="notice error-panel"><span>{error}</span><button onclick={() => { error = ''; }}>关闭</button></div>{/if}
      {#if warning}<div role="status" class="notice warn-panel">部分设备可能未列出：{warning}</div>{/if}
      {#if exportMessage}<div role="status" class="notice"><span>{exportMessage}</span><button onclick={() => { exportMessage = ''; }}>关闭</button></div>{/if}
      {#if snapshot.ReceiveError}
        <div role="alert" class="notice error-panel"><span>设备接收中断：{snapshot.ReceiveError}</span><button disabled={busy} onclick={() => perform(Service.ResumeReceive)}>恢复接收</button></div>
      {/if}
      {#if blocked && tab.id !== 'upgrade'}
        <div class="notice warn-panel"><span>{snapshot.Upgrade.Status === 'unknown' ? '升级结果未知，请核对' : '设备升级待核对'}</span><button onclick={() => { page = 'upgrade'; }}>前往固件升级</button></div>
      {/if}
      <div class="page-heading"><h1>{tab.title}</h1>{#if tab.id === 'info' && device}<button onclick={() => perform(Service.RefreshInfo)} disabled={busy}>刷新信息</button>{/if}</div>
      {#if tab.id === 'upgrade' && (device || snapshot.Upgrade.Status)}
        {#key `${device?.Key ?? ''}:${snapshot.Upgrade.Serial}:${device?.SerialNumber ?? ''}`}
          <UpgradePanel state={snapshot} {busy} choose={() => perform(Service.ChooseFirmware)} install={() => perform(Service.Install)} cancel={() => Service.CancelUpgrade().catch(reason => { error = failure(reason); })} verify={() => perform(Service.VerifyUpgrade)} clearGuard={serial => perform(() => Service.ClearUpgradeGuard(serial))} toApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))} />
        {/key}
      {:else if !device}
        <section class="panel welcome">
          <h3>未检测到已连接设备</h3>
          <p class="muted">在左栏选择设备或串口，然后点击连接。</p>
          <div class="connection-help">
            <div><strong>SLAM <span class="mono muted">USB</span></strong><p>检查 USB 线与供电。Linux 下确认 udev 规则允许访问设备。</p></div>
            <div><strong>USBHost <span class="mono muted">RS232</span></strong><p>检查转接器与 TX/RX 接线，确认端口未被其他工具占用。</p></div>
          </div>
        </section>
      {:else if tab.id === 'info'}
        <DeviceInfo state={snapshot} />
      {:else if requiredMode}
        <section class="panel placeholder">
          <h3>需要切换至 {modeName(requiredMode)}</h3>
          <p class="muted">当前设备处于 {modeName(device.Mode)}，此页需要 {modeName(requiredMode)}。</p>
          <button class="primary" disabled={busy || !device.CanReboot || !device.SerialNumber} onclick={() => perform(() => Service.SwitchMode(requiredMode))}>切换至 {modeName(requiredMode)}</button>
          {#if !device.CanReboot || !device.SerialNumber}<p class="muted">{device.CanReboot ? '缺少设备序列号，请手动切换后重新连接。' : '当前固件未声明 REBOOT 能力，请手动切换后重新连接。'}</p>{/if}
        </section>
      {:else}
        <section class="panel placeholder">
          <h3>设备能力</h3>
          <ul class="features">
            {#each features as feature (feature.id)}
              {@const enabled = device.Available?.some(f => f.id === feature.id)}
              <li><strong>{featureNames[feature.id] || feature.id}</strong><span class="muted">{feature.mode && feature.mode !== device.Mode ? `需要 ${modeName(feature.mode)}` : !enabled ? '当前固件未声明所需能力' : feature.id === 'logs' ? '已接入右侧日志面板' : '设备支持，界面待实现'}</span></li>
            {/each}
          </ul>
          {#if features.some(f => f.mode === Mode.ModeBoot && device.Mode === Mode.ModeApp)}
            <button disabled={busy || !device.CanReboot || !device.SerialNumber} onclick={() => perform(() => Service.SwitchMode(Mode.ModeBoot))}>切换至 Boot Recovery</button>
          {/if}
        </section>
      {/if}
    </div>
  </main>

  <LogPanel entries={logs} {dropped} supported={appLogs} {exporting} onexport={exportLogs} />
</div>
