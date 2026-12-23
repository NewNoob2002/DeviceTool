import { registerConfigEditor, registerDebugSubtab, registerPage } from '../../shell/pageRegistry';
import ExtSpeakerRegistersTab from './ExtSpeakerRegistersTab.svelte';
import ExtSpeakerTelemetryTab from './ExtSpeakerTelemetryTab.svelte';
import SpeakerPanel from './SpeakerPanel.svelte';
import { registersTab, speakerPage, telemetryTab } from './registration';
import { speakerModeNotice, type ExtSpeakerTelemetryView } from './types';

registerPage({ ...speakerPage, component: SpeakerPanel });
registerDebugSubtab({ ...telemetryTab, component: ExtSpeakerTelemetryTab });
registerDebugSubtab({ ...registersTab, component: ExtSpeakerRegistersTab });
registerConfigEditor(speakerPage.product, {
  notice: state => speakerModeNotice((state.Telemetry?.Product as ExtSpeakerTelemetryView | null)?.Speaker?.Mode),
  hint(entry, t) {
    if (entry.Name === 'audio.volume') return t('speakerVolumeHint');
  },
});
