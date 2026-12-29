<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { DevicetoolChanged, SerialBaudProbe } from '../../bindings/events';
  import * as Service from '../../bindings/devicetool/app/service';
  import { UpdateStatus, UpgradeStep, type Candidate, type IdentityProvisionResult, type LogEntry, type ProvisionResult, type SerialBaudProbeEvent, type State } from '../../bindings/devicetool/app/models';
  import { Mode, type Descriptor } from '../../bindings/devicetool/core/product/models';
  import { InstallStage } from '../../bindings/devicetool/core/session/models';
  import AdminPanel from '../pages/AdminPanel.svelte';
  import BaudProbePanel from './BaudProbePanel.svelte';
  import DebugPanel from '../pages/DebugPanel.svelte';
  import DeviceInfo from '../pages/DeviceInfo.svelte';
  import Icon from './Icon.svelte';
  import LogPanel from './LogPanel.svelte';
  import ProvisionPanel from '../pages/ProvisionPanel.svelte';
  import SlotInfoPanel from '../pages/SlotInfoPanel.svelte';
  import UpgradePanel from '../pages/UpgradePanel.svelte';
  import { failure, formatUptime, modeName } from '../display';
  import { locale, setLocale, t, translateMessage } from '../i18n';

  import BlankFlashPanel from './BlankFlashPanel.svelte';
  import UpdateDialog from './UpdateDialog.svelte';
  import { blankFlashProducts } from './blankFlash';
  import { connectionHelp } from './connectionHelp';
  import { staleListToken } from './deviceList';
  import { hideRingAfterPointer } from './focusRing';
  import { resolvePages } from './pageRegistry';

  type ThemePref = 'dark' | 'light' | 'system';

  const empty: State = {
    Device: null, Info: null, Config: null, ProductIdentity: null, Firmware: null, Slots: null,
    SlotsError: '', InfoError: '', ConfigError: '', ProductIdentityError: '', FirmwareError: '',
    Busy: '', CanCancel: false, ReceiveError: '', LogStreaming: false,
    Admin: { ChallengeHex: '', Authenticated: false, KeyFileName: '', KeyFingerprint: '' },
    Debug: {
      TelemetryStreaming: false, LogStreaming: false, StreamPeriodMs: 1000,
      Unlocked: false, UnlockExpiresAtUnixMs: 0, DeviceUptimeMs: 0, HasDeviceUptime: false,
      FirmwareEventsDropped: 0, FirmwareEventsDroppedSinceConnect: 0, HasFirmwareDropped: false,
    },
    Telemetry: null, Image: null,
    Upgrade: {
      Status: '', Stage: InstallStage.$zero, Step: UpgradeStep.$zero, StartedInApp: false, DirectFlash: false, OTA: false, Product: '',
      Message: '', Serial: '', Before: '', Target: '', Observed: '', Sent: 0, Total: 0, StartedAtMs: 0, Logs: null,
    },
    Update: { Supported: false, Current: '', Status: UpdateStatus.UpdateIdle, Version: '', URL: '', Error: '', Written: 0, Total: 0 },
    DevicesRevision: 0,
  };
  let snapshot = $state.raw<State>(empty);
  let products = $state.raw(new Map<string, Descriptor>());
  let devices = $state.raw<Candidate[]>([]);
  let logs = $state.raw<LogEntry[]>([]);
  let dropped = $state(0);
  let selectedKey = $state('');
  let filterKind = $state<'all' | 'usb' | 'serial'>('all');
  let page = $state('info');
  let baud = $state<number | undefined>(0);
  let scanning = $state(false);
  let acting = $state(false);
  let loadingSlots = $state(false);
  let exporting = $state(false);
  let confirmingTopSwitch = $state(false);
  let updateOpen = $state(false);
  let blankKey = $state('');
  let error = $state('');
  let warning = $state('');
  let logsExported = $state(false);
  const LOGS_PREF_KEY = 'devicetool-logs-open';
  const REFRESH_INTERVAL_MS = 150;
  const LOG_LIMIT = 1000;

  const initialTheme = document.documentElement.dataset.themePreference;
  const savedLogs = localStorage.getItem(LOGS_PREF_KEY);
  const themeMedia = window.matchMedia('(prefers-color-scheme: dark)');
  const narrowMedia = window.matchMedia('(max-width: 1140px)');
  let themePref = $state<ThemePref>(initialTheme === 'dark' || initialTheme === 'light' ? initialTheme : 'system');
  let systemDark = $state(themeMedia.matches);
  let logsUserPref = $state(savedLogs === 'true' ? true : savedLogs === 'false' ? false : null);
  let narrowViewport = $state(narrowMedia.matches);
  let baudProbe = $state.raw<SerialBaudProbeEvent | null>(null);
  let pendingProbe: SerialBaudProbeEvent | undefined;
  let probeFrame: number | undefined;
  let refreshJob: Promise<void> | undefined;
  let queuedRefresh: Promise<void> | undefined;
  let refreshTimer: number | undefined;
  let refreshPending = false;
  let nextEventRefreshAt = 0;
  let logGeneration = 0;
  let rescannedFor = '';
  let scannedRevision = 0;
  let mounted = false;
  let bodyScroll = $state<HTMLDivElement>();
  let logToggle: HTMLButtonElement;
  let confirmDialog = $state<HTMLDialogElement>();
  let visitedForKey = $state('');
  let visitedPages = $state<Record<string, boolean>>({});

  const device = $derived(snapshot.Device);
  const filteredDevices = $derived(
    devices.filter(item => filterKind === 'all' || (filterKind === 'usb' ? !item.Port : !!item.Port)),
  );
  const selected = $derived(devices.find(item => item.Key === selectedKey));
  const busy = $derived(acting || !!snapshot.Busy);
  const updateWaiting = $derived(snapshot.Update.Status === UpdateStatus.UpdateAvailable || snapshot.Update.Status === UpdateStatus.UpdateReady);
  const updateLabel = $derived(updateWaiting ? $t('updateFound', { version: snapshot.Update.Version }) : $t('updateTitle'));
  const blocked = $derived(['unknown', 'pending', 'submitted'].includes(snapshot.Upgrade.Status));
  const appLogs = $derived(snapshot.LogStreaming && !snapshot.ReceiveError);
  const pageSignature = $derived.by(() => {
    const product = device?.Candidate.Product ?? '';
    const features = device?.Features;
    if (!features?.length) return product;
    return `${product}|${features.map(f => f.page).join(',')}`;
  });
  const showPages = $derived.by(() => {
    void pageSignature;
    return resolvePages(
      untrack(() => device?.Candidate.Product),
      untrack(() => device?.Features),
    );
  });
  const upgradeTransport = $derived(products.get(snapshot.Upgrade.Product)?.transport ?? device?.Descriptor.transport);
  const tab = $derived(showPages.find(item => item.id === page) ?? showPages[0]);
  const tabID = $derived(tab.id);
  const deviceKey = $derived(device?.Key ?? '');
  const sessionStatus = $derived(snapshot.Busy ? 'busy' : device?.Mode ?? 'offline');
  const blankProducts = $derived(blankFlashProducts(selected, [...products.values()]));
  // 只对打开时选中的串口有效，换选其他串口后须重新进入。
  const blankOpen = $derived(!device && !!blankKey && blankKey === selectedKey && blankProducts.length > 0
    && snapshot.Upgrade.Status !== 'installing' && !blocked);
  const probingKey = $derived(baudProbe?.key);
  const effectiveTheme = $derived<'dark' | 'light'>(
    themePref === 'system' ? (systemDark ? 'dark' : 'light') : themePref,
  );
  const logsOpen = $derived(logsUserPref !== null ? logsUserPref : !narrowViewport);
  const nextQuickMode = $derived(device?.Mode === 'app' ? Mode.ModeBoot : Mode.ModeApp);

  $effect(() => {
    document.documentElement.dataset.theme = effectiveTheme;
  });

  $effect(() => {
    if (!confirmDialog) return;
    if (confirmingTopSwitch && !confirmDialog.open) {
      confirmDialog.showModal();
      confirmDialog.querySelector<HTMLButtonElement>('.dialog-cancel')?.focus();
    } else if (!confirmingTopSwitch && confirmDialog.open) {
      confirmDialog.close();
    } else {
      return;
    }
    hideRingAfterPointer();
  });

  $effect(() => {
    document.documentElement.lang = $locale;
    document.title = $t('shellTitle');
    void Service.SetLocale($locale).catch(reason => { error = failure(reason); });
  });

  // 切换主功能页签时将内容区滚动条复位到顶部，并记录已访问页以便保活切换。
  $effect(() => {
    const currentTab = tabID;
    const key = deviceKey;
    if (bodyScroll && bodyScroll.scrollTop > 0) bodyScroll.scrollTop = 0;
    untrack(() => {
      if (key !== visitedForKey) {
        visitedForKey = key;
        visitedPages = { [currentTab]: true };
      } else if (!visitedPages[currentTab]) {
        visitedPages = { ...visitedPages, [currentTab]: true };
      }
    });
  });

  // 设备插拔，或重连后设备的标识、模式改变时自动重扫。操作期间不扫，结束后补上。
  // 同一状态只扫一次，避免扫不到时反复重试。
  const staleList = $derived(staleListToken(device, devices));
  $effect(() => {
    const plugged = snapshot.DevicesRevision !== scannedRevision;
    if (!staleList) rescannedFor = '';
    if (busy || scanning || (!plugged && rescannedFor === staleList)) return;
    rescannedFor = staleList;
    void untrack(() => scan(true));
  });

  function isPageMounted(id: string): boolean {
    return tabID === id || (visitedForKey === deviceKey && !!visitedPages[id]);
  }

  function reportRefreshError(reason: unknown) {
    if (mounted) error = failure(reason);
  }

  function scheduleRefresh() {
    refreshPending = true;
    if (refreshTimer !== undefined || refreshJob || queuedRefresh) return;
    const delay = Math.max(0, Math.ceil(nextEventRefreshAt - performance.now()));
    refreshTimer = window.setTimeout(() => {
      refreshTimer = undefined;
      void refresh().catch(reportRefreshError);
    }, delay);
  }

  function readState(): Promise<void> {
    if (!mounted) return Promise.resolve();
    window.clearTimeout(refreshTimer);
    refreshTimer = undefined;
    refreshPending = false;
    nextEventRefreshAt = performance.now() + REFRESH_INTERVAL_MS;
    const after = logs.at(-1)?.Sequence ?? 0;
    const generation = logGeneration;
    refreshJob = (async () => {
      const [stateResult, logResult] = await Promise.allSettled([Service.Snapshot(), Service.ReadLogs(after)]);
      if (!mounted) return;
      if (stateResult.status === 'rejected') throw stateResult.reason;
      if (logResult.status === 'rejected') throw logResult.reason;
      snapshot = stateResult.value;
      if (snapshot.Device) selectedKey = snapshot.Device.Key;
      if (generation !== logGeneration) return;
      const batch = logResult.value;
      if (batch.Entries?.length) {
        const keep = LOG_LIMIT - batch.Entries.length;
        const next = keep > 0 ? logs.slice(-keep) : batch.Entries.slice(-LOG_LIMIT);
        if (keep > 0) next.push(...batch.Entries);
        logs = next;
      }
      dropped = batch.Dropped;
    })().finally(() => {
      refreshJob = undefined;
      if (mounted && refreshPending) scheduleRefresh();
    });
    return refreshJob;
  }

  function refresh(): Promise<void> {
    if (queuedRefresh) return queuedRefresh;
    if (!refreshJob) return readState();
    // 操作完成后的主动刷新需要读取当前在途请求之后的状态。
    const readQueuedState = () => {
      queuedRefresh = undefined;
      return readState();
    };
    queuedRefresh = refreshJob.then(readQueuedState, readQueuedState);
    return queuedRefresh;
  }

  function clearProbe() {
    if (probeFrame !== undefined) cancelAnimationFrame(probeFrame);
    probeFrame = undefined;
    pendingProbe = undefined;
    baudProbe = null;
  }

  function updateProbe(payload: SerialBaudProbeEvent | undefined) {
    if (!payload || payload.done) {
      clearProbe();
      return;
    }
    pendingProbe = payload;
    if (probeFrame !== undefined) return;
    probeFrame = requestAnimationFrame(() => {
      probeFrame = undefined;
      baudProbe = pendingProbe ?? null;
      pendingProbe = undefined;
    });
  }

  async function scan(keepError = false) {
    scanning = true;
    scannedRevision = snapshot.DevicesRevision;
    if (!keepError) error = '';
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
      clearProbe();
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

  async function provisionIdentity(serial: string, hwVersion: string, partNumber: string): Promise<IdentityProvisionResult | undefined> {
    return perform(() => Service.ProvisionIdentity(serial, hwVersion, partNumber));
  }

  async function clearLogs() {
    await perform(async () => {
      await Service.ClearLogs();
      // 丢弃清空前已经发出、随后才返回的日志读取。
      logGeneration++;
      logs = [];
      dropped = 0;
    });
  }

  async function exportLogs() {
    exporting = true;
    error = '';
    logsExported = false;
    try {
      logsExported = await Service.ExportLogs();
    } catch (reason) {
      error = failure(reason);
    } finally {
      exporting = false;
    }
  }

  function cycleTheme() {
    const order: ThemePref[] = ['dark', 'light', 'system'];
    themePref = order[(order.indexOf(themePref) + 1) % order.length];
    document.documentElement.dataset.themePreference = themePref;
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
    if (pref === 'dark') return $t('shellDark');
    if (pref === 'light') return $t('shellLight');
    return $t(systemDark ? 'shellSystemDark' : 'shellSystemLight');
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'F5') {
      event.preventDefault();
      if (!scanning && !busy) void scan();
    } else if (event.ctrlKey && !event.shiftKey && !event.altKey) {
      if (event.key.toLowerCase() === 't') {
        event.preventDefault();
        cycleTheme();
      } else if (event.key >= '1' && event.key <= '9') {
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
    const onMedia = (ev: MediaQueryListEvent) => { systemDark = ev.matches; };
    themeMedia.addEventListener('change', onMedia);

    const onNarrow = (ev: MediaQueryListEvent) => { narrowViewport = ev.matches; };
    narrowMedia.addEventListener('change', onNarrow);

    const off = Events.On(DevicetoolChanged, scheduleRefresh);
    const offProbe = Events.On(SerialBaudProbe, ev => updateProbe(ev.data));
    window.addEventListener('keydown', handleKeydown);
    void refresh().catch(reportRefreshError);
    void Service.Products().then(descriptors => {
      if (mounted) products = new Map((descriptors ?? []).map(descriptor => [descriptor.id, descriptor]));
    }).catch(reason => { error = failure(reason); });
    void scan();
    return () => {
      mounted = false;
      off();
      offProbe();
      window.clearTimeout(refreshTimer);
      clearProbe();
      themeMedia.removeEventListener('change', onMedia);
      narrowMedia.removeEventListener('change', onNarrow);
      window.removeEventListener('keydown', handleKeydown);
    };
  });
</script>

<header class="topbar">
  <div class="identity">
    <span class="brand-mark" aria-hidden="true"><Icon name="memory" size={18} /></span>
    <strong>DeviceTool</strong>
    <span class="top-divider"></span>
    <span class="muted">{$t('shellBrand')}</span>
  </div>

  <div class="session" aria-live="polite">
    {#key sessionStatus}
      {#if snapshot.Busy}
        <span class="activity-dot status-indicator"></span><span>{translateMessage(snapshot.Busy, $t)}</span>
      {:else if device}
        <span class="badge">{device.ProductName}</span>
        <span class="badge status-indicator" class:app-mode={device.Mode === 'app'} class:boot-mode={device.Mode === 'boot'}>
          <Icon name={device.Mode === 'app' ? 'check' : device.Mode === 'boot' ? 'boot' : 'dot'} size={14} />
          {modeName(device.Mode, $t)}
        </span>
        <span class="mono">{device.SerialNumber || device.Candidate.Port || device.Candidate.Name}</span>
        {#if device.BaudRate}<span class="subtle mono">{device.BaudRate}</span>{/if}
      {:else}
        <span class="offline-dot status-indicator"></span><span class="muted">{$t('shellDisconnected')}</span>
      {/if}
    {/key}
  </div>

  <div class="top-controls">
    {#if device && device.CanReboot && device.SerialNumber}
      <button class="small-btn" disabled={busy} onclick={() => { confirmingTopSwitch = true; }}>
        <Icon name="boot" size={16} />
        {$t(device.Mode === 'app' ? 'shellEnterBoot' : 'shellToApp')}
      </button>
    {/if}
    <button
      type="button"
      class="icon-btn"
      class:selected={logsOpen}
      bind:this={logToggle}
      onclick={toggleLogs}
      aria-expanded={logsOpen}
      aria-controls="log-panel"
      aria-label={$t(logsOpen ? 'shellHideLogRail' : 'shellShowLogRail')}
      title={$t(logsOpen ? 'shellHideLogRail' : 'shellShowLogRail')}
    >
      <Icon name="logs" />
    </button>
    <button
      class="icon-btn update-btn"
      class:has-update={updateWaiting}
      onclick={() => { updateOpen = true; }}
      aria-label={updateLabel}
      title={updateLabel}
    >
      <Icon name="download" />
    </button>
    <button
      class="icon-btn"
      onclick={cycleTheme}
      aria-label={$t('shellChangeTheme')}
      title={`${themeLabel(themePref)} · ${$t('shellChangeTheme')}`}
    >
      <Icon name={effectiveTheme === 'dark' ? 'light' : 'dark'} />
    </button>
    <select class="small-btn" aria-label={$t('shellLanguage')} value={$locale}
      onchange={event => setLocale(event.currentTarget.value === 'en' ? 'en' : 'zh-CN')}>
      <option value="zh-CN" lang="zh-CN">简体中文</option>
      <option value="en" lang="en">English</option>
    </select>
  </div>
</header>

<div class="workspace" class:logs-collapsed={!logsOpen}>
  <aside class="devices" aria-label={$t('shellDevices')}>
    <div class="rail-header">
      <h2>{$t('shellDevices')}</h2>
      <button
        class="icon-btn"
        onclick={() => scan()}
        disabled={scanning || busy}
        title={$t('shellScanHint')}
        aria-label={$t(scanning ? 'shellScanning' : 'shellScan')}
        aria-busy={scanning}
      >
        <Icon name="refresh" />
      </button>
    </div>
    <div class="rail-filter" role="group" aria-label={$t('shellFilter')}>
      <button class:active={filterKind === 'all'} aria-pressed={filterKind === 'all'} onclick={() => { filterKind = 'all'; }}>{$t('shellAllCount', { count: devices.length })}</button>
      <button class:active={filterKind === 'usb'} aria-pressed={filterKind === 'usb'} onclick={() => { filterKind = 'usb'; }}>USB</button>
      <button class:active={filterKind === 'serial'} aria-pressed={filterKind === 'serial'} onclick={() => { filterKind = 'serial'; }}>{$t('shellSerial')}</button>
    </div>
    <div class="device-list">
      {#if filteredDevices.length === 0}
        <p class="rail-hint">{$t(scanning ? 'shellEnumerating' : 'shellNoCandidates')}</p>
      {/if}
      {#each filteredDevices as item (item.Key)}
        {@const active = item.Key === device?.Key}
        {@const mode = active ? device?.Mode : item.Mode}
        {@const productID = active && device ? device.Candidate.Product : item.Product}
        <button
          class="device-item"
          class:selected={item.Key === selectedKey}
          aria-pressed={item.Key === selectedKey}
          disabled={!!device || busy}
          title={device && !active ? $t('shellDisconnectFirst') : undefined}
          onclick={() => { selectedKey = item.Key; baud = 0; }}
        >
          <span class="device-label">
            <strong>
              <Icon name={item.Port ? 'cable' : 'usb'} size={18} />
              {productID ? (active ? device?.ProductName : products.get(productID)?.name) ?? productID : item.Port ? $t('shellSerial') : 'USB'}
            </strong>
            {#if probingKey === item.Key}
              <span class="badge badge-info status-indicator">
                <Icon name="dot" size={14} />
                {$t('shellMatchingBaud')}
              </span>
            {:else}
              <span class="badge" class:app-mode={mode === 'app'} class:boot-mode={mode === 'boot'}>
                <Icon name={mode === 'app' ? 'check' : mode === 'boot' ? 'boot' : 'dot'} size={14} />
                {!active && item.Port ? $t('shellAwaitingProbe') : modeName(mode, $t)}
              </span>
            {/if}
          </span>
          <span class="device-path mono">{item.Port || item.SerialNumber || item.Name}</span>
          {#if active && device}
            <span class="subtle mono">
              {device.SerialNumber || $t('shellUnprovisioned')} · {device.BaudRate ? `${device.BaudRate} 8N1` : 'USB Bulk'}
            </span>
          {/if}
        </button>
      {/each}
    </div>
    <div class="connection">
      {#if !device && selected?.Port}
        <label for="baud">{$t('shellBaudInput')}</label>
        <input id="baud" class="mono" type="number" min="0" max="2147483647" step="1" bind:value={baud} disabled={busy} />
      {/if}
      {#if device}
        <button onclick={() => perform(Service.Disconnect)} disabled={busy}>
          <Icon name="close" size={16} />
          {$t('shellDisconnect')}
        </button>
      {:else}
        <button
          class="primary"
          onclick={() => connect(false)}
          disabled={!selected || busy || scanning || (!!selected.Port && (!Number.isInteger(baud) || (baud ?? 0) < 0 || (baud ?? 0) > 2147483647))}
          title={!selected ? $t('shellChooseTarget') : (selected.Port && (!Number.isInteger(baud) || (baud ?? 0) < 0 || (baud ?? 0) > 2147483647)) ? $t('shellInvalidBaud') : undefined}
        >
          <Icon name="link" size={16} />
          {$t('shellConnect')}
        </button>
        {#if selected?.Port}
          <button onclick={() => connect(true)} disabled={busy || scanning}>
            <Icon name="boot" size={16} />
            {$t('shellCaptureBoot')}
          </button>
        {/if}
        <p class="rail-hint">{$t(selected?.Port ? 'shellBootHelp' : 'shellSelectHelp')}</p>
        {#if blankProducts.length > 0}
          <button onclick={() => { blankKey = selectedKey; page = 'upgrade'; }} disabled={busy || scanning || blocked}>
            <Icon name="memory" size={16} />
            {$t('blankEntry')}
          </button>
          <p class="rail-hint">{$t('blankEntryHelp')}</p>
        {/if}
      {/if}
    </div>
  </aside>

  <main>
    <nav class="tabs" aria-label={$t('shellFeatures')}>
      {#each showPages as item (item.id)}
        {@const rules = device?.Features?.filter(f => f.page === item.id) ?? []}
        {@const modeGated = rules.length > 0 && rules.every(f => f.mode && f.mode !== device?.Mode)}
        {@const capable = device?.Available?.some(f => f.page === item.id)}
        <button
          class:current={tab.id === item.id}
          class:gated={modeGated || (rules.length > 0 && !capable)}
          aria-current={tab.id === item.id ? 'page' : undefined}
          onclick={() => { page = item.id; }}
        >
          {#if item.icon}<Icon name={item.icon} size={16} />{/if}
          {$t(item.title)}{#if modeGated}<span class="tab-mark" title={$t('shellRequiresMode')}><Icon name="swap" size={16} /></span>{/if}
        </button>
      {/each}
    </nav>

    <div class="body-scroll" bind:this={bodyScroll}>
      {#if error}
        <div role="alert" class="notice error-panel">
          <Icon name="error" size={20} />
          <span>{translateMessage(error, $t)}</span>
          <button class="small-btn" onclick={() => { error = ''; }}>{$t('uiClose')}</button>
        </div>
      {/if}
      {#if warning}
        <div role="status" class="notice warn-panel">
          <Icon name="warn" size={20} />
          <span>{$t('shellPartialScan', { detail: translateMessage(warning, $t) })}</span>
        </div>
      {/if}
      {#if logsExported}
        <div role="status" class="notice ok-panel">
          <Icon name="check" size={20} />
          <span>{$t('shellExported')}</span>
          <button class="small-btn" onclick={() => { logsExported = false; }}>{$t('uiClose')}</button>
        </div>
      {/if}
      {#if snapshot.ReceiveError}
        <div role="alert" class="notice error-panel">
          <Icon name="error" size={20} />
          <span>{$t('shellReceiveFailed', { detail: translateMessage(snapshot.ReceiveError, $t) })}</span>
          <button class="small-btn" disabled={busy} onclick={() => perform(Service.ResumeReceive)}>{$t('shellResumeReceive')}</button>
        </div>
      {/if}
      {#if baudProbe}
        <BaudProbePanel probe={baudProbe} />
      {/if}
      {#if blocked && tab.id !== 'upgrade'}
        <div class="notice warn-panel">
          <Icon name="warn" size={20} />
          <span>{$t(snapshot.Upgrade.Status === 'unknown' ? 'shellCommitUnknown' : 'shellVerificationPending')}</span>
          <button class="small-btn" onclick={() => { page = 'upgrade'; }}>{$t('shellGoUpgrade')}</button>
        </div>
      {/if}

      <div class="page-content">
        <div class="page-heading">
          <h1>{#if tab.icon}<Icon name={tab.icon} size={20} />{/if}{$t(tab.title)}</h1>
          {#if tabID === 'info' && device}
            <button class="small-btn" onclick={() => perform(Service.RefreshInfo)} disabled={busy}>
              <Icon name="refresh" size={16} />
              {$t('shellRefresh')}
            </button>
          {/if}
        </div>

        {#if blankOpen && selected && tabID === 'upgrade'}
          {#key blankKey}
            <BlankFlashPanel
              port={selected.Port}
              products={blankProducts}
              image={snapshot.Image}
              {busy}
              choose={id => perform(() => Service.ChooseBlankFirmware(blankKey, id))}
              flash={(id, appOnly) => perform(() => Service.FlashBlank(blankKey, id, appOnly))}
            />
          {/key}
        {/if}

        {#if !device && !(tabID === 'upgrade' && (snapshot.Upgrade.Status || blankOpen))}
          <section class="panel welcome">
            <h3>{$t(devices.length > 0 ? 'shellChooseConnection' : 'shellNoConnectionDetected')}</h3>
            <p class="muted">
              {devices.length > 0
                ? $t('shellCandidatesFound', { count: devices.length })
                : $t('shellWelcomeHelp')}
            </p>
            <div class="connection-help">
              {#each products.values() as product (product.id)}
                {@const help = connectionHelp(product.transport)}
                <div>
                  <strong>
                    <Icon name={help.usb ? 'usb' : 'cable'} size={18} />
                    {product.name}
                    <span class="mono muted">{help.badge}</span>
                  </strong>
                  <p>{$t(help.message, { vid: help.vid })}</p>
                </div>
              {/each}
            </div>
            <div class="actions">
              <button class="primary" onclick={() => scan()} disabled={scanning || busy}>
                <Icon name="refresh" size={16} />
                {$t('shellRescan')}
              </button>
            </div>
          </section>
        {/if}

        {#if (device || snapshot.Upgrade.Status) && isPageMounted('upgrade')}
          <div class="page-pane" class:is-hidden={tabID !== 'upgrade'}>
            {#key `${device?.Key ?? ''}:${snapshot.Upgrade.Serial}:${device?.SerialNumber ?? ''}`}
              <UpgradePanel
                state={snapshot}
                {busy}
                transport={upgradeTransport}
                choose={() => perform(Service.ChooseFirmware)}
                install={() => perform(Service.Install)}
                cancel={() => Service.CancelUpgrade().catch(reason => { error = failure(reason); })}
                verify={() => perform(Service.VerifyUpgrade)}
                clearGuard={serial => perform(() => Service.ClearUpgradeGuard(serial))}
                toApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))}
              />
            {/key}
          </div>
        {/if}

        {#if device}
          {#key device.Key}
            {#each showPages as item (item.id)}
              {#if item.id !== 'upgrade' && isPageMounted(item.id)}
                <div class="page-pane" class:is-hidden={tabID !== item.id}>
                  {#if item.id === 'info'}
                    <DeviceInfo state={snapshot} />
                  {:else if item.id === 'slots'}
                    <SlotInfoPanel
                      state={snapshot}
                      {busy}
                      loading={loadingSlots}
                      onrefresh={readSlots}
                      ontoBootAndRead={switchToBootAndReadSlots}
                      ongoUpgrade={() => { page = 'upgrade'; }}
                    />
                  {:else if item.id === 'production'}
                    <ProvisionPanel
                      state={snapshot}
                      {busy}
                      onprovision={provision}
                      onprovisionIdentity={provisionIdentity}
                      onrefresh={() => perform(Service.RefreshInfo)}
                      ontoBoot={() => perform(() => Service.SwitchMode(Mode.ModeBoot))}
                    />
                  {:else if item.id === 'admin'}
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
                  {:else if item.id === 'debug'}
                    {#key `${device.Key}:${device.Mode}`}
                      <DebugPanel
                        state={snapshot}
                        {logs}
                        {dropped}
                        {busy}
                        {exporting}
                        active={tabID === 'debug'}
                        onaction={perform}
                        onclearLogs={clearLogs}
                        onexportLogs={exportLogs}
                        ontoApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))}
                        onerror={msg => { error = msg; }}
                      />
                    {/key}
                  {:else if item.component}
                    {#key device.Mode}
                      <item.component
                        state={snapshot}
                        {busy}
                        active={tabID === item.id}
                        onaction={perform}
                        onopenPage={id => { page = id; }}
                        ontoApp={() => perform(() => Service.SwitchMode(Mode.ModeApp))}
                        onerror={msg => { error = msg; }}
                      />
                    {/key}
                  {/if}
                </div>
              {/if}
            {/each}
          {/key}
        {/if}
      </div>
    </div>

    <footer class="statusbar">
      <div class="statusbar-group">
        {#if device}
          <span class="mono">{$t('infoFwupCaps')}: 0x{device.FWUP.Capabilities.toString(16).toUpperCase().padStart(2, '0')}</span>
          {#if device.Mode === 'app'}
            <span class="mono">{$t('infoDbg1Caps')}: 0x{device.DBG1.Capabilities.toString(16).toUpperCase().padStart(3, '0')}</span>
          {/if}
          {#if snapshot.Debug.HasDeviceUptime}
            <span class="mono"><Icon name="clock" size={13} />{$t('shellUptime', { uptime: formatUptime(snapshot.Debug.DeviceUptimeMs) })}</span>
          {/if}
        {:else}
          <span>{$t('shellShortcuts')}</span>
        {/if}
      </div>
      <div class="statusbar-group">
        {#if snapshot.Debug.HasFirmwareDropped}
          <span class:warn={snapshot.Debug.FirmwareEventsDroppedSinceConnect > 0} class="mono">
            {#if snapshot.Debug.FirmwareEventsDroppedSinceConnect > 0}<Icon name="warn" size={13} />{/if}
            {$t('shellDropped', { count: snapshot.Debug.FirmwareEventsDroppedSinceConnect })}
            <small class="muted">{$t('shellDroppedTotal', { count: snapshot.Debug.FirmwareEventsDropped })}</small>
          </span>
        {/if}
        {#if snapshot.Debug.Unlocked}
          <span class="ok"><Icon name="lock_open" size={13} />{$t('shellUnlocked')}</span>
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
    oncollapse={() => { setLogsOpen(false); logToggle.focus(); hideRingAfterPointer(); }}
    onclear={clearLogs}
    onexport={exportLogs}
  />
</div>

<dialog
  bind:this={confirmDialog}
  class="md-dialog"
  aria-labelledby="mode-dialog-title"
  aria-describedby="mode-dialog-desc"
  oncancel={event => { event.preventDefault(); confirmingTopSwitch = false; }}
  onclose={() => { confirmingTopSwitch = false; }}
>
  <span class="dialog-icon" aria-hidden="true"><Icon name="boot" size={24} /></span>
  <h2 id="mode-dialog-title">{$t('shellConfirmMode', { mode: modeName(nextQuickMode, $t) })}</h2>
  <p id="mode-dialog-desc">{$t('shellConfirmModeDesc')}</p>
  <div class="dialog-actions">
    <button type="button" class="dialog-cancel" onclick={() => { confirmingTopSwitch = false; }}>{$t('uiCancel')}</button>
    <button
      type="button"
      class="primary"
      disabled={busy}
      onclick={() => { confirmingTopSwitch = false; void perform(() => Service.SwitchMode(nextQuickMode)); }}
    >{$t(nextQuickMode === Mode.ModeBoot ? 'shellEnterBoot' : 'shellToApp')}</button>
  </div>
</dialog>

<UpdateDialog update={snapshot.Update} bind:open={updateOpen} {busy} />
