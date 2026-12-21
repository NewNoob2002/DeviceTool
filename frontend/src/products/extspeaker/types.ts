import type { MessageKey, Translate } from '../../i18n';

export interface SpeakerState {
  Mode: number;
  Tone: number;
  TestTone: number;
  Volume: number;
  AudioReady: boolean;
}

export interface PowerStatus {
  OnMv: number;
  BatteryMv: number;
  BatteryPct: number;
  USBPresent: boolean;
  Charging: boolean;
}

export interface BTIdentity {
  LocalMAC: string;
  Name: string;
}

export interface BTLinkStatus {
  SPPConnected: boolean;
  ReconnectState: number;
  HasTarget: boolean;
  SeenStatus: boolean;
  TargetMAC: string;
  Attempts: number;
  SDPQueries: number;
  Failures: number;
  Connects: number;
  Disconnects: number;
  NextAttemptMs: number;
  LastStatusAgeMs: number;
  ControlDrops: number;
}

export interface ScanState {
  Scanning: boolean;
  ResultCount: number;
}

export interface ProductConfig {
  Provisioned: boolean;
  Unavailable: boolean;
  DeviceSerial: string;
  HardwareVersion: string;
  PartNumber: string;
}

export interface ExtSpeakerTelemetryView {
  Speaker: SpeakerState | null;
  Power: PowerStatus | null;
  Identity: BTIdentity | null;
  Link: BTLinkStatus | null;
  FirmwareVersion: string;
  Scan: ScanState | null;
  ProductConfig?: ProductConfig | null;
}

export interface ScannedDevice {
  MAC: string;
  RSSI: number;
  Name: string;
}

export interface ScanResults {
  Scanning: boolean;
  Devices: ScannedDevice[];
}

const modes = ['speakerModeNormal', 'speakerModeCharging', 'speakerModeOff'] as const;
export const tones = ['speakerToneStop', 'speakerToneSlow', 'speakerToneFast', 'speakerToneSiren', 'speakerToneLost'] as const;

export function speakerMode(value: number, t: Translate): string {
  return modes[value] ? t(modes[value]) : t('displayUnknown', { value });
}

export function speakerModeNotice(mode: number | undefined): MessageKey | undefined {
  switch (mode) {
    case 1: return 'speakerChargeOnlyControls';
    case 2: return 'speakerOffControls';
  }
}

export function speakerAudioNotice(speaker: SpeakerState | null | undefined): MessageKey | undefined {
  const modeNotice = speakerModeNotice(speaker?.Mode);
  if (modeNotice) return modeNotice;
  if (speaker?.AudioReady === false) return 'speakerAudioUnavailable';
  if (speaker?.Volume === 0) return 'speakerAudioMuted';
}

export function speakerTone(value: number, t: Translate): string {
  return tones[value] ? t(tones[value]) : t('displayUnknown', { value });
}

export function reconnectState(link: BTLinkStatus, t: Translate): string {
  if (link.SPPConnected) return t('speakerReconnectConnected', { state: link.ReconnectState });
  if (!link.HasTarget) return t('speakerReconnectNoTarget', { state: link.ReconnectState });
  return t('speakerReconnectState', { state: link.ReconnectState });
}

export function validMAC(value: string): boolean {
  const mac = value.trim().toUpperCase();
  return /^(?:[0-9A-F]{2}:){5}[0-9A-F]{2}$/.test(mac) && mac !== '00:00:00:00:00:00' && mac !== 'FF:FF:FF:FF:FF:FF';
}

export function validSpeakerSerial(value: string): boolean {
  return /^[A-Za-z0-9]{1,16}$/.test(value.trim());
}

export function validSpeakerHW(value: string): boolean {
  return /^[A-Za-z0-9.]{1,16}$/.test(value.trim());
}

export function validSpeakerPN(value: string): boolean {
  return /^[A-Za-z0-9.-]{1,16}$/.test(value.trim());
}
