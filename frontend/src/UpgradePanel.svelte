<script lang="ts">
  import { UpgradeStep, type State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { InstallStage } from '../bindings/github.com/hc32-proj/devicetool/core/session/models';
  import { hex, modeName, version } from './display';

  let { state: snapshot, busy, choose, install, cancel, verify, clearGuard, toApp }: {
    state: State;
    busy: boolean;
    choose: () => void;
    install: () => void;
    cancel: () => void;
    verify: () => void;
    clearGuard: (serial: string) => void;
    toApp: () => void;
  } = $props();

  type PipelineStatus = 'complete' | 'current' | 'failed' | 'warn' | 'skipped' | 'pending';

  const image = $derived(snapshot.Image);
  const info = $derived(snapshot.Info);
  const device = $derived(snapshot.Device);
  const upgrade = $derived(snapshot.Upgrade);
  const blocked = $derived(['unknown', 'submitted', 'pending'].includes(upgrade.Status));
  const sameVersion = $derived(blocked && upgrade.Status !== 'submitted' && !!upgrade.Before && upgrade.Before === upgrade.Target);
  const canClearGuard = $derived(!!device?.SerialNumber && device.SerialNumber === upgrade.Serial);
  const compatible = $derived(!!image && !!info && image.HardwareID === info.HardwareID && image.BoardID === info.BoardID && image.BoardRevision === info.BoardRevision && image.Size <= info.ImageCapacity);
  const supported = $derived(device?.Available?.some(f => f.id === 'install' || f.id === 'enter_recovery') ?? false);
  const ready = $derived(supported && compatible && snapshot.Config?.Provisioned && device?.SerialNumber);

  const isSLAM = $derived((upgrade.Product || device?.Candidate.Product) === 'slam');
  const startedInApp = $derived(upgrade.Status ? upgrade.StartedInApp : device?.Mode === 'app');

  const pipelineSteps = $derived([
    {
      id: UpgradeStep.StepPrepareApp,
      num: 1,
      label: '连接并校验 App',
      detail: isSLAM ? '锁定 USB 序列号与旧版本' : '确认串口波特率与基准序列号',
    },
    {
      id: UpgradeStep.StepEnterRecovery,
      num: 2,
      label: '请求进入 Recovery',
      detail: '发送 FWUP REBOOT(1)',
    },
    {
      id: UpgradeStep.StepConnectBoot,
      num: 3,
      label: isSLAM ? 'USB Boot 重枚举' : '切换 Boot 115200 握手',
      detail: isSLAM ? '等待 PID 0x0001 并核对序列号' : '固定 115200 轮询 HELLO(seq=0)',
    },
    {
      id: UpgradeStep.StepVerifyBoot,
      num: 4,
      label: '核对身份与容量',
      detail: 'PRODUCT_CONFIG + DEVICE_INFO',
    },
    {
      id: UpgradeStep.StepBegin,
      num: 5,
      label: '准备写入 (BEGIN)',
      detail: '擦除 Secondary 槽 (4 s 超时)',
    },
    {
      id: UpgradeStep.StepTransfer,
      num: 6,
      label: '分片传输 (DATA)',
      detail: '每帧 ≤ 508 B 校验偏移',
    },
    {
      id: UpgradeStep.StepVerifyCommit,
      num: 7,
      label: '校验与提交 (END/COMMIT)',
      detail: 'CRC32 回读校验并标记待升级',
    },
    {
      id: UpgradeStep.StepReconnectApp,
      num: 8,
      label: isSLAM ? '重枚举 App 并核对' : '切回 App 并核对',
      detail: '等待 boot_go 交换并核对版本',
    },
  ]);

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
    if (!startedInApp && index < 3) return 'skipped';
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
    // 启动时从核对记录恢复且无阶段上下文：前 7 步视作已完成或跳过，第 8 步待核对。
    if (index < 7) return 'complete';
    return 'warn';
  }

  function stepStatusText(st: PipelineStatus): string {
    switch (st) {
      case 'complete':
        return '完成';
      case 'current':
        return '进行中';
      case 'failed':
        return '中止';
      case 'warn':
        return '待核对';
      case 'skipped':
        return '已跳过';
      default:
        return '待执行';
    }
  }

  function stepShortName(step: UpgradeStep): string {
    const found = pipelineSteps.find(s => s.id === step);
    return found ? `步骤${found.num}` : '协议';
  }

  const protoLogs = $derived(upgrade.Logs ?? []);
  const transferPercent = $derived(
    upgrade.Total > 0 ? Math.min(100, Math.round((upgrade.Sent / upgrade.Total) * 1000) / 10) : 0,
  );
  const subStageHint = $derived.by(() => {
    if (upgrade.Status === 'installing') {
      if (upgrade.Stage === InstallStage.StageErasing) return '正在擦除 Secondary 槽（BEGIN 超时 4 s）…';
      if (upgrade.Stage === InstallStage.StageTransferring) return `正在分片传输 DATA（${transferPercent.toFixed(1)}%）…`;
      if (upgrade.Stage === InstallStage.StageVerifying) return '正在执行 END 回读 CRC32 校验（超时 3 s）…';
      if (upgrade.Stage === InstallStage.StageCommitting) return '正在执行 COMMIT 提交并复位（不可中止）…';
      if (effectiveStep === UpgradeStep.StepEnterRecovery) return '正在发送 FWUP REBOOT(1) 切入 Boot Recovery…';
      if (effectiveStep === UpgradeStep.StepConnectBoot) return isSLAM ? '正在等待 USB 重枚举 Boot PID 0x0001…' : '正在以 115200 bps 轮询 Boot HELLO(seq=0)…';
      return '正在核对 Boot 身份与槽容量…';
    }
    if (upgrade.Status === 'submitted') return 'COMMIT 已确认，正在等待 Boot 完成镜像交换并重连 App…';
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
    <h3>{upgrade.Status === 'unknown' ? '结果未知，请核对' : upgrade.Status === 'pending' ? '镜像等待交换' : upgrade.Status === 'submitted' ? '已提交，等待核对' : upgrade.Status === 'verified' ? '升级已核对' : upgrade.Status === 'retryable' ? '核对完成，可重试' : '升级已停止'}</h3>
    <p>{upgrade.Message}</p>
    {#if upgrade.Serial}
      <dl>
        <dt>设备序列号</dt><dd>{upgrade.Serial}</dd>
        <dt>升级前版本</dt><dd>{upgrade.Before || '—'}</dd>
        <dt>目标版本</dt><dd>{upgrade.Target || '—'}</dd>
        {#if upgrade.Observed}<dt>当前 App 版本</dt><dd>{upgrade.Observed}</dd>{/if}
      </dl>
    {/if}
    {#if blocked}
      <p class="muted">重连同一序列号的设备。Boot 下先检查 Secondary，App 下核对当前版本。</p>
      {#if sameVersion}
        <p class="muted">这是同版本重装，App 版本号无法判断此次提交是否生效。确认原设备的实际状态后，可手动清除核对记录。</p>
      {/if}
      <div class="actions">
        <button class="primary" onclick={verify} disabled={busy}>重连并核对</button>
        {#if device?.Mode === 'boot' && device.CanReboot && device.SerialNumber}<button onclick={toApp} disabled={busy}>重启至 App</button>{/if}
        {#if canClearGuard}
          <button onclick={() => { serialConfirmation = ''; clearing = true; }} disabled={busy || clearing}>清除核对记录…</button>
        {/if}
      </div>
      {#if clearing && canClearGuard}
        <form class="guard-confirm" onsubmit={confirmClear}>
          <p>清除记录会解除升级阻断。请先独立确认设备状态，再输入原设备序列号 <strong class="mono">{upgrade.Serial}</strong>。</p>
          <label><span>设备序列号</span><input type="text" class="mono" bind:value={serialConfirmation} autocomplete="off" spellcheck="false" disabled={busy} /></label>
          <div class="actions">
            <button type="button" onclick={() => { clearing = false; }} disabled={busy}>取消</button>
            <button type="submit" class="warn" disabled={busy || serialConfirmation !== upgrade.Serial} title={serialConfirmation !== upgrade.Serial ? '请先准确输入原设备序列号' : undefined}>确认清除并解除阻断</button>
          </div>
        </form>
      {/if}
    {/if}
  </section>
{/if}

{#if device || upgrade.Status === 'installing'}
  <section class="panel upgrade-image">
    <div class="panel-header"><h3>镜像与兼容性</h3><button onclick={() => { accepted = false; choose(); }} disabled={busy || blocked || !supported || !info?.ImageCapacity} title={blocked ? '请先完成升级结果核对' : !supported ? '当前固件未声明此模式升级能力' : !info?.ImageCapacity ? '尚未读取到设备镜像容量' : undefined}>选择固件…</button></div>
    {#if image}
      <div class="image-name"><strong>{image.Name}</strong><span class="mono muted">{image.Size.toLocaleString()} B</span></div>
      <dl>
        <dt>镜像版本</dt><dd>{image.Version}</dd>
        <dt>硬件 ID</dt><dd>{hex(image.HardwareID)}</dd>
        <dt>板卡 ID / 修订</dt><dd>{image.BoardID} / {image.BoardRevision}</dd>
      </dl>
    {:else}
      <p class="muted">选择包含兼容性信息的已签名 MCUboot .bin 镜像。</p>
    {/if}
    {#if device}
      <div class="preflight">
        <span>设备 App <strong class="mono">{version(info?.ApplicationVersion)}</strong></span>
        <span>运行模式 <strong>{modeName(device.Mode)}</strong></span>
        <span>产品配置 <strong>{snapshot.Config ? (snapshot.Config.Provisioned ? '已配置' : '未配置') : '不可用'}</strong></span>
        {#if image && info}<span class:warn={!compatible}>{compatible ? '兼容性与容量匹配' : '兼容性或容量不匹配'}</span>{/if}
      </div>
    {/if}
    {#if image && info && image.Version === version(info.ApplicationVersion)}
      <p class="inline-warning warn">镜像与当前 App 版本相同。如果提交结果未知，需要独立核对设备状态。</p>
    {/if}
    {#if !supported && device}<p class="inline-error">当前固件未声明此模式所需的升级能力。</p>{/if}
    {#if device && !device.SerialNumber}<p class="inline-error">缺少设备序列号，无法核对复位后的设备身份。</p>{/if}
    {#if ready && !blocked && upgrade.Status !== 'installing'}
      <label class="confirm"><input type="checkbox" bind:checked={accepted} /> 我已核对设备序列号与目标固件版本</label>
    {/if}
    <div class="actions">
      <button
        class="primary"
        disabled={busy || blocked || !ready || !accepted}
        title={blocked ? '请先完成升级结果核对' : !ready ? '需要兼容镜像、已产测序列号及对应升级能力' : !accepted ? '请先勾选核对确认框' : undefined}
        onclick={() => { accepted = false; install(); }}
      >{device?.Mode === 'app' ? '进入 Boot 并升级' : '开始升级'}</button>
      {#if upgrade.Status === 'installing'}
        <button class="danger" disabled={!snapshot.CanCancel} title={!snapshot.CanCancel ? '镜像已进入提交阶段，不可中止' : '中止当前未提交的升级并留在 Boot'} onclick={cancel}>中止升级 (ABORT)</button>
        {#if !snapshot.CanCancel}
          <span class="subtle">镜像已标记待升级，不可中止</span>
        {/if}
      {/if}
    </div>
  </section>
{/if}

{#if device || upgrade.Status}
  <section class="panel upgrade-progress">
    <div class="panel-header">
      <h3>升级流水线 (8 步)</h3>
      <span class="badge" class:badge-info={upgrade.Status === 'installing' || upgrade.Status === 'submitted'} class:badge-ok={upgrade.Status === 'verified'} class:badge-warn={upgrade.Status === 'unknown' || upgrade.Status === 'pending'} class:badge-err={upgrade.Status === 'failed'}>
        {!upgrade.Status ? (startedInApp ? 'App 入口 · 完整 8 步' : 'Boot 入口 · 跳过步骤 1–3') : upgrade.Status === 'installing' ? '执行中' : upgrade.Status === 'submitted' ? '等待重连核对' : upgrade.Status === 'verified' ? '已核对完成' : upgrade.Status === 'failed' ? '已中止' : '待核对'}
      </span>
    </div>

    <ol class="pipeline-steps" aria-label="固件升级 8 步流水线">
      {#each pipelineSteps as step, i (step.id)}
        {@const st = stepStatus(i)}
        <li
          class="pipeline-step"
          class:complete={st === 'complete'}
          class:current={st === 'current'}
          class:failed={st === 'failed'}
          class:warn={st === 'warn'}
          class:skipped={st === 'skipped'}
          aria-current={st === 'current' ? 'step' : undefined}
        >
          <div class="pipeline-step-head">
            <span class="pipeline-step-num mono">{st === 'complete' ? '✓' : st === 'failed' ? '×' : st === 'skipped' ? '—' : step.num}</span>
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
        <progress value={upgrade.Sent} max={upgrade.Total || 1} aria-label="已传输字节"></progress>
        <div class="transfer-meta mono muted">
          <span>{upgrade.Total > 0 ? `${transferPercent.toFixed(1)}%` : '0.0%'}</span>
          <span>{upgrade.Sent.toLocaleString()} / {upgrade.Total.toLocaleString()} B</span>
        </div>
      </div>
    {/if}

    <details class="proto-logs" open={upgrade.Status === 'failed' || upgrade.Status === 'unknown'}>
      <summary>
        <span>协议交互明细日志</span>
        <span class="badge mono">{protoLogs.length} 条</span>
      </summary>
      {#if protoLogs.length === 0}
        <p class="subtle proto-log-empty">发起升级后，此处将按步骤记录关键协议交互（REBOOT / HELLO / BEGIN / DATA / END / COMMIT）与阶段耗时。</p>
      {:else}
        <div class="terminal proto-log-terminal" role="log" aria-label="升级协议明细日志">
          {#each protoLogs as entry, idx (`${entry.Time}-${idx}`)}
            <div class="proto-log-line">
              <span class="muted">[{entry.Time}]</span>
              <span class="info">+{entry.ElapsedMs}ms</span>
              <span class="badge">{stepShortName(entry.Step)}</span>
              <span class:error={entry.Level === 'ERROR'} class:warn={entry.Level === 'WARN'}>{entry.Level}</span>
              <span>{entry.Message}</span>
            </div>
          {/each}
        </div>
      {/if}
    </details>
  </section>
{/if}
