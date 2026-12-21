import { registerConfigEditor, registerDebugSubtab } from '../../shell/pageRegistry';
import SlamRegistersTab from './SlamRegistersTab.svelte';
import SlamTelemetryTab from './SlamTelemetryTab.svelte';

registerDebugSubtab({
  id: 'telemetry', product: 'slam', title: 'debugTelemetryTab', icon: 'bolt', order: 10, component: SlamTelemetryTab,
});
registerDebugSubtab({
  id: 'registers', product: 'slam', title: 'debugRegistersTab', icon: 'grid', order: 30,
  requiresDeclaration: true, keepMounted: true, component: SlamRegistersTab,
});
registerConfigEditor('slam', {
  title: 'debugSlamConfig',
  groupTitle: 'debugSlamPowerConfig',
  resetDetails: 'debugResetSlamConfigDetails',
  hint(entry, t) {
    if (entry.Name === 'charge_current_limit') return t('debugChargeCurrentLimitHint');
    if (entry.Name === 'led_override') return t('debugLedOverrideHint');
  },
  timing(entry, t) {
    return entry.Key === 6
      ? { text: t('debugApplyRuntimeOnly'), warn: true }
      : { text: t('debugApplyPersisted') };
  },
  choices(entry, t) {
    if (entry.Name === 'led_override') {
      return [
        [0, t('debugLedNormal')], [1, t('debugLedOff')], [2, t('debugLedRed')], [3, t('debugLedBlue')], [4, t('debugLedRedBlue')],
      ];
    }
  },
});
