<script lang="ts">
  import type { State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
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

  const stages = [
    { id: 'device_info', label: '检查设备' },
    { id: 'begin', label: '擦除槽' },
    { id: 'transferring', label: '传输' },
    { id: 'verifying', label: '设备校验' },
    { id: 'committing', label: '提交' },
  ];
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
  const stageIndex = $derived(stages.findIndex(stage => stage.id === upgrade.Stage));
  let accepted = $state(false);
  let clearing = $state(false);
  let serialConfirmation = $state('');

  function confirmClear(event: SubmitEvent) {
    event.preventDefault();
    if (!busy && canClearGuard && serialConfirmation === upgrade.Serial) clearGuard(serialConfirmation);
  }
</script>

{#if upgrade.Status && upgrade.Status !== 'installing'}
  <section class="panel upgrade-result" class:warn-panel={blocked} class:error-panel={upgrade.Status === 'failed'}>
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
        <button disabled={!snapshot.CanCancel} title={!snapshot.CanCancel ? '镜像已进入提交阶段，不可中止' : undefined} onclick={cancel}>取消升级</button>
        {#if !snapshot.CanCancel}
          <span class="subtle">镜像已标记待升级，不可中止</span>
        {/if}
      {/if}
    </div>
  </section>
{/if}

{#if upgrade.Status === 'installing'}
  <section class="panel upgrade-progress">
    <h3>安装进度</h3>
    <ol class="stages">
      {#each stages as stage, i (stage.id)}<li class:complete={i < stageIndex} class:current={i === stageIndex} aria-current={i === stageIndex ? 'step' : undefined}>{stage.label}</li>{/each}
    </ol>
    <progress value={upgrade.Sent} max={upgrade.Total || 1} aria-label="已传输字节"></progress>
    <div class="mono muted transfer">{upgrade.Sent.toLocaleString()} / {upgrade.Total.toLocaleString()} B</div>
  </section>
{/if}
