import type { Device } from '../bindings/github.com/hc32-proj/devicetool/app/models';
import type { Version } from '../bindings/github.com/hc32-proj/devicetool/core/protocol/fwup/models';

export function version(value?: Version): string {
  if (!value) return '—';
  return `${value.Major}.${value.Minor}.${value.Revision}${value.Build ? `+${value.Build}` : ''}`;
}

export function hex(value: number, digits = 8): string {
  return `0x${(value >>> 0).toString(16).toUpperCase().padStart(digits, '0')}`;
}

export function modeName(mode?: string): string {
  return mode === 'boot' ? 'Boot Recovery' : mode === 'app' ? 'App' : '待识别';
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

export function decodeResetCause(mask: number): string[] {
  const table: [number, string][] = [
    [0x001, 'PORF (上电复位)'],
    [0x002, 'PINRF (引脚复位)'],
    [0x004, 'BORF (欠压复位)'],
    [0x008, 'PVD1RF (PVD1)'],
    [0x010, 'PVD2RF (PVD2)'],
    [0x020, 'WDRF (通用看门狗)'],
    [0x040, 'SWDRF (专用看门狗)'],
    [0x080, 'PDRF (掉电唤醒)'],
    [0x100, 'SWRF (软件复位)'],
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
  if (extra !== 0) flags.push(`未知位 ${hex(extra, 4)}`);
  if (flags.length === 0) flags.push('无锁存标志');
  return flags;
}

export function swapMagicName(v: number): string {
  if (v === 0) return 'unset (0)';
  if (v === 1) return 'good (1)';
  if (v === 2) return 'bad (2)';
  return `未知 (${v})`;
}

export function probeStateName(v: number): string {
  switch (v) {
    case 0: return '探测中 (probing)';
    case 1: return '已锁定 (locked)';
    case 2: return '无数据 (no_data)';
    case 3: return '未连接 (disconnected)';
    default: return `未知 (${v})`;
  }
}

export function probeResultName(v: number): string {
  switch (v) {
    case 0: return '未测';
    case 1: return '已锁定';
    case 2: return '无数据';
    case 3: return '校验失败';
    case 4: return '不支持';
    case 5: return '失锁重探';
    default: return `状态 ${v}`;
  }
}

export function chargeStageName(status: number): string {
  switch ((status >> 2) & 0x03) {
    case 0: return '未充电';
    case 1: return '预充';
    case 2: return '快充';
    case 3: return '充电完成';
    default: return '—';
  }
}

export function chargeModeName(mode: number): string {
  switch (mode) {
    case 0: return '活跃控制 (active)';
    case 1: return '挂起·无电池包 (suspended)';
    case 2: return '唤醒探测 (wake_probe)';
    default: return `模式 ${mode}`;
  }
}

const rtcmDictionary: Record<number, string> = {
  1001: 'GPS L1 观测值',
  1002: 'GPS 扩展 L1 观测值',
  1003: 'GPS L1/L2 观测值',
  1004: 'GPS 扩展 L1/L2 观测值',
  1005: '基准站 ARP 坐标',
  1006: '基准站 ARP 坐标与天线高',
  1007: '天线描述符',
  1008: '天线描述符与序列号',
  1019: 'GPS 星历',
  1020: 'GLONASS 星历',
  1033: '接收机与天线描述符',
  1042: 'BeiDou 星历',
  1045: 'Galileo F/NAV 星历',
  1046: 'Galileo I/NAV 星历',
  1074: 'GPS MSM4',
  1075: 'GPS MSM5',
  1077: 'GPS MSM7 高精度观测值',
  1084: 'GLONASS MSM4',
  1085: 'GLONASS MSM5',
  1087: 'GLONASS MSM7 高精度观测值',
  1094: 'Galileo MSM4',
  1095: 'Galileo MSM5',
  1097: 'Galileo MSM7 高精度观测值',
  1114: 'QZSS MSM4',
  1117: 'QZSS MSM7',
  1124: 'BeiDou MSM4',
  1125: 'BeiDou MSM5',
  1127: 'BeiDou MSM7 高精度观测值',
  1230: 'GLONASS L1/L2 码相位偏差',
};

export function rtcmMessageName(type: number): string {
  return rtcmDictionary[type] ?? '自定义/未知消息';
}
