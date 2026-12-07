// Debug 配置页数值与端口选择纯函数校验逻辑（与组件解耦，便于 node --test 单测）。

export interface ConfigEntryMeta {
  Key: number;
  Name: string;
  Min: number;
  Max: number;
  ValueType?: number;
  Unit?: number;
}

type ConfigValidationError =
  | {
      key: 'debugValidationIntegerMissing' | 'debugValidationIntegerOnly' | 'debugValidationInt32' | 'debugValidationRange';
      params: { range: string };
    }
  | {
      key: 'debugValidationVidHex' | 'debugValidationVidZero' | 'debugValidationPidHex' | 'debugValidationPidRange';
      params?: undefined;
    };

export interface NumericValidationResult {
  valid: boolean;
  value: number | null;
  error: ConfigValidationError | null;
}

export interface VidPidValidationResult {
  valid: boolean;
  packed: number | null;
  error: ConfigValidationError | null;
}

export interface ConfigValidationSummary {
  errors: Partial<Record<number, ConfigValidationError>>;
  hasErrors: boolean;
  errorCount: number;
}

const USBHOST_NON_TEXT_KEYS = new Set([1, 3, 4, 5, 6, 7, 8, 9, 11]);
const INT32_MIN = -2147483648;
const INT32_MAX = 2147483647;

/** 根据 ConfigEntry.Unit 与 USBHost 约定返回单位文本。 */
export function configUnitText(entry: ConfigEntryMeta, isUSBHost: boolean): string {
  switch (entry.Unit) {
    case 1:
      return 'mA';
    case 2:
      return 'mV';
    case 3:
      return 'ms';
    case 4:
      return '0.1 °C';
    default:
      if (isUSBHost && (entry.Key === 2 || entry.Key === 10)) return 'bps';
      if (isUSBHost && entry.Key === 12) return 'ms';
      return '';
  }
}

/** 判断某配置项在表单中是否由数字输入框编辑。 */
export function isNumericConfigInput(entry: ConfigEntryMeta, isUSBHost: boolean): boolean {
  if (isUSBHost) {
    return !USBHOST_NON_TEXT_KEYS.has(entry.Key);
  }
  return entry.ValueType !== 1 && entry.Name !== 'led_override';
}

function formatRange(min: number, max: number, unit: string): string {
  return unit ? `${min}..${max} ${unit}` : `${min}..${max}`;
}

/** 校验单个数值配置项的实时输入（支持空串、小数、非数字与越界检测）。 */
export function validateNumericConfigInput(
  raw: string | number | null | undefined,
  entry: ConfigEntryMeta,
  unit = '',
): NumericValidationResult {
  const rangeText = formatRange(entry.Min, entry.Max, unit);
  if (raw === null || raw === undefined) {
    return { valid: false, value: null, error: { key: 'debugValidationIntegerMissing', params: { range: rangeText } } };
  }
  const text = typeof raw === 'number' ? (Number.isFinite(raw) ? String(raw) : '') : raw.trim();
  if (text === '') {
    return { valid: false, value: null, error: { key: 'debugValidationIntegerMissing', params: { range: rangeText } } };
  }
  if (!/^[+-]?\d+$/.test(text)) {
    return { valid: false, value: null, error: { key: 'debugValidationIntegerOnly', params: { range: rangeText } } };
  }
  const value = Number(text);
  if (!Number.isSafeInteger(value) || value < INT32_MIN || value > INT32_MAX) {
    return { valid: false, value: null, error: { key: 'debugValidationInt32', params: { range: rangeText } } };
  }
  if (entry.Min <= entry.Max && (value < entry.Min || value > entry.Max)) {
    return { valid: false, value, error: { key: 'debugValidationRange', params: { range: rangeText } } };
  }
  return { valid: true, value, error: null };
}

/** 校验 USBHost usb.port_select 的 vid_pid 模式输入（VID 非零 1..4 位十六进制，PID 1..4 位十六进制）。 */
export function validatePortSelectVidPid(vidHex: string, pidHex: string): VidPidValidationResult {
  const cleanVid = vidHex.trim().replace(/^0x/i, '');
  const cleanPid = pidHex.trim().replace(/^0x/i, '');
  if (!/^[0-9a-fA-F]{1,4}$/.test(cleanVid)) {
    return { valid: false, packed: null, error: { key: 'debugValidationVidHex' } };
  }
  const vid = parseInt(cleanVid, 16);
  if (!Number.isInteger(vid) || vid <= 0 || vid > 0xffff) {
    return { valid: false, packed: null, error: { key: 'debugValidationVidZero' } };
  }
  if (!/^[0-9a-fA-F]{1,4}$/.test(cleanPid)) {
    return { valid: false, packed: null, error: { key: 'debugValidationPidHex' } };
  }
  const pid = parseInt(cleanPid, 16);
  if (!Number.isInteger(pid) || pid < 0 || pid > 0xffff) {
    return { valid: false, packed: null, error: { key: 'debugValidationPidRange' } };
  }
  return { valid: true, packed: ((vid << 16) | pid) | 0, error: null };
}

/** 汇总校验整个配置表单草稿，返回按 Key 索引的错误消息与总体状态。 */
export function validateConfigDraft(
  entries: readonly ConfigEntryMeta[],
  rawText: Readonly<Record<number, string>>,
  draft: Readonly<Record<number, number>>,
  options: {
    isUSBHost: boolean;
    portMode?: 'first' | 'hub' | 'vidpid';
    portVidHex?: string;
    portPidHex?: string;
  },
): ConfigValidationSummary {
  const errors: Partial<Record<number, ConfigValidationError>> = {};
  for (const entry of entries) {
    if (options.isUSBHost && entry.Key === 9 && options.portMode === 'vidpid') {
      const vp = validatePortSelectVidPid(options.portVidHex ?? '', options.portPidHex ?? '');
      if (vp.error) {
        errors[entry.Key] = vp.error;
      }
      continue;
    }
    if (isNumericConfigInput(entry, options.isUSBHost)) {
      const input = rawText[entry.Key] !== undefined ? rawText[entry.Key] : draft[entry.Key];
      const res = validateNumericConfigInput(input, entry, configUnitText(entry, options.isUSBHost));
      if (res.error) {
        errors[entry.Key] = res.error;
      }
      continue;
    }
    const val = draft[entry.Key];
    if (val !== undefined && entry.Min <= entry.Max && (val < entry.Min || val > entry.Max)) {
      errors[entry.Key] = {
        key: 'debugValidationRange',
        params: { range: formatRange(entry.Min, entry.Max, configUnitText(entry, options.isUSBHost)) },
      };
    }
  }
  const errorCount = Object.keys(errors).length;
  return { errors, hasErrors: errorCount > 0, errorCount };
}
