import type { Version } from '../bindings/github.com/hc32-proj/devicetool/core/protocol/fwup/models';

export function version(value?: Version): string {
  if (!value) return '—';
  return `${value.Major}.${value.Minor}.${value.Revision}${value.Build ? `+${value.Build}` : ''}`;
}

export function hex(value: number, digits = 8): string {
  return `0x${value.toString(16).toUpperCase().padStart(digits, '0')}`;
}

export function modeName(mode?: string): string {
  return mode === 'boot' ? 'Boot Recovery' : mode === 'app' ? 'App' : '待识别';
}

export function failure(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
