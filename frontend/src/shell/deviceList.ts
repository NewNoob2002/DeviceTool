interface ListedDevice { Key: string; Mode: string }

/**
 * 设备列表是上次扫描的结果。已连接设备不在其中，或 USB 模式与列表不符时返回重扫标识，否则返回空串。
 * 例如 SLAM 首次写号升级后改用产品序列号枚举，设备标识随之改变。串口候选没有模式，只比较标识。
 */
export function staleListToken(device: ListedDevice | null, listed: readonly ListedDevice[]): string {
  if (!device) return '';
  const item = listed.find(candidate => candidate.Key === device.Key);
  if (item && (!item.Mode || item.Mode === device.Mode)) return '';
  return `${device.Key}|${device.Mode}`;
}
