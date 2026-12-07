import type { Device } from '../bindings/github.com/hc32-proj/devicetool/app/models';
import type { Version } from '../bindings/github.com/hc32-proj/devicetool/core/protocol/fwup/models';
import type { MessageKey, Translate } from './i18n';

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

export function probeStateName(v: number, t: Translate): string {
  switch (v) {
    case 0: return t('displayProbing');
    case 1: return t('displayLocked');
    case 2: return t('displayNoData');
    case 3: return t('displayDisconnected');
    default: return t('displayUnknown', { value: v });
  }
}

export function probeResultName(v: number, t: Translate): string {
  switch (v) {
    case 0: return t('displayUntested');
    case 1: return t('displayResultLocked');
    case 2: return t('probeNoData');
    case 3: return t('displayInvalid');
    case 4: return t('displayUnsupported');
    case 5: return t('displayRetrying');
    default: return t('displayStatus', { value: v });
  }
}

const chargeStages = ['chargeIdle', 'chargePre', 'chargeFast', 'chargeDone'] as const;

export function chargeStageName(status: number, t: Translate): string {
  return t(chargeStages[(status >> 2) & 0x03]);
}

export function chargeModeName(mode: number, t: Translate): string {
  switch (mode) {
    case 0: return t('chargeActive');
    case 1: return t('chargeSuspended');
    case 2: return t('chargeWake');
    default: return t('chargeMode', { value: mode });
  }
}

const rtcmDictionary: Partial<Record<number, MessageKey>> = {
  1001: 'rtcmType1001',
  1002: 'rtcmType1002',
  1003: 'rtcmType1003',
  1004: 'rtcmType1004',
  1005: 'rtcmType1005',
  1006: 'rtcmType1006',
  1007: 'rtcmType1007',
  1008: 'rtcmType1008',
  1019: 'rtcmType1019',
  1020: 'rtcmType1020',
  1033: 'rtcmType1033',
  1042: 'rtcmType1042',
  1045: 'rtcmType1045',
  1046: 'rtcmType1046',
  1074: 'rtcmType1074',
  1075: 'rtcmType1075',
  1077: 'rtcmType1077',
  1084: 'rtcmType1084',
  1085: 'rtcmType1085',
  1087: 'rtcmType1087',
  1094: 'rtcmType1094',
  1095: 'rtcmType1095',
  1097: 'rtcmType1097',
  1114: 'rtcmType1114',
  1117: 'rtcmType1117',
  1124: 'rtcmType1124',
  1125: 'rtcmType1125',
  1127: 'rtcmType1127',
  1230: 'rtcmType1230',
};

export function rtcmMessageName(type: number, t: Translate): string {
  return t(rtcmDictionary[type] ?? 'rtcmUnknown');
}

// SLAM bsp_i2c2 错误码（Platform/HC32F460/Inc/bsp_i2c2.h），用于 0x43 故障触发解码。
const i2cErrorNames: Record<number, string> = {
  [-6]: 'BUS_BUSY',
  [-7]: 'START_TIMEOUT',
  [-8]: 'ADDR_NACK',
  [-9]: 'ADDR_TIMEOUT',
  [-10]: 'TX_NACK',
  [-11]: 'TX_TIMEOUT',
  [-12]: 'RESTART_TIMEOUT',
  [-13]: 'RX_ADDR_NACK',
  [-14]: 'RX_ADDR_TIMEOUT',
  [-15]: 'RX_STOP_TIMEOUT',
  [-18]: 'STOP_TIMEOUT',
  [-19]: 'ARBITRATION_LOST',
};
const i2cDeviceNames: Record<number, string> = { 0x08: 'HUSB238', 0x0b: 'BQ 0x0B', 0x0c: 'BQ 0x0C', 0x5c: 'MP2762A' };

function formatI2cFailure(half: number, t: Translate): string {
  if (half === 0) return t('uiNone');
  const address = (half >> 8) & 0xff;
  const code = ((half & 0xff) << 24) >> 24; // int8 符号扩展
  const device = i2cDeviceNames[address] ?? `0x${address.toString(16).padStart(2, '0')}`;
  return `${device} ${i2cErrorNames[code] ?? code}`;
}

/** 解码 SLAM 0x43：高 16 位为触发总线故障的 START 失败，低 16 位为其前一次失败传输。 */
export function formatI2cFault(word: number, t: Translate): string {
  if (word === 0) return t('uiNone');
  return t('i2cFault', {
    current: formatI2cFailure((word >>> 16) & 0xffff, t),
    previous: formatI2cFailure(word & 0xffff, t),
  });
}
