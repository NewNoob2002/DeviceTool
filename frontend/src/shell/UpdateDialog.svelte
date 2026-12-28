<script lang="ts">
  import { Browser } from '@wailsio/runtime';
  import * as Service from '../../bindings/devicetool/app/service';
  import { UpdateStatus, type UpdateState } from '../../bindings/devicetool/app/models';
  import { failure, formatBytes } from '../display';
  import { t, translateMessage } from '../i18n';
  import { hideRingAfterPointer } from './focusRing';
  import Icon from './Icon.svelte';

  let { update, open = $bindable(false), busy }: { update: UpdateState; open?: boolean; busy: boolean } = $props();

  const CHANNEL_KEY = 'devicetool-update-prereleases';
  const saved = localStorage.getItem(CHANNEL_KEY);
  let dialog = $state<HTMLDialogElement>();
  let chosen = $state(saved === null ? undefined : saved === 'true');
  let error = $state('');
  let checkedOnStart = false;

  // 未选择过时，测试版默认继续接收测试版，正式版只接收正式版。
  const prereleases = $derived(chosen ?? update.Current.includes('-'));
  const status = $derived(update.Status);
  const working = $derived(status === UpdateStatus.UpdateChecking || status === UpdateStatus.UpdateDownloading || status === UpdateStatus.UpdateRestarting);
  const staged = $derived(status === UpdateStatus.UpdateReady || status === UpdateStatus.UpdateRestarting);
  const percent = $derived(update.Total > 0 ? Math.min(100, Math.floor(update.Written / update.Total * 100)) : 0);
  const shownError = $derived(update.Error || error);

  $effect(() => {
    if (!dialog) return;
    if (open && !dialog.open) dialog.showModal();
    else if (!open && dialog.open) dialog.close();
    else return;
    hideRingAfterPointer();
  });

  $effect(() => {
    if (!update.Supported || checkedOnStart) return;
    checkedOnStart = true;
    // 启动时只检查，不下载。失败写入更新状态，打开对话框时可见，不打扰设备维护。
    void Service.CheckUpdate(prereleases).catch(() => {});
  });

  async function run(action: () => Promise<void>) {
    error = '';
    try {
      await action();
    } catch (reason) {
      error = failure(reason);
    }
  }

  function setChannel(value: boolean) {
    chosen = value;
    localStorage.setItem(CHANNEL_KEY, String(value));
    void run(() => Service.CheckUpdate(value));
  }
</script>

<dialog bind:this={dialog} class="md-dialog update-dialog" aria-labelledby="update-dialog-title" onclose={() => { open = false; }}>
  <h2 id="update-dialog-title">{$t('updateTitle')}</h2>
  <dl>
    <dt>{$t('updateCurrent')}</dt><dd>{update.Current || '—'}</dd>
    {#if update.Version}<dt>{$t('updateNew')}</dt><dd>{update.Version}</dd>{/if}
  </dl>

  {#if !update.Supported}
    <p>{$t('updateUnsupported')}</p>
  {:else}
    {#if update.URL}<button type="button" class="small-btn update-notes" onclick={() => run(() => Browser.OpenURL(update.URL))}>{$t('updateNotes')}</button>{/if}
    <p role="status">
      {#if status === UpdateStatus.UpdateChecking}{$t('updateChecking')}
      {:else if status === UpdateStatus.UpdateLatest}{$t('updateLatest')}
      {:else if status === UpdateStatus.UpdateDownloading}{$t('updateDownloading', { percent, size: formatBytes(update.Total) })}
      {:else if staged}{$t(busy && status === UpdateStatus.UpdateReady ? 'updateWaitDevice' : 'updateReady')}
      {/if}
    </p>
    {#if status === UpdateStatus.UpdateDownloading}<progress max="100" value={percent} aria-label={$t('updateTitle')}></progress>{/if}
    {#if shownError}<p class="inline-error" role="alert">{translateMessage(shownError, $t)}</p>{/if}
    <label class="confirm">
      <input type="checkbox" checked={prereleases} disabled={working || staged} onchange={event => setChannel(event.currentTarget.checked)} />
      {$t('updatePrereleases')}
    </label>
  {/if}

  <div class="dialog-actions">
    <button type="button" class="dialog-cancel" onclick={() => { open = false; }}>{$t('updateClose')}</button>
    {#if status === UpdateStatus.UpdateDownloading}
      <button type="button" onclick={() => run(() => Service.CancelUpdate())}>{$t('uiCancel')}</button>
    {:else if staged}
      <button type="button" class="primary" disabled={busy || working} onclick={() => run(() => Service.RestartToUpdate())}>{$t('updateRestart')}</button>
    {:else if update.Supported}
      <button type="button" disabled={working} onclick={() => run(() => Service.CheckUpdate(prereleases))}>{$t('updateCheck')}</button>
      {#if status === UpdateStatus.UpdateAvailable}
        <button type="button" class="primary" onclick={() => run(() => Service.DownloadUpdate())}>{$t('updateDownload')}</button>
      {/if}
    {/if}
  </div>
</dialog>
