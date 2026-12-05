// DeviceTool P3 GUI 交互原型（TypeScript 源码）
// 与 prototype/app.js 保持逻辑等价；可直接由 Vite/Wails v3 前端接管替换 Mock 后端调用。

import { DBG1_CAP, FWUP_CAP, INITIAL_DEVICES, MOCK_IMAGES, PRODUCTS } from './mockData';
import type {
  DebugSubTab,
  MockDevice,
  PageId,
  ScenarioMode,
  SlotRecord,
} from './types';

export interface UpgradeStep {
  title: string;
  detail: string;
  status: 'pending' | 'running' | 'done' | 'failed' | 'skipped';
}

export interface UpgradeJobState {
  running: boolean;
  finished: boolean;
  failed: boolean;
  afterCommit: boolean;
  canAbort: boolean;
  stepIndex: number;
  bytesSent: number;
  bytesTotal: number;
  speedBps: number;
  retries: number;
  steps: UpgradeStep[];
  logs: string[];
}

export interface AppState {
  theme: 'dark' | 'light';
  scenario: ScenarioMode;
  filter: 'all' | 'usb' | 'serial';
  devices: MockDevice[];
  selectedDeviceId: string;
  activePage: PageId;
  debugSubTab: Record<'usbhost' | 'slam', DebugSubTab>;
  selectedImageId: Record<string, string>;
  skipProvisionCheck: boolean;
  upgradeJobs: Record<string, UpgradeJobState>;
  configDrafts: Record<string, Record<number, number>>;
  baudWarningBanner: Record<string, string>;
  uartRebootPending: Record<string, boolean>;
  provisionDraft: Record<string, { sn: string; hw: string; pid: string }>;
  provisionStatusMsg: Record<string, { kind: 'ok' | 'err'; text: string } | null>;
  adminState: Record<string, { challenge: string; authenticated: boolean; keySelected: string }>;
  slotLoading: boolean;
  slotScenario: 'confirmed' | 'pending_swap' | 'both_empty';
  regChip: number;
  regAddr: string;
  regLen: number;
  regValues: number[];
  logPaused: boolean;
  logQuery: string;
  logLevels: Record<string, boolean>;
  selectedRtcmType: number | null;
  timeoutErrorVisible: boolean;
}

export function createInitialState(): AppState {
  return {
    theme: 'dark',
    scenario: 'normal',
    filter: 'all',
    devices: structuredClone(INITIAL_DEVICES),
    selectedDeviceId: 'uh-app-1',
    activePage: 'debug',
    debugSubTab: { usbhost: 'link', slam: 'telemetry' },
    selectedImageId: { 'uh-app-1': 'uh-ok', 'uh-boot-1': 'uh-ok', 'slam-app-1': 'slam-ok', 'slam-boot-1': 'slam-ok' },
    skipProvisionCheck: false,
    upgradeJobs: {},
    configDrafts: {},
    baudWarningBanner: {},
    uartRebootPending: {},
    provisionDraft: {
      'uh-boot-1': { sn: 'UH26120088', hw: '1.1', pid: '0002' },
      'uh-app-1': { sn: 'UH26120001', hw: '1.1', pid: '0002' },
      'slam-boot-1': { sn: 'SLM26110099', hw: '1.1', pid: '0002' },
      'slam-app-1': { sn: 'SLM26110088', hw: '1.1', pid: '0002' },
    },
    provisionStatusMsg: {},
    adminState: {
      'slam-boot-1': { challenge: '', authenticated: false, keySelected: 'admin_ecdsa_p256.pem (本地)' },
    },
    slotLoading: false,
    slotScenario: 'pending_swap',
    regChip: 0,
    regAddr: '0x00',
    regLen: 16,
    regValues: [0x1c, 0x05, 0x1e, 0x06, 0x2a, 0x84, 0x00, 0x08, 0x3b, 0x11, 0x00, 0x42, 0x01, 0x00, 0x04, 0x1c],
    logPaused: false,
    logQuery: '',
    logLevels: { A: true, E: true, W: true, I: true, D: true, V: true },
    selectedRtcmType: 1077,
    timeoutErrorVisible: false,
  };
}

export function isPageVisibleForProduct(dev: MockDevice, page: PageId): boolean {
  const p = PRODUCTS[dev.productId].pages;
  if (page === 'upgrade') return p.upgrade;
  if (page === 'slots') return p.slotInfo;
  if (page === 'provision') return p.provision;
  if (page === 'admin') return p.admin;
  if (page === 'debug') return p.debug.enabled;
  if (page === 'rtcm') return p.rtcmMonitor;
  return false;
}

