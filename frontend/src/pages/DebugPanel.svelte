<script lang="ts">
  import { onMount } from 'svelte';
  import * as Service from '../../bindings/devicetool/app/service';
  import type { LogEntry, State } from '../../bindings/devicetool/app/models';
  import type { ConfigEntry } from '../../bindings/devicetool/core/protocol/dbg1/models';
  import { runDebugFirstLoad } from '../debugInit';
  import { failure, hasFeature } from '../display';
  import { t, translateMessage } from '../i18n';
  import { speakerModeNotice, type ExtSpeakerTelemetryView } from '../products/extspeaker/types';
  import { resolveDebugSubtabs } from '../shell/pageRegistry';
  import Icon from '../shell/Icon.svelte';
  import DebugToolbar from './DebugToolbar.svelte';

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

  const device = $derived(snapshot.Device);
  const tel = $derived(snapshot.Telemetry);
  const speakerConfigMode = $derived(device?.Candidate.Product === 'extspeaker'
    ? speakerModeNotice((tel?.Product as ExtSpeakerTelemetryView | null)?.Speaker?.Mode)
    : undefined);
  const dbg = $derived(snapshot.Debug);
  const telemetryCapability = 1 << 0;
  const canTelemetry = $derived(((device?.DBG1.Capabilities ?? 0) & telemetryCapability) !== 0);
  const canConfig = $derived(hasFeature(device, 'config'));
  const subtabs = $derived(resolveDebugSubtabs(device?.Candidate.Product, device?.Features ?? null, device?.Available ?? null));

  let activeSubtab = $state('');
  let consumedInitialSubtab = $state('');
  let nowMs = $state(Date.now());
  let configEntries = $state<ConfigEntry[]>([]);
  let loadingConfig = $state(false);
  let subtabData = $state<Record<string, unknown>>({});
  let loadingSubtab = $state('');
  const busy = $derived(deviceBusy || initializing || loadingConfig || !!loadingSubtab);

  const remainingUnlockSec = $derived.by(() => {
    if (!dbg.Unlocked || !dbg.UnlockExpiresAtUnixMs) return 0;
    return Math.max(0, Math.ceil((dbg.UnlockExpiresAtUnixMs - nowMs) / 1000));
  });
  const effectivelyUnlocked = $derived(dbg.Unlocked && remainingUnlockSec > 0);
  $effect(() => {
    if (initialSubtab && initialSubtab !== consumedInitialSubtab && subtabs.some(t => t.id === initialSubtab)) {
      consumedInitialSubtab = initialSubtab;
      activeSubtab = initialSubtab;
    } else if (!subtabs.some(t => t.id === activeSubtab)) {
      activeSubtab = subtabs[0]?.id ?? '';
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

  async function debugReboot() {
    await runAction(() => Service.DebugReboot());
  }

  async function loadSubtab(tab: (typeof subtabs)[number]) {
    if (!tab.load || !hasFeature(device, tab.load.feature)) return;
    loadingSubtab = tab.id;
    try {
      subtabData[tab.id] = await tab.load.fetch();
    } catch (reason) {
      onerror(failure(reason));
    } finally {
      loadingSubtab = '';
    }
  }

  onMount(() => {
    const clock = setInterval(() => { nowMs = Date.now(); }, 1000);
    let mounted = true;
    if (device?.Mode === 'app' && !device.DebugError) {
      initializing = true;
      void runDebugFirstLoad([
        canTelemetry && !tel ? fetchTelemetry : undefined,
        ...subtabs.filter(tab => tab.load).map(tab => () => loadSubtab(tab)),
        canConfig ? loadConfig : undefined,
      ], () => mounted).finally(() => {
        if (mounted) initializing = false;
      });
    }
    return () => {
      mounted = false;
      clearInterval(clock);
    };
  });
</script>

{#if !device}
  <section class="panel"><p class="muted">{$t('debugConnectFirst')}</p></section>
{:else if device.Mode !== 'app'}
  <section class="panel placeholder">
    <h3>{$t('debugAppOnly')}</h3>
    <p class="muted">{$t('debugRecoveryNoDebug')}</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? $t('debugRecoveryNoReboot') : !device.SerialNumber ? $t('debugRecoveryRebootManual') : undefined}
        onclick={ontoApp}
      >{$t('debugRebootToApp')}</button>
    </div>
  </section>
{:else if device.DebugError}
  <section class="panel error-panel">
    <h3>{$t('debugChannelUnavailable')}</h3>
    <p>{translateMessage(device.DebugError, $t)}</p>
    <p class="subtle" style="margin-top: 6px;">{$t('debugFwupAvailable')}</p>
  </section>
{:else}
  <DebugToolbar
    state={snapshot}
    {busy}
    unlocked={effectivelyUnlocked}
    {canTelemetry}
    {remainingUnlockSec}
    onfetchTelemetry={fetchTelemetry}
    onaction={runAction}
    onreboot={debugReboot}
  />

  <!-- 三级分段子页导航 -->
  <div class="subtabs" role="tablist" aria-label={$t('debugTabList')}>
    {#each subtabs as tab (tab.id)}
      <button
        role="tab"
        aria-selected={activeSubtab === tab.id}
        class:active={activeSubtab === tab.id}
        disabled={!tab.enabled}
        title={!tab.enabled ? $t('debugTabUnavailable') : undefined}
        onclick={e => {
          activeSubtab = tab.id;
          const scroller = e.currentTarget.closest('.body-scroll');
          if (scroller && scroller.scrollTop > 0) scroller.scrollTop = 0;
          if (busy) return;
          if (tab.id === 'config' && configEntries.length === 0) void loadConfig();
          if (tab.load && subtabData[tab.id] === undefined && !loadingSubtab) void loadSubtab(tab);
        }}
      >{$t(tab.title)}</button>
    {/each}
  </div>

  {#each subtabs as tab (tab.id)}
    {#if activeSubtab === tab.id || tab.keepMounted}
      <div style:display={activeSubtab === tab.id ? 'contents' : 'none'}>
        {#if tab.id === 'config' && speakerConfigMode}
          <div class="notice warn-panel" role="status">
            <Icon name="warn" size={20} />
            <span>{$t(speakerConfigMode)}</span>
          </div>
        {/if}
        <tab.component
          state={snapshot}
          {busy}
          unlocked={effectivelyUnlocked}
          {onerror}
          onaction={runAction}
          onfetchTelemetry={fetchTelemetry}
          onreloadConfig={loadConfig}
          onreboot={debugReboot}
          {configEntries}
          {loadingConfig}
          {logs}
          {dropped}
          {exporting}
          {onclearLogs}
          {onexportLogs}
          data={subtabData[tab.id]}
          loading={loadingSubtab === tab.id}
          onreload={() => loadSubtab(tab)}
        />
      </div>
    {/if}
  {/each}
{/if}
