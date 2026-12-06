<script lang="ts">
  import type { State } from '../bindings/github.com/hc32-proj/devicetool/app/models';
  import { hex, modeName, version } from './display';
  let { state }: { state: State } = $props();
  const device = $derived(state.Device);
  const info = $derived(state.Info);
  const config = $derived(state.Config);
</script>

{#if device}
  <div class="info-grid">
    <section class="panel">
      <h3>产品身份</h3>
      <dl>
        <dt>产品</dt><dd>{device.Candidate.Product === 'slam' ? 'SLAM' : 'USBHost'}</dd>
        <dt>设备序列号</dt><dd>{device.SerialNumber || '未读到序列号'}</dd>
        <dt>硬件版本</dt><dd>{config?.HardwareVersion || '—'}</dd>
        <dt>产品配置</dt><dd>{config ? (config.Provisioned ? '已配置' : '未配置') : '不可用'}</dd>
        <dt>运行模式</dt><dd><span class="badge" class:app-mode={device.Mode === 'app'} class:boot-mode={device.Mode === 'boot'}>{modeName(device.Mode)}</span></dd>
      </dl>
      {#if state.ConfigError}<p class="inline-error">{state.ConfigError}</p>{/if}
    </section>
    <section class="panel">
      <h3>固件与槽容量</h3>
      {#if info}
        <dl>
          <dt>App 版本</dt><dd>{version(info.ApplicationVersion)}</dd>
          <dt>Boot 版本</dt><dd>{version(info.BootloaderVersion)}</dd>
          <dt>硬件 ID</dt><dd>{hex(info.HardwareID)}</dd>
          <dt>板卡 ID / 修订</dt><dd>{info.BoardID} / {info.BoardRevision}</dd>
          <dt>镜像容量</dt><dd>{info.ImageCapacity.toLocaleString()} B</dd>
          <dt>写入 / 擦除对齐</dt><dd>{info.WriteAlignment} / {info.EraseAlignment} B</dd>
        </dl>
      {:else}
        <p class:inline-error={state.InfoError}>{state.InfoError || '正在读取 DEVICE_INFO…'}</p>
      {/if}
    </section>
    <section class="panel full-width">
      <h3>连接与协议</h3>
      <dl>
        {#if device.Candidate.Port}
          <dt>端口</dt><dd>{device.Candidate.Port}</dd>
          <dt>当前波特率</dt><dd>{device.BaudRate.toLocaleString()} bps</dd>
          {#if device.BaudEvidence}<dt>波特率匹配依据</dt><dd>{device.BaudEvidence}</dd>{/if}
        {:else}
          <dt>VID : PID</dt><dd>{hex(device.Candidate.VID, 4)} : {hex(device.Candidate.PID, 4)}</dd>
          <dt>总线 / 地址</dt><dd>{device.Candidate.Bus} / {device.Candidate.Address}</dd>
        {/if}
        <dt>FWUP 能力位</dt><dd>{hex(device.FWUP.Capabilities)}</dd>
        <dt>DBG1 能力位</dt><dd>{hex(device.DBG1.Capabilities)}</dd>
      </dl>
      {#if device.DebugError}<p class="inline-error">DBG1：{device.DebugError}</p>{/if}
      {#if device.BaudCacheError}<p class="inline-error">波特率缓存：{device.BaudCacheError}</p>{/if}
    </section>
  </div>
{/if}
