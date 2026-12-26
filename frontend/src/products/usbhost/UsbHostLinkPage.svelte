<script lang="ts">
  import AppGate from '../../pages/AppGate.svelte';
  import MaintenanceLock from '../../pages/MaintenanceLock.svelte';
  import TelemetryBar from '../../pages/TelemetryBar.svelte';
  import { createUnlockClock } from '../../pages/unlock.svelte';
  import type { PageProps } from '../../shell/pageRegistry';
  import UsbHostForwarding from './UsbHostForwarding.svelte';
  import UsbHostLinkStatus from './UsbHostLinkStatus.svelte';

  let { state: snapshot, busy, active = true, ontoApp, onaction }: PageProps = $props();
  const lock = createUnlockClock(() => snapshot.Debug, () => active);
</script>

<AppGate state={snapshot} {busy} {ontoApp}>
  <TelemetryBar state={snapshot} {busy} {active} {onaction}>
    <MaintenanceLock state={snapshot} {busy} seconds={lock.seconds} {onaction} />
  </TelemetryBar>
  <UsbHostLinkStatus state={snapshot} {busy} unlocked={lock.unlocked} {onaction} />
  <UsbHostForwarding state={snapshot} {busy} unlocked={lock.unlocked} {onaction} />
</AppGate>
