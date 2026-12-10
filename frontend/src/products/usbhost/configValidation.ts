import { configUnitText, type ConfigEntryMeta, type ConfigValidationError, type ConfigValidatorOptions } from '../../configValidation.ts';

export interface VidPidValidationResult {
  valid: boolean;
  packed: number | null;
  error: ConfigValidationError | null;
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

const nonNumericKeys = new Set([1, 3, 4, 5, 6, 7, 8, 9, 11]);

export function configUnit(entry: ConfigEntryMeta): string {
  return configUnitText(entry) || (entry.Key === 2 || entry.Key === 10 ? 'bps' : entry.Key === 12 ? 'ms' : '');
}

export function configValidator(vidPid?: { vid: string; pid: string }): ConfigValidatorOptions {
  return {
    unit: configUnit,
    isNumeric: entry => !nonNumericKeys.has(entry.Key),
    validate: entry => entry.Key === 9 && vidPid ? validatePortSelectVidPid(vidPid.vid, vidPid.pid).error : undefined,
  };
}
