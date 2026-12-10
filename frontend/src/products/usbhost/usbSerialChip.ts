// VID/PID 来自 CherryUSB 的 serial 驱动表和 HC32 ch9102 适配。
// 同一 PID 覆盖多个芯片时显示系列名，具体变体不能仅凭 VID/PID 区分。
const chips: Readonly<Record<number, string>> = {
  0x1a867523: 'CH340',
  0x1a867522: 'CH340K',
  0x1a865523: 'CH341',
  0x1a86e523: 'CH330',
  0x43485523: 'CH340',
  0x1a8655d3: 'CH343P',
  0x1a8655d4: 'CH9102',
  0x10c4ea60: 'CP210x',
  0x04036001: 'FT232',
  0x04036010: 'FT2232',
  0x04036014: 'FT232H',
  0x067b2303: 'PL2303',
  0x067b2304: 'PL2303HXN TB',
  0x067b23a3: 'PL2303HXN GC',
  0x067b23b3: 'PL2303HXN GB',
  0x067b23c3: 'PL2303HXN GT',
  0x067b23d3: 'PL2303HXN GL',
  0x067b23e3: 'PL2303HXN GE',
  0x067b23f3: 'PL2303HXN GS',
  0x2c7c0120: 'Quectel EC20',
  0x2c7c0121: 'Quectel EC21',
  0x2c7c0125: 'Quectel EC25',
  0x2c7c0191: 'Quectel EG91',
  0x2c7c0195: 'Quectel EG95',
  0x2c7c6002: 'Quectel EC200/EC600/EC800/EG91x',
  0x1e0e9001: 'SIMCom SIM7600',
  0x2ecc3012: 'China Mobile ML307R',
};

export function usbSerialChip(vid: number, pid: number): string | undefined {
  return chips[vid * 0x10000 + pid];
}
