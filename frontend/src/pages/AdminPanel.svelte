<script lang="ts">
  import type { State } from '../../bindings/devicetool/app/models';
  import { hasFeature } from '../display';
  import { t } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  let {
    state: snapshot,
    busy,
    onchallenge,
    onchooseKey,
    onclearKey,
    onauthKey,
    onauthSig,
    onerase,
    ontoBoot,
  }: {
    state: State;
    busy: boolean;
    onchallenge: () => void;
    onchooseKey: () => void;
    onclearKey: () => void;
    onauthKey: () => void;
    onauthSig: (sigHex: string) => void;
    onerase: (confirmSerial: string) => void;
    ontoBoot: () => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const admin = $derived(snapshot.Admin);
  const supported = $derived(hasFeature(device, 'admin'));
  const expectedSerial = $derived(device?.SerialNumber || snapshot.Config?.DeviceSerial || 'FACTORY_ERASE');

  let authMode = $state<'key' | 'signature'>('key');
  let sigHex = $state('');
  let confirmSerial = $state('');
  let copied = $state(false);

  async function copyChallenge() {
    if (!admin.ChallengeHex) return;
    try {
      await navigator.clipboard.writeText(admin.ChallengeHex);
      copied = true;
      setTimeout(() => { copied = false; }, 1500);
    } catch {
      // 忽略剪贴板权限异常
    }
  }
</script>

{#if !device}
  <section class="panel"><p class="muted">{$t('adminConnectDevice')}</p></section>
{:else if device.Mode !== 'boot'}
  <section class="panel placeholder">
    <h3><Icon name="boot" size={18} />{$t('adminBootOnly')}</h3>
    <p class="muted">{$t('adminBootFunction')}</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? $t('adminRebootUnsupported') : !device.SerialNumber ? $t('adminManualBoot') : undefined}
        onclick={ontoBoot}
      ><Icon name="boot" size={16} />{$t('adminEnterBoot')}</button>
    </div>
  </section>
{:else if !supported}
  <section class="panel warn-panel">
    <h3><Icon name="warn" size={18} />{$t('adminFirmwareUnsupported')}</h3>
    <p>{$t('adminRequiresPublicKey')} <code>HC32_ADMIN_PUBLIC_KEY</code> {$t('adminRequiresTRNG')}</p>
  </section>
{:else}
  <div class="notice" class:ok-panel={admin.Authenticated} class:warn-panel={!admin.Authenticated}>
    <Icon name={admin.Authenticated ? 'lock_open' : 'lock'} size={20} />
    <span>
      {#if admin.Authenticated}
        <strong>{$t('adminAuthenticatedTitle')}</strong> {$t('adminSessionExpiration')}
      {:else}
        <strong>{$t('adminUnauthenticatedTitle')}</strong> {$t('adminAuthenticationInstructions')}
      {/if}
    </span>
    <span class="badge" class:badge-ok={admin.Authenticated} class:badge-warn={!admin.Authenticated}>
      <Icon name={admin.Authenticated ? 'lock_open' : 'lock'} size={14} />
      {admin.Authenticated ? $t('adminAuthorized') : $t('adminUnauthorized')}
    </span>
  </div>

  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="key" size={18} />{$t('adminChallengeStep')}</h3>
      <button class="primary" onclick={onchallenge} disabled={busy}>
        <Icon name="key" size={16} />
        {$t('adminRequestChallenge')}
      </button>
    </div>
    <p class="subtle" style="margin-top: 6px;">
      {$t('adminChallengeSingleUse')}
    </p>

    {#if admin.ChallengeHex}
      <div style="margin-top: 10px;">
        <div class="panel-header">
          <span class="field-label">{$t('adminChallengeHex')}</span>
          <button class="small-btn" onclick={copyChallenge}>
            <Icon name={copied ? 'check' : 'copy'} size={15} />
            {copied ? $t('adminChallengeCopied') : $t('adminCopyChallenge')}
          </button>
        </div>
        <div class="code-box">{admin.ChallengeHex}</div>
      </div>
    {:else}
      <p class="subtle" style="margin-top: 8px;">{$t('adminNoChallenge')}</p>
    {/if}

    <div class="actions" style="margin-top: 12px;">
      <div class="segmented" role="tablist" aria-label={$t('adminSignatureMethod')}>
        <button role="tab" aria-selected={authMode === 'key'} class:active={authMode === 'key'} onclick={() => { authMode = 'key'; }}>
          <Icon name="key" size={15} />
          {$t('adminLocalKeyTab')}
        </button>
        <button role="tab" aria-selected={authMode === 'signature'} class:active={authMode === 'signature'} onclick={() => { authMode = 'signature'; }}>
          <Icon name="file" size={15} />
          {$t('adminExternalSignatureTab')}
        </button>
      </div>
    </div>

    {#if authMode === 'key'}
      <div class="panel" style="margin-top: 10px; background: var(--md-sys-color-surface-container);">
        <p class="subtle">
          {$t('adminSigningInMemory')} <code>SHA-256("HC32-FWUP-ADMIN-V1" || challenge)</code>{$t('adminKeyHandling')}
        </p>
        <div class="actions">
          <button class="small-btn" onclick={onchooseKey} disabled={busy}>
            <Icon name="folder" size={15} />
            {$t('adminChooseKey')}
          </button>
          {#if admin.KeyFileName}
            <span class="badge badge-info">{$t('adminKeyFingerprint', { name: admin.KeyFileName, fingerprint: admin.KeyFingerprint })}</span>
            <button class="small-btn" onclick={onclearKey} disabled={busy}>{$t('adminUnloadKey')}</button>
          {:else}
            <span class="subtle">{$t('adminKeyNotLoaded')}</span>
          {/if}
        </div>
        <div class="actions">
          <button
            class="primary"
            disabled={busy || !admin.ChallengeHex || !admin.KeyFileName}
            title={!admin.ChallengeHex ? $t('adminChallengeRequired') : !admin.KeyFileName ? $t('adminLocalKeyRequired') : undefined}
            onclick={onauthKey}
          >{$t('adminAuthenticateWithKey')}</button>
        </div>
      </div>
    {:else}
      <div class="field" style="margin-top: 10px;">
        <label for="admin-sig">{$t('adminSignatureLabel')}</label>
        <textarea
          id="admin-sig"
          class="mono"
          rows="3"
          placeholder={$t('adminSignaturePlaceholder')}
          bind:value={sigHex}
          disabled={busy}
        ></textarea>
        <div class="actions">
          <button
            class="primary"
            disabled={busy || !admin.ChallengeHex || sigHex.trim().length < 128}
            title={!admin.ChallengeHex ? $t('adminChallengeRequired') : sigHex.trim().length < 128 ? $t('adminSignatureRequired') : undefined}
            onclick={() => { onauthSig(sigHex); sigHex = ''; }}
          >{$t('adminAuthenticateWithSignature')}</button>
        </div>
      </div>
    {/if}
  </section>

  <section class="panel" class:error-panel={admin.Authenticated}>
    <div class="panel-header">
      <h3><Icon name="trash" size={18} />{$t('adminEraseStep')}</h3>
      <span class="badge badge-err"><Icon name="error" size={14} />{$t('adminIrreversible')}</span>
    </div>
    <p style="margin-top: 8px;">
      {$t('adminEraseOrder')} <strong>Secondary → Scratch → Primary → product_kv</strong>{$t('adminEraseReboot')} <strong>{$t('adminErasePreservedConfig')}</strong>{$t('adminEraseResult')}
    </p>
    <div class="field" style="margin-top: 10px; max-width: 340px;">
      <label for="erase-confirm">{$t('adminEraseSerialInstructions')} <strong class="mono">{expectedSerial}</strong></label>
      <input
        id="erase-confirm"
        class="mono"
        type="text"
        bind:value={confirmSerial}
        disabled={busy || !admin.Authenticated}
        autocomplete="off"
        spellcheck="false"
      />
    </div>
    <div class="actions">
      <button
        class="danger-solid"
        disabled={busy || !admin.Authenticated || confirmSerial.trim() !== expectedSerial}
        title={!admin.Authenticated ? $t('adminEraseAuthRequired') : confirmSerial.trim() !== expectedSerial ? $t('adminEraseSerialRequired', { serial: expectedSerial }) : undefined}
        onclick={() => { onerase(confirmSerial.trim()); confirmSerial = ''; }}
      ><Icon name="trash" size={16} />{$t('adminConfirmErase')}</button>
    </div>
  </section>
{/if}
