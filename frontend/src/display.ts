import type { Device } from '../bindings/devicetool/app/models';
import type { Version } from '../bindings/devicetool/core/protocol/fwup/models';
import type { Translate } from './i18n';

export function version(value?: Version): string {
  if (!value) return '—';
  return `${value.Major}.${value.Minor}.${value.Revision}${value.Build ? `+${value.Build}` : ''}`;
}

export function hex(value: number, digits = 8): string {
  return `0x${(value >>> 0).toString(16).toUpperCase().padStart(digits, '0')}`;
}

export function modeName(mode: string | undefined, t: Translate): string {
  return mode === 'boot' ? 'Boot Recovery' : mode === 'app' ? 'App' : t('shellAwaitingProbe');
}

export function baudEvidenceName(evidence: string | undefined, t: Translate): string {
  switch (evidence) {
    case 'rtcm': return t('probeEvidenceRtcm');
    case 'maintenance': return t('probeEvidenceMaintenance');
    case 'hello': return t('probeEvidenceHello');
    default: return evidence || t('probeEvidenceMatched');
  }
}

export function failure(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export function hasFeature(device: Device | null | undefined, id: string): boolean {
  return !!device?.Available?.some(f => f.id === id);
}

export function declaresFeature(device: Device | null | undefined, id: string): boolean {
  return !!device?.Features?.some(f => f.id === id);
}

export function formatUptime(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '—';
  const totalSec = Math.floor(ms / 1000);
  const remMs = Math.floor(ms % 1000);
  const days = Math.floor(totalSec / 86400);
  const hours = Math.floor((totalSec % 86400) / 3600);
  const mins = Math.floor((totalSec % 3600) / 60);
  const secs = totalSec % 60;
  const pad2 = (n: number) => String(n).padStart(2, '0');
  const pad3 = (n: number) => String(n).padStart(3, '0');
  const hms = `${pad2(hours)}:${pad2(mins)}:${pad2(secs)}.${pad3(remMs)}`;
  return days > 0 ? `${days}d ${hms}` : hms;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes)) return '—';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`;
}

export function decodeResetCause(mask: number, t: Translate): string[] {
  const table: [number, string][] = [
    [0x001, t('resetPor')],
    [0x002, t('resetPin')],
    [0x004, t('resetBor')],
    [0x008, 'PVD1RF (PVD1)'],
    [0x010, 'PVD2RF (PVD2)'],
    [0x020, t('resetWdr')],
    [0x040, t('resetSwdr')],
    [0x080, t('resetPdr')],
    [0x100, t('resetSwr')],
  ];
  const flags: string[] = [];
  let known = 0;
  for (const [bit, label] of table) {
    if ((mask & bit) !== 0) {
      flags.push(label);
      known |= bit;
    }
  }
  const extra = (mask & ~known) >>> 0;
  if (extra !== 0) flags.push(t('resetUnknownBits', { bits: hex(extra, 4) }));
  if (flags.length === 0) flags.push(t('resetNone'));
  return flags;
}

export function swapMagicName(v: number, t: Translate): string {
  if (v === 0) return 'unset (0)';
  if (v === 1) return 'good (1)';
  if (v === 2) return 'bad (2)';
  return t('displayUnknown', { value: v });
}
