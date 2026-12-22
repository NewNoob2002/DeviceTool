<script lang="ts">
  import type { IdentityProvisionResult, ProvisionResult, State } from '../../bindings/devicetool/app/models';
  import { hasFeature, hex, modeName } from '../display';
  import { t, translateMessage } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  let {
    state: snapshot,
    busy,
    onprovision,
    onprovisionIdentity,
    onrefresh,
    ontoBoot,
  }: {
    state: State;
    busy: boolean;
    onprovision: (serial: string, hwVersion: string, pid: number) => Promise<ProvisionResult | undefined>;
    onprovisionIdentity: (serial: string, hwVersion: string, partNumber: string) => Promise<IdentityProvisionResult | undefined>;
    onrefresh: () => void;
    ontoBoot: () => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const usesDBG1Identity = $derived(device?.Descriptor.id === 'extspeaker' || (!!device && !device.Descriptor.transport.protocols?.includes('fwup') && (device.Descriptor.transport.protocols?.length ?? 0) > 0));
  const config = $derived(snapshot.Config);
  const identity = $derived(snapshot.ProductIdentity);
  const usesUSBPID = $derived(device?.Descriptor.mode_source === 'usb_pid');
  const pidMin = $derived(usesUSBPID ? (device?.Descriptor.transport.app_pid_min ?? 1) : 1);
  const pidMax = $derived(usesUSBPID ? (device?.Descriptor.transport.app_pid_max ?? 0xffff) : 0xffff);
  const defaultPID = $derived(usesUSBPID ? pidMin : 2);
  const pidRange = $derived({ min: hex(pidMin, 4), max: hex(pidMax, 4) });
  const isBoot = $derived(device?.Mode === 'boot');
  const isApp = $derived(device?.Mode === 'app');
  const canDBG1Write = $derived(usesDBG1Identity && isApp && hasFeature(device, 'provision') && !identity?.Unavailable);

  let deviceSerial = $state('');
  let hardwareVersion = $state('1.1');
  let partNumber = $state('');
  let appPidHex = $state('0002');
  let showAdvancedPid = $state(false);
  let confirming = $state(false);
  let lastResult = $state<ProvisionResult | null>(null);
  let lastIdentityResult = $state<IdentityProvisionResult | null>(null);
  let seededKey = $state('');

  $effect(() => {
    const key = usesDBG1Identity
      ? `${device?.Key ?? ''}:id:${identity?.Provisioned ?? ''}:${identity?.Unavailable ?? ''}:${identity?.DeviceSerial ?? ''}`
      : `${device?.Key ?? ''}:${config?.Provisioned ?? ''}:${config?.DeviceSerial ?? ''}`;
    if (key !== seededKey && device) {
      seededKey = key;
      if (usesDBG1Identity) {
        if (identity?.Provisioned) {
          deviceSerial = identity.DeviceSerial;
          hardwareVersion = identity.HardwareVersion;
          partNumber = identity.PartNumber;
        } else {
          deviceSerial = '';
          hardwareVersion = 'V1.0';
          partNumber = '';
        }
      } else if (config?.Provisioned) {
        deviceSerial = config.DeviceSerial;
        hardwareVersion = config.HardwareVersion;
        appPidHex = (config.ApplicationPID || defaultPID).toString(16).toUpperCase().padStart(4, '0');
      } else {
        deviceSerial = '';
        hardwareVersion = '1.1';
        appPidHex = hex(defaultPID, 4).slice(2);
      }
      confirming = false;
      lastResult = null;
      lastIdentityResult = null;
    }
  });

  const serialValid = $derived(usesDBG1Identity ? /^[A-Za-z0-9]{1,16}$/.test(deviceSerial.trim()) : /^[A-Za-z0-9]{1,32}$/.test(deviceSerial.trim()));
  const hwValid = $derived(/^[A-Za-z0-9.]{1,16}$/.test(hardwareVersion.trim()));
  const pnValid = $derived(/^[A-Za-z0-9.-]{1,16}$/.test(partNumber.trim()));
  const parsedPid = $derived.by(() => {
    const cleaned = appPidHex.trim().replace(/^0x/i, '');
    if (!/^[0-9a-fA-F]{1,4}$/.test(cleaned)) return NaN;
    return parseInt(cleaned, 16);
  });
  const pidValid = $derived(
    Number.isInteger(parsedPid) && parsedPid >= pidMin && parsedPid <= pidMax,
  );

  const exactMatch = $derived(usesDBG1Identity
    ? !!identity?.Provisioned &&
      identity.DeviceSerial === deviceSerial.trim() &&
      identity.HardwareVersion === hardwareVersion.trim() &&
      identity.PartNumber === partNumber.trim()
    : !!config?.Provisioned &&
      config.DeviceSerial === deviceSerial.trim() &&
      config.HardwareVersion === hardwareVersion.trim() &&
      config.ApplicationPID === parsedPid);
  const hasConflict = $derived(usesDBG1Identity
    ? !!identity?.Provisioned && !exactMatch
    : !!config?.Provisioned && !exactMatch);
  const canSubmit = $derived(usesDBG1Identity
    ? canDBG1Write && serialValid && hwValid && pnValid && !hasConflict && !busy
    : isBoot && serialValid && hwValid && pidValid && !hasConflict && !busy);
  const formEditable = $derived(usesDBG1Identity ? canDBG1Write && !busy : isBoot && !busy);

  async function executeWrite() {
    if (!canSubmit) return;
    if (usesDBG1Identity) {
      const res = await onprovisionIdentity(deviceSerial.trim(), hardwareVersion.trim(), partNumber.trim());
      if (res) {
        lastIdentityResult = res;
        confirming = false;
      }
      return;
    }
    const res = await onprovision(deviceSerial.trim(), hardwareVersion.trim(), parsedPid);
    if (res) {
      lastResult = res;
      confirming = false;
    }
  }
</script>

{#if !device}
  <section class="panel"><p class="muted">{$t('provisionConnectDevice')}</p></section>
{:else if usesDBG1Identity}
  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="tag" size={18} />{$t('provisionCurrentConfig')}</h3>
      <div class="actions" style="margin-top: 0;">
        {#if identity}
          <span class="badge" class:badge-ok={identity.Provisioned} class:badge-warn={!identity.Provisioned && !identity.Unavailable} class:badge-err={identity.Unavailable}>
            <Icon name={identity.Unavailable ? 'error' : identity.Provisioned ? 'lock' : 'warn'} size={14} />
            {identity.Unavailable
              ? $t('provisionConfigUnavailableFctry')
              : identity.Provisioned ? $t('provisionConfigLocked') : $t('provisionConfigPending')}
          </span>
        {/if}
        <button class="small-btn" onclick={onrefresh} disabled={busy}>
          <Icon name="refresh" size={15} />
          {$t('provisionRefresh')}
        </button>
      </div>
    </div>
    {#if identity}
      {#if identity.Unavailable}
        <p class="inline-error">{$t('provisionIdentityUnavailableNotice')}</p>
      {/if}
      <dl>
        <dt>{$t('provisionDeviceSerial')}</dt><dd class="mono">{identity.DeviceSerial || '—'}</dd>
        <dt>{$t('provisionPartNumber')}</dt><dd class="mono">{identity.PartNumber || '—'}</dd>
        <dt>{$t('provisionHardwareVersion')}</dt><dd class="mono">{identity.HardwareVersion || '—'}</dd>
      </dl>
    {:else}
      <p class="inline-error">{snapshot.ProductIdentityError ? translateMessage(snapshot.ProductIdentityError, $t) : $t('provisionConfigUnavailable')}</p>
    {/if}
  </section>

  {#if lastIdentityResult}
    <div class="notice ok-panel" style="margin-top: 10px;">
      <Icon name="check" size={20} />
      <span>
        {lastIdentityResult.Status === 'already_provisioned_match'
          ? $t('provisionAlreadyMatched')
          : $t('provisionWriteIdentitySuccess', {
              serial: lastIdentityResult.Identity.DeviceSerial,
              pn: lastIdentityResult.Identity.PartNumber,
              hardwareVersion: lastIdentityResult.Identity.HardwareVersion,
            })}
      </span>
      <button class="small-btn" onclick={() => { lastIdentityResult = null; }}>{$t('provisionDismissResult')}</button>
    </div>
  {/if}

  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="save" size={18} />{$t('provisionWriteTitle')}</h3>
      <span class="badge" class:app-mode={isApp} class:boot-mode={!isApp}>
        <Icon name={isApp ? 'check' : 'boot'} size={14} />
        {modeName(device.Mode, $t)}
      </span>
    </div>

    {#if !isApp}
      <p class="muted" style="margin-top: 8px;">{$t('provisionAppModeRequired')}</p>
    {/if}

    <div class="form-grid">
      <div class="field">
        <label for="prov-sn">{$t('provisionSpeakerSerialLabel')}</label>
        <input id="prov-sn" class="mono" type="text" maxlength="16" placeholder={$t('provisionSerialPlaceholder')}
          bind:value={deviceSerial} disabled={!formEditable} autocomplete="off" spellcheck="false" />
        {#if deviceSerial.length > 0 && !serialValid}
          <span class="field-err">{$t('provisionSpeakerSerialInvalid')}</span>
        {/if}
      </div>

      <div class="field">
        <label for="prov-pn">{$t('provisionPartNumberLabel')}</label>
        <input id="prov-pn" class="mono" type="text" maxlength="16" placeholder={$t('provisionPartNumberPlaceholder')}
          bind:value={partNumber} disabled={!formEditable} autocomplete="off" spellcheck="false" />
        {#if partNumber.length > 0 && !pnValid}
          <span class="field-err">{$t('provisionPartNumberInvalid')}</span>
        {/if}
      </div>

      <div class="field">
        <label for="prov-hw">{$t('provisionHardwareLabel')}</label>
        <input id="prov-hw" class="mono" type="text" maxlength="16" placeholder={$t('provisionHardwarePlaceholder')}
          bind:value={hardwareVersion} disabled={!formEditable} autocomplete="off" spellcheck="false" />
        {#if hardwareVersion.length > 0 && !hwValid}
          <span class="field-err">{$t('provisionHardwareInvalid')}</span>
        {/if}
      </div>
    </div>

    {#if exactMatch}
      <div class="notice ok-panel" style="margin-top: 12px; margin-bottom: 0;">
        <Icon name="check" size={20} />
        <span>{$t('provisionAlreadyMatched')}</span>
      </div>
    {/if}

    {#if hasConflict && identity}
      <div class="panel error-panel" style="margin-top: 12px;">
        <strong class="panel-inline-title"><Icon name="error" size={18} />{$t('provisionIdentityConflictTitle')}</strong>
        <div class="table-wrap">
          <table class="data-table">
            <thead><tr><th>{$t('provisionField')}</th><th>{$t('provisionDeviceValue')}</th><th>{$t('provisionInputValue')}</th></tr></thead>
            <tbody>
              <tr>
                <td>{$t('provisionDeviceSerial')}</td>
                <td class="mono">{identity.DeviceSerial}</td>
                <td class="mono" class:inline-error={identity.DeviceSerial !== deviceSerial.trim()}>{deviceSerial.trim() || '—'}</td>
              </tr>
              <tr>
                <td>{$t('provisionPartNumber')}</td>
                <td class="mono">{identity.PartNumber}</td>
                <td class="mono" class:inline-error={identity.PartNumber !== partNumber.trim()}>{partNumber.trim() || '—'}</td>
              </tr>
              <tr>
                <td>{$t('provisionHardwareVersion')}</td>
                <td class="mono">{identity.HardwareVersion}</td>
                <td class="mono" class:inline-error={identity.HardwareVersion !== hardwareVersion.trim()}>{hardwareVersion.trim() || '—'}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    {/if}

    <div class="actions">
      {#if !confirming}
        <button class="primary" disabled={!canSubmit}
          title={identity?.Unavailable ? $t('provisionIdentityUnavailableNotice') : hasConflict ? $t('provisionConflictHelp') : (!serialValid || !hwValid || !pnValid) ? $t('provisionCorrectInvalidFields') : undefined}
          onclick={() => {
            if (exactMatch) {
              void executeWrite();
            } else {
              confirming = true;
            }
          }}>
          {exactMatch ? $t('provisionVerifyRepeat') : $t('provisionWriteConfig')}
        </button>
      {:else}
        <div class="panel warn-panel full-width" style="width: 100%;">
          <strong class="panel-inline-title"><Icon name="warn" size={18} />{$t('provisionConfirmTitle')}</strong>
          <p class="subtle" style="margin-top: 4px;">
            <span class="mono">{deviceSerial.trim()} / {partNumber.trim()} / {hardwareVersion.trim()}</span> {$t('provisionIdentityConfirmLock')}
          </p>
          <div class="actions">
            <button onclick={() => { confirming = false; }} disabled={busy}>{$t('provisionCancelWrite')}</button>
            <button class="primary" onclick={executeWrite} disabled={!canSubmit}>{$t('provisionConfirmWrite')}</button>
          </div>
        </div>
      {/if}
    </div>
  </section>
{:else}
  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="tag" size={18} />{$t('provisionCurrentConfig')}</h3>
      <div class="actions" style="margin-top: 0;">
        {#if config}
          <span class="badge" class:badge-ok={config.Provisioned} class:badge-warn={!config.Provisioned}>
            <Icon name={config.Provisioned ? 'lock' : 'warn'} size={14} />
            {config.Provisioned ? $t('provisionConfigLocked') : $t('provisionConfigPending')}
          </span>
        {/if}
        <button class="small-btn" onclick={onrefresh} disabled={busy}>
          <Icon name="refresh" size={15} />
          {$t('provisionRefresh')}
        </button>
      </div>
    </div>
    {#if config}
      <dl>
        <dt>{$t('provisionDeviceSerial')}</dt><dd>{config.DeviceSerial || '—'}</dd>
        <dt>{$t('provisionHardwareVersion')}</dt><dd>{config.HardwareVersion || '—'}</dd>
        <dt>{$t('provisionApplicationPID')}</dt>
        <dd>
          {hex(config.ApplicationPID, 4)}
          {#if !usesUSBPID}<span class="subtle">{$t('provisionReservedSerialPID')}</span>{/if}
        </dd>
      </dl>
    {:else}
      <p class="inline-error">{snapshot.ConfigError ? translateMessage(snapshot.ConfigError, $t) : $t('provisionConfigUnavailable')}</p>
    {/if}
  </section>

  {#if lastResult}
    <div class="notice ok-panel" style="margin-top: 10px;">
      <Icon name="check" size={20} />
      <span>
        {lastResult.Status === 'already_provisioned_match'
          ? $t('provisionAlreadyMatched')
          : $t('provisionWriteSuccess', {
              serial: lastResult.Config.DeviceSerial,
              hardwareVersion: lastResult.Config.HardwareVersion,
              pid: hex(lastResult.Config.ApplicationPID, 4),
            })}
      </span>
      <button class="small-btn" onclick={() => { lastResult = null; }}>{$t('provisionDismissResult')}</button>
    </div>
  {/if}

  <section class="panel">
    <div class="panel-header">
      <h3><Icon name="save" size={18} />{$t('provisionWriteTitle')}</h3>
      <span class="badge" class:boot-mode={isBoot} class:app-mode={!isBoot}>
        <Icon name={isBoot ? 'boot' : 'check'} size={14} />
        {modeName(device.Mode, $t)}
      </span>
    </div>

    {#if !isBoot}
      <p class="muted" style="margin-top: 8px;">{$t('provisionReadOnlyInMode', { mode: modeName(device.Mode, $t) })}</p>
      <div class="actions">
        <button
          class="primary"
          disabled={busy || !device.CanReboot || !device.SerialNumber}
          title={!device.CanReboot ? $t('provisionRebootUnsupported') : !device.SerialNumber ? $t('provisionManualBoot') : undefined}
          onclick={ontoBoot}
        ><Icon name="boot" size={16} />{$t('provisionEnterBoot')}</button>
        {#if !device.SerialNumber}
          <span class="subtle">{$t('provisionManualBoot')}</span>
        {/if}
      </div>
    {/if}

    <div class="form-grid">
      <div class="field">
        <label for="prov-sn">{$t('provisionSerialLabel')}</label>
        <input
          id="prov-sn"
          class="mono"
          type="text"
          maxlength="32"
          placeholder={$t('provisionSerialPlaceholder')}
          bind:value={deviceSerial}
          disabled={!isBoot || busy}
          autocomplete="off"
          spellcheck="false"
        />
        {#if deviceSerial.length > 0 && !serialValid}
          <span class="field-err">{$t('provisionSerialInvalid')}</span>
        {/if}
      </div>

      <div class="field">
        <label for="prov-hw">{$t('provisionHardwareLabel')}</label>
        <input
          id="prov-hw"
          class="mono"
          type="text"
          maxlength="16"
          placeholder={$t('provisionHardwarePlaceholder')}
          bind:value={hardwareVersion}
          disabled={!isBoot || busy}
          autocomplete="off"
          spellcheck="false"
        />
        {#if hardwareVersion.length > 0 && !hwValid}
          <span class="field-err">{$t('provisionHardwareInvalid')}</span>
        {/if}
      </div>

      {#if usesUSBPID || showAdvancedPid}
        <div class="field">
          <label for="prov-pid">{usesUSBPID ? $t('provisionUSBPIDLabel', pidRange) : $t('provisionSerialPIDLabel')}</label>
          <input
            id="prov-pid"
            class="mono"
            type="text"
            maxlength="6"
            bind:value={appPidHex}
            disabled={!isBoot || busy}
            autocomplete="off"
          />
          {#if !pidValid}
            <span class="field-err">{usesUSBPID ? $t('provisionUSBPIDInvalid', pidRange) : $t('provisionSerialPIDInvalid')}</span>
          {/if}
        </div>
      {:else}
        <div class="field">
          <span class="field-label">{$t('provisionReservedPIDLabel')}</span>
          <div>
            <span class="mono muted">0x{appPidHex}</span>
            <button class="small-btn" style="margin-left: 8px;" onclick={() => { showAdvancedPid = true; }}>{$t('provisionShowAdvanced')}</button>
          </div>
        </div>
      {/if}
    </div>

    {#if exactMatch}
      <div class="notice ok-panel" style="margin-top: 12px; margin-bottom: 0;">
        <Icon name="check" size={20} />
        <span>{$t('provisionAlreadyMatched')}</span>
      </div>
    {/if}

    {#if hasConflict && config}
      <div class="panel error-panel" style="margin-top: 12px;">
        <strong class="panel-inline-title"><Icon name="error" size={18} />{$t('provisionConflictTitle')}</strong>
        <div class="table-wrap">
          <table class="data-table">
            <thead><tr><th>{$t('provisionField')}</th><th>{$t('provisionDeviceValue')}</th><th>{$t('provisionInputValue')}</th></tr></thead>
            <tbody>
              <tr>
                <td>{$t('provisionDeviceSerial')}</td>
                <td class="mono">{config.DeviceSerial}</td>
                <td class="mono" class:inline-error={config.DeviceSerial !== deviceSerial.trim()}>{deviceSerial.trim() || '—'}</td>
              </tr>
              <tr>
                <td>{$t('provisionHardwareVersion')}</td>
                <td class="mono">{config.HardwareVersion}</td>
                <td class="mono" class:inline-error={config.HardwareVersion !== hardwareVersion.trim()}>{hardwareVersion.trim() || '—'}</td>
              </tr>
              <tr>
                <td>{$t('provisionApplicationPID')}</td>
                <td class="mono">{hex(config.ApplicationPID, 4)}</td>
                <td class="mono" class:inline-error={config.ApplicationPID !== parsedPid}>{Number.isInteger(parsedPid) ? hex(parsedPid, 4) : $t('provisionInvalidValue')}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    {/if}

    <div class="actions">
      {#if !confirming}
        <button
          class="primary"
          disabled={!canSubmit}
          title={!isBoot ? $t('provisionBootOnly') : hasConflict ? $t('provisionConflictHelp') : (!serialValid || !hwValid || !pidValid) ? $t('provisionCorrectInvalidFields') : undefined}
          onclick={() => {
            if (exactMatch) {
              void executeWrite();
            } else {
              confirming = true;
            }
          }}
        >
          {exactMatch ? $t('provisionVerifyRepeat') : $t('provisionWriteConfig')}
        </button>
      {:else}
        <div class="panel warn-panel full-width" style="width: 100%;">
          <strong class="panel-inline-title"><Icon name="warn" size={18} />{$t('provisionConfirmTitle')}</strong>
          <p class="subtle" style="margin-top: 4px;">
            <span class="mono">{deviceSerial.trim()} / {hardwareVersion.trim()} / {hex(parsedPid, 4)}</span> {$t('provisionConfirmLock')}
          </p>
          <div class="actions">
            <button onclick={() => { confirming = false; }} disabled={busy}>{$t('provisionCancelWrite')}</button>
            <button class="primary" onclick={executeWrite} disabled={!canSubmit}>{$t('provisionConfirmWrite')}</button>
          </div>
        </div>
      {/if}
    </div>
  </section>
{/if}
