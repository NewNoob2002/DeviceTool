// DeviceTool P3 GUI 领域类型定义（与 docs/ui_design.md §5 & §8 草案对齐）

export type ProductId = 'usbhost' | 'slam';
export type TransportKind = 'serial' | 'usb';
export type DeviceMode = 'app' | 'boot';
export type ConnectionState = 'connected' | 'probing' | 'reconnecting' | 'disconnected';
export type PageId = 'upgrade' | 'slots' | 'provision' | 'admin' | 'debug' | 'rtcm';
export type DebugSubTab = 'link' | 'stats' | 'config' | 'logs' | 'telemetry' | 'registers';
export type ScenarioMode = 'normal' | 'empty' | 'disconnected' | 'timeout';

export interface ProductDescriptor {
  id: ProductId;
  displayName: string;
  shortName: string;
  transport: TransportKind;
  modeSource: 'pid' | 'fwup_hello_cap';
  identitySource: 'usb_serial' | 'product_config';
  bootBaudRate?: number;
  pages: {
    upgrade: boolean;
    slotInfo: boolean;
    provision: boolean;
    admin: boolean;
    debug: {
      enabled: boolean;
      tabs: DebugSubTab[];
    };
    rtcmMonitor: boolean;
  };
}

export interface SerialProbeCandidate {
  baud: number;
  fromCache?: boolean;
  status: 'queued' | 'probing' | 'failed' | 'matched';
  detail?: string;
}

export interface SerialProbeState {
  phase: 'passive' | 'active' | 'boot_window' | 'locked' | 'failed';
  activeBaud: number;
  matchedBy?: string;
  candidates: SerialProbeCandidate[];
  bootWindowRemainingSec?: number;
}

export interface SlotRecord {
  state: 0 | 1; // 0 空, 1 有镜像
  validFlags: number; // bit0 头部, bit1 签名, bit2 TLV
  swapMagic: 0 | 1 | 2; // 0 unset, 1 good, 2 bad
  imageOk: 0 | 1;
  copyDone: 0 | 1;
  version: string;
  imageSize: number;
  headerAndProtTlvSize: number;
  hashPrefix: string;
}

export interface UsbHostTelemetry {
  uptimeMs: number;
  logDropped: number;
  resetCause: number;
  portConnected: boolean;
  port?: {
    vid: string;
    pid: string;
    bcdDevice: string;
    chipVersion: number;
    bulkInMps: number;
    hubPort: number; // 0=根口, 1-4=hub 下游口
    driverIndex: number;
    driverName: string;
    manufacturer: string;
    product: string;
    serial: string;
  };
  baudProbe: {
    mode: 0 | 1; // 0 auto, 1 fixed
    state: 0 | 1 | 2 | 3; // 0 probing, 1 locked, 2 no_data, 3 disconnected
    baud: number;
    candidates: Array<{
      baud: number;
      result: 0 | 1 | 2 | 3 | 4 | 5; // untested, locked, no_data, bad_data, unsupported, lost
    }>;
  };
  stats: {
    rxToRing: number;
    txSent: number;
    dropBytes: number;
    overflowCount: number;
    usbErrors: number;
    rateHistoryBps: number[];
  };
  drivers: Array<{
    index: number;
    name: string;
    enabled: boolean;
    vidPids: string[];
  }>;
}

export interface SlamTelemetry {
  uptimeMs: number;
  loopCount: number;
  powerProbeMask: number;
  i2cRecoveries: number;
  usbUpdateErrors: number;
  logDropped: number;
  resetCause: number;
  charger: {
    stage: '未充电' | '预充' | '快充' | '已完成';
    faultHex: string;
    vbatMv: number;
    vsysMv: number;
    ichgMa: number;
    vinMv: number;
    iinMa: number;
    junctionTempC: number;
  };
  chargeControl: {
    mode: 'active' | 'suspended' | 'wake_probe';
    allowed: boolean;
    targetMv: number;
    targetMa: number;
    inputLimitMa: number;
    sourceLimitMa: number;
    result: number;
  };
  pdStatus: { status0: string; status1: string; contract: string };
  packs: Array<{
    addr: string;
    role: string;
    present: boolean;
    voltageMv?: number;
    currentMa?: number;
    soc?: number;
    tempC?: number;
    remainingMah?: number;
    fullMah?: number;
    cycles?: number;
    chargingMv?: number;
    chargingMa?: number;
  }>;
}

export interface DbgConfigItem {
  key: number;
  name: string;
  group: string;
  type: 'enum' | 'int' | 'bool' | 'bitmask' | 'port_select';
  current: number;
  defaultVal: number;
  min?: number;
  max?: number;
  unit?: string;
  effectiveTiming: string;
  note?: string;
  options?: Array<{ value: number; label: string }>;
}

export interface DbgLogEntry {
  uptimeMs: number;
  level: 'A' | 'E' | 'W' | 'I' | 'D' | 'V';
  text: string;
}

export interface RtcmTypeStat {
  msgType: number;
  desc: string;
  hz: number;
  bytesPerSec: number;
  avgLen: number;
  totalFrames: number;
  lastAgoMs: number;
  sampleHex: string;
}

export interface MockDevice {
  id: string;
  productId: ProductId;
  name: string;
  transport: TransportKind;
  channel: string;
  channelDetail: string;
  mode: DeviceMode;
  modeEvidence: string;
  connState: ConnectionState;
  baudRate?: number;
  baudCached?: boolean;
  fwupCaps: number;
  dbgCaps: number;
  sessionSeq: number;
  sessionTimeoutMs: number;
  deviceInfo: {
    hardwareId: string;
    boardId: string;
    boardRevision: number;
    imageCapacity: number;
    writeAlignment: number;
    eraseAlignment: number;
    appVersion: string;
    bootVersion: string;
  };
  productConfig: {
    provisioned: boolean;
    deviceSerial: string;
    hardwareVersion: string;
    applicationPid: number;
  };
  serialProbe?: SerialProbeState;
  slots?: { primary: SlotRecord; secondary: SlotRecord };
  dbgUnlocked: boolean;
  dbgUnlockRemainingSec: number;
  dbgStreamTelemetry: boolean;
  dbgStreamLogs: boolean;
  dbgStreamPeriodMs: number;
  usbHostTelemetry?: UsbHostTelemetry;
  slamTelemetry?: SlamTelemetry;
  configs: DbgConfigItem[];
  logs: DbgLogEntry[];
  rtcm?: {
    enabled: boolean;
    windowSec: 1 | 5 | 10;
    recording: boolean;
    recordedBytes: number;
    crcOk: number;
    crcErr: number;
    protoFramesStripped: number;
    nonRtcmBytes: number;
    rateHistoryBps: number[];
    types: RtcmTypeStat[];
  };
}

export interface MockFirmwareImage {
  id: string;
  filename: string;
  productId: ProductId;
  version: string;
  sizeBytes: number;
  crc32: string;
  hardwareId: string;
  boardId: string;
  boardRevision: number;
  note: string;
}
