import { registerDebugSubtab, registerPage } from '../shell/pageRegistry';
import DebugConfigTab from './DebugConfigTab.svelte';
import DebugLogsTab from './DebugLogsTab.svelte';

registerPage({ id: 'info', title: 'shellInfo', icon: 'info', order: 10, always: true });
registerPage({ id: 'upgrade', title: 'shellUpgrade', icon: 'upgrade', order: 20, always: true });
registerPage({ id: 'slots', title: 'shellSlots', icon: 'layers', order: 30 });
registerPage({ id: 'production', title: 'shellProduction', icon: 'tag', order: 40 });
registerPage({ id: 'admin', title: 'shellAdmin', icon: 'shield', order: 50 });
registerPage({ id: 'debug', title: 'shellDebug', icon: 'terminal', order: 60 });

registerDebugSubtab({ id: 'config', title: 'debugConfigTab', icon: 'tune', order: 25, component: DebugConfigTab });
registerDebugSubtab({ id: 'logs', title: 'debugLogsTab', icon: 'logs', order: 40, component: DebugLogsTab });