export function isPageModeGated(dev: MockDevice, page: PageId): boolean {
  if (page === 'slots') return dev.mode !== 'boot' || (dev.fwupCaps & FWUP_CAP.SLOT_INFO) === 0;
  if (page === 'admin') return dev.mode !== 'boot' || (dev.fwupCaps & FWUP_CAP.ADMIN) === 0;
  if (page === 'debug') return dev.mode !== 'app' || dev.dbgCaps === 0;
  if (page === 'rtcm') return dev.mode !== 'app' || dev.connState !== 'connected' || !dev.rtcm;
  return false;
}

export function decodeResetCause(raw: number): string[] {
  const bits: Array<[number, string]> = [
    [0x001, 'PORF 上电复位'],
    [0x002, 'PINRF 引脚复位'],
    [0x004, 'BORF 欠压复位'],
    [0x008, 'PVD1RF PVD1 复位'],
    [0x010, 'PVD2RF PVD2 复位'],
    [0x020, 'WDRF 看门狗复位'],
    [0x040, 'SWDRF 专用看门狗复位'],
    [0x080, 'PDRF 掉电唤醒复位'],
    [0x100, 'SWRF 软件复位'],
  ];
  const flags: string[] = [];
  let knownMask = 0;
  for (const [mask, label] of bits) {
    knownMask |= mask;
    if ((raw & mask) !== 0) flags.push(label);
  }
  const unknown = raw & ~knownMask;
  if (unknown !== 0) {
    flags.push(`UNKNOWN(0x${(unknown >>> 0).toString(16).toUpperCase()})`);
  }
  return flags.length ? flags : ['NONE (0x0)'];
}

export function summarizeSlots(primary: SlotRecord, secondary: SlotRecord): {
  tone: 'ok' | 'warn' | 'err';
  text: string;
} {
  // 槽引导有效性按 (validFlags & 0x03) == 0x03（头部 + 签名）；bit2 兼容性 TLV 单独告警
  const pValid = primary.state === 1 && (primary.validFlags & 0x03) === 0x03;
  const sValid = secondary.state === 1 && (secondary.validFlags & 0x03) === 0x03;
  const tlvWarn =
    (pValid && (primary.validFlags & 0x04) === 0) ||
    (sValid && (secondary.validFlags & 0x04) === 0);
  const tlvSuffix = tlvWarn ? '（注意：存在兼容性 TLV bit2 未匹配槽位，请核对板型）' : '';
  if (!pValid && !sValid) {
    return { tone: 'err', text: '两槽均无有效镜像，boot_go() 失败后停留在 Boot Recovery，可经串口直接安装恢复。' };
  }
  if (pValid && sValid && secondary.swapMagic === 1 && secondary.imageOk === 0) {
    return { tone: 'warn', text: `Secondary 槽存在已标记待交换的试运行镜像（v${secondary.version}），下次复位后将与 Primary 交换。${tlvSuffix}` };
  }
  if (pValid && primary.imageOk === 1) {
    return { tone: tlvWarn ? 'warn' : 'ok', text: `Primary 槽镜像（v${primary.version}）有效且已确认（image_ok=1），设备可正常引导 App。${tlvSuffix}` };
  }
  return { tone: 'warn', text: `Primary 槽镜像尚未确认（试运行态），未调用 boot_set_confirmed() 前复位将回滚。${tlvSuffix}` };
}

export function getCapabilityBadges(dev: MockDevice): string[] {
  const out: string[] = [];
  if (dev.fwupCaps & FWUP_CAP.TEST_UPGRADE) out.push('FWUP:INSTALL');
  if (dev.fwupCaps & FWUP_CAP.PRODUCT_CONFIG) out.push('FWUP:CFG');
  if (dev.fwupCaps & FWUP_CAP.REBOOT) out.push('FWUP:REBOOT');
  if (dev.fwupCaps & FWUP_CAP.ADMIN) out.push('FWUP:ADMIN');
  if (dev.fwupCaps & FWUP_CAP.SLOT_INFO) out.push('FWUP:SLOT_INFO');
  if (dev.dbgCaps & DBG1_CAP.DRIVER_LIST) out.push('DBG1:DRV_LIST');
  if (dev.dbgCaps & DBG1_CAP.CLEAR_STATS) out.push('DBG1:CLR_STATS');
  if (dev.dbgCaps & DBG1_CAP.REPROBE) out.push('DBG1:REPROBE');
  if (dev.dbgCaps & DBG1_CAP.REG_READ) out.push('DBG1:REG_READ');
  return out;
}

// 浏览器直接运行入口位于 ../app.js（零构建、支持 file:// 直接打开，并包含完整 DOM 渲染与交互状态机）。
export { MOCK_IMAGES, PRODUCTS, FWUP_CAP, DBG1_CAP };
