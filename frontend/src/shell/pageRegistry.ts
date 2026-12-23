import type { Component } from 'svelte';
import type { ConfigWriteResult, LogEntry, State } from '../../bindings/devicetool/app/models';
import type { ConfigEntry } from '../../bindings/devicetool/core/protocol/dbg1/models';
import type { ConfigEntryMeta } from '../configValidation';
import type { MessageKey, Translate } from '../i18n';
import type { IconName } from './icons';

/** 执行一次设备操作：占用操作锁、刷新状态并上报错误，失败时返回 undefined。 */
export type RunAction = <T>(action: () => Promise<T>) => Promise<T | undefined>;

export interface PageProps {
  state: State;
  busy: boolean;
  active?: boolean;
  ontoApp: () => void;
  onaction: RunAction;
  onopenPage: (id: string) => void;
  onerror: (message: string) => void;
}

export interface DebugTabProps {
  state: State;
  busy: boolean;
  active?: boolean;
  onaction: RunAction;
  onerror: (message: string) => void;
  logs: LogEntry[];
  dropped: number;
  exporting: boolean;
  onclearLogs: () => void;
  onexportLogs: () => void;
  data: unknown;
  loading: boolean;
  onreload: () => Promise<void>;
}

export interface ConfigEditorProps {
  entries: ConfigEntry[];
  loading: boolean;
  busy: boolean;
  unlocked: boolean;
  onreload: () => void;
  onsaveAll: (changes: { key: number; value: number }[]) => Promise<ConfigWriteResult[]>;
  onresetDefaults: () => Promise<void>;
  onreboot: () => void;
}

interface Page {
  id: string;
  title: MessageKey;
  icon?: IconName;
  order: number;
  always?: boolean;
  product?: string;
  component?: Component<PageProps>;
}

interface DebugSubtab {
  id: string;
  title: MessageKey;
  icon?: IconName;
  order: number;
  product?: string;
  features?: readonly string[];
  requiresDeclaration?: boolean;
  keepMounted?: boolean;
  load?: { feature: string; fetch: () => Promise<unknown> };
  component: Component<DebugTabProps>;
}

interface ConfigEditor {
  component?: Component<ConfigEditorProps>;
  title?: MessageKey;
  group?: (entry: ConfigEntry) => MessageKey;
  resetDetails?: MessageKey;
  /** 当前状态下写入受限时的提示。 */
  notice?: (state: State) => MessageKey | undefined;
  hint?: (entry: ConfigEntry, t: Translate) => string | undefined;
  timing?: (entry: ConfigEntry, t: Translate) => { text: string; warn?: boolean };
  choices?: (entry: ConfigEntryMeta, t: Translate) => ReadonlyArray<readonly [number, string]> | undefined;
}

type Feature = { page: string; id: string };

function add<T>(entries: Map<string, T>, key: string, entry: T) {
  if (entries.has(key)) throw new Error(`Duplicate registration: ${key}`);
  entries.set(key, entry);
}

function ordered<T extends { order: number }>(items: T[]): T[] {
  return items.sort((a, b) => a.order - b.order);
}

export function createPageRegistry() {
  const pages = new Map<string, Page>();
  const subtabs: DebugSubtab[] = [];
  const editors = new Map<string, ConfigEditor>();
  return {
    registerPage(page: Page) {
      add(pages, page.id, page);
    },
    resolvePages(product: string | undefined, declared: readonly Feature[] | null | undefined) {
      return ordered([...pages.values()].filter(page =>
        (!page.product || page.product === product) &&
        (page.always || declared?.some(feature => feature.page === page.id)),
      ));
    },
    registerDebugSubtab(tab: DebugSubtab) {
      if (subtabs.some(item => item.id === tab.id && (!item.product || !tab.product || item.product === tab.product))) {
        throw new Error(`Duplicate debug subtab: ${tab.id}`);
      }
      subtabs.push(tab);
    },
    resolveDebugSubtabs(product: string | undefined, declared: readonly Feature[] | null, available: readonly Feature[] | null) {
      return ordered(subtabs.filter(tab => {
        if (tab.product && tab.product !== product) return false;
        return !tab.requiresDeclaration || declared?.some(f => f.page === 'debug' && f.id === tab.id);
      })).map(tab => ({
        ...tab,
        enabled: (tab.features ?? [tab.id]).some(id => available?.some(f => f.page === 'debug' && f.id === id)),
      }));
    },
    registerConfigEditor(product: string, editor: ConfigEditor) {
      add(editors, product, editor);
    },
    getConfigEditor(product: string | undefined) {
      return product ? editors.get(product) : undefined;
    },
  };
}

export const {
  registerPage, resolvePages, registerDebugSubtab, resolveDebugSubtabs, registerConfigEditor, getConfigEditor,
} = createPageRegistry();
