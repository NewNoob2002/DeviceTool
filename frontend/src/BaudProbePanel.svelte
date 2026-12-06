<script lang="ts">
  import type { SerialBaudProbeEvent } from '../bindings/github.com/hc32-proj/devicetool/app/models';

  let { probe }: { probe: SerialBaudProbeEvent } = $props();

  const candidates = $derived(probe.candidates ?? []);

  function phaseBadge(phase: string): string {
    switch (phase) {
      case 'passive':
        return '阶段 1 · 被动监听 (1.2 s/档)';
      case 'active':
        return '阶段 2 · 主动探测 (150 ms/档)';
      case 'boot_window':
        return '阶段 3 · Boot 300 ms 窗口捕获';
      default:
        return '正在匹配波特率';
    }
  }

  function phaseDesc(phase: string): string {
    switch (phase) {
      case 'passive':
        return '只听不发，尝试解析 CRC 正确的 RTCM3 或 FWUP/DBG1 帧；下游持续输出数据时无需发包即可命中。';
      case 'active':
        return '被动阶段未命中，正在依次发送 FWUP HELLO(seq=0) 等待合法应答（速率不匹配时设备静默丢弃，无副作用）。';
      case 'boot_window':
        return '正在以固定 115200 bps 间隔 25 ms 发送 HELLO(seq=0)，请立即给目标板重新上电或按复位键（捕获窗口 300 ms）。';
      default:
        return '正在尝试匹配串口波特率…';
    }
  }

  function evidenceLabel(evidence?: string): string {
    switch (evidence) {
      case 'rtcm':
        return '被动命中 RTCM3';
      case 'maintenance':
        return '被动命中维护帧';
      case 'hello':
        return '主动命中 FWUP HELLO';
      default:
        return '已命中';
    }
  }
</script>

<section class="panel info-panel baud-probe-panel" role="status" aria-live="polite" aria-label="RS232 波特率自动匹配进度">
  <div class="panel-header">
    <div class="baud-probe-title">
      <span class="activity-dot" aria-hidden="true"></span>
      <h3>RS232 波特率自动匹配</h3>
      {#if probe.port}<span class="badge mono">{probe.port}</span>{/if}
    </div>
    <span class="badge badge-info">{phaseBadge(probe.phase)}</span>
  </div>

  <p class="subtle" style="margin-top: 6px;">{phaseDesc(probe.phase)}</p>

  {#if candidates.length > 0}
    <div class="baud-capsules" role="list" aria-label="候选波特率列表">
      {#each candidates as item (item.baud)}
        <span
          role="listitem"
          class="baud-capsule mono"
          class:pending={item.status === 'pending'}
          class:probing={item.status === 'probing'}
          class:failed={item.status === 'failed'}
          class:matched={item.status === 'matched'}
          title={item.status === 'failed' && item.reason ? `失败原因：${item.reason}` : item.status === 'matched' ? evidenceLabel(item.evidence) : undefined}
        >
          {#if item.status === 'probing'}
            <span class="capsule-dot" aria-hidden="true"></span>
          {:else if item.status === 'matched'}
            <span aria-hidden="true">✓</span>
          {:else if item.status === 'failed'}
            <span aria-hidden="true">×</span>
          {:else}
            <span aria-hidden="true">○</span>
          {/if}
          <span>{item.baud}</span>
          {#if item.status === 'probing'}
            <span class="capsule-note">检测中</span>
          {:else if item.status === 'matched'}
            <span class="capsule-note">{evidenceLabel(item.evidence)}</span>
          {/if}
        </span>
      {/each}
    </div>
  {/if}
</section>
