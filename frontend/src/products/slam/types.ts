import type { Translate } from '../../i18n';

export interface BqIdentity {
  DeviceType: number;
  DeviceNumber: number;
  FirmwareVersion: number;
  FirmwareBuild: number;
  FirmwareType: number;
  ImpedanceTrackVersion: number;
  Reserved: number;
  ExecutionContext: number;
  HardwareVersion: number;
  ChemistryID: number;
}

export interface ChargerStatus {
  Status: number;
  Fault: number;
  BatteryVoltage: number;
  SystemVoltage: number;
  ChargeCurrent: number;
  InputVoltage: number;
  InputCurrent: number;
}

export interface ChargerConfig {
  InputLimit: number;
  InputLimit2: number;
  ChargeCurrent: number;
  ChargeVoltage: number;
  Control: number;
  JunctionTemp: number;
}

export interface ChargeControl {
  Mode: number;
  Allowed: boolean;
  TargetMv: number;
  TargetMa: number;
  InputLimitMa: number;
  SourceLimitMa: number;
  Result: number;
}

export interface PdStatus {
  Status0: number;
  Status1: number;
}

export interface BatteryStatus {
  BatteryMode: number;
  VoltageMv: number;
  CurrentMa: number;
  TemperatureDk: number;
  RelativeSocPercent: number;
  RemainingCapacity: number;
  FullChargeCapacity: number;
  ChargingVoltageMv: number;
  ChargingCurrentMa: number;
  BatteryStatus: number;
  CycleCount: number;
}

export interface SlamTelemetryView {
  PowerProbeMask: number;
  HasPowerProbeMask: boolean;
  BqIdentity: BqIdentity | null;
  Charger: ChargerStatus | null;
  ChargerConfig: ChargerConfig | null;
  ChargeControl: ChargeControl | null;
  PdStatus: PdStatus | null;
  ChargerPG: number;
  HasChargerPG: boolean;
  ChargerInt: number;
  HasChargerInt: boolean;
  ChargerChangeCount: number;
  HasChargerChanges: boolean;
  I2CFaultTrigger: number;
  HasI2CFaultTrigger: boolean;
  Battery0B: BatteryStatus | null;
  Battery0C: BatteryStatus | null;
}

export function adcScaled(raw: number, step: number): string {
  return (((raw >>> 6) & 0x3ff) * step).toFixed(1);
}

export function junctionTempC(raw: number): string {
  const code = (raw >>> 6) & 0x3ff;
  return ((903 - code) / 2.578).toFixed(1);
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
  [-20]: 'ARB_LOST_ADDR',
  [-21]: 'ARB_LOST_TX',
  [-22]: 'ARB_LOST_RESTART',
  [-23]: 'ARB_LOST_RX',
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
