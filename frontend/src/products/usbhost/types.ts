import type { MessageKey, Translate } from '../../i18n';

export interface USBPortView {
  VID: number;
  PID: number;
  DeviceVersion: number;
  ChipVersion: number;
  BulkInMaxPacket: number;
  HubPort: number;
  DriverIndex: number;
  DriverName: string;
  Manufacturer: string;
  Product: string;
  Serial: string;
}

export interface BaudProbeCandidateView {
  Baud: number;
  Result: number;
}

export interface BaudProbeView {
  Mode: number;
  State: number;
  Baud: number;
  Candidates: BaudProbeCandidateView[] | null;
}

export interface VIDPID {
  VID: number;
  PID: number;
}

export interface DriverInfo {
  Total: number;
  Index: number;
  Enabled: boolean;
  Name: string;
  IDs: VIDPID[] | null;
}

export interface UsbHostTelemetryView {
  USBPort: USBPortView | null;
  BaudProbe: BaudProbeView | null;
  RxToRingBytes: number;
  TxSentBytes: number;
  DropBytes: number;
  OverflowCount: number;
  USBErrors: number;
  HasForwardStats: boolean;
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
