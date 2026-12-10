import { registerConfigEditor, registerDebugSubtab, registerPage } from '../../shell/pageRegistry';
import ExtSpeakerRegistersTab from './ExtSpeakerRegistersTab.svelte';
import ExtSpeakerTelemetryTab from './ExtSpeakerTelemetryTab.svelte';
import SpeakerPanel from './SpeakerPanel.svelte';
import { registersTab, speakerPage, telemetryTab } from './registration';

registerPage({ ...speakerPage, component: SpeakerPanel });
registerDebugSubtab({ ...telemetryTab, component: ExtSpeakerTelemetryTab });
registerDebugSubtab({ ...registersTab, component: ExtSpeakerRegistersTab });
registerConfigEditor(speakerPage.product, {
  hint(entry, t) {
    if (entry.Name === 'audio.volume') return t('speakerVolumeHint');
  },
});
