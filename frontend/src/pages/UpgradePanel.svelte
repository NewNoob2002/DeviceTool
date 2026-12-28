<script lang="ts">
  import { UpgradeStep, type State } from '../../bindings/devicetool/app/models';
  import type { Transport } from '../../bindings/devicetool/core/product/models';
  import { InstallStage } from '../../bindings/devicetool/core/session/models';
  import { hex, modeName, version } from '../display';
  import { compareFirmwareVersion } from '../firmwareVersion';
  import { t, translateMessage } from '../i18n';
  import Icon from '../shell/Icon.svelte';

  let { state: snapshot, transport, busy, choose, install, cancel, verify, clearGuard, toApp }: {
    state: State;
    transport?: Transport;
    busy: boolean;
    choose: () => void;
    install: () => void;
    cancel: () => void;
    verify: () => void;
    clearGuard: (serial: string) => void;
    toApp: () => void;
  } = $props();

  type PipelineStatus = 'complete' | 'current' | 'failed' | 'warn' | 'pending';

  const image = $derived(snapshot.Image);
  const info = $derived(snapshot.Info);
  const device = $derived(snapshot.Device);
  const upgrade = $derived(snapshot.Upgrade);
  const blocked = $derived(['unknown', 'submitted', 'pending'].includes(upgrade.Status));
  const sameVersion = $derived(blocked && upgrade.Status !== 'submitted' && !!upgrade.Before && upgrade.Before === upgrade.Target);
  const canClearGuard = $derived(!!device?.SerialNumber && device.SerialNumber === upgrade.Serial);
  const protocols = $derived((device?.Descriptor.transport ?? transport)?.protocols);
  const direct = $derived(upgrade.DirectFlash || (!!protocols?.length && !protocols.includes('fwup')));
  const ota = $derived(upgrade.Status ? upgrade.OTA : !!device?.OTA);
  const compatible = $derived(!!image && (direct ? !!image.Format :
    !!info && image.HardwareID === info.HardwareID && image.BoardID === info.BoardID &&
    image.BoardRevision === info.BoardRevision && image.Size <= info.ImageCapacity));
  const supported = $derived(device?.Available?.some(f =>
    direct ? f.page === 'upgrade' : f.id === 'install' || f.id === 'enter_recovery') ?? false);
  const canChoose = $derived(supported && (direct || !!info?.ImageCapacity));
  const ready = $derived(supported && compatible && (direct || (snapshot.Config?.Provisioned && device?.SerialNumber)));

  const currentVersion = $derived(snapshot.Firmware?.Current ?? '');
  const relation = $derived(direct && image && snapshot.Firmware && upgrade.Status !== 'installing'
    ? compareFirmwareVersion(image.Version, currentVersion) : undefined);

  const isUSB = $derived((transport ?? device?.Descriptor.transport)?.kind === 'usb');
  const startedInApp = $derived(upgrade.Status ? upgrade.StartedInApp : device?.Mode === 'app');

  const allSteps = $derived(direct ? [
    { id: UpgradeStep.StepBegin, num: 1, label: $t('upgradeDirectPrepare'), detail: $t(ota ? 'upgradeOtaPrepareDetail' : 'upgradeDirectPrepareDetail') },
    { id: UpgradeStep.StepTransfer, num: 2, label: $t('upgradeDirectTransfer'), detail: $t(ota ? 'upgradeOtaTransferDetail' : 'upgradeDirectTransferDetail') },
    { id: UpgradeStep.StepVerifyCommit, num: 3, label: $t('upgradeDirectVerify'), detail: $t(ota ? 'upgradeOtaVerifyDetail' : 'upgradeDirectVerifyDetail') },
    { id: UpgradeStep.StepReconnectApp, num: 4, label: $t('upgradeDirectReconnect'), detail: $t(ota ? 'upgradeOtaReconnectDetail' : 'upgradeDirectReconnectDetail') },
  ] : [
    {
      id: UpgradeStep.StepPrepareApp,
      num: 1,
      label: $t('upgradeStepPrepareApp'),
      detail: isUSB ? $t('upgradeStepPrepareUSB') : $t('upgradeStepPrepareSerial'),
    },
    {
      id: UpgradeStep.StepEnterRecovery,
      num: 2,
      label: $t('upgradeStepEnterRecovery'),
      detail: $t('upgradeStepSendReboot'),
    },
    {
      id: UpgradeStep.StepConnectBoot,
      num: 3,
      label: isUSB ? $t('upgradeStepConnectUSB') : $t('upgradeStepConnectSerial'),
      detail: isUSB ? $t('upgradeStepWaitBootUSB') : $t('upgradeStepPollBootSerial'),
    },
    {
      id: UpgradeStep.StepVerifyBoot,
      num: 4,
      label: $t('upgradeStepVerifyBoot'),
      detail: 'PRODUCT_CONFIG + DEVICE_INFO',
    },
    {
      id: UpgradeStep.StepBegin,
      num: 5,
      label: $t('upgradeStepBegin'),
      detail: $t('upgradeStepEraseSecondary'),
    },
    {
      id: UpgradeStep.StepTransfer,
      num: 6,
      label: $t('upgradeStepTransfer'),
      detail: $t('upgradeStepCheckOffset'),
    },
    {
      id: UpgradeStep.StepVerifyCommit,
      num: 7,
      label: $t('upgradeStepVerifyCommit'),
      detail: $t('upgradeStepCheckReadback'),
    },
    {
      id: UpgradeStep.StepReconnectApp,
      num: 8,
      label: isUSB ? $t('upgradeStepReconnectUSBApp') : $t('upgradeStepReconnectSerialApp'),
      detail: $t('upgradeStepWaitSwap'),
    },
  ]);
  // 前三步用于从 App 切到 Boot。设备已在 Boot 时不执行，也不列出，其余步骤重新编号。
  const pipelineSteps = $derived(
    direct || startedInApp ? allSteps : allSteps.slice(3).map((step, i) => ({ ...step, num: i + 1 })),
  );

  const effectiveStep = $derived.by((): UpgradeStep => {
    if (upgrade.Step) return upgrade.Step;
    switch (upgrade.Stage) {
      case InstallStage.StageDeviceInfo:
        return UpgradeStep.StepVerifyBoot;
      case InstallStage.StageErasing:
        return UpgradeStep.StepBegin;
      case InstallStage.StageTransferring:
        return UpgradeStep.StepTransfer;
      case InstallStage.StageVerifying:
      case InstallStage.StageCommitting:
        return UpgradeStep.StepVerifyCommit;
      default:
        return UpgradeStep.$zero;
    }
  });

  const activeStepIndex = $derived(pipelineSteps.findIndex(s => s.id === effectiveStep));

  function stepStatus(index: number): PipelineStatus {
    if (!upgrade.Status) return 'pending';
    if (upgrade.Status === 'verified') return 'complete';
    if (upgrade.Status === 'installing' || upgrade.Status === 'submitted') {
      if (activeStepIndex < 0) return 'pending';
      if (index < activeStepIndex) return 'complete';
      if (index === activeStepIndex) return 'current';
      return 'pending';
    }
    if (activeStepIndex >= 0) {
      if (index < activeStepIndex) return 'complete';
      if (index === activeStepIndex) return upgrade.Status === 'failed' ? 'failed' : 'warn';
      return 'pending';
    }
    // 启动时从核对记录恢复且无阶段上下文：最后一步待核对，之前的视作已完成。
    if (index < pipelineSteps.length - 1) return 'complete';
    return 'warn';
  }

  function stepStatusText(st: PipelineStatus): string {
    switch (st) {
      case 'complete':
        return $t('upgradeStepComplete');
      case 'current':
        return $t('upgradeStepCurrent');
      case 'failed':
        return $t('upgradeStepFailed');
      case 'warn':
        return $t('upgradeStepNeedsVerification');
      default:
        return $t('upgradeStepPending');
    }
  }

  function stepShortName(step: UpgradeStep): string {
    const found = pipelineSteps.find(s => s.id === step);
    return found ? $t('upgradeLogStep', { num: found.num }) : $t('upgradeLogProtocol');
  }

  const protoLogs = $derived(upgrade.Logs ?? []);
  const transferPercent = $derived(
    upgrade.Total > 0 ? Math.min(100, Math.round((upgrade.Sent / upgrade.Total) * 1000) / 10) : 0,
  );
  const subStageHint = $derived.by(() => {
    if (upgrade.Status === 'installing') {
      if (direct) {
        if (upgrade.Stage === InstallStage.StageErasing) return $t('backend.upgrade.flashErase');
        if (effectiveStep === UpgradeStep.StepReconnectApp) return $t('backend.upgrade.flashReconnect');
        if (effectiveStep === UpgradeStep.StepVerifyCommit) return $t('backend.upgrade.flashVerify');
        if (effectiveStep === UpgradeStep.StepTransfer) return $t('upgradeDirectPercent', { percent: transferPercent.toFixed(1) });
        return $t(ota ? 'upgradeOtaPrepareDetail' : 'upgradeDirectPrepareDetail');
      }
      if (upgrade.Stage === InstallStage.StageErasing) return $t('upgradeHintErasing');
      if (upgrade.Stage === InstallStage.StageTransferring) return $t('upgradeHintTransferring', { percent: transferPercent.toFixed(1) });
      if (upgrade.Stage === InstallStage.StageVerifying) return $t('upgradeHintVerifying');
      if (upgrade.Stage === InstallStage.StageCommitting) return $t('upgradeHintCommitting');
      if (effectiveStep === UpgradeStep.StepEnterRecovery) return $t('upgradeHintEnterRecovery');
      if (effectiveStep === UpgradeStep.StepConnectBoot) return isUSB ? $t('upgradeHintConnectUSB') : $t('upgradeHintConnectSerial');
      return $t('upgradeHintVerifyBoot');
    }
    if (upgrade.Status === 'submitted') return $t('upgradeHintWaitForSwap');
    return '';
  });

  let accepted = $state(false);
  let clearing = $state(false);
  let serialConfirmation = $state('');

  function confirmClear(event: SubmitEvent) {
    event.preventDefault();
    if (!busy && canClearGuard && serialConfirmation === upgrade.Serial) clearGuard(serialConfirmation);
  }
