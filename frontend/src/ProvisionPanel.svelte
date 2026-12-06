<script lang="ts">
  import type { ProvisionResult, State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { hex, modeName } from './display';

  let {
    state: snapshot,
    busy,
    onprovision,
    onrefresh,
    ontoBoot,
  }: {
    state: State;
    busy: boolean;
    onprovision: (serial: string, hwVersion: string, pid: number) => Promise<ProvisionResult | undefined>;
    onrefresh: () => void;
    ontoBoot: () => void;
  } = $props();

  const device = $derived(snapshot.Device);
  const config = $derived(snapshot.Config);
  const isSLAM = $derived(device?.Candidate.Product === 'slam');
  const isBoot = $derived(device?.Mode === 'boot');

  let deviceSerial = $state('');
  let hardwareVersion = $state('1.1');
  let appPidHex = $state('0002');
  let showAdvancedPid = $state(false);
  let confirming = $state(false);
  let lastResult = $state<ProvisionResult | null>(null);
  let seededKey = $state('');

  $effect(() => {
    const key = `${device?.Key ?? ''}:${config?.Provisioned ?? ''}:${config?.DeviceSerial ?? ''}`;
    if (key !== seededKey && device) {
      seededKey = key;
      if (config?.Provisioned) {
        deviceSerial = config.DeviceSerial;
        hardwareVersion = config.HardwareVersion;
        appPidHex = (config.ApplicationPID || 2).toString(16).toUpperCase().padStart(4, '0');
      } else {
        deviceSerial = '';
        hardwareVersion = '1.1';
        appPidHex = '0002';
      }
      confirming = false;
      lastResult = null;
    }
  });

  const serialValid = $derived(/^[A-Za-z0-9]{1,32}$/.test(deviceSerial.trim()));
  const hwValid = $derived(/^[A-Za-z0-9.]{1,16}$/.test(hardwareVersion.trim()));
  const parsedPid = $derived.by(() => {
    const cleaned = appPidHex.trim().replace(/^0x/i, '');
    if (!/^[0-9a-fA-F]{1,4}$/.test(cleaned)) return NaN;
    return parseInt(cleaned, 16);
  });
  const pidValid = $derived(
    Number.isInteger(parsedPid) && (isSLAM ? parsedPid >= 0x0002 && parsedPid <= 0x00ff : parsedPid >= 1 && parsedPid <= 0xffff),
  );

  const exactMatch = $derived(
    !!config?.Provisioned &&
      config.DeviceSerial === deviceSerial.trim() &&
      config.HardwareVersion === hardwareVersion.trim() &&
      config.ApplicationPID === parsedPid,
  );
  const hasConflict = $derived(!!config?.Provisioned && !exactMatch);
  const canSubmit = $derived(isBoot && serialValid && hwValid && pidValid && !hasConflict && !busy);

  async function executeWrite() {
    if (!canSubmit) return;
    const res = await onprovision(deviceSerial.trim(), hardwareVersion.trim(), parsedPid);
    if (res) {
      lastResult = res;
      confirming = false;
    }
  }
</script>

{#if !device}
  <section class="panel"><p class="muted">请先连接设备。</p></section>
{:else}
  <section class="panel">
    <div class="panel-header">
      <h3>当前产品配置（只读）</h3>
      <div class="actions" style="margin-top: 0;">
        {#if config}
          <span class="badge" class:badge-ok={config.Provisioned} class:badge-warn={!config.Provisioned}>
            {config.Provisioned ? '已配置（已锁定）' : '未配置（待写入）'}
          </span>
        {/if}
        <button class="small-btn" onclick={onrefresh} disabled={busy}>刷新</button>
      </div>
    </div>
    {#if config}
      <dl>
        <dt>设备序列号 (DeviceSerial)</dt><dd>{config.DeviceSerial || '—'}</dd>
        <dt>硬件版本 (HardwareVersion)</dt><dd>{config.HardwareVersion || '—'}</dd>
        <dt>应用 PID (ApplicationPID)</dt>
        <dd>
          {hex(config.ApplicationPID, 4)}
          {#if !isSLAM}<span class="subtle">（沿用统一配置格式，串口产品保留值）</span>{/if}
        </dd>
      </dl>
    {:else}
      <p class="inline-error">{snapshot.ConfigError || '当前设备未读取到产品配置。'}</p>
    {/if}
  </section>

  {#if lastResult}
    <div class="notice ok-panel" style="margin-top: 10px;">
      <span>
        {lastResult.Status === 'already_provisioned_match'
          ? '设备已配置且参数一致（already provisioned），无需重复写入。'
          : `产品配置已一次性写入并回读确认：${lastResult.Config.DeviceSerial} / ${lastResult.Config.HardwareVersion} / ${hex(lastResult.Config.ApplicationPID, 4)}。`}
      </span>
      <button class="small-btn" onclick={() => { lastResult = null; }}>关闭</button>
    </div>
  {/if}

  <section class="panel">
    <div class="panel-header">
      <h3>一次性产品参数写入</h3>
      <span class="badge" class:boot-mode={isBoot} class:app-mode={!isBoot}>{modeName(device.Mode)}</span>
    </div>

    {#if !isBoot}
      <p class="muted" style="margin-top: 8px;">产品参数仅可在 Boot Recovery 中写入。当前处于 {modeName(device.Mode)}，表单已锁定为只读。</p>
      <div class="actions">
        <button
          class="primary"
          disabled={busy || !device.CanReboot || !device.SerialNumber}
          title={!device.CanReboot ? '当前固件未声明 REBOOT 能力' : !device.SerialNumber ? '未配置序列号的设备请手动复位进入 Boot Recovery' : undefined}
          onclick={ontoBoot}
        >进入 Boot Recovery</button>
        {#if !device.SerialNumber}
          <span class="subtle">未配置序列号的设备请手动复位进入 Boot Recovery。</span>
        {/if}
      </div>
    {/if}

    <div class="form-grid">
      <div class="field">
        <label for="prov-sn">设备序列号（1..32 位字母数字）</label>
        <input
          id="prov-sn"
          class="mono"
          type="text"
          maxlength="32"
          placeholder="例如 UH20260001"
          bind:value={deviceSerial}
          disabled={!isBoot || busy}
          autocomplete="off"
          spellcheck="false"
        />
        {#if deviceSerial.length > 0 && !serialValid}
          <span class="field-err">仅允许 ASCII 字母与数字（A-Z, a-z, 0-9），长度 1..32。</span>
        {/if}
      </div>

      <div class="field">
        <label for="prov-hw">硬件版本（1..16 位字母数字或 '.'）</label>
        <input
          id="prov-hw"
          class="mono"
          type="text"
          maxlength="16"
          placeholder="例如 1.1 或 V1.1"
          bind:value={hardwareVersion}
          disabled={!isBoot || busy}
          autocomplete="off"
          spellcheck="false"
        />
        {#if hardwareVersion.length > 0 && !hwValid}
          <span class="field-err">仅允许 ASCII 字母、数字或 '.'，长度 1..16。</span>
        {/if}
      </div>

      {#if isSLAM || showAdvancedPid}
        <div class="field">
          <label for="prov-pid">应用 PID（十六进制{isSLAM ? '，范围 0x0002..0x00FF' : '，默认 0x0002'}）</label>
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
            <span class="field-err">{isSLAM ? '请输入 0x0002..0x00FF 的合法十六进制 PID。' : '请输入 1..0xFFFF 的合法十六进制值。'}</span>
          {/if}
        </div>
      {:else}
        <div class="field">
          <span class="field-label">应用 PID（保留项）</span>
          <div>
            <span class="mono muted">0x{appPidHex}</span>
            <button class="small-btn" style="margin-left: 8px;" onclick={() => { showAdvancedPid = true; }}>展开高级项</button>
          </div>
        </div>
      {/if}
    </div>

    {#if exactMatch}
      <div class="notice ok-panel" style="margin-top: 12px; margin-bottom: 0;">
        <span>设备已配置且输入参数与当前值完全一致（already provisioned），无需重复写入。</span>
      </div>
    {/if}

    {#if hasConflict && config}
      <div class="panel error-panel" style="margin-top: 12px;">
        <strong>冲突拦截：Boot 只允许写入一次，禁止覆盖既有产品配置</strong>
        <div class="table-wrap">
          <table class="data-table">
            <thead><tr><th>字段</th><th>当前设备值</th><th>输入值</th></tr></thead>
            <tbody>
              <tr>
                <td>DeviceSerial</td>
                <td class="mono">{config.DeviceSerial}</td>
                <td class="mono" class:inline-error={config.DeviceSerial !== deviceSerial.trim()}>{deviceSerial.trim() || '—'}</td>
              </tr>
              <tr>
                <td>HardwareVersion</td>
                <td class="mono">{config.HardwareVersion}</td>
                <td class="mono" class:inline-error={config.HardwareVersion !== hardwareVersion.trim()}>{hardwareVersion.trim() || '—'}</td>
              </tr>
              <tr>
                <td>ApplicationPID</td>
                <td class="mono">{hex(config.ApplicationPID, 4)}</td>
                <td class="mono" class:inline-error={config.ApplicationPID !== parsedPid}>{Number.isInteger(parsedPid) ? hex(parsedPid, 4) : '非法'}</td>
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
          title={!isBoot ? '产品参数仅可在 Boot Recovery 中写入' : hasConflict ? '设备已配置且输入参数与当前值冲突，禁止覆盖' : (!serialValid || !hwValid || !pidValid) ? '请先修正标红的非法字段' : undefined}
          onclick={() => {
            if (exactMatch) {
              void executeWrite();
            } else {
              confirming = true;
            }
          }}
        >
          {exactMatch ? '核对幂等状态' : '写入产品配置…'}
        </button>
      {:else}
        <div class="panel warn-panel full-width" style="width: 100%;">
          <strong>确认一次性写入产品配置？</strong>
          <p class="subtle" style="margin-top: 4px;">
            写入后 <span class="mono">{deviceSerial.trim()} / {hardwareVersion.trim()} / {hex(parsedPid, 4)}</span> 将锁定在 product_kv 分区，除管理员出厂擦除外不可更改。
          </p>
          <div class="actions">
            <button onclick={() => { confirming = false; }} disabled={busy}>取消</button>
            <button class="primary" onclick={executeWrite} disabled={!canSubmit}>确认不可逆写入</button>
          </div>
        </div>
      {/if}
    </div>
  </section>
{/if}
