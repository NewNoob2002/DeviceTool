<script lang="ts">
  import { untrack } from 'svelte';
  import type { LogEntry } from '../../bindings/devicetool/app/models';
  import { hasFeature } from '../display';
  import { createFirstLoad } from '../firstLoad';
  import { t } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  import { resolveDebugSubtabs, type PageProps } from '../shell/pageRegistry';
  import AppGate from './AppGate.svelte';
  import DebugToolbar from './DebugToolbar.svelte';

  let {
    state: snapshot,
    logs,
    dropped,
    busy,
    exporting,
    active = true,
    onclearLogs,
    onexportLogs,
    onaction,
    ontoApp,
    onerror,
  }: Omit<PageProps, 'onopenPage'> & {
    logs: LogEntry[];
    dropped: number;
    exporting: boolean;
    onclearLogs: () => void;
    onexportLogs: () => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const subtabSignature = $derived.by(() => {
    const product = device?.Candidate.Product ?? '';
    const declared = device?.Features?.filter(f => f.page === 'debug').map(f => f.id).join(',') ?? '';
    const available = device?.Available?.filter(f => f.page === 'debug').map(f => f.id).join(',') ?? '';
    return `${product}|${declared}|${available}`;
  });
  const subtabs = $derived.by(() => {
    void subtabSignature;
    return resolveDebugSubtabs(
      untrack(() => device?.Candidate.Product),
      untrack(() => device?.Features ?? null),
      untrack(() => device?.Available ?? null),
    );
  });

  let selectedSubtab = $state('');
  let visitedSubtabs = $state<Record<string, boolean>>({});
  let subtabData = $state<Record<string, unknown>>({});
  let loadingSubtab = $state('');
  const firstLoad = createFirstLoad();
  const activeSubtab = $derived(subtabs.some(tab => tab.id === selectedSubtab) ? selectedSubtab : subtabs[0]?.id ?? '');

  $effect(() => {
    const current = activeSubtab;
    if (!current) return;
    untrack(() => {
      if (!visitedSubtabs[current]) {
        visitedSubtabs = { ...visitedSubtabs, [current]: true };
      }
    });
  });

  // 首次打开带附加数据的子页时读取一次。
  $effect(() => {
    const tab = subtabs.find(item => item.id === activeSubtab);
    if (!active || !tab?.load || !hasFeature(device, tab.load.feature) || !firstLoad(tab.id, !busy)) return;
    untrack(() => { void loadSubtab(tab); });
  });

  async function loadSubtab(tab: (typeof subtabs)[number]) {
    if (!tab.load || !hasFeature(device, tab.load.feature)) return;
    loadingSubtab = tab.id;
    subtabData[tab.id] = await onaction(tab.load.fetch) ?? subtabData[tab.id];
    loadingSubtab = '';
  }
</script>

<AppGate state={snapshot} {busy} {ontoApp}>
  <DebugToolbar state={snapshot} {busy} {active} {onaction} />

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
          selectedSubtab = tab.id;
          const scroller = e.currentTarget.closest('.body-scroll');
          if (scroller && scroller.scrollTop > 0) scroller.scrollTop = 0;
        }}
      >
        {#if tab.icon}<Icon name={tab.icon} size={15} />{/if}
        {$t(tab.title)}
      </button>
    {/each}
  </div>

  {#each subtabs as tab (tab.id)}
    {#if activeSubtab === tab.id || tab.keepMounted || visitedSubtabs[tab.id]}
      <div class="subtab-pane" class:is-hidden={activeSubtab !== tab.id}>
        <tab.component
          state={snapshot}
          {busy}
          active={active && activeSubtab === tab.id}
          {onerror}
          {onaction}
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
</AppGate>
