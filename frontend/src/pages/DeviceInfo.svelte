<script lang="ts">
  import type { State } from '../../bindings/devicetool/app/models';
  import { baudEvidenceName, hex, modeName, version } from '../display';
  import { locale, t, translateMessage } from '../i18n';
  import Icon from '../shell/Icon.svelte';
  let { state }: { state: State } = $props();
  const device = $derived(state.Device);
  const info = $derived(state.Info);
  const config = $derived(state.Config);
  const protocols = $derived(device?.Descriptor.transport.protocols);
  const supportsFWUP = $derived(!protocols?.length || protocols.includes('fwup'));
</script>

{#if device}
  <div class="info-grid">
    <section class="panel">
      <h3><Icon name="tag" size={18} />{$t('infoIdentity')}</h3>
      <dl>
        <dt>{$t('infoProduct')}</dt><dd>{device.ProductName}</dd>
        <dt>{$t('infoSerial')}</dt><dd>{device.SerialNumber || $t('infoSerialMissing')}</dd>
        {#if supportsFWUP}
          <dt>{$t('infoHardwareVersion')}</dt><dd>{config?.HardwareVersion || '—'}</dd>
          <dt>{$t('infoConfig')}</dt>
          <dd>
            {#if config}
              <span class="badge" class:badge-ok={config.Provisioned} class:badge-warn={!config.Provisioned}>
                <Icon name={config.Provisioned ? 'lock' : 'warn'} size={14} />
                {$t(config.Provisioned ? 'infoProvisioned' : 'infoUnprovisioned')}
              </span>
            {:else}
              {$t('infoUnavailable')}
            {/if}
          </dd>
        {:else if state.ProductIdentity}
          {@const identity = state.ProductIdentity}
          <dt>{$t('speakerPartNumber')}</dt><dd>{identity.PartNumber || '—'}</dd>
          <dt>{$t('infoHardwareVersion')}</dt><dd>{identity.HardwareVersion || '—'}</dd>
          <dt>{$t('infoConfig')}</dt>
          <dd>
            {#if identity.Unavailable}
              {$t('speakerIdentUnavailable')}
            {:else}
              <span class="badge" class:badge-ok={identity.Provisioned} class:badge-warn={!identity.Provisioned}>
                <Icon name={identity.Provisioned ? 'lock' : 'warn'} size={14} />
                {$t(identity.Provisioned ? 'infoProvisioned' : 'infoUnprovisioned')}
              </span>
            {/if}
          </dd>
        {/if}
        <dt>{$t('infoMode')}</dt>
        <dd>
          <span class="badge" class:app-mode={device.Mode === 'app'} class:boot-mode={device.Mode === 'boot'}>
            <Icon name={device.Mode === 'app' ? 'check' : device.Mode === 'boot' ? 'boot' : 'dot'} size={14} />
            {modeName(device.Mode, $t)}
          </span>
        </dd>
      </dl>
      {#if state.ConfigError}<p class="inline-error">{translateMessage(state.ConfigError, $t)}</p>{/if}
    </section>
    {#if supportsFWUP}
      <section class="panel">
        <h3><Icon name="memory" size={18} />{$t('infoFirmware')}</h3>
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
    {/if}
    {#if state.Firmware}
      {@const firmware = state.Firmware}
      <section class="panel">
        <h3><Icon name="memory" size={18} />{$t('infoFirmwareVersions')}</h3>
        <dl>
          <dt>{$t('infoCurrentVersion')}</dt><dd>{firmware.Current || '—'}</dd>
          {#each firmware.Slots ?? [] as slot (slot.Name)}
            <dt class="mono">{slot.Name}</dt>
            <dd>
              {slot.Version || $t('infoSlotEmpty')}
              {#if slot.Running}<span class="badge badge-ok"><Icon name="check" size={14} />{$t('infoSlotRunning')}</span>{/if}
            </dd>
          {/each}
        </dl>
        {#if state.FirmwareError}
          <p class="inline-error">{translateMessage(state.FirmwareError, $t)}</p>
        {:else if !firmware.Slots?.length}
          <p class="muted">{$t('infoSlotsUnsupported')}</p>
        {/if}
      </section>
    {/if}
    <section class="panel" class:full-width={supportsFWUP || !!state.Firmware}>
      <h3><Icon name={device.Candidate.Port ? 'cable' : 'usb'} size={18} />{$t('infoConnection')}</h3>
      <dl>
        {#if device.Candidate.Port}
          <dt>{$t('infoPort')}</dt><dd>{device.Candidate.Port}</dd>
          <dt>{$t('infoBaud')}</dt><dd>{device.BaudRate.toLocaleString($locale)} bps</dd>
          {#if device.BaudEvidence}<dt>{$t('infoBaudEvidence')}</dt><dd>{baudEvidenceName(device.BaudEvidence, $t)}</dd>{/if}
        {:else}
          <dt>VID : PID</dt><dd>{hex(device.Candidate.VID, 4)} : {hex(device.Candidate.PID, 4)}</dd>
          <dt>{$t('infoBus')}</dt><dd>{device.Candidate.Bus} / {device.Candidate.Address}</dd>
        {/if}
        {#if supportsFWUP}
          <dt>{$t('infoFwupCaps')}</dt><dd>{hex(device.FWUP.Capabilities)}</dd>
        {:else}
          <dt>{$t('infoProtocols')}</dt><dd>{protocols?.map(protocol => protocol.toUpperCase()).join(', ')}</dd>
        {/if}
        <dt>{$t('infoDbg1Caps')}</dt><dd>{hex(device.DBG1.Capabilities)}</dd>
      </dl>
      {#if device.DebugError}<p class="inline-error">{$t('infoDbg1Error', { detail: translateMessage(device.DebugError, $t) })}</p>{/if}
      {#if device.BaudCacheError}<p class="inline-error">{$t('infoCacheError', { detail: translateMessage(device.BaudCacheError, $t) })}</p>{/if}
    </section>
  </div>
{/if}