</script>

{#if upgrade.Status && upgrade.Status !== 'installing'}
  <section class="panel upgrade-result" class:warn-panel={blocked} class:error-panel={upgrade.Status === 'failed'} class:ok-panel={upgrade.Status === 'verified'}>
    <h3>
      <Icon
        name={upgrade.Status === 'verified' ? 'check'
          : upgrade.Status === 'failed' ? 'error'
          : blocked ? 'warn'
          : 'info'}
        size={18}
      />
      {
        upgrade.Status === 'unknown' ? $t('upgradeResultUnknown') :
        upgrade.Status === 'pending' ? $t('upgradeResultPending') :
        upgrade.Status === 'submitted' ? $t('upgradeResultSubmitted') :
        upgrade.Status === 'verified' ? $t('upgradeResultVerified') :
        upgrade.Status === 'retryable' ? $t('upgradeResultRetryable') : $t('upgradeResultStopped')
      }
    </h3>
    <p>{translateMessage(upgrade.Message, $t)}</p>
    {#if upgrade.Serial}
      <dl>
        <dt>{$t('upgradeDeviceSerial')}</dt><dd>{upgrade.Serial}</dd>
        {#if !direct || upgrade.Before}<dt>{$t('upgradePreviousVersion')}</dt><dd>{upgrade.Before || '—'}</dd>{/if}
        <dt>{$t('upgradeTargetVersion')}</dt><dd>{upgrade.Target || '—'}</dd>
        {#if upgrade.Observed}<dt>{$t('upgradeObservedVersion')}</dt><dd>{upgrade.Observed}</dd>{/if}
      </dl>
    {/if}
    {#if blocked}
      <p class="muted">{$t('upgradeVerifyInstructions')}</p>
      {#if sameVersion}
        <p class="muted">{$t('upgradeSameVersionGuard')}</p>
      {/if}
      <div class="actions">
        <button class="primary" onclick={verify} disabled={busy}>{$t('upgradeVerify')}</button>
        {#if device?.Mode === 'boot' && device.CanReboot && device.SerialNumber}<button onclick={toApp} disabled={busy}>{$t('upgradeRebootToApp')}</button>{/if}
        {#if canClearGuard}
          <button onclick={() => { serialConfirmation = ''; clearing = true; }} disabled={busy || clearing}>{$t('upgradeClearGuard')}</button>
        {/if}
      </div>
      {#if clearing && canClearGuard}
        <form class="guard-confirm" onsubmit={confirmClear}>
          <p>{$t('upgradeClearGuardInstruction')} <strong class="mono">{upgrade.Serial}</strong></p>
          <label><span>{$t('upgradeDeviceSerial')}</span><input type="text" class="mono" bind:value={serialConfirmation} autocomplete="off" spellcheck="false" disabled={busy} /></label>
          <div class="actions">
            <button type="button" onclick={() => { clearing = false; }} disabled={busy}>{$t('upgradeCancelClear')}</button>
            <button type="submit" class="warn" disabled={busy || serialConfirmation !== upgrade.Serial} title={serialConfirmation !== upgrade.Serial ? $t('upgradeEnterOriginalSerial') : undefined}>{$t('upgradeConfirmClear')}</button>
          </div>
        </form>
      {/if}
    {/if}
  </section>
{/if}

{#if device || upgrade.Status === 'installing'}
  <section class="panel upgrade-image">
    <div class="panel-header">
      <h3><Icon name="file" size={18} />{$t('upgradeImageCompatibility')}</h3>
      <button onclick={() => { accepted = false; choose(); }} disabled={busy || blocked || !canChoose} title={blocked ? $t('upgradeVerifyFirst') : !supported ? $t('upgradeFirmwareUnsupported') : !canChoose ? $t('upgradeCapacityUnread') : undefined}>
        <Icon name="folder" size={16} />
        {$t('upgradeChooseImage')}
      </button>
    </div>
    {#if image}
      <div class="image-name"><strong>{image.Name}</strong><span class="mono muted">{image.Size.toLocaleString()} B</span></div>
      <dl>
        <dt>{$t('upgradeImageVersion')}</dt><dd>{image.Version || '—'}</dd>
        {#if direct}
          <dt>{$t('upgradeDirectProject')}</dt><dd>{image.ProjectName || '—'}</dd>
          <dt>{$t('upgradeDirectFormat')}</dt><dd>{image.Format}</dd>
          <dt>{$t('upgradeDirectOffset')}</dt><dd class="mono">{hex(image.FlashOffset)}</dd>
        {:else}
          <dt>{$t('upgradeHardwareID')}</dt><dd>{hex(image.HardwareID)}</dd>
          <dt>{$t('upgradeBoardRevision')}</dt><dd>{image.BoardID} / {image.BoardRevision}</dd>
        {/if}
      </dl>
    {:else}
      <p class="muted">{$t(ota ? 'upgradeOtaChooseInstructions' : direct ? 'upgradeDirectChooseInstructions' : 'upgradeChooseInstructions')}</p>
    {/if}
    {#if device && !direct}
      <div class="preflight">
        <span>{$t('upgradeDeviceApp')} <strong class="mono">{version(info?.ApplicationVersion)}</strong></span>
        <span>{$t('upgradeDeviceMode')} <strong>{modeName(device.Mode, $t)}</strong></span>
        <span>{$t('upgradeProductConfig')} <strong>{snapshot.Config ? (snapshot.Config.Provisioned ? $t('upgradeConfigProvisioned') : $t('upgradeConfigUnprovisioned')) : $t('upgradeConfigUnavailable')}</strong></span>
        {#if image && info}
          <span class:ok={compatible} class:warn={!compatible}>
            <Icon name={compatible ? 'check' : 'warn'} size={15} />
            {compatible ? $t('upgradeImageFits') : $t('upgradeImageDoesNotFit')}
          </span>
        {/if}
      </div>
    {/if}
    {#if direct && snapshot.Firmware}
      <div class="preflight">
        <span>{$t('upgradeDeviceVersion')} <strong class="mono">{currentVersion || $t('upgradeDeviceVersionUnknown')}</strong></span>
        {#if relation === 'newer'}
          <span class="ok"><Icon name="check" size={15} />{$t('upgradeDirectNewer')}</span>
        {/if}
      </div>
    {/if}
    {#if relation && relation !== 'newer'}
      {@const versions = { image: image?.Version || '—', current: currentVersion || $t('upgradeDeviceVersionUnknown') }}
      <p class="inline-warning warn">
        {relation === 'same' ? $t('upgradeDirectSame', versions)
          : relation === 'older' ? $t('upgradeDirectOlder', versions)
          : $t('upgradeDirectUnknown', versions)}
      </p>
    {/if}
    {#if !direct && image && info && image.Version === version(info.ApplicationVersion)}
      <p class="inline-warning warn">{$t('upgradeSameVersionImage')}</p>
    {/if}
    {#if !supported && device}<p class="inline-error">{$t('upgradeFirmwareUnsupported')}</p>{/if}
    {#if device && !direct && !device.SerialNumber}<p class="inline-error">{$t('upgradeMissingSerial')}</p>{/if}
    {#if ready && !blocked && upgrade.Status !== 'installing'}
      <label class="confirm"><input type="checkbox" bind:checked={accepted} /> {$t(ota ? 'upgradeOtaConfirm' : direct ? 'upgradeDirectConfirm' : 'upgradeConfirmDeviceAndVersion')}</label>
    {/if}
    <div class="actions">
      <button
        class="primary"
        disabled={busy || blocked || !ready || !accepted}
        title={blocked ? $t('upgradeVerifyFirst') : !ready ? $t(direct ? 'upgradeDirectImageRequired' : 'upgradeImageRequirements') : !accepted ? $t('upgradeCheckConfirmation') : undefined}
        onclick={() => { accepted = false; install(); }}
      >
        <Icon name="upgrade" size={16} />
        {!direct && device?.Mode === 'app' ? $t('upgradeEnterBootAndInstall') : $t('upgradeStartInstall')}
      </button>
      {#if upgrade.Status === 'installing'}
        <button class="danger" disabled={!snapshot.CanCancel} title={direct ? undefined : $t(snapshot.CanCancel ? 'upgradeAbortAndStayInBoot' : 'upgradeCannotAbortDuringCommit')} onclick={cancel}>
          <Icon name="close" size={16} />
          {$t('upgradeAbort')}
        </button>
        {#if !snapshot.CanCancel && !direct}
          <span class="subtle">{$t('upgradeCannotAbortPendingImage')}</span>
        {/if}
      {/if}
    </div>
  </section>
{/if}

{#if device || upgrade.Status}
  <section class="panel upgrade-progress">
    <div class="panel-header">
      <h3><Icon name="speed" size={18} />{$t('upgradePipelineTitle', { count: pipelineSteps.length })}</h3>
      <span class="badge" class:badge-info={upgrade.Status === 'installing' || upgrade.Status === 'submitted'} class:badge-ok={upgrade.Status === 'verified'} class:badge-warn={upgrade.Status === 'unknown' || upgrade.Status === 'pending'} class:badge-err={upgrade.Status === 'failed'}>
        <Icon
          name={upgrade.Status === 'verified' ? 'check'
            : upgrade.Status === 'failed' ? 'error'
            : upgrade.Status === 'unknown' || upgrade.Status === 'pending' ? 'warn'
            : 'dot'}
          size={14}
        />
        {
          !upgrade.Status ? $t(ota ? 'upgradeOtaEntry' : direct ? 'upgradeDirectEntry' : startedInApp ? 'upgradePipelineAppEntry' : 'upgradePipelineBootEntry') :
          upgrade.Status === 'installing' ? $t('upgradePipelineInstalling') :
          upgrade.Status === 'submitted' ? $t('upgradePipelineSubmitted') :
          upgrade.Status === 'verified' ? $t('upgradePipelineVerified') :
          upgrade.Status === 'failed' ? $t('upgradePipelineFailed') : $t('upgradeStepNeedsVerification')
        }
      </span>
    </div>

    <ol class="pipeline-steps" style:--columns={pipelineSteps.length > 5 ? 4 : pipelineSteps.length} aria-label={$t('upgradePipelineAriaLabel')}>
      {#each pipelineSteps as step, i (step.id)}
        {@const st = stepStatus(i)}
        <li
          class="pipeline-step"
          class:complete={st === 'complete'}
          class:current={st === 'current'}
          class:failed={st === 'failed'}
          class:warn={st === 'warn'}
          aria-current={st === 'current' ? 'step' : undefined}
        >
          <div class="pipeline-step-head">
            <span class="pipeline-step-num mono">
              {#if st === 'complete'}
                <Icon name="check" size={14} />
              {:else if st === 'failed'}
                <Icon name="error" size={14} />
              {:else}
                {step.num}
              {/if}
            </span>
            <strong class="pipeline-step-title">{step.label}</strong>
            <span class="pipeline-step-state">{stepStatusText(st)}</span>
          </div>
          <div class="pipeline-step-detail">{step.detail}</div>
        </li>
      {/each}
    </ol>

    {#if upgrade.Status === 'installing' || upgrade.Total > 0}
      <div class="transfer-box">
        {#if subStageHint}
          <div class="subtle" style="margin-bottom: 4px;">{subStageHint}</div>
        {/if}
        <progress value={upgrade.Sent} max={upgrade.Total || 1} aria-label={$t('upgradeTransferredBytes')}></progress>
        <div class="transfer-meta mono muted">
          <span>{upgrade.Total > 0 ? `${transferPercent.toFixed(1)}%` : '0.0%'}</span>
          <span>{upgrade.Sent.toLocaleString()} / {upgrade.Total.toLocaleString()} B</span>
        </div>
      </div>
    {/if}

    <details class="proto-logs" open={upgrade.Status === 'failed' || upgrade.Status === 'unknown'}>
      <summary>
        <span class="panel-inline-title"><Icon name="terminal" size={15} />{$t('upgradeLogTitle')}</span>
        <span class="badge mono">{$t('upgradeLogCount', { count: protoLogs.length })}</span>
      </summary>
      {#if protoLogs.length === 0}
        <p class="subtle proto-log-empty">{$t('upgradeLogEmpty')}</p>
      {:else}
        <div class="terminal proto-log-terminal" role="log" aria-label={$t('upgradeLogAriaLabel')}>
          {#each protoLogs as entry, idx (`${entry.Time}-${idx}`)}
            <div class="proto-log-line">
              <span class="muted">[{entry.Time}]</span>
              <span class="info">+{entry.ElapsedMs}ms</span>
              <span class="badge">{stepShortName(entry.Step)}</span>
              <span class:error={entry.Level === 'ERROR'} class:warn={entry.Level === 'WARN'}>{entry.Level === 'ERROR' ? $t('upgradeLogError') : entry.Level === 'WARN' ? $t('upgradeLogWarn') : entry.Level === 'INFO' ? $t('upgradeLogInfo') : entry.Level}</span>
              <span>{translateMessage(entry.Message, $t)}</span>
            </div>
          {/each}
        </div>
      {/if}
    </details>
  </section>
{/if}
