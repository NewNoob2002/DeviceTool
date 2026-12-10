import { registerDebugSubtab, registerPage } from '../shell/pageRegistry';
import DebugConfigTab from './DebugConfigTab.svelte';
import DebugLogsTab from './DebugLogsTab.svelte';

registerPage({ id: 'info', title: 'shellInfo', order: 10, always: true });
registerPage({ id: 'upgrade', title: 'shellUpgrade', order: 20, always: true });
registerPage({ id: 'slots', title: 'shellSlots', order: 30 });
registerPage({ id: 'production', title: 'shellProduction', order: 40 });
registerPage({ id: 'admin', title: 'shellAdmin', order: 50 });
registerPage({ id: 'debug', title: 'shellDebug', order: 60 });

registerDebugSubtab({ id: 'config', title: 'debugConfigTab', order: 25, component: DebugConfigTab });
registerDebugSubtab({ id: 'logs', title: 'debugLogsTab', order: 40, component: DebugLogsTab });
