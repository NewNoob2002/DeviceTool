import { derived, writable } from 'svelte/store';
import { en as backendEn, zh as backendZh } from './messages/backend.ts';
import { en as debugEn, zh as debugZh } from './messages/debug.ts';
import { en as maintenanceEn, zh as maintenanceZh } from './messages/maintenance.ts';
import { en as monitorEn, zh as monitorZh } from './messages/monitor.ts';
import { en as shellEn, zh as shellZh } from './messages/shell.ts';
import { en as speakerEn, zh as speakerZh } from './messages/speaker.ts';

export type Locale = 'zh-CN' | 'en';
export const localeStorageKey = 'devicetool-locale';

export const dictionaries = {
  'zh-CN': { ...shellZh, ...monitorZh, ...debugZh, ...maintenanceZh, ...speakerZh, ...backendZh },
  en: { ...shellEn, ...monitorEn, ...debugEn, ...maintenanceEn, ...speakerEn, ...backendEn },
};

export type MessageKey = keyof typeof dictionaries['zh-CN'];
type Params = Record<string, string | number | boolean | null | undefined>;
export type Translate = (key: MessageKey, params?: Params) => string;

export function initialLocale(saved?: string | null, language?: string): Locale {
  if (saved === 'en' || saved === 'zh-CN') return saved;
  return /^en(?:-|$)/i.test(language ?? '') ? 'en' : 'zh-CN';
}

export const locale = writable<Locale>(initialLocale(
  typeof window === 'undefined' ? undefined : window.localStorage.getItem(localeStorageKey),
  typeof window === 'undefined' ? undefined : window.navigator.language,
));

export function setLocale(value: Locale) {
  locale.set(value);
  localStorage.setItem(localeStorageKey, value);
}

export function translator(language: Locale): Translate {
  const messages: Record<MessageKey, string> = dictionaries[language];
  return (key, params) => (messages[key] ?? key).replace(
    /\{(\w+)\}/g,
    (placeholder, name) => params && Object.hasOwn(params, name) ? String(params[name] ?? '') : placeholder,
  );
}

export const t = derived(locale, translator);

export function messageCode(key: MessageKey): string {
  return `i18n:${JSON.stringify([key])}`;
}

// 后端固定文案用键传输，设备日志和系统错误仍可直接展示。
export function translateMessage(text: string, translate: Translate): string {
  if (!text.startsWith('i18n:')) return text;
  try {
    const parsed: unknown = JSON.parse(text.slice(5));
    if (!Array.isArray(parsed)) return text;
    const [key, values] = parsed;
    if (typeof key !== 'string' || !Object.hasOwn(dictionaries['zh-CN'], key)) return text;
    const params: Params = {};
    for (const [name, value] of Object.entries(values ?? {})) {
      params[name] = typeof value === 'string' ? translateMessage(value, translate) : String(value ?? '');
    }
    return translate(key as MessageKey, params);
  } catch {
    return text;
  }
}
