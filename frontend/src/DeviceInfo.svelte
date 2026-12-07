<script lang="ts">
  import type { State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { baudEvidenceName, hex, modeName, version } from './display';
  import { locale, t, translateMessage } from './i18n';
  let { state }: { state: State } = $props();
  const device = $derived(state.Device);
  const info = $derived(state.Info);
  const config = $derived(state.Config);
</script>

{#if device}
  <div class="info-grid">
    <section class="panel">
      <h3>{$t('infoIdentity')}</h3>
      <dl>
        <dt>{$t('infoProduct')}</dt><dd>{device.Candidate.Product === 'slam' ? 'SLAM' : 'USBHost'}</dd>
        <dt>{$t('infoSerial')}</dt><dd>{device.SerialNumber || $t('infoSerialMissing')}</dd>
        <dt>{$t('infoHardwareVersion')}</dt><dd>{config?.HardwareVersion || '—'}</dd>
        <dt>{$t('infoConfig')}</dt><dd>{$t(config ? (config.Provisioned ? 'infoProvisioned' : 'infoUnprovisioned') : 'infoUnavailable')}</dd>
        <dt>{$t('infoMode')}</dt><dd><span class="badge" class:app-mode={device.Mode === 'app'} class:boot-mode={device.Mode === 'boot'}>{modeName(device.Mode, $t)}</span></dd>
      </dl>
      {#if state.ConfigError}<p class="inline-error">{translateMessage(state.ConfigError, $t)}</p>{/if}
    </section>
    <section class="panel">
      <h3>{$t('infoFirmware')}</h3>
      {#if info}
        <dl>
          <dt>{$t('infoAppVersion')}</dt><dd>{version(info.ApplicationVersion)}</dd>
          <dt>{$t('infoBootVersion')}</dt><dd>{version(info.BootloaderVersion)}</dd>
          <dt>{$t('infoHardwareId')}</dt><dd>{hex(info.HardwareID)}</dd>
          <dt>{$t('infoBoard')}</dt><dd>{info.BoardID} / {info.BoardRevision}</dd>
          <dt>{$t('infoCapacity')}</dt><dd>{info.ImageCapacity.toLocaleString($locale)} B</dd>
          <dt>{$t('infoAlignment')}</dt><dd>{info.WriteAlignment} / {info.EraseAlignment} B</dd>
        </dl>
      {:else}
        <p class:inline-error={state.InfoError}>{state.InfoError ? translateMessage(state.InfoError, $t) : $t('infoReading')}</p>
      {/if}
    </section>
    <section class="panel full-width">
      <h3>{$t('infoConnection')}</h3>
      <dl>
        {#if device.Candidate.Port}
          <dt>{$t('infoPort')}</dt><dd>{device.Candidate.Port}</dd>
          <dt>{$t('infoBaud')}</dt><dd>{device.BaudRate.toLocaleString($locale)} bps</dd>
          {#if device.BaudEvidence}<dt>{$t('infoBaudEvidence')}</dt><dd>{baudEvidenceName(device.BaudEvidence, $t)}</dd>{/if}
        {:else}
          <dt>VID : PID</dt><dd>{hex(device.Candidate.VID, 4)} : {hex(device.Candidate.PID, 4)}</dd>
          <dt>{$t('infoBus')}</dt><dd>{device.Candidate.Bus} / {device.Candidate.Address}</dd>
        {/if}
        <dt>{$t('infoFwupCaps')}</dt><dd>{hex(device.FWUP.Capabilities)}</dd>
        <dt>{$t('infoDbg1Caps')}</dt><dd>{hex(device.DBG1.Capabilities)}</dd>
      </dl>
      {#if device.DebugError}<p class="inline-error">{$t('infoDbg1Error', { detail: translateMessage(device.DebugError, $t) })}</p>{/if}
      {#if device.BaudCacheError}<p class="inline-error">{$t('infoCacheError', { detail: translateMessage(device.BaudCacheError, $t) })}</p>{/if}
    </section>
  </div>
{/if}
