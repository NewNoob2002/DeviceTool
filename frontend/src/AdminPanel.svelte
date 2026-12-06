<script lang="ts">
  import type { State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { hasFeature } from './display';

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
  <section class="panel"><p class="muted">请先连接设备。</p></section>
{:else if device.Mode !== 'boot'}
  <section class="panel placeholder">
    <h3>管理员功能仅在 Boot Recovery 可用</h3>
    <p class="muted">挑战签名认证与出厂擦除由 Bootloader 执行（需 FWUP 能力位 5）。</p>
    <div class="actions">
      <button
        class="primary"
        disabled={busy || !device.CanReboot || !device.SerialNumber}
        title={!device.CanReboot ? '当前固件未声明 REBOOT 能力' : !device.SerialNumber ? '缺少设备序列号，请手动复位进入 Boot Recovery' : undefined}
        onclick={ontoBoot}
      >进入 Boot Recovery</button>
    </div>
  </section>
{:else if !supported}
  <section class="panel warn-panel">
    <h3>当前 Boot 固件未启用管理员能力（FWUP bit 5 = 0）</h3>
    <p>仅编入 <code>HC32_ADMIN_PUBLIC_KEY</code> 且 TRNG 自检通过的 Boot 固件开放管理员认证与出厂擦除。</p>
  </section>
{:else}
  <div class="notice" class:ok-panel={admin.Authenticated} class:warn-panel={!admin.Authenticated}>
    <span>
      {#if admin.Authenticated}
        <strong>管理员已授权（当前会话有效）</strong> — 断开、超时、ABORT、BEGIN、新 HELLO 或新挑战均会自动撤销权限。
      {:else}
        <strong>管理员未认证</strong> — 请按步骤获取 TRNG 挑战并提交 ECDSA-P256 签名。
      {/if}
    </span>
    <span class="badge" class:badge-ok={admin.Authenticated} class:badge-warn={!admin.Authenticated}>
      {admin.Authenticated ? '已授权' : '未授权'}
    </span>
  </div>

  <section class="panel">
    <div class="panel-header">
      <h3>步骤 1 · 获取 TRNG 挑战与签名认证</h3>
      <button class="primary" onclick={onchallenge} disabled={busy}>获取 TRNG 挑战 (0x20)</button>
    </div>
    <p class="subtle" style="margin-top: 6px;">
      每次挑战仅允许一次认证尝试；若签名校验失败（VERIFY_ERROR）会消耗当前挑战，须重新获取。
    </p>

    {#if admin.ChallengeHex}
      <div style="margin-top: 10px;">
        <div class="panel-header">
          <span class="field-label">32 字节 TRNG 挑战（Hex）</span>
          <button class="small-btn" onclick={copyChallenge}>{copied ? '已复制' : '复制挑战'}</button>
        </div>
        <div class="code-box">{admin.ChallengeHex}</div>
      </div>
    {:else}
      <p class="subtle" style="margin-top: 8px;">尚未持有有效挑战。点击「获取 TRNG 挑战」向设备请求 32 字节随机数。</p>
    {/if}

    <div class="actions" style="margin-top: 12px;">
      <div class="segmented" role="tablist" aria-label="签名方式">
        <button role="tab" aria-selected={authMode === 'key'} class:active={authMode === 'key'} onclick={() => { authMode = 'key'; }}>本地 ECDSA-P256 私钥文件</button>
        <button role="tab" aria-selected={authMode === 'signature'} class:active={authMode === 'signature'} onclick={() => { authMode = 'signature'; }}>外部 64 字节 r||s 签名</button>
      </div>
    </div>

    {#if authMode === 'key'}
      <div class="panel" style="margin-top: 10px; background: var(--bg-elevated);">
        <p class="subtle">
          私钥仅在本地进程内存中签名 <code>SHA-256("HC32-FWUP-ADMIN-V1" || challenge)</code>，绝不发送给设备或落盘保存。
        </p>
        <div class="actions">
          <button class="small-btn" onclick={onchooseKey} disabled={busy}>选择私钥 PEM…</button>
          {#if admin.KeyFileName}
            <span class="badge badge-info">{admin.KeyFileName} · fp:{admin.KeyFingerprint}</span>
            <button class="small-btn" onclick={onclearKey} disabled={busy}>卸载私钥</button>
          {:else}
            <span class="subtle">未加载私钥</span>
          {/if}
        </div>
        <div class="actions">
          <button
            class="primary"
            disabled={busy || !admin.ChallengeHex || !admin.KeyFileName}
            title={!admin.ChallengeHex ? '请先获取 TRNG 挑战' : !admin.KeyFileName ? '请先选择本地私钥 PEM 文件' : undefined}
            onclick={onauthKey}
          >使用私钥签名并认证 (0x21)</button>
        </div>
      </div>
    {:else}
      <div class="field" style="margin-top: 10px;">
        <label for="admin-sig">64 字节原始 r||s 签名（128 位十六进制，可含空格或冒号）</label>
        <textarea
          id="admin-sig"
          class="mono"
          rows="3"
          placeholder="粘贴 128 位十六进制原始签名…"
          bind:value={sigHex}
          disabled={busy}
        ></textarea>
        <div class="actions">
          <button
            class="primary"
            disabled={busy || !admin.ChallengeHex || sigHex.trim().length < 128}
            title={!admin.ChallengeHex ? '请先获取 TRNG 挑战' : sigHex.trim().length < 128 ? '请输入完整 128 位十六进制 r||s 签名' : undefined}
            onclick={() => { onauthSig(sigHex); sigHex = ''; }}
          >提交外部签名认证 (0x21)</button>
        </div>
      </div>
    {/if}
  </section>

  <section class="panel" class:error-panel={admin.Authenticated}>
    <div class="panel-header">
      <h3>步骤 2 · 出厂擦除（FACTORY_ERASE 0x22 · 高危）</h3>
      <span class="badge badge-err">不可逆操作</span>
    </div>
    <p style="margin-top: 8px;">
      按断电安全顺序依次擦除 <strong>Secondary → Scratch → Primary → product_kv</strong> 并复位，<strong>保留 app_kv 应用配置分区</strong>。擦除后设备停留在 Boot Recovery 并恢复未产测状态。
    </p>
    <div class="field" style="margin-top: 10px; max-width: 340px;">
      <label for="erase-confirm">请输入当前设备序列号 <strong class="mono">{expectedSerial}</strong> 以解锁擦除按钮</label>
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
        title={!admin.Authenticated ? '请先完成步骤 1 的管理员签名认证' : confirmSerial.trim() !== expectedSerial ? `请准确输入设备序列号 ${expectedSerial}` : undefined}
        onclick={() => { onerase(confirmSerial.trim()); confirmSerial = ''; }}
      >确认执行出厂擦除</button>
    </div>
  </section>
{/if}
