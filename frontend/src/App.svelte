<script lang="ts">
  import { onMount } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { DevicetoolChanged, SerialBaudProbe } from '../bindings/events';
  import * as Service from '../bindings/github.com/hc32-proj/devicetool/app/service';
  import { UpgradeStep, type Candidate, type LogEntry, type ProvisionResult, type SerialBaudProbeEvent, type State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { ID, Mode } from '../bindings/github.com/hc32-proj/devicetool/core/product/models';
  import { InstallStage } from '../bindings/github.com/hc32-proj/devicetool/core/session/models';
  import AdminPanel from './AdminPanel.svelte';
  import BaudProbePanel from './BaudProbePanel.svelte';
  import DebugPanel from './DebugPanel.svelte';
  import DeviceInfo from './DeviceInfo.svelte';
  import LogPanel from './LogPanel.svelte';
  import ProvisionPanel from './ProvisionPanel.svelte';
  import RtcmPanel from './RtcmPanel.svelte';
  import SlotInfoPanel from './SlotInfoPanel.svelte';
  import UpgradePanel from './UpgradePanel.svelte';
  import { failure, formatUptime, modeName } from './display';

  type ThemePref = 'dark' | 'light' | 'system';

  const empty: State = {
    Device: null, Info: null, Config: null, Slots: null, SlotsError: '', InfoError: '', ConfigError: '',
    Busy: '', CanCancel: false, ReceiveError: '', LogStreaming: false,
    Admin: { ChallengeHex: '', Authenticated: false, KeyFileName: '', KeyFingerprint: '' },
    Debug: {
      TelemetryStreaming: false, LogStreaming: false, StreamPeriodMs: 1000,
      Unlocked: false, UnlockExpiresAtUnixMs: 0, DeviceUptimeMs: 0, HasDeviceUptime: false,
      FirmwareEventsDropped: 0, FirmwareEventsDroppedSinceConnect: 0, HasFirmwareDropped: false,
    },
    Telemetry: null, Image: null,
    Upgrade: {
      Status: '', Stage: InstallStage.$zero, Step: UpgradeStep.$zero, StartedInApp: false, Product: ID.$zero,
      Message: '', Serial: '', Before: '', Target: '', Observed: '', Sent: 0, Total: 0, StartedAtMs: 0, Logs: null,
    },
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

  let snapshot = $state.raw<State>(empty);
  let devices = $state.raw<Candidate[]>([]);
  let logs = $state.raw<LogEntry[]>([]);
  let dropped = $state(0);
  let selectedKey = $state('');
  let filterKind = $state<'all' | 'slam' | 'usbhost'>('all');
  let page = $state('info');
  let debugInitialSubtab = $state('');
  let baud = $state<number | undefined>(0);
  let scanning = $state(false);
  let acting = $state(false);
  let loadingSlots = $state(false);
  let exporting = $state(false);
  let confirmingTopSwitch = $state(false);
  let error = $state('');
  let warning = $state('');
  let exportMessage = $state('');
  const LOGS_PREF_KEY = 'devicetool-logs-open';

  let themePref = $state<ThemePref>('system');
  let systemDark = $state(true);
  let logsUserPref = $state<boolean | null>(null);
  let narrowViewport = $state(false);
  let baudProbe = $state<SerialBaudProbeEvent | null>(null);
  let refreshJob: Promise<void> | undefined;
  let refreshAgain = false;
  let mounted = false;
  let bodyScroll: HTMLDivElement | undefined;

  const device = $derived(snapshot.Device);
  const filteredDevices = $derived(
    devices.filter(item => filterKind === 'all' || item.Product === filterKind),
  );
  const selected = $derived(devices.find(item => item.Key === selectedKey));
  const busy = $derived(acting || !!snapshot.Busy);
  const blocked = $derived(['unknown', 'pending', 'submitted'].includes(snapshot.Upgrade.Status));
  const appLogs = $derived(snapshot.LogStreaming && !snapshot.ReceiveError);
  const showPages = $derived(
    pages.filter(tab => tab.id === 'info' || tab.id === 'upgrade' || device?.Features?.some(f => f.page === tab.id)),
  );
  const tab = $derived(showPages.find(item => item.id === page) ?? showPages[0]);
  const effectiveTheme = $derived<'dark' | 'light'>(
    themePref === 'system' ? (systemDark ? 'dark' : 'light') : themePref,
  );
  const logsOpen = $derived(logsUserPref !== null ? logsUserPref : !narrowViewport);
  const nextQuickMode = $derived(device?.Mode === 'app' ? Mode.ModeBoot : Mode.ModeApp);

  $effect(() => {
    document.documentElement.dataset.theme = effectiveTheme;
  });

  // 切换主功能页签时将内容区滚动条复位到顶部，避免沿用上一页的滚动位置。
  $effect(() => {
    void tab.id;
    if (bodyScroll) bodyScroll.scrollTop = 0;
  });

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

  async function perform<T>(action: () => Promise<T>): Promise<T | undefined> {
    if (acting) return undefined;
    acting = true;
    error = '';
    try {
      return await action();
    } catch (reason) {
      error = failure(reason);
      return undefined;
    } finally {
      try { await refresh(); } catch (reason) { error ||= failure(reason); }
      acting = false;
    }
  }

  function connect(catchBoot: boolean) {
    if (!selected) return;
    void perform(() => Service.Connect(selected.Key, catchBoot ? 0 : (baud ?? 0), catchBoot)).finally(() => {
      // 连接完成（无论成功或失败）兜底收起波特率探测过程面板。
      baudProbe = null;
    });
  }

  async function readSlots() {
    loadingSlots = true;
    try {
      await perform(() => Service.ReadSlotInfo());
    } finally {
      loadingSlots = false;
    }
  }

  async function switchToBootAndReadSlots() {
    const ok = await perform(async () => {
      await Service.SwitchMode(Mode.ModeBoot);
      return true;
    });
    if (ok) {
      await readSlots();
    }
  }

  async function provision(serial: string, hwVersion: string, pid: number): Promise<ProvisionResult | undefined> {
    return perform(() => Service.Provision(serial, hwVersion, pid));
  }

  async function clearLogs() {
    await perform(() => Service.ClearLogs());
    logs = [];
    dropped = 0;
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

  function cycleTheme() {
    const order: ThemePref[] = ['dark', 'light', 'system'];
    themePref = order[(order.indexOf(themePref) + 1) % order.length];
    localStorage.setItem('devicetool-theme', themePref);
  }

  function setLogsOpen(next: boolean) {
    logsUserPref = next;
    localStorage.setItem(LOGS_PREF_KEY, String(next));
  }

  function toggleLogs() {
    setLogsOpen(!logsOpen);
  }

  function themeLabel(pref: ThemePref): string {
    if (pref === 'dark') return '主题：暗色';
    if (pref === 'light') return '主题：亮色';
    return `主题：跟随系统 (${systemDark ? '暗' : '亮'})`;
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'F5') {
      event.preventDefault();
      if (!scanning && !busy) void scan();
    } else if (event.ctrlKey && !event.shiftKey && !event.altKey) {
      if (event.key.toLowerCase() === 't') {
        event.preventDefault();
        cycleTheme();
      } else if (event.key >= '1' && event.key <= '7') {
        const idx = Number(event.key) - 1;
        if (showPages[idx]) {
          event.preventDefault();
          page = showPages[idx].id;
        }
      }
    } else if (event.key === 'Escape') {
      confirmingTopSwitch = false;
    }
  }

  onMount(() => {
    mounted = true;
    const saved = localStorage.getItem('devicetool-theme');
    if (saved === 'dark' || saved === 'light' || saved === 'system') {
      themePref = saved;
    }
    const savedLogs = localStorage.getItem(LOGS_PREF_KEY);
    if (savedLogs === 'true' || savedLogs === 'false') {
      logsUserPref = savedLogs === 'true';
    }
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    systemDark = mq.matches;
    const onMedia = (ev: MediaQueryListEvent) => { systemDark = ev.matches; };
    mq.addEventListener('change', onMedia);

    const narrowMq = window.matchMedia('(max-width: 1140px)');
    narrowViewport = narrowMq.matches;
    const onNarrow = (ev: MediaQueryListEvent) => { narrowViewport = ev.matches; };
    narrowMq.addEventListener('change', onNarrow);

    const off = Events.On(DevicetoolChanged, () => {
      void refresh().catch(reason => { error = failure(reason); });
    });
    const offProbe = Events.On(SerialBaudProbe, ev => {
      const payload = ev.data;
      if (!payload || payload.done) {
        baudProbe = null;
      } else {
        baudProbe = payload;
      }
    });
    window.addEventListener('keydown', handleKeydown);
    void refresh().catch(reason => { error = failure(reason); });
    void scan();
    return () => {
      mounted = false;
      off();
      offProbe();
      mq.removeEventListener('change', onMedia);
      narrowMq.removeEventListener('change', onNarrow);
      window.removeEventListener('keydown', handleKeydown);
    };
  });
</script>

<header class="topbar">
  <div class="identity">
    <span class="brand-mark" aria-hidden="true">DT</span>
    <strong>DeviceTool</strong>
    <span class="top-divider"></span>
    <span class="muted">HC32 统一维护工作台</span>
  </div>

  <div class="session" aria-live="polite">
    {#if snapshot.Busy}
      <span class="activity-dot"></span><span>{snapshot.Busy}</span>
    {:else if device}
      <span class="badge">{device.Candidate.Product === 'slam' ? 'SLAM' : 'USBHost'}</span>
      <span class="badge" class:app-mode={device.Mode === 'app'} class:boot-mode={device.Mode === 'boot'}>
        {modeName(device.Mode)}
      </span>
      <span class="mono">{device.SerialNumber || device.Candidate.Port || device.Candidate.Name}</span>
      {#if device.BaudRate}<span class="subtle mono">{device.BaudRate}</span>{/if}
    {:else}
      <span class="offline-dot"></span><span class="muted">未连接设备</span>
    {/if}
  </div>

  <div class="top-controls">
    {#if device && device.CanReboot && device.SerialNumber}
      {#if !confirmingTopSwitch}
        <button class="small-btn" disabled={busy} onclick={() => { confirmingTopSwitch = true; }}>
          {device.Mode === 'app' ? '进入 Boot Recovery' : '重启至 App'}
        </button>
      {:else}
        <span class="inline-confirm">
          <span>确认切换至 {modeName(nextQuickMode)}？</span>
          <button class="small-btn" onclick={() => { confirmingTopSwitch = false; }}>取消</button>
          <button
            class="primary small-btn"
            disabled={busy}
            onclick={() => { confirmingTopSwitch = false; void perform(() => Service.SwitchMode(nextQuickMode)); }}
          >确认</button>
        </span>
      {/if}
    {/if}
    <button
      type="button"
      class="small-btn"
      onclick={toggleLogs}
      aria-expanded={logsOpen}
      aria-controls="log-panel"
      title={logsOpen ? '收起右侧实时日志栏' : '展开右侧实时日志栏'}
    >
      {logsOpen ? '收起日志' : '展开日志'}
    </button>
    <button class="small-btn" onclick={cycleTheme} title="切换亮色 / 暗色 / 跟随系统（Ctrl+T）">
      {themeLabel(themePref)}
    </button>
  </div>
</header>

<div class="workspace" class:logs-collapsed={!logsOpen}>
  <aside class="devices" aria-label="设备列表">
    <div class="rail-header">
      <h2>设备列表</h2>
      <button onclick={scan} disabled={scanning || busy} title="扫描 USB 与串口（F5）">{scanning ? '扫描中…' : '扫描'}</button>
    </div>
    <div class="rail-filter" role="group" aria-label="按传输类型筛选">
      <button class:active={filterKind === 'all'} aria-pressed={filterKind === 'all'} onclick={() => { filterKind = 'all'; }}>全部 ({devices.length})</button>
      <button class:active={filterKind === 'slam'} aria-pressed={filterKind === 'slam'} onclick={() => { filterKind = 'slam'; }}>USB</button>
      <button class:active={filterKind === 'usbhost'} aria-pressed={filterKind === 'usbhost'} onclick={() => { filterKind = 'usbhost'; }}>串口</button>
    </div>
    <div class="device-list">
      {#if filteredDevices.length === 0}
        <p class="rail-hint">{scanning ? '正在枚举设备…' : '未发现匹配设备或串口。'}</p>
      {/if}
      {#each filteredDevices as item (item.Key)}
        {@const active = item.Key === device?.Key}
        {@const mode = active ? device?.Mode : item.Mode}
        <button
          class="device-item"
          class:selected={item.Key === selectedKey}
          aria-pressed={item.Key === selectedKey}
          disabled={!!device || busy}
          title={device && !active ? '请先断开当前连接再切换设备' : undefined}
          onclick={() => { selectedKey = item.Key; baud = 0; }}
        >
          <span class="device-label">
            <strong>{item.Product === 'slam' ? 'SLAM' : 'USBHost'}</strong>
            {#if baudProbe && !baudProbe.done && baudProbe.key === item.Key}
              <span class="badge badge-info">匹配波特率</span>
            {:else}
              <span class="badge" class:app-mode={mode === 'app'} class:boot-mode={mode === 'boot'}>
                {!active && item.Port ? '待探测' : modeName(mode)}
              </span>
            {/if}
          </span>
          <span class="device-path mono">{item.Port || item.SerialNumber || item.Name}</span>
          {#if active && device}
            <span class="subtle mono">
              {device.SerialNumber || '未产测'} · {device.BaudRate ? `${device.BaudRate} 8N1` : 'USB Bulk'}
            </span>
          {/if}
        </button>
      {/each}
    </div>
    <div class="connection">
      {#if !device && selected?.Port}
        <label for="baud">波特率（0 为自动匹配）</label>
        <input id="baud" class="mono" type="number" min="0" max="2147483647" step="1" bind:value={baud} disabled={busy} />
      {/if}
      {#if device}
        <button onclick={() => perform(Service.Disconnect)} disabled={busy}>断开连接</button>
      {:else}
        <button
          class="primary"
          onclick={() => connect(false)}
          disabled={!selected || busy || scanning || (!!selected.Port && (!Number.isInteger(baud) || (baud ?? 0) < 0 || (baud ?? 0) > 2147483647))}
          title={!selected ? '请先在左侧列表选择设备或串口' : (selected.Port && (!Number.isInteger(baud) || (baud ?? 0) < 0 || (baud ?? 0) > 2147483647)) ? '波特率必须为 0 或有效正整数' : undefined}
        >连接设备</button>
        {#if selected?.Port}
          <button onclick={() => connect(true)} disabled={busy || scanning}>捕获 Boot 窗口 (115200)</button>
        {/if}
        <p class="rail-hint">{selected?.Port ? '捕获时请重新上电或按复位键（300 ms 窗口）。' : '选择设备或串口后连接。'}</p>
      {/if}
    </div>
  </aside>

  <main>
    <nav class="tabs" aria-label="设备功能">
      {#each showPages as item (item.id)}
        {@const rules = device?.Features?.filter(f => f.page === item.id) ?? []}
        {@const modeGated = rules.length > 0 && rules.every(f => f.mode && f.mode !== device?.Mode)}
        {@const capable = device?.Available?.some(f => f.page === item.id)}
        <button
          class:current={tab.id === item.id}
          class:gated={modeGated || (rules.length > 0 && !capable)}
          aria-current={tab.id === item.id ? 'page' : undefined}
          onclick={() => {
            page = item.id;
            if (item.id !== 'debug') debugInitialSubtab = '';
          }}
        >
          {item.title}{#if modeGated}<span class="tab-mark" title="需要切换运行模式">↔</span>{/if}
        </button>
      {/each}
    </nav>

    <div class="body-scroll" bind:this={bodyScroll}>
      {#if error}
        <div role="alert" class="notice error-panel">
          <span>{error}</span>
          <button class="small-btn" onclick={() => { error = ''; }}>关闭</button>
        </div>
      {/if}
      {#if warning}
        <div role="status" class="notice warn-panel">部分设备可能未列出：{warning}</div>
      {/if}
      {#if exportMessage}
        <div role="status" class="notice ok-panel">
          <span>{exportMessage}</span>
          <button class="small-btn" onclick={() => { exportMessage = ''; }}>关闭</button>
        </div>
      {/if}
      {#if snapshot.ReceiveError}
        <div role="alert" class="notice error-panel">
          <span>设备被动接收中断：{snapshot.ReceiveError}</span>
          <button class="small-btn" disabled={busy} onclick={() => perform(Service.ResumeReceive)}>恢复接收</button>
        </div>
      {/if}
      {#if baudProbe && !baudProbe.done}
        <BaudProbePanel probe={baudProbe} />
      {/if}
      {#if blocked && tab.id !== 'upgrade'}
        <div class="notice warn-panel">
          <span>{snapshot.Upgrade.Status === 'unknown' ? '升级 COMMIT 结果未知，请核对' : '设备升级待核对'}</span>
          <button class="small-btn" onclick={() => { page = 'upgrade'; }}>前往固件升级</button>
        </div>
      {/if}

      <div class="page-heading">
        <h1>{tab.title}</h1>
        {#if tab.id === 'info' && device}
          <button class="small-btn" onclick={() => perform(Service.RefreshInfo)} disabled={busy}>刷新信息</button>
        {/if}
      </div>

      {#if tab.id === 'upgrade' && (device || snapshot.Upgrade.Status)}
        {#key `${device?.Key ?? ''}:${snapshot.Upgrade.Serial}:${device?.SerialNumber ?? ''}`}
          <UpgradePanel
            state={snapshot}
            {busy}
            choose={() => perform(Service.ChooseFirmware)}
            install={() => perform(Service.Install)}
            cancel={() => Service.CancelUpgrade().catch(reason => { error = failure(reason); })}
            verify={() => perform(Service.VerifyUpgrade)}
            clearGuard={serial => perform(() => Service.ClearUpgradeGuard(serial))}
            toApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))}
          />
        {/key}
      {:else if !device}
        <section class="panel welcome">
          <h3>{devices.length > 0 ? '尚未连接设备' : '未检测到已连接设备'}</h3>
          <p class="muted">
            {devices.length > 0
              ? `左侧已扫描到 ${devices.length} 个设备或串口，请在左侧列表选择目标并点击「连接设备」。`
              : '在左侧选择 USB 设备或串口，然后点击连接。'}
          </p>
          <div class="connection-help">
            <div>
              <strong>SLAM <span class="mono muted">USB 0xCAFE</span></strong>
              <p>检查 USB 线连接与供电。Windows 确认 WinUSB 驱动，Linux 确认 udev 规则允许访问 VID 0xCAFE。</p>
            </div>
            <div>
              <strong>USBHost <span class="mono muted">RS232 / UART</span></strong>
              <p>检查 USB 转 RS232 适配器与 TX/RX 交叉接线，确认端口未被其他串口工具占用。</p>
            </div>
          </div>
          <div class="actions">
            <button class="primary" onclick={scan} disabled={scanning || busy}>重新扫描设备</button>
          </div>
        </section>
      {:else if tab.id === 'info'}
        <DeviceInfo state={snapshot} />
      {:else if tab.id === 'slots'}
        <SlotInfoPanel
          state={snapshot}
          {busy}
          loading={loadingSlots}
          onrefresh={readSlots}
          ontoBootAndRead={switchToBootAndReadSlots}
          ongoUpgrade={() => { page = 'upgrade'; }}
        />
      {:else if tab.id === 'production'}
        <ProvisionPanel
          state={snapshot}
          {busy}
          onprovision={provision}
          onrefresh={() => perform(Service.RefreshInfo)}
          ontoBoot={() => perform(() => Service.SwitchMode(Mode.ModeBoot))}
        />
      {:else if tab.id === 'admin'}
        <AdminPanel
          state={snapshot}
          {busy}
          onchallenge={() => perform(Service.RequestAdminChallenge)}
          onchooseKey={() => perform(Service.ChooseAdminKey)}
          onclearKey={() => perform(Service.ClearAdminKey)}
          onauthKey={() => perform(Service.AuthenticateAdminWithKey)}
          onauthSig={sigHex => perform(() => Service.AuthenticateAdminWithSignature(sigHex))}
          onerase={confirmSerial => perform(() => Service.FactoryErase(confirmSerial))}
          ontoBoot={() => perform(() => Service.SwitchMode(Mode.ModeBoot))}
        />
      {:else if tab.id === 'debug'}
        <DebugPanel
          state={snapshot}
          {logs}
          {dropped}
          {busy}
          {exporting}
          initialSubtab={debugInitialSubtab}
          onrefreshState={refresh}
          onclearLogs={clearLogs}
          onexportLogs={exportLogs}
          ontoApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))}
          onerror={msg => { error = msg; }}
        />
      {:else if tab.id === 'rtcm'}
        <RtcmPanel
          state={snapshot}
          {busy}
          onopenLinkTab={() => { debugInitialSubtab = 'link'; page = 'debug'; }}
          ontoApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))}
          onerror={msg => { error = msg; }}
        />
      {/if}
    </div>

    <footer class="statusbar">
      <div class="statusbar-group">
        {#if device}
          <span class="mono">FWUP caps: 0x{device.FWUP.Capabilities.toString(16).toUpperCase().padStart(2, '0')}</span>
          {#if device.Mode === 'app'}
            <span class="mono">DBG1 caps: 0x{device.DBG1.Capabilities.toString(16).toUpperCase().padStart(3, '0')}</span>
          {/if}
          {#if snapshot.Debug.HasDeviceUptime}
            <span class="mono">Uptime: {formatUptime(snapshot.Debug.DeviceUptimeMs)}</span>
          {/if}
        {:else}
          <span>就绪 · 快捷键：F5 扫描 · Ctrl+1..7 切页 · Ctrl+T 切主题</span>
        {/if}
      </div>
      <div class="statusbar-group">
        {#if snapshot.Debug.HasFirmwareDropped}
          <span class:warn={snapshot.Debug.FirmwareEventsDroppedSinceConnect > 0} class="mono">
            本次连接丢弃 {snapshot.Debug.FirmwareEventsDroppedSinceConnect}
            <small class="muted">开机累计 {snapshot.Debug.FirmwareEventsDropped}</small>
          </span>
        {/if}
        {#if snapshot.Debug.Unlocked}
          <span class="ok">维护模式已解锁</span>
        {/if}
      </div>
    </footer>
  </main>

  <LogPanel
    entries={logs}
    {dropped}
    firmwareDropped={snapshot.Debug.FirmwareEventsDropped}
    firmwareDroppedSinceConnect={snapshot.Debug.FirmwareEventsDroppedSinceConnect}
    hasFirmwareDropped={snapshot.Debug.HasFirmwareDropped}
    supported={appLogs}
    {exporting}
    open={logsOpen}
    oncollapse={() => setLogsOpen(false)}
    onclear={clearLogs}
    onexport={exportLogs}
  />
</div>
