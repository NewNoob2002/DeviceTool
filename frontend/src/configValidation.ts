import type { MessageKey } from './i18n';

export interface ConfigEntryMeta {
  Key: number;
  Name: string;
  Min: number;
  Max: number;
  ValueType?: number;
  Unit?: number;
}

export interface ConfigValidationError {
  key: MessageKey;
  params?: { range: string };
}

export interface ConfigValidatorOptions {
  isNumeric?: (entry: ConfigEntryMeta) => boolean;
  unit?: (entry: ConfigEntryMeta) => string;
  validate?: (entry: ConfigEntryMeta) => ConfigValidationError | null | undefined;
}

export interface NumericValidationResult {
  valid: boolean;
  value: number | null;
  error: ConfigValidationError | null;
}

export interface ConfigValidationSummary {
  errors: Partial<Record<number, ConfigValidationError>>;
  hasErrors: boolean;
  errorCount: number;
}

const INT32_MIN = -2147483648;
const INT32_MAX = 2147483647;

/** 根据 ConfigEntry.Unit 返回单位文本。 */
export function configUnitText(entry: ConfigEntryMeta): string {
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
      return '';
  }
}

/** 判断某配置项在表单中是否由数字输入框编辑。 */
export function isNumericConfigInput(entry: ConfigEntryMeta): boolean {
  return entry.ValueType !== 1;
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

/** 汇总校验整个配置表单草稿，返回按 Key 索引的错误消息与总体状态。 */
export function validateConfigDraft(
  entries: readonly ConfigEntryMeta[],
  rawText: Readonly<Record<number, string>>,
  draft: Readonly<Record<number, number>>,
  options: ConfigValidatorOptions = {},
): ConfigValidationSummary {
  const errors: Partial<Record<number, ConfigValidationError>> = {};
  const isNumeric = options.isNumeric ?? isNumericConfigInput;
  const unit = options.unit ?? configUnitText;
  for (const entry of entries) {
    const custom = options.validate?.(entry);
    if (custom !== undefined) {
      if (custom) errors[entry.Key] = custom;
      continue;
    }
    if (isNumeric(entry)) {
      const input = rawText[entry.Key] !== undefined ? rawText[entry.Key] : draft[entry.Key];
      const res = validateNumericConfigInput(input, entry, unit(entry));
      if (res.error) {
        errors[entry.Key] = res.error;
      }
      continue;
    }
    const val = draft[entry.Key];
    if (val !== undefined && entry.Min <= entry.Max && (val < entry.Min || val > entry.Max)) {
      errors[entry.Key] = {
        key: 'debugValidationRange',
        params: { range: formatRange(entry.Min, entry.Max, unit(entry)) },
      };
    }
  }
  const errorCount = Object.keys(errors).length;
  return { errors, hasErrors: errorCount > 0, errorCount };
}
