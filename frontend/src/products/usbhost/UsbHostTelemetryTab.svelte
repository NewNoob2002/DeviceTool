<script lang="ts">
  import { decodeResetCause } from '../../display';
  import { t } from '../../i18n';
  import SystemHealth from '../../pages/SystemHealth.svelte';
  import type { DebugTabProps } from '../../shell/pageRegistry';

  let { state: snapshot }: Pick<DebugTabProps, 'state'> = $props();
</script>

<SystemHealth state={snapshot} decodeReset={value => decodeResetCause(value, $t)} />
