/* DeviceTool P3 GUI 自包含可点击原型（无网络依赖、支持 file:// 直接打开）
 * 类型与协议规范同步自 prototype/src/types.ts、mockData.ts 与 docs/ui_design.md
 */
(function () {
  'use strict';

  const FWUP_CAP = {
    TEST_UPGRADE: 1 << 0,
    READBACK_CRC: 1 << 1,
    STRICT_DATA: 1 << 2,
    PRODUCT_CONFIG: 1 << 3,
    REBOOT: 1 << 4,
    ADMIN: 1 << 5,
    SLOT_INFO: 1 << 6,
  };

  const DBG1_CAP = {
    TELEMETRY: 1 << 0,
    LOGS: 1 << 1,
    CONFIG: 1 << 2,
    REG_READ: 1 << 3,
    REBOOT: 1 << 4,
    STATS: 1 << 5,
    DRIVER_LIST: 1 << 6,
    CLEAR_STATS: 1 << 7,
    REPROBE: 1 << 8,
  };

  const PRODUCTS = {
    usbhost: {
      id: 'usbhost',
      displayName: 'USBHost RTCM 转发器',
      shortName: 'USBHost',
      transport: 'serial',
      modeSource: 'fwup_hello_cap',
      identitySource: 'product_config',
      bootBaudRate: 115200,
      pages: {
        upgrade: true,
        slotInfo: true,
        provision: true,
        admin: false,
        debug: { enabled: true, tabs: ['link', 'stats', 'config', 'logs'] },
        rtcmMonitor: true,
      },
    },
    slam: {
      id: 'slam',
      displayName: 'SLAM ChargerManager',
      shortName: 'SLAM',
      transport: 'usb',
      modeSource: 'pid',
      identitySource: 'usb_serial',
      pages: {
        upgrade: true,
        slotInfo: false,
        provision: true,
        admin: true,
        debug: { enabled: true, tabs: ['telemetry', 'config', 'registers', 'logs'] },
        rtcmMonitor: false,
      },
    },
  };

  const MOCK_IMAGES = [
    {
      id: 'uh-ok',
      filename: 'usbhost_app_v1.3.0+20261205_signed.bin',
      productId: 'usbhost',
      version: '1.3.0+20261205',
      sizeBytes: 91248,
      crc32: '0x8F4C21A9',
      hardwareId: '0x4601',
      boardId: '2',
      boardRevision: 1,
      note: '标准兼容签名镜像（保护 TLV 0x00A0 完全匹配）',
    },
    {
      id: 'uh-mismatch',
      filename: 'slam_app_v2.4.1_wrong_board.bin',
      productId: 'usbhost',
      version: '2.4.1+9012',
      sizeBytes: 118400,
      crc32: '0x3B10E77D',
      hardwareId: '0x4601',
      boardId: '1',
      boardRevision: 1,
      note: '误选 SLAM 镜像（BoardID=1 与 USBHost BoardID=2 不匹配）',
    },
    {
      id: 'uh-oversize',
      filename: 'usbhost_debug_oversize_210k.bin',
      productId: 'usbhost',
      version: '1.3.1+debug',
      sizeBytes: 215040,
      crc32: '0xD02A5511',
      hardwareId: '0x4601',
      boardId: '2',
      boardRevision: 1,
      note: '超出 Secondary 逻辑容量（204,800 B）',
    },
    {
      id: 'slam-ok',
      filename: 'slam_charger_app_v2.5.0+1205_signed.bin',
      productId: 'slam',
      version: '2.5.0+1205',
      sizeBytes: 124672,
      crc32: '0x41B90E3C',
      hardwareId: '0x4601',
      boardId: '1',
      boardRevision: 1,
      note: 'SLAM 标准兼容签名镜像（保护 TLV 0x00A0 完全匹配）',
    },
  ];

  function createUsbHostConfigs(uartBaud) {
    return [
      { key: 1, name: 'usb.baud_mode', group: 'USB 串口参数', type: 'enum', current: 0, defaultVal: 0, effectiveTiming: '下次 USB 会话生效', options: [{ value: 0, label: 'auto (0)' }, { value: 1, label: 'fixed (1)' }] },
      { key: 2, name: 'usb.baud', group: 'USB 串口参数', type: 'int', current: 115200, defaultVal: 115200, min: 1200, max: 921600, unit: 'bps', effectiveTiming: '下次 USB 会话生效', note: 'auto 模式下为首选候选，锁定后更新学习记录' },
      { key: 3, name: 'usb.data_bits', group: 'USB 串口参数', type: 'enum', current: 8, defaultVal: 8, effectiveTiming: '下次 USB 会话生效', note: 'auto 固定 8N1，仅 fixed 生效', options: [{ value: 5, label: '5' }, { value: 6, label: '6' }, { value: 7, label: '7' }, { value: 8, label: '8' }] },
      { key: 4, name: 'usb.parity', group: 'USB 串口参数', type: 'enum', current: 0, defaultVal: 0, effectiveTiming: '下次 USB 会话生效', options: [{ value: 0, label: 'none (0)' }, { value: 1, label: 'odd (1)' }, { value: 2, label: 'even (2)' }] },
      { key: 5, name: 'usb.stop_bits', group: 'USB 串口参数', type: 'enum', current: 1, defaultVal: 1, effectiveTiming: '下次 USB 会话生效', options: [{ value: 1, label: '1' }, { value: 2, label: '2' }] },
      { key: 6, name: 'usb.dtr', group: 'USB 串口参数', type: 'bool', current: 1, defaultVal: 1, effectiveTiming: '下次 USB 会话生效', note: '部分模块使用 DTR/RTS 控制复位' },
      { key: 7, name: 'usb.rts', group: 'USB 串口参数', type: 'bool', current: 1, defaultVal: 1, effectiveTiming: '下次 USB 会话生效' },
      { key: 8, name: 'usb.driver_enable', group: '驱动与端口选择', type: 'bitmask', current: 0x3f, defaultVal: 0x3f, effectiveTiming: '下次 USB 枚举生效', note: 'bit0–5: ch34x, cp210x, ftdi, pl2303, cdc_acm, ch9102' },
      { key: 9, name: 'usb.port_select', group: '驱动与端口选择', type: 'port_select', current: 0, defaultVal: 0, effectiveTiming: '下次 USB 会话生效', note: '0=first, 1–4=hub_port:N, 其他=(VID<<16)|PID (VID≠0)' },
      { key: 10, name: 'uart.baud', group: 'USART3 输出与维护', type: 'int', current: uartBaud || 230400, defaultVal: 115200, min: 9600, max: 230400, unit: 'bps', effectiveTiming: '下次复位生效', note: '受 MAX3232 250 kbps 限制；Boot 固定 115200 不受此项影响' },
      { key: 11, name: 'log.level', group: '监控日志', type: 'enum', current: 3, defaultVal: 3, effectiveTiming: '启动 / 下次会话生效', options: [{ value: 1, label: 'error (1)' }, { value: 2, label: 'warn (2)' }, { value: 3, label: 'info (3)' }, { value: 4, label: 'debug (4)' }] },
      { key: 12, name: 'log.period_ms', group: '监控日志', type: 'int', current: 5000, defaultVal: 5000, min: 1000, max: 60000, unit: 'ms', effectiveTiming: '启动 / 下次会话生效' },
    ];
  }

  function createInitialDevices() {
    return [
      {
        id: 'uh-app-1',
        productId: 'usbhost',
        name: 'USBHost V1.1',
        transport: 'serial',
        channel: '/dev/ttyUSB0',
        channelDetail: 'FT232R USB-RS232 · SN FT7A1209',
        mode: 'app',
        modeEvidence: 'HELLO Cap 0x18 (App)',
        connState: 'connected',
        baudRate: 230400,
        baudCached: true,
        fwupCaps: FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT,
        dbgCaps: 0x000001f7,
        sessionSeq: 14,
        sessionTimeoutMs: 5000,
        deviceInfo: {
          hardwareId: '0x4601',
          boardId: '2',
          boardRevision: 1,
          imageCapacity: 204800,
          writeAlignment: 4,
          eraseAlignment: 8192,
          appVersion: '1.2.0+20261203',
          bootVersion: '1.1.0+402',
        },
        productConfig: {
          provisioned: true,
          deviceSerial: 'UH26120001',
          hardwareVersion: '1.1',
          applicationPid: 0x0002,
        },
        slots: {
          primary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 1, copyDone: 1, version: '1.2.0+20261203', imageSize: 88696, headerAndProtTlvSize: 560, hashPrefix: 'A4 7E 1C 90' },
          secondary: { state: 0, validFlags: 0x00, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
        },
        dbgUnlocked: false,
        dbgUnlockRemainingSec: 0,
        dbgStreamTelemetry: true,
        dbgStreamLogs: true,
        dbgStreamPeriodMs: 1000,
        usbHostTelemetry: {
          uptimeMs: 4285120,
          logDropped: 0,
          resetCause: 0x00000101,
          portConnected: true,
          port: {
            vid: '1A86',
            pid: '7523',
            bcdDevice: '0x0264',
            chipVersion: 0x31,
            bulkInMps: 32,
            hubPort: 2,
            driverIndex: 0,
            driverName: 'ch34x',
            manufacturer: 'wch.cn',
            product: 'USB2.0-Serial (GNSS Base)',
            serial: 'WCH982104',
          },
          baudProbe: {
            mode: 0,
            state: 1,
            baud: 115200,
            candidates: [
              { baud: 115200, result: 1 },
              { baud: 230400, result: 0 },
              { baud: 460800, result: 0 },
              { baud: 921600, result: 0 },
              { baud: 57600, result: 0 },
              { baud: 38400, result: 0 },
              { baud: 19200, result: 0 },
              { baud: 9600, result: 0 },
            ],
          },
          stats: {
            rxToRing: 1842610,
            txSent: 1842610,
            dropBytes: 0,
            overflowCount: 0,
            usbErrors: 1,
            rateHistoryBps: [940, 1020, 985, 1120, 1015, 970, 1050, 1008, 1090, 995, 1040, 1012, 1025, 998, 1044],
          },
          drivers: [
            { index: 0, name: 'ch34x', enabled: true, vidPids: ['1A86:7523', '1A86:5523'] },
            { index: 1, name: 'cp210x', enabled: true, vidPids: ['10C4:EA60', '10C4:EA70'] },
            { index: 2, name: 'ftdi', enabled: true, vidPids: ['0403:6001', '0403:6015'] },
            { index: 3, name: 'pl2303', enabled: true, vidPids: ['067B:2303', '067B:23A3'] },
            { index: 4, name: 'cdc_acm', enabled: true, vidPids: [] },
            { index: 5, name: 'ch9102', enabled: true, vidPids: ['1A86:55D3', '1A86:55D4'] },
          ],
        },
        configs: createUsbHostConfigs(230400),
        logs: [
          { uptimeMs: 120, level: 'I', text: 'app: boot_set_confirmed() ok, image confirmed in Primary slot' },
          { uptimeMs: 410, level: 'I', text: 'usbh: hub port 2 enumerated 1A86:7523 ch34x chip=0x31 mps=32' },
          { uptimeMs: 890, level: 'I', text: 'baud_probe: locked 115200 8N1 (2 valid RTCM3 frames within 180ms)' },
          { uptimeMs: 14200, level: 'W', text: 'usbh: bulk IN STALL on ep 0x82, CLEAR_FEATURE(ENDPOINT_HALT) recovered' },
          { uptimeMs: 4280000, level: 'I', text: 'stats: rx=1842KB tx=1842KB drop=0 ovf=0 usb_err=1' },
        ],
        rtcm: {
          enabled: true,
          windowSec: 5,
          recording: false,
          recordedBytes: 0,
          crcOk: 8942,
          crcErr: 0,
          protoFramesStripped: 316,
          nonRtcmBytes: 0,
          rateHistoryBps: [940, 1020, 985, 1120, 1015, 970, 1050, 1008, 1090, 995, 1040, 1012, 1025, 998, 1044],
          types: [
            { msgType: 1005, desc: '基准站 ARP 坐标（无天线高）', hz: 0.2, bytesPerSec: 5, avgLen: 25, totalFrames: 298, lastAgoMs: 1420, sampleHex: 'D3 00 13 3E D0 00 03 8A 51 2C 90 14 82 F1 00 19 4C 8B 7A C9 1B' },
            { msgType: 1077, desc: 'GPS MSM7 全观测值', hz: 1.0, bytesPerSec: 342, avgLen: 342, totalFrames: 2490, lastAgoMs: 140, sampleHex: 'D3 01 50 43 50 00 04 B2 11 9F 8C 40 2A 71 9C 03 55 81 E2 04 9F' },
            { msgType: 1087, desc: 'GLONASS MSM7 全观测值', hz: 1.0, bytesPerSec: 214, avgLen: 214, totalFrames: 2488, lastAgoMs: 165, sampleHex: 'D3 00 D0 43 F0 00 04 19 88 2E A5 03 6C 1F 22 44 09 3A 55 B8 10' },
            { msgType: 1097, desc: 'Galileo MSM7 全观测值', hz: 1.0, bytesPerSec: 186, avgLen: 186, totalFrames: 1810, lastAgoMs: 190, sampleHex: 'D3 00 B4 44 90 00 04 71 CC 30 9A 11 8B 44 70 15 0E 61 12 4F 88' },
            { msgType: 1127, desc: 'BeiDou MSM7 全观测值', hz: 1.0, bytesPerSec: 258, avgLen: 258, totalFrames: 1706, lastAgoMs: 210, sampleHex: 'D3 00 FC 46 70 00 04 93 00 E1 52 7A 3C 09 41 B7 82 55 9E 2A C4' },
            { msgType: 1230, desc: 'GLONASS 码相位偏置', hz: 0.2, bytesPerSec: 4, avgLen: 18, totalFrames: 150, lastAgoMs: 2850, sampleHex: 'D3 00 0C 4C E0 00 03 00 00 0F 00 12 00 08 00 04 00 00 4B 11 D2' },
          ],
        },
      },
      {
        id: 'uh-boot-1',
        productId: 'usbhost',
        name: 'USBHost V1.1 (产线板)',
        transport: 'serial',
        channel: '/dev/ttyUSB1',
        channelDetail: 'CP2102N USB-RS232 · SN CP00918',
        mode: 'boot',
        modeEvidence: 'HELLO Cap 0x5F ((caps&0x07)==0x07 Boot + bit6 SLOT_INFO)',
        connState: 'connected',
        baudRate: 115200,
        baudCached: false,
        fwupCaps: FWUP_CAP.TEST_UPGRADE | FWUP_CAP.READBACK_CRC | FWUP_CAP.STRICT_DATA | FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT | FWUP_CAP.SLOT_INFO,
        dbgCaps: 0,
        sessionSeq: 3,
        sessionTimeoutMs: 5000,
        deviceInfo: {
          hardwareId: '0x4601',
          boardId: '2',
          boardRevision: 1,
          imageCapacity: 204800,
          writeAlignment: 4,
          eraseAlignment: 8192,
          appVersion: '1.2.0+20261203',
          bootVersion: '1.1.0+402',
        },
        productConfig: {
          provisioned: false,
          deviceSerial: '',
          hardwareVersion: '',
          applicationPid: 0x0002,
        },
        slots: {
          primary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 1, copyDone: 1, version: '1.2.0+20261203', imageSize: 88696, headerAndProtTlvSize: 560, hashPrefix: 'A4 7E 1C 90' },
          secondary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 0, copyDone: 0, version: '1.3.0+20261205', imageSize: 91248, headerAndProtTlvSize: 560, hashPrefix: '8F 4C 21 A9' },
        },
        dbgUnlocked: false,
        dbgUnlockRemainingSec: 0,
        dbgStreamTelemetry: false,
        dbgStreamLogs: false,
        dbgStreamPeriodMs: 1000,
        configs: [],
        logs: [],
      },
      {
        id: 'uh-probe-1',
        productId: 'usbhost',
        name: '串口端口 ttyUSB2',
        transport: 'serial',
        channel: '/dev/ttyUSB2',
        channelDetail: 'CH340 USB-RS232 · 波特率自动匹配中',
        mode: 'app',
        modeEvidence: 'RS232 自动匹配 (§4.3)',
        connState: 'probing',
        baudRate: 57600,
        baudCached: false,
        fwupCaps: FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT,
        dbgCaps: 0x000001f7,
        sessionSeq: 0,
        sessionTimeoutMs: 5000,
        deviceInfo: {
          hardwareId: '0x4601',
          boardId: '2',
          boardRevision: 1,
          imageCapacity: 204800,
          writeAlignment: 4,
          eraseAlignment: 8192,
          appVersion: '1.2.0+20261203',
          bootVersion: '1.1.0+402',
        },
        productConfig: {
          provisioned: true,
          deviceSerial: 'UH26110042',
          hardwareVersion: '1.1',
          applicationPid: 0x0002,
        },
        serialProbe: {
          phase: 'passive',
          activeBaud: 57600,
          bootWindowRemainingSec: 15,
          candidates: [
            { baud: 115200, fromCache: true, status: 'failed', detail: '1.2s 无合法 RTCM/FWUP 帧' },
            { baud: 230400, status: 'failed', detail: '1.2s 帧头 CRC 失败' },
            { baud: 57600, status: 'probing', detail: '被动监听 1.2s 中…' },
            { baud: 38400, status: 'queued' },
            { baud: 19200, status: 'queued' },
            { baud: 9600, status: 'queued' },
          ],
        },
        dbgUnlocked: false,
        dbgUnlockRemainingSec: 0,
        dbgStreamTelemetry: false,
        dbgStreamLogs: false,
        dbgStreamPeriodMs: 1000,
        configs: createUsbHostConfigs(57600),
        logs: [],
      },
      {
        id: 'slam-app-1',
        productId: 'slam',
        name: 'SLAM ChargerManager',
        transport: 'usb',
        channel: 'USB 0xCAFE:0002',
        channelDetail: 'Bus 001 Dev 014 · IF0:FWUP · IF1:DBG1',
        mode: 'app',
        modeEvidence: 'USB PID 0x0002 (App 模式)',
        connState: 'connected',
        fwupCaps: FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT,
        dbgCaps: 0x0000003f,
        sessionSeq: 8,
        sessionTimeoutMs: 5000,
        deviceInfo: {
          hardwareId: '0x4601',
          boardId: '1',
          boardRevision: 1,
          imageCapacity: 204800,
          writeAlignment: 4,
          eraseAlignment: 8192,
          appVersion: '2.4.0+1104',
          bootVersion: '1.0.2+310',
        },
        productConfig: {
          provisioned: true,
          deviceSerial: 'SLM26110088',
          hardwareVersion: '1.1',
          applicationPid: 0x0002,
        },
        dbgUnlocked: false,
        dbgUnlockRemainingSec: 0,
        dbgStreamTelemetry: true,
        dbgStreamLogs: true,
        dbgStreamPeriodMs: 1000,
        slamTelemetry: {
          uptimeMs: 1893200,
          loopCount: 189312,
          powerProbeMask: 0x0f,
          i2cRecoveries: 0,
          usbUpdateErrors: 0,
          logDropped: 0,
          resetCause: 0x00000001,
          charger: {
            stage: '快充',
            faultHex: '0x00',
            vbatMv: 7925,
            vsysMv: 8010,
            ichgMa: 1450,
            vinMv: 14980,
            iinMa: 890,
            junctionTempC: 41.3,
          },
          chargeControl: {
            mode: 'active',
            allowed: true,
            targetMv: 8400,
            targetMa: 1500,
            inputLimitMa: 1500,
            sourceLimitMa: 3000,
            result: 0,
          },
          pdStatus: { status0: '0x36', status1: '0x80', contract: '15V / 3.0A (PD Contract)' },
          packs: [
            { addr: '0x0B', role: 'J2 充电电池包', present: true, voltageMv: 7918, currentMa: 1435, soc: 74, tempC: 29.4, remainingMah: 3620, fullMah: 4900, cycles: 18, chargingMv: 8400, chargingMa: 1500 },
            { addr: '0x0C', role: '输出监视包（仅监视不充电）', present: true, voltageMv: 8120, currentMa: -420, soc: 86, tempC: 27.8, remainingMah: 4180, fullMah: 4860, cycles: 12, chargingMv: 8400, chargingMa: 0 },
          ],
        },
        configs: [
          { key: 1, name: 'charge_enable', group: '充电控制（MP2762A）', type: 'bool', current: 1, defaultVal: 1, effectiveTiming: '立即生效并持久化 (app_kv)' },
          { key: 2, name: 'charge_current_limit', group: '充电控制（MP2762A）', type: 'int', current: 1500, defaultVal: 2000, min: 100, max: 2000, unit: 'mA', effectiveTiming: '1s 周期应用并持久化', note: '100–179 mA 因 MP2762A 硬件下限等同禁用充电' },
          { key: 3, name: 'charge_voltage_limit', group: '充电控制（MP2762A）', type: 'int', current: 8400, defaultVal: 8400, min: 7425, max: 8400, unit: 'mV', effectiveTiming: '1s 周期应用并持久化' },
          { key: 4, name: 'input_current_limit', group: '充电控制（MP2762A）', type: 'int', current: 1500, defaultVal: 1500, min: 100, max: 3000, unit: 'mA', effectiveTiming: '写入 REG00H/REG0FH 并持久化' },
          { key: 5, name: 'telemetry_period', group: '调试与指示', type: 'int', current: 1000, defaultVal: 1000, min: 100, max: 5000, unit: 'ms', effectiveTiming: '持久化（不隐式开启流）' },
          { key: 6, name: 'led_override', group: '调试与指示', type: 'enum', current: 0, defaultVal: 0, effectiveTiming: '仅运行时生效（不入 Flash）', options: [{ value: 0, label: '0 正常指示' }, { value: 1, label: '1 全灭' }, { value: 2, label: '2 红常亮' }, { value: 3, label: '3 蓝常亮' }, { value: 4, label: '4 红+蓝' }] },
        ],
        logs: [
          { uptimeMs: 1120, level: 'I', text: 'power: probed MP2762A(0x5C) BQ(0x0B) BQ(0x0C) HUSB238(0x08)' },
          { uptimeMs: 1400, level: 'I', text: 'pd: negotiated 15V/3.0A contract, source_limit=3000mA' },
          { uptimeMs: 1892000, level: 'I', text: 'chg: fast-charge VBAT=7925mV ICHG=1450mA TJ=41.3C' },
        ],
      },
      {
        id: 'slam-boot-1',
        productId: 'slam',
        name: 'SLAM Recovery',
        transport: 'usb',
        channel: 'USB 0xCAFE:0001',
        channelDetail: 'Bus 001 Dev 015 · IF0:FWUP (Single IF)',
        mode: 'boot',
        modeEvidence: 'USB PID 0x0001 · FWUP Cap 0x3F (Boot Recovery)',
        connState: 'connected',
        fwupCaps: FWUP_CAP.TEST_UPGRADE | FWUP_CAP.READBACK_CRC | FWUP_CAP.STRICT_DATA | FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT | FWUP_CAP.ADMIN,
        dbgCaps: 0,
        sessionSeq: 1,
        sessionTimeoutMs: 5000,
        deviceInfo: {
          hardwareId: '0x4601',
          boardId: '1',
          boardRevision: 1,
          imageCapacity: 204800,
          writeAlignment: 4,
          eraseAlignment: 8192,
          appVersion: '2.4.0+1104',
          bootVersion: '1.0.2+310',
        },
        productConfig: {
          provisioned: true,
          deviceSerial: 'SLM26110099',
          hardwareVersion: '1.1',
          applicationPid: 0x0002,
        },
        dbgUnlocked: false,
        dbgUnlockRemainingSec: 0,
        dbgStreamTelemetry: false,
        dbgStreamLogs: false,
        dbgStreamPeriodMs: 1000,
        configs: [],
        logs: [],
      },
    ];
  }

  const savedTheme = (function () {
    try {
      const t = localStorage.getItem('devicetool-theme');
      if (t === 'light' || t === 'dark') return t;
    } catch (_) {}
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  })();

  const state = {
    theme: savedTheme,
    scenario: 'normal',
    filter: 'all',
    devices: createInitialDevices(),
    selectedDeviceId: 'uh-app-1',
    activePage: 'debug',
    debugSubTab: { usbhost: 'link', slam: 'telemetry' },
    selectedImageId: { 'uh-app-1': 'uh-ok', 'uh-boot-1': 'uh-ok', 'uh-probe-1': 'uh-ok', 'slam-app-1': 'slam-ok', 'slam-boot-1': 'slam-ok' },
    skipProvisionCheck: false,
    upgradeJobs: {},
    upgradeTimers: {},
    configDrafts: {},
    baudWarningBanner: {},
    uartRebootPending: {},
    provisionDraft: {
      'uh-boot-1': { sn: 'UH26120088', hw: '1.1', pid: '0002' },
      'uh-app-1': { sn: 'UH26120001', hw: '1.1', pid: '0002' },
      'slam-boot-1': { sn: 'SLM26110099', hw: '1.1', pid: '0002' },
      'slam-app-1': { sn: 'SLM26110088', hw: '1.1', pid: '0002' },
    },
    provisionMsg: {},
    adminState: {
      'slam-boot-1': { challenge: '', authenticated: false, keyFile: 'admin_ecdsa_p256.pem (本地)' },
    },
    slotLoading: false,
    slotScenario: 'pending_swap',
    regChip: 0,
    regAddr: '0x00',
    regLen: 16,
    regValues: [0x1c, 0x05, 0x1e, 0x06, 0x2a, 0x84, 0x00, 0x08, 0x3b, 0x11, 0x00, 0x42, 0x01, 0x00, 0x04, 0x1c],
    logPaused: false,
    logPending: {},
    logQuery: '',
    logLevels: { A: true, E: true, W: true, I: true, D: true, V: true },
    selectedRtcmType: 1077,
    modal: null,
    reprobeRunning: false,
  };

  document.documentElement.setAttribute('data-theme', state.theme);

  function esc(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function fmtBytes(n) {
    if (n >= 1048576) return (n / 1048576).toFixed(2) + ' MB';
    if (n >= 1024) return (n / 1024).toFixed(1) + ' KB';
    return n + ' B';
  }

  function fmtUptime(ms) {
    const s = Math.floor(ms / 1000);
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const sec = s % 60;
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
  }

  function fmtHex4(n) {
    return '0x' + Number(n).toString(16).toUpperCase().padStart(4, '0');
  }

  function toast(text, kind) {
    const root = document.getElementById('toast-root');
    if (!root) return;
    const el = document.createElement('div');
    el.className = 'toast toast-' + (kind || 'info');
    el.textContent = text;
    root.appendChild(el);
    setTimeout(function () {
      if (el.parentNode) el.parentNode.removeChild(el);
    }, 3600);
  }

  function getSelectedDevice() {
    if (state.scenario === 'empty') return null;
    return state.devices.find(function (d) { return d.id === state.selectedDeviceId; }) || state.devices[0] || null;
  }

  function isPageVisible(dev, page) {
    const p = PRODUCTS[dev.productId].pages;
    if (page === 'upgrade') return p.upgrade;
    if (page === 'slots') return p.slotInfo;
    if (page === 'provision') return p.provision;
    if (page === 'admin') return p.admin;
    if (page === 'debug') return p.debug.enabled;
    if (page === 'rtcm') return p.rtcmMonitor;
    return false;
  }

  function isPageModeGated(dev, page) {
    if (page === 'slots') return dev.mode !== 'boot' || (dev.fwupCaps & FWUP_CAP.SLOT_INFO) === 0;
    if (page === 'admin') return dev.mode !== 'boot' || (dev.fwupCaps & FWUP_CAP.ADMIN) === 0;
    if (page === 'debug') return dev.mode !== 'app' || dev.dbgCaps === 0;
    if (page === 'rtcm') return dev.mode !== 'app' || dev.connState !== 'connected' || !dev.rtcm;
    return false;
  }

  function decodeResetCause(raw) {
    const bits = [
      [0x001, 'PORF 上电'],
      [0x002, 'PINRF 引脚'],
      [0x004, 'BORF 欠压'],
      [0x008, 'PVD1RF'],
      [0x010, 'PVD2RF'],
      [0x020, 'WDRF 通用看门狗'],
      [0x040, 'SWDRF 专用看门狗'],
      [0x080, 'PDRF 掉电唤醒'],
      [0x100, 'SWRF 软件复位'],
    ];
    const flags = [];
    let knownMask = 0;
    bits.forEach(function (entry) {
      knownMask |= entry[0];
      if ((raw & entry[0]) !== 0) flags.push(entry[1]);
    });
    const unknown = raw & ~knownMask;
    if (unknown !== 0) {
      flags.push('UNKNOWN(0x' + (unknown >>> 0).toString(16).toUpperCase() + ')');
    }
    return flags.length ? flags : ['NONE (0x0)'];
  }

  function ensureValidPage(dev) {
    if (!dev) return;
    if (!isPageVisible(dev, state.activePage)) {
      state.activePage = dev.mode === 'app' ? 'debug' : 'upgrade';
    }
  }

  function getDraftValue(dev, cfg) {
    const drafts = state.configDrafts[dev.id];
    if (drafts && Object.prototype.hasOwnProperty.call(drafts, cfg.key)) {
      return drafts[cfg.key];
    }
    return cfg.current;
  }

  function setDraftValue(dev, key, val) {
    if (!state.configDrafts[dev.id]) state.configDrafts[dev.id] = {};
    const cfg = dev.configs.find(function (c) { return c.key === key; });
    if (cfg && cfg.current === val) {
      delete state.configDrafts[dev.id][key];
    } else {
      state.configDrafts[dev.id][key] = val;
    }
  }

  function buildSparklineSvg(values, maxYHint, overflowPulse) {
    const pts = values && values.length ? values : [0, 0];
    const w = 480;
    const h = 92;
    const maxV = Math.max(maxYHint || 100, Math.max.apply(null, pts) * 1.15);
    const stepX = w / Math.max(1, pts.length - 1);
    const poly = pts.map(function (v, idx) {
      const x = (idx * stepX).toFixed(1);
      const y = (h - 10 - (v / maxV) * (h - 22)).toFixed(1);
      return x + ',' + y;
    }).join(' ');
    const area = '0,' + (h - 6) + ' ' + poly + ' ' + w + ',' + (h - 6);
    const pulseLine = overflowPulse ? `<line x1="${w - 24}" y1="6" x2="${w - 24}" y2="${h - 6}" stroke="var(--status-err)" stroke-width="2" stroke-dasharray="3 2" />` : '';
    return `
      <svg class="spark-svg" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none">
        <line x1="0" y1="${(h * 0.25).toFixed(0)}" x2="${w}" y2="${(h * 0.25).toFixed(0)}" stroke="var(--border-subtle)" stroke-width="1" />
        <line x1="0" y1="${(h * 0.6).toFixed(0)}" x2="${w}" y2="${(h * 0.6).toFixed(0)}" stroke="var(--border-subtle)" stroke-width="1" />
        <polygon points="${area}" fill="var(--accent-soft)" />
        <polyline points="${poly}" fill="none" stroke="var(--accent-fg)" stroke-width="2" />
        ${pulseLine}
      </svg>`;
  }

  /* ==================== 渲染函数 ==================== */
  function renderTopbar(dev) {
    let ctxHtml = '<span class="context-pill"><span class="badge">未选择设备</span><span style="color:var(--text-muted)">请接入设备或切换演练场景</span></span>';
    if (dev) {
      const effectiveConn = state.scenario === 'disconnected' ? 'disconnected' : dev.connState;
      const modeClass = effectiveConn === 'disconnected' ? 'state-err' : (dev.mode === 'boot' ? 'mode-boot' : '');
      const modeBadge = effectiveConn === 'disconnected'
        ? '<span class="badge badge-err">连接中断</span>'
        : effectiveConn === 'probing'
          ? '<span class="badge badge-info">波特率匹配中</span>'
          : dev.mode === 'boot'
            ? '<span class="badge badge-warn">Boot Recovery</span>'
            : '<span class="badge badge-ok">App 运行态</span>';
      const snText = dev.productConfig.provisioned ? dev.productConfig.deviceSerial : '未产测';
      const chExtra = dev.transport === 'serial' ? ` · ${dev.baudRate || 115200} bps` : '';
      ctxHtml = `
        <div class="context-pill ${modeClass}">
          <strong>${esc(PRODUCTS[dev.productId].shortName)}</strong>
          ${modeBadge}
          <span class="mono" style="color:var(--text-secondary)">${esc(dev.channel + chExtra)}</span>
          <span style="color:var(--border-strong)">|</span>
          <span class="mono">SN: ${esc(snText)}</span>
          <span style="color:var(--text-muted);font-size:11px">(${esc(dev.modeEvidence)})</span>
        </div>`;
    }

    const modeActionBtn = dev && state.scenario !== 'disconnected' && dev.connState === 'connected'
      ? (dev.mode === 'app'
          ? `<button class="btn btn-warn btn-sm" data-action="reboot-to-boot">进入 Boot Recovery</button>`
          : `<button class="btn btn-sm" data-action="reboot-to-app">重启至 App</button>`)
      : '';

    return `
      <header class="topbar">
        <div class="topbar-left">
          <div class="brand">
            <span class="brand-mark">DT</span>
            <span>DeviceTool</span>
            <span class="brand-sub">P3 原型</span>
          </div>
          ${ctxHtml}
        </div>
        <div class="topbar-right">
          ${modeActionBtn}
          <select class="scenario-select" data-action="switch-scenario" title="原型专用：快速检视异常与空状态">
            <option value="normal" ${state.scenario === 'normal' ? 'selected' : ''}>场景：正常多设备</option>
            <option value="empty" ${state.scenario === 'empty' ? 'selected' : ''}>场景：无设备空状态</option>
            <option value="disconnected" ${state.scenario === 'disconnected' ? 'selected' : ''}>场景：意外断开连接</option>
            <option value="timeout" ${state.scenario === 'timeout' ? 'selected' : ''}>场景：命令超时与非幂等保护</option>
          </select>
          <button class="btn btn-sm" data-action="toggle-theme">${state.theme === 'dark' ? '亮色主题' : '暗色主题'}</button>
        </div>
      </header>`;
  }

  function renderSidebar() {
    const visibleDevices = state.scenario === 'empty'
      ? []
      : state.devices.filter(function (d) {
          if (state.filter === 'usb') return d.transport === 'usb';
          if (state.filter === 'serial') return d.transport === 'serial';
          return true;
        });

    const cardsHtml = visibleDevices.length === 0
      ? `<div style="padding:20px 10px;text-align:center;color:var(--text-muted);font-size:12px;">当前筛选下无设备<br/>点击上方「扫描设备」刷新</div>`
      : visibleDevices.map(function (d) {
          const isSel = d.id === state.selectedDeviceId;
          const job = state.upgradeJobs[d.id];
          const conn = state.scenario === 'disconnected' && isSel ? 'disconnected' : d.connState;
          let badge = '';
          if (conn === 'disconnected') badge = '<span class="badge badge-err">已断开</span>';
          else if (conn === 'probing') badge = '<span class="badge badge-info">匹配波特率</span>';
          else if (d.mode === 'boot') badge = '<span class="badge badge-warn">Boot</span>';
          else badge = '<span class="badge badge-ok">App</span>';

          const snBadge = d.productConfig.provisioned
            ? `<span class="mono">${esc(d.productConfig.deviceSerial)}</span>`
            : `<span style="color:var(--status-warn)">未配置 SN</span>`;

          const baudInfo = d.transport === 'serial'
            ? `<span class="mono">${d.baudRate || 115200} bps${d.baudCached ? ' · 记忆' : ''}</span>`
            : `<span class="mono">${d.mode === 'boot' ? 'IF0:FWUP' : 'IF0+IF1'}</span>`;

          let extraBar = '';
          if (conn === 'probing' && d.serialProbe) {
            const doneCount = d.serialProbe.candidates.filter(function (c) { return c.status === 'failed' || c.status === 'matched'; }).length;
            const pct = Math.round((doneCount / d.serialProbe.candidates.length) * 100);
            extraBar = `
              <div style="font-size:11px;color:var(--status-info)">${d.serialProbe.phase === 'boot_window' ? '等待上电 · Boot 300ms 窗口 (115200)' : '正在尝试 ' + d.serialProbe.activeBaud + ' bps (' + (d.serialProbe.phase === 'passive' ? '被动 1.2s' : '主动 HELLO 150ms') + ')'}</div>
              <div class="mini-progress"><div class="mini-progress-fill" style="width:${pct}%"></div></div>`;
          } else if (job && job.running) {
            const pct = job.bytesTotal ? Math.round((job.bytesSent / job.bytesTotal) * 100) : Math.round((job.stepIndex / job.steps.length) * 100);
            extraBar = `
              <div style="font-size:11px;color:var(--accent-primary)">升级中 · 步骤 ${job.stepIndex + 1}/${job.steps.length} (${pct}%)</div>
              <div class="mini-progress"><div class="mini-progress-fill" style="width:${pct}%"></div></div>`;
          }

          return `
            <button class="device-card ${isSel ? 'selected' : ''} ${d.mode === 'boot' ? 'boot-accent' : ''}" data-action="select-device" data-id="${d.id}">
              <div class="device-card-top">
                <span class="device-name">
                  <span class="badge">${d.transport === 'usb' ? 'USB' : '串口'}</span>
                  <span>${esc(d.name)}</span>
                </span>
                ${badge}
              </div>
              <div class="device-meta">
                <span class="mono">${esc(d.channel)}</span>
                ${baudInfo}
              </div>
              <div class="device-sub">
                ${snBadge}
                <span>${esc(d.mode === 'boot' ? 'Boot v' + d.deviceInfo.bootVersion : 'App v' + d.deviceInfo.appVersion)}</span>
              </div>
              ${extraBar}
            </button>`;
        }).join('');

    return `
      <aside class="sidebar">
        <div class="sidebar-header">
          <div class="sidebar-actions">
            <button class="btn btn-sm" style="flex:1" data-action="scan-devices">扫描设备</button>
            <button class="btn btn-warn btn-sm" data-action="open-boot-catch">捕获 Boot 窗口</button>
          </div>
          <div class="filter-tabs">
            <button class="filter-tab ${state.filter === 'all' ? 'active' : ''}" data-action="set-filter" data-val="all">全部 (${state.scenario === 'empty' ? 0 : state.devices.length})</button>
            <button class="filter-tab ${state.filter === 'usb' ? 'active' : ''}" data-action="set-filter" data-val="usb">SLAM USB</button>
            <button class="filter-tab ${state.filter === 'serial' ? 'active' : ''}" data-action="set-filter" data-val="serial">USBHost 串口</button>
          </div>
        </div>
        <div class="device-list">${cardsHtml}</div>
      </aside>`;
  }

  function renderNavBar(dev) {
    const pages = [
      { id: 'upgrade', label: '固件升级' },
      { id: 'slots', label: '槽信息' },
      { id: 'provision', label: '产测配置' },
      { id: 'admin', label: '管理员' },
      { id: 'debug', label: 'Debug' },
      { id: 'rtcm', label: 'RTCM 监视' },
    ];
    const tabsHtml = pages.filter(function (p) { return isPageVisible(dev, p.id); }).map(function (p) {
      const active = state.activePage === p.id;
      const gated = isPageModeGated(dev, p.id);
      let indicator = '';
      if (gated) indicator = '<span class="nav-tab-dot" title="需切换运行模式"></span>';
      else if (p.id === 'rtcm' && dev.rtcm && dev.rtcm.enabled) indicator = '<span class="nav-tab-dot live" title="实时监视中"></span>';
      return `<button class="nav-tab ${active ? 'active' : ''} ${gated ? 'mode-gated' : ''}" data-action="select-page" data-page="${p.id}">${esc(p.label)}${indicator}</button>`;
    }).join('');

    const capSummary = dev.mode === 'boot'
      ? `FWUP Cap: ${fmtHex4(dev.fwupCaps)}`
      : `FWUP: ${fmtHex4(dev.fwupCaps)} · DBG1: ${fmtHex4(dev.dbgCaps)}`;

    return `
      <nav class="nav-bar">
        <div class="nav-tabs">${tabsHtml}</div>
        <div class="mono" style="font-size:11px;color:var(--text-muted)">${esc(capSummary)}</div>
      </nav>`;
  }

  function renderEmptyState() {
    return `
      <div class="content-scroll">
        <div class="empty-center">
          <div>
            <div style="font-size:16px;font-weight:700;margin-bottom:4px;">未检测到已连接设备</div>
            <div style="color:var(--text-secondary);font-size:13px;">
              请接入 SLAM（USB）或 USBHost（RS232 串口）后点击扫描；若串口设备 App 已卡死或波特率未知，可直接启动 Boot 300 ms 窗口捕获。
            </div>
          </div>
          <div class="grid-2">
            <div class="panel">
              <div class="panel-header"><span class="panel-title">SLAM（USB Bulk）检查清单</span></div>
              <div class="panel-body">
                <ul class="checklist">
                  <li>确认 USB 数据线已接通且板载电源正常</li>
                  <li>确认目标 VID <span class="mono">0xCAFE</span>（Boot PID <span class="mono">0x0001</span> / App <span class="mono">0x0002</span>）</li>
                  <li>Windows：确认 MS OS 2.0 WinUSB 驱动已绑定</li>
                  <li>Linux：确认 <span class="mono">udev</span> 规则允许当前用户读写</li>
                </ul>
              </div>
            </div>
            <div class="panel">
              <div class="panel-header"><span class="panel-title">USBHost（USART3 / RS232）检查清单</span></div>
              <div class="panel-body">
                <ul class="checklist">
                  <li>确认 USB 转 RS232 适配器已识别且端口未被其他工具占用</li>
                  <li>核对 PB12(RX) / PB13(TX) 经 MAX3232 接线与共地</li>
                  <li>App 波特率遗忘时，点击连接后将按 §4.3 自动匹配</li>
                  <li>App 卡死时，使用固定 <span class="mono">115200</span> 捕获上电 300 ms Boot 窗口</li>
                </ul>
              </div>
            </div>
          </div>
          <div style="display:flex;gap:8px;">
            <button class="btn btn-primary" data-action="restore-normal">重新扫描设备</button>
            <button class="btn btn-warn" data-action="open-boot-catch">串口捕获 Boot 300ms 窗口</button>
          </div>
        </div>
      </div>`;
  }

  function renderSerialProbePanel(dev) {
    const p = dev.serialProbe;
    if (!p) return '';
    const phaseLabel = {
      passive: '阶段 1/2 · 被动监听（每候选 1.2s，检测 CRC 合法的 RTCM3 / FWUP / DBG1 帧）',
      active: '阶段 2/2 · 主动探测（每候选 150ms，发送 FWUP HELLO(seq=0)，错误波特率会被 MCU 静默丢弃）',
      boot_window: '阶段 3 · Boot 300ms 监听窗口捕获（固定 115200，每 25ms 发送 HELLO(seq=0)）',
      locked: '波特率自动匹配成功，已按串口 USB 序列号与设备序列号写入本地记忆',
      failed: '所有候选波特率均未收到合法帧或应答',
    }[p.phase];

    const chips = p.candidates.map(function (c) {
      const cls = c.status === 'matched' ? 'locked' : (c.status === 'probing' ? 'probing' : (c.status === 'failed' ? 'failed' : ''));
      const tag = c.fromCache ? ' [记忆]' : '';
      const suffix = c.status === 'matched' ? ' ✓' : (c.status === 'probing' ? ' ●' : '');
      return `<span class="baud-chip ${cls}" title="${esc(c.detail || '')}">${c.baud}${tag}${suffix}</span>`;
    }).join('');

    return `
      <div class="panel" style="border-color:var(--status-info-border)">
        <div class="panel-header">
          <span class="panel-title">
            <span class="badge badge-info">RS232 波特率自动匹配</span>
            <span class="mono">${esc(dev.channel)}</span>
          </span>
          <div style="display:flex;gap:6px;flex-wrap:wrap;">
            <button class="btn btn-primary btn-sm" data-action="probe-demo-match">演示：被动/主动命中 57600</button>
            <button class="btn btn-warn btn-sm" data-action="probe-demo-fail">演示：全失败 → 进 Boot 窗口</button>
            <button class="btn btn-sm" data-action="probe-demo-reset">重置探测</button>
          </div>
        </div>
        <div class="panel-body" style="display:flex;flex-direction:column;gap:10px;">
          <div style="font-size:12px;color:var(--text-secondary)">${esc(phaseLabel)}</div>
          <div class="baud-chips">${chips}</div>
          ${p.phase === 'failed' ? `
            <div class="banner banner-warn">
              <div>
                <div class="banner-title">自动匹配未找到 App（可能 App 卡死、双槽无效或串口线路未接通）</div>
                <div class="banner-desc">可启动 115200 Boot 窗口捕获：上位机将以 25 ms 间隔持续发送 sequence=0 的 HELLO 帧，请在启动后立即重新上电或按下复位键（捕获窗口 300 ms）。</div>
              </div>
              <button class="btn btn-warn" data-action="probe-start-boot-window">启动 115200 Boot 窗口捕获</button>
            </div>` : ''}
          ${p.phase === 'boot_window' ? `
            <div class="banner banner-info">
              <div>
                <div class="banner-title">正在以 115200 bps 持续发送 HELLO(seq=0)（间隔 25 ms）… 剩余 ${p.bootWindowRemainingSec || 15}s</div>
                <div class="banner-desc">请立即给目标板上电或按下硬件复位键。捕获到 Boot Recovery 能力位（0x07）后将自动进入恢复模式。</div>
              </div>
              <button class="btn btn-primary" data-action="probe-sim-reset-catch">模拟目标板复位（命中 300ms 窗口）</button>
            </div>` : ''}
        </div>
      </div>`;
  }

  function renderScenarioBanners(dev) {
    let html = '';
    const job = state.upgradeJobs[dev.id];
    if (job && job.commitUnknown) {
      html += `
        <div class="banner banner-err">
          <div>
            <div class="banner-title">COMMIT 结果未知 — ${esc(dev.channel)} 在 COMMIT 应答前断开或超时（已锁定重复升级）</div>
            <div class="banner-desc">严禁自动重发 COMMIT 或立即重刷！请先执行重连核对：若在 Boot 先查 SLOT_INFO（Secondary 为 pending 则等待交换），随后核对 App DEVICE_INFO 新版本与序列号，确认结果后解除锁定。</div>
          </div>
          <div style="display:flex;gap:6px;flex-wrap:wrap;">
            ${state.scenario === 'disconnected' ? `<button class="btn btn-sm" data-action="restore-normal">先恢复连接</button>` : ''}
            <button class="btn btn-primary btn-sm" data-action="verify-commit-unknown">核对 SLOT_INFO + DEVICE_INFO</button>
          </div>
        </div>`;
    } else if (state.scenario === 'disconnected') {
      const msg = job && job.afterCommit
        ? '注意：设备在 COMMIT 成功应答后断开——镜像已成功标记为待升级，请重新接回线缆或上电后核对新版本与序列号，无需重复刷写。'
        : '当前会话已终止；若正在升级且尚未到达 COMMIT，设备原有 Primary 槽固件未受影响，重连后可安全重试。';
      html += `
        <div class="banner banner-err">
          <div>
            <div class="banner-title">连接已意外中断 — ${esc(dev.channel)} 无响应或已拔出</div>
            <div class="banner-desc">${esc(msg)}</div>
          </div>
          <button class="btn btn-primary btn-sm" data-action="restore-normal">重新连接并核对</button>
        </div>`;
    }
    if (state.scenario === 'timeout') {
      html += `
        <div class="banner banner-warn">
          <div>
            <div class="banner-title">命令超时 — DBG1 CONFIG_SET (key=10 uart.baud) 未在规定时间内收到应答</div>
            <div class="banner-desc">
              计算超时：<span class="mono">26 B × 10 / 115200 + 200 ms = 203 ms</span>（非幂等写命令，协议禁止自动盲目重发）。
              该写入可能已在设备侧落盘，请先刷新配置核对实际值后再决定是否重新提交。
            </div>
          </div>
          <div style="display:flex;gap:6px;">
            <button class="btn btn-primary btn-sm" data-action="restore-normal">刷新设备状态</button>
          </div>
        </div>`;
    }
    if (dev.connState === 'probing') {
      html += renderSerialProbePanel(dev);
    }
    return html;
  }

  /* ---------- 页面 1：固件升级 ---------- */
  function renderUpgradePage(dev) {
    const productImages = MOCK_IMAGES.filter(function (img) { return img.productId === dev.productId; });
    const imgId = state.selectedImageId[dev.id] || (productImages[0] && productImages[0].id);
    const img = productImages.find(function (i) { return i.id === imgId; }) || productImages[0];
    const hwMatch = img.hardwareId === dev.deviceInfo.hardwareId && img.boardId === dev.deviceInfo.boardId && img.boardRevision === dev.deviceInfo.boardRevision;
    const sizeOk = img.sizeBytes <= dev.deviceInfo.imageCapacity;
    const provBlocked = !dev.productConfig.provisioned && !state.skipProvisionCheck;
    const job = state.upgradeJobs[dev.id];
    const commitUnknownBlocked = !!(job && job.commitUnknown);
    const canStart = hwMatch && sizeOk && !provBlocked && !commitUnknownBlocked && state.scenario !== 'disconnected' && dev.connState === 'connected';

    const defaultSteps = buildUpgradeStepsPreview(dev);
    const steps = job ? job.steps : defaultSteps;
    const estSec = dev.transport === 'serial' ? Math.max(8, Math.round((img.sizeBytes / 508) * 0.055 + 5)) : Math.max(3, Math.round(img.sizeBytes / 48000 + 2));

    const stepsHtml = steps.map(function (st, idx) {
      const icon = st.status === 'done' ? '✓' : (st.status === 'failed' ? '!' : String(idx + 1));
      const badge = st.status === 'running' ? '<span class="badge badge-info">执行中</span>'
        : st.status === 'done' ? '<span class="badge badge-ok">完成</span>'
          : st.status === 'failed' ? '<span class="badge badge-err">失败</span>'
            : st.status === 'skipped' ? '<span class="badge">跳过</span>'
              : '<span class="badge">待执行</span>';
      return `
        <div class="step-row ${st.status}">
          <span class="step-num">${icon}</span>
          <div>
            <div class="step-title">${esc(st.title)}</div>
            <div class="step-detail">${esc(st.detail)}</div>
          </div>
          ${badge}
        </div>`;
    }).join('');

    const pct = job && job.bytesTotal ? Math.round((job.bytesSent / job.bytesTotal) * 100) : 0;

    return `
      ${!dev.productConfig.provisioned ? `
        <div class="banner banner-warn">
          <div>
            <div class="banner-title">设备尚未完成产测配置（PRODUCT_CONFIG 未写入）</div>
            <div class="banner-desc">默认流程要求先写入设备序列号与硬件版本，以便升级复位后核对设备身份。</div>
          </div>
          <div style="display:flex;gap:8px;align-items:center;">
            <label style="font-size:12px;display:inline-flex;align-items:center;gap:5px;cursor:pointer;">
              <input type="checkbox" data-action="toggle-skip-prov" ${state.skipProvisionCheck ? 'checked' : ''} /> 跳过产测检查 (--skip-provision-check)
            </label>
            <button class="btn btn-warn btn-sm" data-action="select-page" data-page="provision">前往产测页</button>
          </div>
        </div>` : ''}

      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">1. 选择 MCUboot 签名镜像与兼容性预检（TLV 0x00A0）</span>
          <span class="mono" style="font-size:11px;color:var(--text-muted)">预估耗时：${dev.transport === 'serial' ? '约 ' + estSec + ' s (@115200 串口)' : '约 ' + estSec + ' s (USB Bulk)'}</span>
        </div>
        <div class="panel-body" style="display:flex;flex-direction:column;gap:12px;">
          <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
            <select class="select mono" style="flex:1;min-width:280px" data-action="select-image" ${job && job.running ? 'disabled' : ''}>
              ${productImages.map(function (i) {
                return `<option value="${i.id}" ${i.id === img.id ? 'selected' : ''}>${esc(i.filename)} — ${esc(i.note)}</option>`;
              }).join('')}
            </select>
            <button class="btn btn-sm" data-action="pick-image-hint" ${job && job.running ? 'disabled' : ''}>浏览本地 .bin…</button>
          </div>

          <div class="grid-2">
            <div style="border:1px solid var(--border-subtle);border-radius:var(--radius-sm);padding:10px;background:var(--bg-canvas)">
              <div style="font-weight:600;font-size:12px;margin-bottom:6px;display:flex;justify-content:space-between;">
                <span>待刷入镜像（Header + TLV 0x00A0）</span>
                <span class="badge ${hwMatch && sizeOk ? 'badge-ok' : 'badge-err'}">${hwMatch && sizeOk ? '预检通过' : '预检阻断'}</span>
              </div>
              <div class="kv-row"><span class="kv-key">目标版本</span><span class="kv-val mono">${esc(img.version)}</span></div>
              <div class="kv-row"><span class="kv-key">镜像大小</span><span class="kv-val mono" style="color:${sizeOk ? 'inherit' : 'var(--status-err)'}">${img.sizeBytes.toLocaleString()} B (${((img.sizeBytes / dev.deviceInfo.imageCapacity) * 100).toFixed(1)}%)</span></div>
              <div class="kv-row"><span class="kv-key">Hardware / Board / Rev</span><span class="kv-val mono" style="color:${hwMatch ? 'var(--status-ok)' : 'var(--status-err)'}">${esc(img.hardwareId)} / ${esc(img.boardId)} / rev.${img.boardRevision}</span></div>
              <div class="kv-row"><span class="kv-key">镜像 CRC-32</span><span class="kv-val mono">${esc(img.crc32)}</span></div>
            </div>
            <div style="border:1px solid var(--border-subtle);border-radius:var(--radius-sm);padding:10px;background:var(--bg-canvas)">
              <div style="font-weight:600;font-size:12px;margin-bottom:6px;display:flex;justify-content:space-between;">
                <span>当前设备（DEVICE_INFO）</span>
                <span class="badge ${dev.mode === 'boot' ? 'badge-warn' : 'badge-ok'}">${dev.mode === 'boot' ? 'Boot Recovery' : 'App 运行态'}</span>
              </div>
              <div class="kv-row"><span class="kv-key">当前 App / Boot 版本</span><span class="kv-val mono">${esc(dev.deviceInfo.appVersion)} / ${esc(dev.deviceInfo.bootVersion)}</span></div>
              <div class="kv-row"><span class="kv-key">Secondary 逻辑容量</span><span class="kv-val mono">${dev.deviceInfo.imageCapacity.toLocaleString()} B（写对齐 ${dev.deviceInfo.writeAlignment}B / 擦除 ${dev.deviceInfo.eraseAlignment}B）</span></div>
              <div class="kv-row"><span class="kv-key">Hardware / Board / Rev</span><span class="kv-val mono">${esc(dev.deviceInfo.hardwareId)} / ${esc(dev.deviceInfo.boardId)} / rev.${dev.deviceInfo.boardRevision}</span></div>
              <div class="kv-row"><span class="kv-key">身份核对序列号</span><span class="kv-val mono">${esc(dev.productConfig.provisioned ? dev.productConfig.deviceSerial : '未配置')}</span></div>
            </div>
          </div>

          ${!hwMatch ? `<div class="banner banner-err"><div><div class="banner-title">兼容性 TLV 0x00A0 不匹配，已禁止刷写</div><div class="banner-desc">镜像 BoardID=${esc(img.boardId)} 与当前设备 BoardID=${esc(dev.deviceInfo.boardId)} 不一致。</div></div></div>` : ''}
          ${!sizeOk ? `<div class="banner banner-err"><div><div class="banner-title">镜像超出 Secondary 槽容量（IMAGE_TOO_LARGE）</div><div class="banner-desc">镜像大小 ${img.sizeBytes.toLocaleString()} B 超过设备允许上限 ${dev.deviceInfo.imageCapacity.toLocaleString()} B。</div></div></div>` : ''}
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">2. 升级流程编排与实时进度</span>
          <div style="display:flex;gap:8px;">
            ${job && job.running ? `
              <button class="btn btn-danger btn-sm" data-action="abort-upgrade" ${!job.canAbort ? 'disabled title="已进入 COMMIT，不可中止"' : ''}>中止升级 (ABORT)</button>
              <button class="btn btn-warn btn-sm" data-action="sim-upgrade-disconnect">演练：模拟中途断开</button>
            ` : `
              <button class="btn btn-primary" data-action="start-upgrade" ${canStart ? '' : 'disabled'} ${commitUnknownBlocked ? 'title="COMMIT 结果未知，请先完成 SLOT_INFO + DEVICE_INFO 核对"' : ''}>${commitUnknownBlocked ? '已锁定：请先核对 COMMIT 结果' : '开始升级（自动完成切 Boot → 安装 → 重连核对）'}</button>
            `}
          </div>
        </div>
        <div class="panel-body" style="display:flex;flex-direction:column;gap:12px;">
          ${job ? `
            <div style="display:flex;flex-direction:column;gap:6px;">
              <div style="display:flex;justify-content:space-between;font-size:12px;">
                <span class="mono">DATA 传输：${job.bytesSent.toLocaleString()} / ${job.bytesTotal.toLocaleString()} B (${pct}%)</span>
                <span class="mono">速率 ${(job.speedBps / 1024).toFixed(1)} KB/s · 重试 ${job.retries} 次 · ${job.afterCommit ? '已提交（不可中止）' : (job.commitUnknown || job.commitSent ? '已发出 COMMIT（结果未知，禁止重发与中止）' : '未提交（可安全中止）')}</span>
              </div>
              <div class="bar-track"><div class="bar-fill ${job.failed ? 'err' : (job.finished ? 'ok' : '')}" style="width:${pct}%"></div></div>
            </div>` : ''}
          <div class="stepper">${stepsHtml}</div>
          ${job && job.logs.length ? `
            <details open>
              <summary style="cursor:pointer;font-size:12px;color:var(--text-secondary);margin-bottom:6px;">协议交互明细日志（${job.logs.length} 条）</summary>
              <div class="log-terminal" style="max-height:140px">
                ${job.logs.map(function (l) { return `<div>${esc(l)}</div>`; }).join('')}
              </div>
            </details>` : ''}
        </div>
      </div>`;
  }

  function buildUpgradeStepsPreview(dev) {
    if (dev.transport === 'serial') {
      const inBoot = dev.mode === 'boot';
      return [
        { title: '连接 App 并锁定身份基准', detail: inBoot ? '设备已在 Boot Recovery，跳过 App 握手' : `串口 ${dev.baudRate} bps 确认序列号 ${dev.productConfig.deviceSerial || '未配置'}`, status: inBoot ? 'skipped' : 'pending' },
        { title: '发送 FWUP REBOOT(1) 进入 Recovery', detail: inBoot ? '已在 Recovery 模式' : '等待完整应答并写保留 RAM 0x200F0FF0 后软复位', status: inBoot ? 'skipped' : 'pending' },
        { title: '串口切换至 Boot 固定 115200 并 HELLO', detail: inBoot ? '已在 115200 Boot 会话' : '固定 115200 8N1 握手，按 (caps & 0x07) == 0x07 校验 Boot Recovery', status: inBoot ? 'skipped' : 'pending' },
        { title: '核对序列号与槽容量', detail: 'PRODUCT_CONFIG_GET 核对序列号 + DEVICE_INFO 二次确认容量', status: 'pending' },
        { title: 'BEGIN 擦除 Secondary 槽', detail: '单次处理超时 4 s，校验硬件号后擦除目标槽', status: 'pending' },
        { title: 'DATA 分片顺序传输', detail: '每帧最多 508 B 镜像数据（载荷 512 B 含 4 B offset，整帧 532 B），逐帧应答 next_offset', status: 'pending' },
        { title: 'END 读回校验与 COMMIT 提交试运行', detail: 'END（3 s 超时）验证读回 CRC-32 → COMMIT 标记待交换并复位（此后不可 ABORT）', status: 'pending' },
        { title: '切回 App 波特率重连并核对序列号与新版本', detail: `等待 boot_go() 交换完成 → 恢复 ${dev.baudRate || 115200} bps → 核对 SN 一致与 boot_set_confirmed`, status: 'pending' },
      ];
    }
    const inBoot = dev.mode === 'boot';
    return [
      { title: '发送 REBOOT(1) 并等待 USB 重枚举为 Boot PID 0x0001', detail: inBoot ? '已在 Boot Recovery (PID 0x0001)' : `按 USB 序列号 ${dev.productConfig.deviceSerial} 重新匹配接口 0`, status: inBoot ? 'skipped' : 'pending' },
      { title: 'BEGIN 擦除 Secondary 槽', detail: '单次超时 4 s，擦除旧试运行标记与目标槽', status: 'pending' },
      { title: 'DATA 分片顺序传输 (USB Bulk IF0)', detail: '64 B 包对齐，满包自动补发 ZLP', status: 'pending' },
      { title: 'END 读回校验与 COMMIT 提交试运行', detail: '核对 CRC-32 后提交 MCUboot test upgrade 并软复位', status: 'pending' },
      { title: '等待 USB 重枚举为 App PID 并核对序列号与新版本', detail: '确认进入 App 模式且序列号、新版本号一致', status: 'pending' },
    ];
  }

  /* ---------- 页面 2：槽信息 ---------- */
  function renderSlotCard(title, addr, rec, capacity, hashMatch) {
    const hasImg = rec.state === 1;
    const hOk = (rec.validFlags & 1) !== 0;
    const sOk = (rec.validFlags & 2) !== 0;
    const tOk = (rec.validFlags & 4) !== 0;
    const swapText = rec.swapMagic === 1 ? 'good (1)' : (rec.swapMagic === 2 ? 'bad (2)' : 'unset (0)');
    const pct = capacity ? Math.min(100, (rec.imageSize / capacity) * 100) : 0;

    return `
      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">
            <span>${esc(title)}</span>
            <span class="mono" style="font-size:11px;color:var(--text-muted)">${esc(addr)}</span>
          </span>
          <span class="badge ${hasImg ? 'badge-ok' : ''}">${hasImg ? '有镜像 (state=1)' : '空槽 (state=0)'}</span>
        </div>
        <div class="panel-body">
          <div class="check-pills">
            <span class="badge ${hOk ? 'badge-ok' : 'badge-err'}">${hOk ? '✓' : '×'} 头部有效 (bit0)</span>
            <span class="badge ${sOk ? 'badge-ok' : 'badge-err'}">${sOk ? '✓' : '×'} 签名有效 (bit1)</span>
            <span class="badge ${tOk ? 'badge-ok' : 'badge-err'}">${tOk ? '✓' : '×'} 兼容性 TLV (bit2)</span>
          </div>
          <div class="kv-row"><span class="kv-key">镜像版本</span><span class="kv-val mono">${esc(hasImg ? rec.version : '0.0.0 (空)')}</span></div>
          <div class="kv-row"><span class="kv-key">镜像大小 (ih_img_size)</span><span class="kv-val mono">${rec.imageSize.toLocaleString()} B / ${capacity.toLocaleString()} B</span></div>
          <div style="margin:6px 0 8px"><div class="bar-track"><div class="bar-fill ${hasImg ? 'ok' : ''}" style="width:${pct.toFixed(1)}%"></div></div></div>
          <div class="kv-row"><span class="kv-key">头部 + 保护 TLV 大小</span><span class="kv-val mono">${rec.headerAndProtTlvSize} B</span></div>
          <div class="kv-row">
            <span class="kv-key">SHA-256 前 4 字节</span>
            <span class="kv-val mono">${esc(rec.hashPrefix)} ${hashMatch ? '<span class="badge badge-info">两槽一致</span>' : ''}</span>
          </div>
          <div class="kv-row"><span class="kv-key">swap_magic</span><span class="kv-val mono"><span class="badge ${rec.swapMagic === 1 ? 'badge-ok' : (rec.swapMagic === 2 ? 'badge-err' : '')}">${swapText}</span></span></div>
          <div class="kv-row"><span class="kv-key">image_ok</span><span class="kv-val mono"><span class="badge ${rec.imageOk === 1 ? 'badge-ok' : (hasImg ? 'badge-warn' : '')}">${rec.imageOk === 1 ? '已确认 (1)' : '未确认 / 试运行 (0)'}</span></span></div>
          <div class="kv-row"><span class="kv-key">copy_done</span><span class="kv-val mono">${rec.copyDone === 1 ? 'set (1)' : 'unset (0)'}</span></div>
        </div>
      </div>`;
  }

  function renderSlotsPage(dev) {
    if (dev.mode !== 'boot') {
      return `
        <div class="panel">
          <div class="panel-header"><span class="panel-title">槽信息（SLOT_INFO 0x06 · Boot Recovery 专用）</span></div>
          <div class="panel-body" style="display:flex;flex-direction:column;gap:12px;">
            <div class="banner banner-warn">
              <div>
                <div class="banner-title">当前设备处于 App 运行态，无法直接查询双槽签名状态</div>
                <div class="banner-desc">按协议设计 §3.3，只有 Boot Recovery 提供 SLOT_INFO（App 返回 UNSUPPORTED_COMMAND）。点击下方按钮将发送 REBOOT(1) 并切换串口至 115200 自动读取槽信息。</div>
              </div>
              <button class="btn btn-warn" data-action="reboot-to-boot-and-slots">重启进入 Boot 并读取槽信息</button>
            </div>
          </div>
        </div>`;
    }

    const slots = dev.slots || {
      primary: { state: 0, validFlags: 0, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
      secondary: { state: 0, validFlags: 0, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
    };
    const pOk = slots.primary.state === 1 && (slots.primary.validFlags & 0x03) === 0x03;
    const sOk = slots.secondary.state === 1 && (slots.secondary.validFlags & 0x03) === 0x03;
    const pTlvWarn = pOk && (slots.primary.validFlags & 0x04) === 0;
    const sTlvWarn = sOk && (slots.secondary.validFlags & 0x04) === 0;
    const tlvSuffix = (pTlvWarn || sTlvWarn) ? '（注意：兼容性 TLV bit2 未匹配，MCUboot 启动路径不检查该位，请核对目标板型）' : '';
    let summaryTone = pTlvWarn ? 'warn' : 'ok';
    let summaryText = `Primary 槽镜像（v${slots.primary.version}）有效且已确认（image_ok=1），设备可正常引导 App。${tlvSuffix}`;
    if (!pOk && !sOk) {
      summaryTone = 'err';
      summaryText = '两槽均无有效镜像（需满足 bit0 头部 + bit1 签名有效），boot_go() 失败后停留在 Boot Recovery；请前往「固件升级」页经串口直接恢复。';
    } else if (pOk && sOk && slots.secondary.swapMagic === 1 && slots.secondary.imageOk === 0) {
      summaryTone = 'warn';
      summaryText = `Secondary 槽存在待交换试运行镜像（v${slots.secondary.version}），下次复位后 Boot 将执行 swap 并在 App 就绪后自确认。${tlvSuffix}`;
    }
    const hashMatch = slots.primary.state === 1 && slots.secondary.state === 1 && slots.primary.hashPrefix === slots.secondary.hashPrefix;

    return `
      <div class="banner banner-${summaryTone}">
        <div>
          <div class="banner-title">MCUboot 双槽引导研判（单次请求超时 3 s）</div>
          <div class="banner-desc">${esc(summaryText)}</div>
        </div>
        <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;">
          <select class="select" data-action="switch-slot-scenario" title="原型演练：切换三种典型双槽状态">
            <option value="pending_swap" ${state.slotScenario === 'pending_swap' ? 'selected' : ''}>演练：待交换试运行</option>
            <option value="confirmed" ${state.slotScenario === 'confirmed' ? 'selected' : ''}>演练：Primary 已确认</option>
            <option value="both_empty" ${state.slotScenario === 'both_empty' ? 'selected' : ''}>演练：双槽空恢复态</option>
          </select>
          <button class="btn btn-primary btn-sm" data-action="refresh-slots" ${state.slotLoading ? 'disabled' : ''}>${state.slotLoading ? '签名校验中 (约2–3s)…' : '刷新槽信息'}</button>
        </div>
      </div>
      <div class="grid-2">
        ${renderSlotCard('Primary 槽（主运行槽）', '0x00010000 · 200 KiB', slots.primary, dev.deviceInfo.imageCapacity, hashMatch)}
        ${renderSlotCard('Secondary 槽（升级暂存槽）', '0x00042000 · 200 KiB', slots.secondary, dev.deviceInfo.imageCapacity, hashMatch)}
      </div>
      ${(!pOk && !sOk) ? `<div style="display:flex;justify-content:flex-end"><button class="btn btn-primary" data-action="select-page" data-page="upgrade">前往固件升级页恢复设备</button></div>` : ''}`;
  }

  /* ---------- 页面 3：产测配置 ---------- */
  function renderProvisionPage(dev) {
    const pc = dev.productConfig;
    const draft = state.provisionDraft[dev.id] || { sn: pc.deviceSerial || '', hw: pc.hardwareVersion || '1.1', pid: fmtHex4(pc.applicationPid || 2).slice(2) };
    const snValid = /^[A-Za-z0-9]{1,32}$/.test(draft.sn);
    const hwValid = /^[A-Za-z0-9.]{1,16}$/.test(draft.hw);
    const pidInt = parseInt(draft.pid, 16);
    const pidValid = !isNaN(pidInt) && pidInt >= 0x0002 && pidInt <= 0x00ff;
    const isExactMatch = pc.provisioned && draft.sn === pc.deviceSerial && draft.hw === pc.hardwareVersion && pidInt === pc.applicationPid;
    const isConflict = pc.provisioned && !isExactMatch;
    const canWrite = dev.mode === 'boot' && snValid && hwValid && pidValid && !isConflict && state.scenario !== 'disconnected';
    const msg = state.provisionMsg[dev.id];

    return `
      <div class="grid-2">
        <div class="panel">
          <div class="panel-header">
            <span class="panel-title">设备当前产品配置（PRODUCT_CONFIG_GET 0x03）</span>
            <span class="badge ${pc.provisioned ? 'badge-ok' : 'badge-warn'}">${pc.provisioned ? '已配置（一次性锁定）' : '未配置'}</span>
          </div>
          <div class="panel-body">
            <div class="kv-row"><span class="kv-key">配置格式版本</span><span class="kv-val mono">v3 (product_kv 0x00076000)</span></div>
            <div class="kv-row"><span class="kv-key">设备序列号 (device_serial)</span><span class="kv-val mono">${esc(pc.provisioned ? pc.deviceSerial : '— (未写入)')}</span></div>
            <div class="kv-row"><span class="kv-key">硬件版本 (hw_version)</span><span class="kv-val mono">${esc(pc.provisioned ? pc.hardwareVersion : '— (未写入)')}</span></div>
            <div class="kv-row"><span class="kv-key">应用 PID (app_pid)</span><span class="kv-val mono">${fmtHex4(pc.applicationPid)}${dev.productId === 'usbhost' ? '（串口产品保留值）' : ''}</span></div>
          </div>
        </div>

        <div class="panel">
          <div class="panel-header">
            <span class="panel-title">产线写入（PRODUCT_CONFIG_SET 0x04）</span>
            <span class="badge ${dev.mode === 'boot' ? 'badge-warn' : ''}">${dev.mode === 'boot' ? 'Boot 可写' : '仅 Boot Recovery 可写'}</span>
          </div>
          <div class="panel-body" style="display:flex;flex-direction:column;gap:10px;">
            ${dev.mode !== 'boot' ? `
              <div class="banner banner-warn">
                <div><div class="banner-title">当前处于 App 模式（只读）</div><div class="banner-desc">一次性产品参数仅允许在 Boot Recovery 中写入。</div></div>
                <button class="btn btn-warn btn-sm" data-action="reboot-to-boot">进入 Boot</button>
              </div>` : ''}

            <div class="field-group">
              <label class="field-label">设备序列号（1–32 位 ASCII 字母或数字）</label>
              <input class="input mono ${draft.sn && !snValid ? 'invalid' : ''}" id="prov-sn" data-action="prov-input" data-field="sn" value="${esc(draft.sn)}" placeholder="例如 UH26120088" ${dev.mode !== 'boot' ? 'disabled' : ''} />
              <span class="field-error" id="prov-sn-err" style="display:${draft.sn && !snValid ? 'block' : 'none'}">仅允许 1–32 位英文字母与数字，不允许空格或连字符。</span>
            </div>

            <div class="grid-2">
              <div class="field-group">
                <label class="field-label">硬件版本（1–16 位字母/数字/点）</label>
                <input class="input mono ${draft.hw && !hwValid ? 'invalid' : ''}" id="prov-hw" data-action="prov-input" data-field="hw" value="${esc(draft.hw)}" placeholder="例如 1.1" ${dev.mode !== 'boot' ? 'disabled' : ''} />
                <span class="field-error" id="prov-hw-err" style="display:${draft.hw && !hwValid ? 'block' : 'none'}">仅允许字母、数字与 "."</span>
              </div>
              <div class="field-group">
                <label class="field-label">应用 PID（Hex 0002–00FF）</label>
                <input class="input mono ${!pidValid ? 'invalid' : ''}" id="prov-pid" data-action="prov-input" data-field="pid" value="${esc(draft.pid)}" ${dev.mode !== 'boot' ? 'disabled' : ''} />
              </div>
            </div>

            <div id="prov-feedback-zone">
              ${isExactMatch ? `<div class="banner banner-ok"><div><div class="banner-title">已配置且值完全一致（already provisioned）</div><div class="banner-desc">点击按钮将执行幂等核对并返回成功，不会重复擦写 Flash。</div></div></div>` : ''}
              ${isConflict ? `<div class="banner banner-err"><div><div class="banner-title">配置值冲突，已拦截写入</div><div class="banner-desc">Boot 只允许写入一次。当前设备已锁定为 SN=<span class="mono">${esc(pc.deviceSerial)}</span> / HW=<span class="mono">${esc(pc.hardwareVersion)}</span>，禁止覆盖。</div></div></div>` : ''}
              ${msg ? `<div class="banner banner-${msg.kind}"><div><div class="banner-title">${esc(msg.text)}</div></div></div>` : ''}
            </div>

            <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:4px;">
              <button class="btn btn-primary" id="prov-submit-btn" data-action="submit-provision" ${canWrite ? '' : 'disabled'}>
                ${isExactMatch ? '幂等核对配置' : '写入产品配置（一次性）'}
              </button>
            </div>
          </div>
        </div>
      </div>`;
  }

  /* ---------- 页面 4：管理员（SLAM Boot 专用） ---------- */
  function renderAdminPage(dev) {
    if (dev.mode !== 'boot' || (dev.fwupCaps & FWUP_CAP.ADMIN) === 0) {
      return `
        <div class="panel">
          <div class="panel-header"><span class="panel-title">管理员操作（ADMIN_AUTH / FACTORY_ERASE）</span></div>
          <div class="panel-body">
            <div class="banner banner-warn">
              <div>
                <div class="banner-title">需在支持管理员能力（Cap bit 5）的 Boot Recovery 中执行</div>
                <div class="banner-desc">当前处于 App 模式，请重启进入 Boot Recovery 后进行 ECDSA-P256 挑战认证。</div>
              </div>
              <button class="btn btn-warn" data-action="reboot-to-boot">进入 Boot Recovery</button>
            </div>
          </div>
        </div>`;
    }

    const adm = state.adminState[dev.id] || { challenge: '', authenticated: false, keyFile: 'admin_ecdsa_p256.pem (本地)' };
    return `
      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">步骤 1 · 管理员会话认证（ECDSA-P256）</span>
          <span class="badge ${adm.authenticated ? 'badge-ok' : 'badge-warn'}">${adm.authenticated ? '当前会话已授权' : '未认证'}</span>
        </div>
        <div class="panel-body" style="display:flex;flex-direction:column;gap:12px;">
          <div style="font-size:12px;color:var(--text-secondary)">
            签名消息为 <span class="mono">SHA-256("HC32-FWUP-ADMIN-V1" || 32B challenge)</span>。私钥仅在上位机本地签名，绝不发送给设备；每次挑战仅允许一次验证尝试，断开、超时、ABORT、BEGIN、新 HELLO 或新 ADMIN_CHALLENGE 均自动撤销权限。
          </div>
          <div style="display:flex;gap:8px;align-items:center;">
            <button class="btn" data-action="admin-get-challenge">获取 32B TRNG 挑战 (0x20)</button>
            <input class="input mono" style="flex:1" readonly value="${esc(adm.challenge || '尚未获取挑战...')}" />
          </div>
          <div style="display:flex;gap:8px;align-items:center;">
            <input class="input mono" style="flex:1" readonly value="${esc(adm.keyFile)}" />
            <button class="btn btn-primary" data-action="admin-auth" ${adm.challenge && !adm.authenticated ? '' : 'disabled'}>本地签名并提交认证 (0x21)</button>
          </div>
        </div>
      </div>

      <div class="panel" style="border-color:var(--status-err-border)">
        <div class="panel-header">
          <span class="panel-title" style="color:var(--status-err)">步骤 2 · 出厂擦除（FACTORY_ERASE 0x22 · 高危不可逆）</span>
          <span class="badge badge-err">高危操作</span>
        </div>
        <div class="panel-body" style="display:flex;flex-direction:column;gap:10px;">
          <div style="font-size:12px;color:var(--text-secondary)">
            按断电安全顺序依次擦除：<strong>Secondary → Scratch → Primary → product_kv</strong> 后自动复位，<strong>保留 app_kv 应用配置分区</strong>。擦除完成后设备停留在 Boot Recovery 并恢复未产测状态，可重新执行产测与安装。
          </div>
          <div>
            <button class="btn btn-danger-solid" data-action="admin-open-erase" ${adm.authenticated ? '' : 'disabled'}>执行出厂擦除…</button>
          </div>
        </div>
      </div>`;
  }

  /* ---------- 页面 5：Debug ---------- */
  function renderDebugCommonBar(dev) {
    const canUnlock = dev.productConfig.provisioned;
    const unlockSection = dev.dbgUnlocked
      ? `<span class="badge badge-ok">维护模式已解锁 · 剩余 <span data-unlock-timer>${dev.dbgUnlockRemainingSec}</span>s</span>
         <button class="btn btn-sm" data-action="dbg-lock">立即锁定</button>`
      : canUnlock
        ? `<span class="badge badge-warn">只读锁定态</span>
           <button class="btn btn-warn btn-sm" data-action="dbg-unlock">解锁维护模式 (SN: ${esc(dev.productConfig.deviceSerial)})</button>`
        : `<span class="badge badge-err" title="未配置产品序列号，仅保留只读查询">未产测 · 写操作禁用</span>`;

    return `
      <div class="panel">
        <div class="panel-body" style="padding:8px 12px;display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
          <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;">
            <label style="font-size:12px;display:inline-flex;align-items:center;gap:5px;cursor:pointer;">
              <input type="checkbox" data-action="dbg-toggle-stream" data-kind="telemetry" ${dev.dbgStreamTelemetry ? 'checked' : ''} /> 遥测流 (bit0)
            </label>
            <label style="font-size:12px;display:inline-flex;align-items:center;gap:5px;cursor:pointer;">
              <input type="checkbox" data-action="dbg-toggle-stream" data-kind="logs" ${dev.dbgStreamLogs ? 'checked' : ''} /> 日志流 (bit1)
            </label>
            <select class="select mono" data-action="dbg-set-period">
              ${[100, 250, 500, 1000, 2000, 5000].map(function (ms) {
                return `<option value="${ms}" ${dev.dbgStreamPeriodMs === ms ? 'selected' : ''}>周期 ${ms} ms</option>`;
              }).join('')}
            </select>
            <button class="btn btn-sm" data-action="dbg-manual-pull">单次拉取 (0x02)</button>
          </div>
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
            ${unlockSection}
            <button class="btn btn-sm" data-action="dbg-reboot" ${dev.dbgUnlocked ? '' : 'disabled title="需先解锁维护模式"'}>正常重启 (0x40)</button>
          </div>
        </div>
      </div>`;
  }

  function renderUsbHostLinkTab(dev) {
    const t = dev.usbHostTelemetry;
    if (!t) return '<div class="banner">暂无遥测数据</div>';
    const bp = t.baudProbe;
    const stateMap = { 0: ['探测中 (probing)', 'badge-info'], 1: ['已锁定 (locked)', 'badge-ok'], 2: ['无数据 (no_data)', 'badge-warn'], 3: ['未连接 (disconnected)', ''] };
    const resultMap = {
      0: ['未测', ''],
      1: ['已锁定', 'locked'],
      2: ['无数据', 'no_data'],
      3: ['校验失败', 'bad_data'],
      4: ['不支持', 'bad_data'],
      5: ['失锁重探', 'lost'],
    };
    const stInfo = stateMap[bp.state] || ['未知', ''];
    const canReprobe = dev.dbgUnlocked && t.portConnected && bp.mode === 0 && (dev.dbgCaps & DBG1_CAP.REPROBE);
    const canPinFixed = dev.dbgUnlocked && t.portConnected && bp.state === 1;

    return `
      <div class="grid-2">
        <div class="panel">
          <div class="panel-header">
            <span class="panel-title">下游 USB 串口端口信息（TLV 0x60 · 只读）</span>
            <button class="btn btn-sm" data-action="toggle-downstream-usb">${t.portConnected ? '演练：模拟拔除下游设备' : '演练：模拟接入 CH340'}</button>
          </div>
          <div class="panel-body">
            ${t.portConnected && t.port ? `
              <div class="kv-row"><span class="kv-key">Hub 拓扑路径</span><span class="kv-val mono">${t.port.hubPort === 0 ? '根口直连 (hub_port=0)' : '外部 Hub · 下游口 ' + t.port.hubPort}</span></div>
              <div class="kv-row"><span class="kv-key">VID : PID / bcdDevice</span><span class="kv-val mono">${esc(t.port.vid)}:${esc(t.port.pid)} · ${esc(t.port.bcdDevice)}</span></div>
              <div class="kv-row"><span class="kv-key">匹配驱动 / 芯片版本</span><span class="kv-val mono">${esc(t.port.driverName)} (idx=${t.port.driverIndex}) · ${t.port.chipVersion ? '0x' + t.port.chipVersion.toString(16).toUpperCase() : '未报告 (—)'}</span></div>
              <div class="kv-row"><span class="kv-key">Bulk IN 最大包长</span><span class="kv-val mono">${t.port.bulkInMps} B</span></div>
              <div class="kv-row"><span class="kv-key">厂商 / 产品</span><span class="kv-val mono">${esc(t.port.manufacturer)} / ${esc(t.port.product)}</span></div>
              <div class="kv-row"><span class="kv-key">USB 序列号</span><span class="kv-val mono">${esc(t.port.serial)}</span></div>
            ` : `
              <div class="banner banner-warn">
                <div>
                  <div class="banner-title">未检测到活动下游 USB 串口设备（TLV 0x60 省略）</div>
                  <div class="banner-desc">提示：V1.1 板不向 J3 供 VBUS，请确认外部 5V 供电已接通，且目标驱动已在「配置」中启用。</div>
                </div>
              </div>`}
          </div>
        </div>

        <div class="panel">
          <div class="panel-header">
            <span class="panel-title">USB 侧波特率自动适应（TLV 0x61）</span>
            <span class="badge ${stInfo[1]}">${stInfo[0]}</span>
          </div>
          <div class="panel-body" style="display:flex;flex-direction:column;gap:10px;">
            <div style="display:flex;align-items:baseline;justify-content:space-between;gap:8px;flex-wrap:wrap;">
              <div>
                <div style="font-size:11px;color:var(--text-secondary)">当前模式：${bp.mode === 0 ? 'auto（仅探测 8N1）' : 'fixed（固定线路参数）'}</div>
                <div class="mono" style="font-size:22px;font-weight:700;">${t.portConnected ? bp.baud + ' bps' : '—'}</div>
              </div>
              <div style="display:flex;gap:6px;">
                <button class="btn btn-sm" data-action="usb-reprobe" ${canReprobe && !state.reprobeRunning ? '' : 'disabled title="需解锁且存在 auto 活动端口"'}>${state.reprobeRunning ? '探测中…' : '重新探测 (0x44)'}</button>
                <button class="btn btn-primary btn-sm" data-action="usb-pin-fixed" ${canPinFixed ? '' : 'disabled title="需解锁且已锁定波特率"'}>设为固定值</button>
              </div>
            </div>
            <div>
              <div style="font-size:11px;color:var(--text-secondary);margin-bottom:5px;">候选波特率探测结果矩阵（500 ms 内连续 2 帧 RTCM3/NMEA 锁定，探测期间静默不转发）：</div>
              <div class="baud-chips">
                ${bp.candidates.map(function (c) {
                  const r = resultMap[c.result] || ['未知', ''];
                  return `<span class="baud-chip ${r[1]}">${c.baud} · ${r[0]}</span>`;
                }).join('')}
              </div>
            </div>
            <div class="field-hint">已知限制：仅输出 1 Hz 单句 NMEA 的模块可能达不到 500 ms 锁定判据，请点击「设为固定值」或在配置页切换 fixed 模式。</div>
          </div>
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">固件已编入 USB 串口驱动列表（DRIVER_LIST 0x43 · 只读）</span>
          <span class="mono" style="font-size:11px;color:var(--text-muted)">共 ${t.drivers.length} 个驱动</span>
        </div>
        <table class="data-table">
          <thead>
            <tr><th>索引</th><th>驱动名</th><th>匹配状态</th><th>支持的 VID:PID</th></tr>
          </thead>
          <tbody>
            ${t.drivers.map(function (drv) {
              const maskCfg = dev.configs.find(function (c) { return c.key === 8; });
              const enabled = maskCfg ? ((maskCfg.current & (1 << drv.index)) !== 0) : drv.enabled;
              return `
                <tr>
                  <td class="mono">${drv.index}</td>
                  <td class="mono" style="font-weight:600">${esc(drv.name)}</td>
                  <td><span class="badge ${enabled ? 'badge-ok' : ''}">${enabled ? '已启用' : '已禁用'}</span></td>
                  <td class="mono" style="color:var(--text-secondary)">${drv.vidPids.length ? esc(drv.vidPids.join(', ')) : '通用 CDC ACM（按接口类匹配）'}</td>
                </tr>`;
            }).join('')}
          </tbody>
        </table>
      </div>`;
  }

  function renderUsbHostStatsTab(dev) {
    const t = dev.usbHostTelemetry;
    if (!t) return '';
    const st = t.stats;
    const latestRate = st.rateHistoryBps[st.rateHistoryBps.length - 1] || 0;
    const resetFlags = decodeResetCause(t.resetCause);
    const hasClearStatsCap = (dev.dbgCaps & DBG1_CAP.CLEAR_STATS) !== 0;

    return `
      <div id="debug-stats-live">
        ${st.overflowCount > 0 ? `
          <div class="banner banner-err" style="margin-bottom:12px;">
            <div>
              <div class="banner-title">检测到转发环溢出（overflow = ${st.overflowCount} 次，累计丢弃 ${st.dropBytes} B）</div>
              <div class="banner-desc">4096 B RTCM 转发环曾发生满载丢弃。请核对 USB 侧输入波特率是否高于 USART3 输出波特率（uart.baud=${dev.baudRate} bps），或在「配置」页调高 uart.baud（最高 230400）。</div>
            </div>
          </div>` : ''}

        <div class="grid-4" style="margin-bottom:12px;">
          <div class="kpi-box">
            <span class="kpi-label"><span>送往转发环 (0x62)</span><span class="mono">RX</span></span>
            <span class="kpi-value">${fmtBytes(st.rxToRing)}</span>
            <span class="kpi-sub mono">${st.rxToRing.toLocaleString()} B · 约 ${latestRate} B/s</span>
          </div>
          <div class="kpi-box">
            <span class="kpi-label"><span>已发送转发 (0x63)</span><span class="mono">TX</span></span>
            <span class="kpi-value">${fmtBytes(st.txSent)}</span>
            <span class="kpi-sub mono">${st.txSent.toLocaleString()} B</span>
          </div>
          <div class="kpi-box ${st.overflowCount > 0 ? 'alert-err' : ''}">
            <span class="kpi-label"><span>转发环溢出次数 (0x65)</span><span class="mono">OVF</span></span>
            <span class="kpi-value" style="color:${st.overflowCount > 0 ? 'var(--status-err)' : 'inherit'}">${st.overflowCount}</span>
            <span class="kpi-sub mono">丢弃字节 (0x64): ${st.dropBytes} B</span>
          </div>
          <div class="kpi-box ${st.usbErrors > 0 || t.logDropped > 0 ? 'alert-warn' : ''}">
            <span class="kpi-label"><span>USB 错误 / 事件日志丢弃</span><span class="mono">ERR</span></span>
            <span class="kpi-value">${st.usbErrors} / ${t.logDropped}</span>
            <span class="kpi-sub mono">0x66 usb_err · 0x40 IN丢弃+环溢出</span>
          </div>
        </div>

        <div class="panel" style="margin-bottom:12px;">
          <div class="panel-header">
            <span class="panel-title">转发吞吐趋势（近采样周期 · B/s）</span>
            <div style="display:flex;gap:6px;">
              <button class="btn btn-danger btn-sm" data-action="sim-overflow">演练：模拟一次溢出 (overflow+1)</button>
              ${hasClearStatsCap ? `<button class="btn btn-sm" data-action="clear-stats" ${dev.dbgUnlocked ? '' : 'disabled title="需先解锁维护模式"'}>清零统计 (0x42)</button>` : ''}
            </div>
          </div>
          <div class="panel-body">
            ${buildSparklineSvg(st.rateHistoryBps, 1500, st.overflowCount > 0)}
            <div style="display:flex;justify-content:space-between;margin-top:8px;font-size:12px;color:var(--text-secondary);">
              <span>设备运行时间 (0x01)：<strong class="mono">${fmtUptime(t.uptimeMs)}</strong> (${t.uptimeMs.toLocaleString()} ms)</span>
              <span>上次复位原因 RMU_RSTF0 (0x41)：<strong class="mono">0x${t.resetCause.toString(16).toUpperCase().padStart(8, '0')}</strong> (${resetFlags.join(', ')})</span>
            </div>
          </div>
        </div>
      </div>`;
  }

  function renderConfigTab(dev) {
    const drafts = state.configDrafts[dev.id] || {};
    const dirtyKeys = Object.keys(drafts);
    const groups = [];
    dev.configs.forEach(function (c) {
      if (groups.indexOf(c.group) === -1) groups.push(c.group);
    });

    // 检查 USBHost 的 usb.baud > uart.baud 实时告警
    let liveBaudWarn = false;
    let usbBaudVal = 0;
    let uartBaudVal = 0;
    if (dev.productId === 'usbhost') {
      const cUsb = dev.configs.find(function (c) { return c.key === 2; });
      const cUart = dev.configs.find(function (c) { return c.key === 10; });
      if (cUsb && cUart) {
        usbBaudVal = getDraftValue(dev, cUsb);
        uartBaudVal = getDraftValue(dev, cUart);
        liveBaudWarn = usbBaudVal > uartBaudVal;
      }
    }

    // 检查 SLAM charge_current_limit 100..179 mA 提醒
    let slamLowCurrWarn = false;
    if (dev.productId === 'slam') {
      const cCurr = dev.configs.find(function (c) { return c.key === 2; });
      if (cCurr) {
        const v = getDraftValue(dev, cCurr);
        slamLowCurrWarn = v >= 100 && v < 180;
      }
    }

    const serverWarn = state.baudWarningBanner[dev.id];
    const uartPending = state.uartRebootPending[dev.id];

    const groupsHtml = groups.map(function (grp) {
      const items = dev.configs.filter(function (c) { return c.group === grp; });
      const rows = items.map(function (cfg) {
        const val = getDraftValue(dev, cfg);
        const isDirty = Object.prototype.hasOwnProperty.call(drafts, cfg.key);
        const dis = dev.dbgUnlocked ? '' : 'disabled';
        let ctrl = '';

        if (cfg.type === 'bool') {
          ctrl = `
            <div class="seg-group">
              <button class="seg-btn ${val === 0 ? 'active' : ''}" data-action="cfg-set" data-key="${cfg.key}" data-val="0" ${dis}>off (0)</button>
              <button class="seg-btn ${val === 1 ? 'active' : ''}" data-action="cfg-set" data-key="${cfg.key}" data-val="1" ${dis}>on (1)</button>
            </div>`;
        } else if (cfg.type === 'enum') {
          ctrl = `
            <div class="seg-group">
              ${cfg.options.map(function (opt) {
                return `<button class="seg-btn ${val === opt.value ? 'active' : ''}" data-action="cfg-set" data-key="${cfg.key}" data-val="${opt.value}" ${dis}>${esc(opt.label)}</button>`;
              }).join('')}
            </div>`;
        } else if (cfg.type === 'int') {
          const quickPreset = cfg.key === 2
            ? [9600, 115200, 230400, 460800, 921600]
            : (cfg.key === 10 ? [9600, 57600, 115200, 230400] : null);
          ctrl = `
            <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
              <input class="input mono" style="width:116px" type="number" min="${cfg.min}" max="${cfg.max}" value="${val}" data-action="cfg-input" data-key="${cfg.key}" ${dis} />
              ${cfg.unit ? `<span class="mono" style="color:var(--text-muted)">${esc(cfg.unit)}</span>` : ''}
              ${quickPreset ? quickPreset.map(function (pv) {
                return `<button class="btn btn-sm mono" data-action="cfg-set" data-key="${cfg.key}" data-val="${pv}" ${dis}>${pv}</button>`;
              }).join('') : ''}
            </div>`;
        } else if (cfg.type === 'bitmask') {
          const names = ['ch34x', 'cp210x', 'ftdi', 'pl2303', 'cdc_acm', 'ch9102'];
          ctrl = `<div class="driver-checks">${names.map(function (nm, bit) {
            const checked = (val & (1 << bit)) !== 0;
            return `<label class="driver-check"><input type="checkbox" data-action="cfg-bit" data-key="${cfg.key}" data-bit="${bit}" ${checked ? 'checked' : ''} ${dis} />${nm}</label>`;
          }).join('')}</div>`;
        } else if (cfg.type === 'port_select') {
          const mode = val === 0 ? 'first' : (val >= 1 && val <= 4 ? 'hub' : 'vidpid');
          const vidHex = mode === 'vidpid' ? ((val >>> 16) & 0xffff).toString(16).toUpperCase().padStart(4, '0') : '1A86';
          const pidHex = mode === 'vidpid' ? (val & 0xffff).toString(16).toUpperCase().padStart(4, '0') : '7523';
          ctrl = `
            <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
              <select class="select" data-action="cfg-port-mode" data-key="${cfg.key}" ${dis}>
                <option value="first" ${mode === 'first' ? 'selected' : ''}>first (优先枚举 0)</option>
                <option value="hub" ${mode === 'hub' ? 'selected' : ''}>hub_port:N (1–4)</option>
                <option value="vidpid" ${mode === 'vidpid' ? 'selected' : ''}>vid_pid:XXXX:YYYY</option>
              </select>
              ${mode === 'hub' ? `
                <select class="select mono" data-action="cfg-set-select" data-key="${cfg.key}" ${dis}>
                  ${[1, 2, 3, 4].map(function (n) { return `<option value="${n}" ${val === n ? 'selected' : ''}>Hub 口 ${n}</option>`; }).join('')}
                </select>` : ''}
              ${mode === 'vidpid' ? `<span class="mono badge">0x${vidHex}:0x${pidHex}</span>` : ''}
            </div>`;
        }

        const rangeStr = cfg.min != null ? `${cfg.min}–${cfg.max}${cfg.unit ? ' ' + cfg.unit : ''}` : `默认 ${cfg.defaultVal}`;
        return `
          <tr>
            <td style="width:190px">
              <div class="mono" style="font-weight:600">${esc(cfg.name)}${isDirty ? '<span class="dirty-dot" title="未保存修改"></span>' : ''}</div>
              <div style="font-size:11px;color:var(--text-muted)">key ${cfg.key} · ${esc(rangeStr)}</div>
            </td>
            <td>
              ${ctrl}
              ${cfg.note ? `<div class="field-hint" style="margin-top:3px">${esc(cfg.note)}</div>` : ''}
            </td>
            <td style="width:140px;text-align:right">
              <span class="badge ${cfg.effectiveTiming.indexOf('复位') !== -1 ? 'badge-warn' : ''}">${esc(cfg.effectiveTiming)}</span>
            </td>
          </tr>`;
      }).join('');

      return `
        <div class="panel">
          <div class="panel-header"><span class="panel-title">${esc(grp)}</span></div>
          <table class="data-table"><tbody>${rows}</tbody></table>
        </div>`;
    }).join('');

    return `
      ${!dev.dbgUnlocked ? `
        <div class="banner banner-info">
          <div>
            <div class="banner-title">配置表当前为只读模式</div>
            <div class="banner-desc">点击上方「解锁维护模式」发送 UNLOCK 后即可修改并写入 Flash（app_kv）；写操作为非幂等命令，超时不会盲目重发。</div>
          </div>
          ${dev.productConfig.provisioned ? `<button class="btn btn-warn btn-sm" data-action="dbg-unlock">立即解锁</button>` : ''}
        </div>` : ''}

      ${liveBaudWarn ? `
        <div class="banner banner-warn">
          <div>
            <div class="banner-title">吞吐风险预警：usb.baud (${usbBaudVal} bps) 高于 uart.baud (${uartBaudVal} bps)</div>
            <div class="banner-desc">持续高流量输入时 4096 B 转发环必然溢出；因 RTCM 平均速率通常较低，设备允许写入并返回警告 TLV 67 01 01。保存后请在「统计」页观察 overflow 计数。</div>
          </div>
        </div>` : ''}

      ${serverWarn ? `
        <div class="banner banner-warn">
          <div>
            <div class="banner-title">设备回执吞吐警告（CONFIG_SET 附加 TLV 67 01 01）</div>
            <div class="banner-desc">${esc(serverWarn)}</div>
          </div>
          <button class="btn btn-sm" data-action="select-debug-subtab" data-tab="stats">查看 overflow 统计</button>
        </div>` : ''}

      ${uartPending ? `
        <div class="banner banner-ok">
          <div>
            <div class="banner-title">uart.baud 已写入 app_kv，将在下次复位后生效</div>
            <div class="banner-desc">当前维护会话维持旧波特率不断开；点击右侧按钮立即复位，上位机将按新波特率自动重连。</div>
          </div>
          <button class="btn btn-primary btn-sm" data-action="dbg-reboot">立即复位生效</button>
        </div>` : ''}

      ${slamLowCurrWarn ? `
        <div class="banner banner-warn">
          <div>
            <div class="banner-title">充电电流限制处于 100–179 mA 区间</div>
            <div class="banner-desc">MP2762A 预充下限为 180 mA，写入低于 180 mA 的上限将禁用全阶段充电。</div>
          </div>
        </div>` : ''}

      ${groupsHtml}

      <div class="panel">
        <div class="panel-body" style="padding:10px 12px;display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;">
          <span class="field-hint">
            ${dev.productId === 'usbhost'
              ? '不开放配置：看门狗周期、BulkTimeoutMs、4096 B 缓冲容量与 FreeRTOS 任务优先级。'
              : '按键 0x0001–0x0005 持久化至 app_kv；led_override (0x0006) 仅运行时有效，复位清零。'}
          </span>
          <div style="display:flex;gap:8px;">
            <button class="btn btn-danger btn-sm" data-action="cfg-reset" ${dev.dbgUnlocked ? '' : 'disabled'}>恢复默认配置 (CONFIG_RESET)</button>
            <button class="btn btn-sm" data-action="cfg-discard" ${dirtyKeys.length ? '' : 'disabled'}>放弃修改</button>
            <button class="btn btn-primary btn-sm" data-action="cfg-save" ${dev.dbgUnlocked && dirtyKeys.length ? '' : 'disabled'}>保存修改（${dirtyKeys.length} 项）</button>
          </div>
        </div>
      </div>`;
  }

  function renderLogsTab(dev) {
    const logDropped = dev.usbHostTelemetry ? dev.usbHostTelemetry.logDropped : (dev.slamTelemetry ? dev.slamTelemetry.logDropped : 0);
    const pendingCount = (state.logPending[dev.id] || []).length;
    const q = state.logQuery.trim().toLowerCase();
    const filtered = dev.logs.filter(function (entry) {
      if (!state.logLevels[entry.level]) return false;
      if (q && entry.text.toLowerCase().indexOf(q) === -1) return false;
      return true;
    });

    return `
      <div class="panel">
        <div class="panel-header" style="flex-wrap:wrap;">
          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
            ${['A', 'E', 'W', 'I', 'D', 'V'].map(function (lv) {
              return `<button class="btn btn-sm mono ${state.logLevels[lv] ? 'btn-primary' : ''}" data-action="toggle-log-level" data-level="${lv}">${lv}</button>`;
            }).join('')}
            <input class="input" style="width:190px" placeholder="搜索日志关键字…" value="${esc(state.logQuery)}" data-action="log-search" />
          </div>
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
            <span class="badge ${logDropped > 0 ? 'badge-warn' : ''}" title="EasyLogger IN 事件丢弃与日志环形缓冲溢出之和">IN丢弃+环溢出 (0x40): ${logDropped}</span>
            <button class="btn btn-sm ${state.logPaused ? 'btn-warn' : ''}" data-action="toggle-log-pause">${state.logPaused ? '恢复滚动' + (pendingCount ? ' (+' + pendingCount + ')' : '') : '暂停渲染'}</button>
            <button class="btn btn-sm" data-action="export-logs">导出 .log</button>
            <button class="btn btn-sm" data-action="clear-logs">清空视图</button>
          </div>
        </div>
        <div class="panel-body">
          <div class="log-terminal" id="debug-logs-live">
            ${filtered.length === 0
              ? '<div style="color:var(--text-muted);padding:12px 0;text-align:center;">暂无匹配日志（elog 环最多保留 20 条、每条 ≤ 200 B）</div>'
              : filtered.map(function (l) {
                  return `<div class="log-line"><span style="color:var(--text-muted)">${(l.uptimeMs / 1000).toFixed(3)}s</span><span class="log-lvl log-lvl-${l.level}">${l.level}</span><span>${esc(l.text)}</span></div>`;
                }).join('')}
          </div>
        </div>
      </div>`;
  }

  function renderSlamTelemetryTab(dev) {
    const t = dev.slamTelemetry;
    if (!t) return '';
    const chips = [
      { name: 'MP2762A (0x5C)', bit: 0 },
      { name: 'BQ40Z50 (0x0B)', bit: 1 },
      { name: 'BQ40Z50 (0x0C)', bit: 2 },
      { name: 'HUSB238 (0x08)', bit: 3 },
    ];
    return `
      <div class="grid-4">
        <div class="kpi-box">
          <span class="kpi-label"><span>充电阶段 (0x12)</span><span class="badge badge-ok">${esc(t.charger.stage)}</span></span>
          <span class="kpi-value">${t.charger.ichgMa} mA</span>
          <span class="kpi-sub mono">VBAT ${t.charger.vbatMv} mV · VSYS ${t.charger.vsysMv} mV</span>
        </div>
        <div class="kpi-box">
          <span class="kpi-label"><span>输入与 PD 合同 (0x15)</span><span class="mono">HUSB238</span></span>
          <span class="kpi-value">${(t.charger.vinMv / 1000).toFixed(2)} V</span>
          <span class="kpi-sub mono">IIN ${t.charger.iinMa} mA · ${esc(t.pdStatus.contract)}</span>
        </div>
        <div class="kpi-box">
          <span class="kpi-label"><span>充电控制决策 (0x14)</span><span class="badge ${t.chargeControl.allowed ? 'badge-ok' : 'badge-warn'}">${t.chargeControl.allowed ? '允许' : '禁止'}</span></span>
          <span class="kpi-value">${t.chargeControl.targetMv} mV</span>
          <span class="kpi-sub mono">目标 ${t.chargeControl.targetMa} mA · 限流 ${t.chargeControl.inputLimitMa} mA</span>
        </div>
        <div class="kpi-box">
          <span class="kpi-label"><span>结温与总线健康</span><span class="mono">0x13/0x42</span></span>
          <span class="kpi-value">${t.charger.junctionTempC.toFixed(1)} °C</span>
          <span class="kpi-sub mono">I2C 恢复 ${t.i2cRecoveries} · 复位 ${esc(decodeResetCause(t.resetCause).join('/'))}</span>
        </div>
      </div>

      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">电源芯片探测掩码（TLV 0x10 = 0x${t.powerProbeMask.toString(16).toUpperCase().padStart(2, '0')}）</span>
          <div style="display:flex;gap:6px;">
            ${chips.map(function (c) {
              const ok = (t.powerProbeMask & (1 << c.bit)) !== 0;
              return `<span class="badge ${ok ? 'badge-ok' : 'badge-err'}">${ok ? '✓' : '×'} ${c.name}</span>`;
            }).join('')}
          </div>
        </div>
      </div>

      <div class="grid-2">
        ${t.packs.map(function (pk) {
          return `
            <div class="panel">
              <div class="panel-header">
                <span class="panel-title">BQ40Z50 ${esc(pk.addr)} · ${esc(pk.role)}</span>
                <span class="badge ${pk.present ? 'badge-ok' : 'badge-err'}">${pk.present ? 'SoC ' + pk.soc + '%' : '未响应'}</span>
              </div>
              <div class="panel-body">
                <div class="kv-row"><span class="kv-key">电池电压 / 电流</span><span class="kv-val mono">${pk.voltageMv} mV / ${pk.currentMa > 0 ? '+' : ''}${pk.currentMa} mA</span></div>
                <div class="kv-row"><span class="kv-key">剩余 / 满充容量</span><span class="kv-val mono">${pk.remainingMah} / ${pk.fullMah} mAh</span></div>
                <div class="kv-row"><span class="kv-key">电芯温度 / 循环次数</span><span class="kv-val mono">${pk.tempC.toFixed(1)} °C / ${pk.cycles} 次</span></div>
                <div class="kv-row"><span class="kv-key">包请求充电电压 / 电流</span><span class="kv-val mono">${pk.chargingMv} mV / ${pk.chargingMa} mA</span></div>
              </div>
            </div>`;
        }).join('')}
      </div>`;
  }

  function renderSlamRegistersTab() {
    const chipNames = [
      '0 · MP2762A (I2C 0x5C)',
      '1 · BQ40Z50 Pack 0 (0x0B)',
      '2 · BQ40Z50 Pack 1 (0x0C)',
      '3 · HUSB238 PD (0x08)',
    ];
    const baseAddr = Math.max(0, Math.min(255, parseInt(state.regAddr, 16) || 0));
    return `
      <div class="panel">
        <div class="panel-header">
          <span class="panel-title">白名单芯片只读寄存器检查器（REG_READ 0x30 · 仅读无写）</span>
          <span class="badge badge-info">DBG1 Cap bit3</span>
        </div>
        <div class="panel-body" style="display:flex;flex-direction:column;gap:12px;">
          <div style="display:flex;gap:8px;align-items:flex-end;flex-wrap:wrap;">
            <div class="field-group">
              <label class="field-label">目标白名单芯片</label>
              <select class="select mono" data-action="reg-chip">
                ${chipNames.map(function (n, idx) { return `<option value="${idx}" ${state.regChip === idx ? 'selected' : ''}>${n}</option>`; }).join('')}
              </select>
            </div>
            <div class="field-group">
              <label class="field-label">起始寄存器 (Hex)</label>
              <input class="input mono" style="width:90px" value="${esc(state.regAddr)}" data-action="reg-addr" />
            </div>
            <div class="field-group">
              <label class="field-label">读取字节数 (1–32)</label>
              <input class="input mono" style="width:84px" type="number" min="1" max="32" value="${state.regLen}" data-action="reg-len" />
            </div>
            <button class="btn btn-primary" data-action="reg-read">读取寄存器 (0x30)</button>
          </div>

          <div class="hex-grid">
            ${state.regValues.map(function (v, idx) {
              const addr = (baseAddr + idx) & 0xff;
              return `
                <div class="hex-cell">
                  <div class="hex-cell-addr">REG 0x${addr.toString(16).toUpperCase().padStart(2, '0')}</div>
                  <div class="hex-cell-val">0x${v.toString(16).toUpperCase().padStart(2, '0')}</div>
                  <div class="hex-cell-bits">${v.toString(2).padStart(8, '0')}</div>
                </div>`;
            }).join('')}
          </div>
        </div>
      </div>`;
  }

  function renderDebugPage(dev) {
    if (dev.mode !== 'app') {
      return `
        <div class="panel">
          <div class="panel-header"><span class="panel-title">Debug Link V1（仅 App 运行态可用）</span></div>
          <div class="panel-body">
            <div class="banner banner-warn">
              <div>
                <div class="banner-title">Boot Recovery 不提供 DBG1 调试接口</div>
                <div class="banner-desc">遥测、配置、日志、链路与寄存器检查均在 App 中运行。点击右侧按钮重启进入 App 模式。</div>
              </div>
              <button class="btn btn-primary" data-action="reboot-to-app">重启至 App</button>
            </div>
          </div>
        </div>`;
    }

    const tabs = PRODUCTS[dev.productId].pages.debug.tabs;
    const activeSub = tabs.indexOf(state.debugSubTab[dev.productId]) !== -1 ? state.debugSubTab[dev.productId] : tabs[0];
    const tabNames = { link: '链路与自动适应', stats: '统计与溢出', config: '配置 (app_kv)', logs: '日志 (elog)', telemetry: '电源与电池遥测', registers: '寄存器只读' };

    let subBody = '';
    if (activeSub === 'link') subBody = renderUsbHostLinkTab(dev);
    else if (activeSub === 'stats') subBody = renderUsbHostStatsTab(dev);
    else if (activeSub === 'config') subBody = renderConfigTab(dev);
    else if (activeSub === 'logs') subBody = renderLogsTab(dev);
    else if (activeSub === 'telemetry') subBody = renderSlamTelemetryTab(dev);
    else if (activeSub === 'registers') subBody = renderSlamRegistersTab();

    return `
      ${renderDebugCommonBar(dev)}
      <div class="subtabs-bar">
        <div class="subtabs">
          ${tabs.map(function (t) {
            return `<button class="subtab ${t === activeSub ? 'active' : ''}" data-action="select-debug-subtab" data-tab="${t}">${tabNames[t] || t}</button>`;
          }).join('')}
        </div>
      </div>
      ${subBody}`;
  }

  /* ---------- 页面 6：RTCM 监视 ---------- */
  function renderRtcmLiveInner(dev) {
    const r = dev.rtcm;
    const totalHz = r.types.reduce(function (s, x) { return s + x.hz; }, 0);
    const totalBps = r.types.reduce(function (s, x) { return s + x.bytesPerSec; }, 0);
    const baudMaxBps = Math.floor((dev.baudRate || 115200) / 10);
    const bwPct = Math.min(100, (totalBps / baudMaxBps) * 100);
    const crcTotal = r.crcOk + r.crcErr;
    const crcPassPct = crcTotal ? ((r.crcOk / crcTotal) * 100).toFixed(2) : '100.00';
    const selRow = r.types.find(function (t) { return t.msgType === state.selectedRtcmType; }) || r.types[0];

    const downstreamOffline = dev.usbHostTelemetry && !dev.usbHostTelemetry.portConnected;
    if (downstreamOffline) {
      return `
        <div class="banner banner-warn">
          <div>
            <div class="banner-title">当前无 RTCM 输入 — USBHost 下游串口未连接或处于探测静默期</div>
            <div class="banner-desc">固件在探测期间不向 USART 转发数据，避免输出乱码；锁定后此处将自动显示按消息类型统计的 RTCM3 速率。</div>
          </div>
          <button class="btn btn-sm" data-action="goto-debug-link">前往 Debug → 链路</button>
        </div>`;
    }

    return `
      <div class="grid-4" style="margin-bottom:12px;">
        <div class="kpi-box">
          <span class="kpi-label"><span>总消息速率</span><span class="mono">${r.windowSec}s 窗口</span></span>
          <span class="kpi-value">${totalHz.toFixed(1)} msg/s</span>
          <span class="kpi-sub">活跃消息类型：${r.types.length} 种</span>
        </div>
        <div class="kpi-box ${bwPct > 70 ? 'alert-warn' : ''}">
          <span class="kpi-label"><span>净吞吐 / 串口占比</span><span class="mono">${bwPct.toFixed(1)}%</span></span>
          <span class="kpi-value">${totalBps} B/s</span>
          <span class="kpi-sub mono">${(totalBps * 8).toLocaleString()} bps / 上限 ${(baudMaxBps * 8).toLocaleString()} bps</span>
        </div>
        <div class="kpi-box ${r.crcErr > 0 ? 'alert-err' : ''}">
          <span class="kpi-label"><span>CRC24Q 通过率</span><span class="mono">0xD3</span></span>
          <span class="kpi-value" style="color:${r.crcErr > 0 ? 'var(--status-err)' : 'var(--status-ok)'}">${crcPassPct}%</span>
          <span class="kpi-sub mono">有效 ${r.crcOk.toLocaleString()} · 错误 ${r.crcErr}</span>
        </div>
        <div class="kpi-box">
          <span class="kpi-label"><span>混合协议分流状态</span><span class="badge badge-ok">无串扰</span></span>
          <span class="kpi-value">${r.protoFramesStripped} 帧</span>
          <span class="kpi-sub mono">已剥离 FWUP/DBG1 · 杂字节 ${r.nonRtcmBytes} B</span>
        </div>
      </div>

      <div class="panel" style="margin-bottom:12px;">
        <div class="panel-header">
          <span class="panel-title">按 RTCM3 消息类型速率统计</span>
          <span class="mono" style="font-size:11px;color:var(--text-muted)">点击任意消息行查看最近一帧十六进制载荷</span>
        </div>
        <table class="data-table">
          <thead>
            <tr>
              <th>消息类型</th>
              <th>语义说明</th>
              <th class="num">频率 (Hz)</th>
              <th class="num">字节速率</th>
              <th class="num">平均帧长</th>
              <th class="num">累计帧数</th>
              <th class="num">最近到达</th>
            </tr>
          </thead>
          <tbody>
            ${r.types.map(function (t) {
              const share = totalBps ? Math.round((t.bytesPerSec / totalBps) * 100) : 0;
              const selected = selRow && selRow.msgType === t.msgType;
              return `
                <tr class="clickable ${selected ? 'row-selected' : ''}" data-action="select-rtcm-row" data-type="${t.msgType}">
                  <td class="mono" style="font-weight:700">RTCM ${t.msgType}</td>
                  <td>${esc(t.desc)}</td>
                  <td class="num">
                    <div class="rate-bar-wrap" style="justify-content:flex-end">
                      <span>${t.hz.toFixed(2)} Hz</span>
                      <div class="rate-bar-bg"><div class="rate-bar-fg" style="width:${Math.min(100, t.hz * 80)}%"></div></div>
                    </div>
                  </td>
                  <td class="num">${t.bytesPerSec} B/s <span style="color:var(--text-muted)">(${share}%)</span></td>
                  <td class="num">${t.avgLen} B</td>
                  <td class="num">${t.totalFrames.toLocaleString()}</td>
                  <td class="num" style="color:${t.lastAgoMs > 4000 ? 'var(--status-warn)' : 'var(--text-secondary)'}">${t.lastAgoMs} ms 前</td>
                </tr>`;
            }).join('')}
          </tbody>
        </table>
      </div>

      <div class="grid-2">
        <div class="panel">
          <div class="panel-header"><span class="panel-title">实时 RTCM 总速率曲线（B/s）</span></div>
          <div class="panel-body">${buildSparklineSvg(r.rateHistoryBps, 1400, false)}</div>
        </div>
        <div class="panel">
          <div class="panel-header">
            <span class="panel-title">最近帧检查器 · RTCM ${selRow ? selRow.msgType : '—'}</span>
            <span class="badge badge-ok">CRC24Q PASS</span>
          </div>
          <div class="panel-body">
            <div style="font-size:12px;color:var(--text-secondary);margin-bottom:6px;">${selRow ? esc(selRow.desc) + ' · 帧长 ' + selRow.avgLen + ' B' : ''}</div>
            <div class="log-terminal" style="max-height:76px;word-break:break-all;">${selRow ? esc(selRow.sampleHex) : '—'}</div>
          </div>
        </div>
      </div>`;
  }

  function renderRtcmPage(dev) {
    if (dev.mode !== 'app') {
      return `
        <div class="panel">
          <div class="panel-header"><span class="panel-title">RTCM 监视（仅 USBHost App 可用）</span></div>
          <div class="panel-body">
            <div class="banner banner-warn">
              <div><div class="banner-title">Boot Recovery 不转发下游 RTCM 数据</div><div class="banner-desc">请重启进入 App 运行态以监视 USART3 旁路 RTCM3 流。</div></div>
              <button class="btn btn-primary" data-action="reboot-to-app">重启至 App</button>
            </div>
          </div>
        </div>`;
    }
    if (dev.connState !== 'connected' || !dev.rtcm) {
      return `
        <div class="panel">
          <div class="panel-header"><span class="panel-title">RTCM 监视（等待串口旁路会话建立）</span></div>
          <div class="panel-body">
            <div class="banner banner-info">
              <div>
                <div class="banner-title">尚未建立 RTCM 旁路监视数据流</div>
                <div class="banner-desc">${dev.connState === 'probing' ? '串口正在执行 §4.3 波特率自动匹配，RTCM 监视将在连接 App 会话建立后自动启动。' : '当前设备会话缺少 RTCM 统计通道，请重新连接串口后查看。'}</div>
              </div>
            </div>
          </div>
        </div>`;
    }
    const r = dev.rtcm;
    return `
      <div class="panel">
        <div class="panel-body" style="padding:8px 12px;display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
            <button class="btn btn-sm ${r.enabled ? 'btn-primary' : ''}" data-action="rtcm-toggle">${r.enabled ? '监视运行中（点击暂停）' : '已暂停（点击恢复）'}</button>
            <div class="seg-group">
              ${[1, 5, 10].map(function (w) {
                return `<button class="seg-btn ${r.windowSec === w ? 'active' : ''}" data-action="rtcm-window" data-val="${w}">${w}s 窗口</button>`;
              }).join('')}
            </div>
            <button class="btn btn-sm" data-action="rtcm-clear">清零统计</button>
          </div>
          <div style="display:flex;align-items:center;gap:8px;">
            ${r.recording ? `<span class="badge badge-err">录制中 · ${fmtBytes(r.recordedBytes)}</span>` : ''}
            <button class="btn btn-sm ${r.recording ? 'btn-danger' : ''}" data-action="rtcm-record">${r.recording ? '停止录制 .rtcm3' : '录制原始 .rtcm3'}</button>
          </div>
        </div>
      </div>
      <div id="rtcm-live-root">${renderRtcmLiveInner(dev)}</div>`;
  }

  function renderStatusbar(dev) {
    if (!dev) {
      return `<footer class="statusbar"><span>就绪 · 无活跃设备会话</span><span class="mono">Wails v3 GUI 原型</span></footer>`;
    }
    const streamDesc = dev.transport === 'serial'
      ? `串口分流器：FWUP + DBG1 + RTCM3 旁路 (${dev.baudRate || 115200} 8N1)`
      : `USB Bulk：${dev.mode === 'boot' ? 'IF0=FWUP' : 'IF0=FWUP · IF1=DBG1'}`;
    const lockInfo = dev.mode === 'app'
      ? (dev.dbgUnlocked ? `DBG1 已解锁 (<span data-unlock-timer>${dev.dbgUnlockRemainingSec}</span>s)` : 'DBG1 只读锁定')
      : 'Boot Recovery 维护态';
    return `
      <footer class="statusbar">
        <div class="statusbar-group">
          <span class="mono">${esc(streamDesc)}</span>
          <span>|</span>
          <span class="mono">Session seq=${dev.sessionSeq} · timeout=${dev.sessionTimeoutMs}ms</span>
        </div>
        <div class="statusbar-group">
          <span class="mono">${lockInfo}</span>
        </div>
      </footer>`;
  }

  function renderModal() {
    const root = document.getElementById('modal-root');
    if (!root) return;
    if (!state.modal) {
      root.innerHTML = '';
      return;
    }
    const m = state.modal;
    root.innerHTML = `
      <div class="modal-backdrop" data-action="modal-backdrop">
        <div class="modal-card">
          <div class="modal-header">
            <span>${esc(m.title)}</span>
            <button class="btn btn-sm" data-action="modal-close">×</button>
          </div>
          <div class="modal-body">${m.bodyHtml}</div>
          <div class="modal-footer">
            <button class="btn" data-action="modal-close">取消</button>
            <button class="btn ${m.danger ? 'btn-danger-solid' : 'btn-primary'}" data-action="modal-confirm">${esc(m.confirmLabel || '确认')}</button>
          </div>
        </div>
      </div>`;
  }

  function render() {
    const app = document.getElementById('app');
    if (!app) return;
    const dev = getSelectedDevice();
    ensureValidPage(dev);

    let mainHtml = '';
    if (!dev) {
      mainHtml = `<main class="main-pane"><div></div>${renderEmptyState()}${renderStatusbar(null)}</main>`;
    } else {
      let pageBody = '';
      if (state.activePage === 'upgrade') pageBody = renderUpgradePage(dev);
      else if (state.activePage === 'slots') pageBody = renderSlotsPage(dev);
      else if (state.activePage === 'provision') pageBody = renderProvisionPage(dev);
      else if (state.activePage === 'admin') pageBody = renderAdminPage(dev);
      else if (state.activePage === 'debug') pageBody = renderDebugPage(dev);
      else if (state.activePage === 'rtcm') pageBody = renderRtcmPage(dev);

      mainHtml = `
        <main class="main-pane">
          ${renderNavBar(dev)}
          <div class="content-scroll">
            ${renderScenarioBanners(dev)}
            ${pageBody}
          </div>
          ${renderStatusbar(dev)}
        </main>`;
    }

    app.innerHTML = `
      ${renderTopbar(dev)}
      <div class="workspace-body">
        ${renderSidebar()}
        ${mainHtml}
      </div>`;
    renderModal();
  }

  /* ==================== 业务动作模拟 ==================== */
  function stopUpgradeTimer(devId) {
    if (state.upgradeTimers[devId]) {
      clearInterval(state.upgradeTimers[devId]);
      delete state.upgradeTimers[devId];
    }
  }

  function startUpgradeJob(dev) {
    const productImages = MOCK_IMAGES.filter(function (i) { return i.productId === dev.productId; });
    const imgId = state.selectedImageId[dev.id] || productImages[0].id;
    const img = productImages.find(function (i) { return i.id === imgId; }) || productImages[0];
    const steps = buildUpgradeStepsPreview(dev);
    const firstPending = steps.findIndex(function (s) { return s.status === 'pending'; });
    const uartCfg = dev.configs && dev.configs.find(function (c) { return c.key === 10; });
    const savedAppBaud = dev.transport === 'serial' ? ((uartCfg && uartCfg.current) || dev.baudRate || 115200) : undefined;
    const expectedIdentity = {
      provisioned: dev.productConfig.provisioned,
      deviceSerial: dev.productConfig.deviceSerial,
      hardwareVersion: dev.productConfig.hardwareVersion,
      applicationPid: dev.productConfig.applicationPid,
    };

    const job = {
      running: true,
      finished: false,
      failed: false,
      commitSent: false,
      commitUnknown: false,
      afterCommit: false,
      canAbort: true,
      stepIndex: firstPending >= 0 ? firstPending : 0,
      bytesSent: 0,
      bytesTotal: img.sizeBytes,
      speedBps: dev.transport === 'serial' ? 8900 : 54000,
      retries: 0,
      savedAppBaud: savedAppBaud,
      expectedIdentity: expectedIdentity,
      steps: steps,
      logs: [`[00:00.0] 启动升级任务：${img.filename} (${img.sizeBytes} B, CRC=${img.crc32})`],
    };
    job.steps[job.stepIndex].status = 'running';
    state.upgradeJobs[dev.id] = job;
    render();

    stopUpgradeTimer(dev.id);
    const enterBootStepIdx = dev.transport === 'serial' ? 2 : 1;
    const dataStepIdx = dev.transport === 'serial' ? 5 : 2;
    const commitStepIdx = dev.transport === 'serial' ? 6 : 3;

    state.upgradeTimers[dev.id] = setInterval(function () {
      const cur = state.upgradeJobs[dev.id];
      if (!cur || !cur.running) {
        stopUpgradeTimer(dev.id);
        return;
      }

      if (cur.stepIndex === dataStepIdx && cur.bytesSent < cur.bytesTotal) {
        const chunk = Math.min(cur.bytesTotal - cur.bytesSent, Math.ceil(cur.bytesTotal / 5));
        cur.bytesSent += chunk;
        if (cur.bytesSent < cur.bytesTotal && cur.retries === 0 && cur.bytesSent > cur.bytesTotal * 0.4) {
          cur.retries = 1;
          cur.logs.push(`[DATA] seq=112 线路噪声触发 CRC 重试 (1/3) 幂等重发成功`);
        } else {
          cur.logs.push(`[DATA] next_offset=${cur.bytesSent} / ${cur.bytesTotal}`);
        }
        render();
        return;
      }

      // 进入 COMMIT 步骤时先置 commitSent（允许演练“应答丢失/结果未知”第三态）
      if (cur.stepIndex === commitStepIdx && !cur.commitSent) {
        cur.commitSent = true;
        cur.canAbort = false;
        cur.logs.push(`[END/COMMIT] END 读回 CRC-32 ${img.crc32} 通过；已发出 COMMIT，等待应答（不可中止）`);
        render();
        return;
      }

      cur.steps[cur.stepIndex].status = 'done';
      if (cur.stepIndex === commitStepIdx) {
        cur.afterCommit = true;
        cur.canAbort = false;
        cur.logs.push(`[COMMIT OK] 已标记 MCUboot 试运行并触发设备软复位`);
      } else {
        cur.logs.push(`[OK] ${cur.steps[cur.stepIndex].title}`);
      }

      cur.stepIndex += 1;
      if (cur.stepIndex >= cur.steps.length) {
        cur.running = false;
        cur.finished = true;
        // 完成后按 App HELLO 完整恢复设备状态、能力字、uart.baud、slots 与 identity
        const templates = createInitialDevices();
        dev.mode = 'app';
        dev.fwupCaps = FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT; // 0x18
        dev.dbgCaps = dev.productId === 'usbhost' ? 0x000001f7 : 0x0000003f;
        dev.dbgUnlocked = false;
        dev.dbgUnlockRemainingSec = 0;
        dev.deviceInfo.appVersion = img.version;
        dev.productConfig = cur.expectedIdentity;
        if (dev.transport === 'serial') {
          if (!dev.configs || !dev.configs.length) dev.configs = createUsbHostConfigs(cur.savedAppBaud || 115200);
          if (!dev.usbHostTelemetry) dev.usbHostTelemetry = templates[0].usbHostTelemetry;
          if (!dev.rtcm) dev.rtcm = templates[0].rtcm;
          if (!dev.logs || !dev.logs.length) dev.logs = templates[0].logs;
          const latestUartCfg = dev.configs.find(function (c) { return c.key === 10; });
          dev.baudRate = (latestUartCfg && latestUartCfg.current) || cur.savedAppBaud || 115200;
          dev.modeEvidence = `HELLO Cap 0x18 (升级重连 @${dev.baudRate} 核对 SN 通过)`;
          dev.slots = {
            primary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 1, copyDone: 1, version: img.version, imageSize: img.sizeBytes, headerAndProtTlvSize: 560, hashPrefix: img.crc32.slice(2, 10).match(/../g).join(' ') },
            secondary: { state: 0, validFlags: 0x00, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
          };
        } else {
          if (!dev.configs || !dev.configs.length) dev.configs = templates[3].configs;
          if (!dev.slamTelemetry) dev.slamTelemetry = templates[3].slamTelemetry;
          if (!dev.logs || !dev.logs.length) dev.logs = templates[3].logs;
          dev.modeEvidence = 'USB PID 0x0002 · FWUP Cap 0x18 (重枚举核对 SN 通过)';
        }
        cur.logs.push(`[DONE] App 重连成功 (fwupCaps=0x18, dbgCaps=${fmtHex4(dev.dbgCaps)})，序列号 ${dev.productConfig.deviceSerial || '未配置'} 核对一致，新版本 v${img.version}`);
        stopUpgradeTimer(dev.id);
        toast(`升级完成：${dev.name} 已运行 v${img.version}`, 'ok');
      } else {
        cur.steps[cur.stepIndex].status = 'running';
        if (cur.stepIndex === enterBootStepIdx) {
          // 进入 Boot Recovery：同步 mode / 波特率 115200 / fwupCaps / dbgCaps=0
          dev.mode = 'boot';
          dev.dbgCaps = 0;
          dev.dbgUnlocked = false;
          dev.dbgUnlockRemainingSec = 0;
          if (dev.transport === 'serial') {
            dev.baudRate = 115200;
            dev.fwupCaps = FWUP_CAP.TEST_UPGRADE | FWUP_CAP.READBACK_CRC | FWUP_CAP.STRICT_DATA | FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT | FWUP_CAP.SLOT_INFO; // 0x5F
            dev.modeEvidence = 'HELLO Cap 0x5F (已切 Boot 115200)';
            cur.logs.push(`[BOOT] 串口已切换至 Boot 固定 115200 bps，握手成功 (fwupCaps=0x5F, dbgCaps=0)`);
          } else {
            dev.fwupCaps = FWUP_CAP.TEST_UPGRADE | FWUP_CAP.READBACK_CRC | FWUP_CAP.STRICT_DATA | FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT | FWUP_CAP.ADMIN; // 0x3F
            dev.modeEvidence = 'USB PID 0x0001 · FWUP Cap 0x3F (Boot Recovery)';
            cur.logs.push(`[BOOT] USB 重枚举为 Boot PID 0x0001，握手成功 (fwupCaps=0x3F, dbgCaps=0)`);
          }
        }
      }
      render();
    }, 850);
  }

  function handleAction(action, target) {
    const dev = getSelectedDevice();

    if (action === 'toggle-theme') {
      state.theme = state.theme === 'dark' ? 'light' : 'dark';
      document.documentElement.setAttribute('data-theme', state.theme);
      try { localStorage.setItem('devicetool-theme', state.theme); } catch (_) {}
      render();
      return;
    }

    if (action === 'switch-scenario') {
      state.scenario = target.value;
      render();
      return;
    }

    if (action === 'restore-normal') {
      state.scenario = 'normal';
      const curJob = dev && state.upgradeJobs[dev.id];
      if (curJob && curJob.commitUnknown) {
        toast('连接已恢复；COMMIT 结果仍未知，请点击「核对 SLOT_INFO + DEVICE_INFO」确认后再操作', 'warn');
      } else {
        toast('已重新扫描并恢复正常连接状态', 'ok');
      }
      render();
      return;
    }

    if (action === 'verify-commit-unknown') {
      if (!dev) return;
      state.scenario = 'normal';
      const curJob = state.upgradeJobs[dev.id];
      if (curJob && curJob.commitUnknown) {
        curJob.commitUnknown = false;
        curJob.afterCommit = true;
        curJob.finished = true;
        curJob.steps.forEach(function (s) { if (s.status !== 'skipped') s.status = 'done'; });
        const templates = createInitialDevices();
        const productImages = MOCK_IMAGES.filter(function (i) { return i.productId === dev.productId; });
        const imgId = state.selectedImageId[dev.id] || (productImages[0] && productImages[0].id);
        const img = productImages.find(function (i) { return i.id === imgId; }) || productImages[0];
        dev.mode = 'app';
        dev.fwupCaps = FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT;
        dev.dbgCaps = dev.productId === 'usbhost' ? 0x000001f7 : 0x0000003f;
        if (img) dev.deviceInfo.appVersion = img.version;
        if (dev.transport === 'serial') {
          if (!dev.configs || !dev.configs.length) dev.configs = createUsbHostConfigs(curJob.savedAppBaud || 115200);
          if (!dev.usbHostTelemetry) dev.usbHostTelemetry = templates[0].usbHostTelemetry;
          if (!dev.rtcm) dev.rtcm = templates[0].rtcm;
          dev.baudRate = curJob.savedAppBaud || 115200;
          dev.modeEvidence = `HELLO Cap 0x18 (核对 SLOT_INFO+DEVICE_INFO 通过 @${dev.baudRate})`;
        } else {
          if (!dev.configs || !dev.configs.length) dev.configs = templates[3].configs;
          if (!dev.slamTelemetry) dev.slamTelemetry = templates[3].slamTelemetry;
          dev.modeEvidence = 'USB PID 0x0002 · FWUP Cap 0x18 (核对 DEVICE_INFO 通过)';
        }
        curJob.logs.push(`[VERIFY] 重连核对 SLOT_INFO(Secondary pending→swapped) + DEVICE_INFO(v${dev.deviceInfo.appVersion}) 与序列号一致，已解除 COMMIT 未知锁`);
        toast(`核对完成：镜像已完成交换并运行 v${dev.deviceInfo.appVersion}，无需重复刷写`, 'ok');
      }
      render();
      return;
    }

    if (action === 'set-filter') {
      state.filter = target.getAttribute('data-val');
      render();
      return;
    }

    if (action === 'select-device') {
      state.selectedDeviceId = target.getAttribute('data-id');
      const next = getSelectedDevice();
      if (next && next.mode === 'boot' && (state.activePage === 'debug' || state.activePage === 'rtcm')) {
        state.activePage = next.productId === 'usbhost' ? 'slots' : 'upgrade';
      }
      render();
      return;
    }

    if (action === 'select-page') {
      state.activePage = target.getAttribute('data-page');
      render();
      return;
    }

    if (action === 'select-debug-subtab') {
      if (dev) state.debugSubTab[dev.productId] = target.getAttribute('data-tab');
      render();
      return;
    }

    if (action === 'goto-debug-link') {
      if (dev) {
        state.activePage = 'debug';
        state.debugSubTab[dev.productId] = 'link';
      }
      render();
      return;
    }

    if (action === 'scan-devices') {
      if (state.scenario === 'empty') state.scenario = 'normal';
      toast(`扫描完成：发现 ${state.devices.length} 个设备/端口`, 'info');
      render();
      return;
    }

    if (action === 'open-boot-catch') {
      state.scenario = 'normal';
      state.selectedDeviceId = 'uh-probe-1';
      const probeDev = state.devices.find(function (d) { return d.id === 'uh-probe-1'; });
      if (probeDev) {
        probeDev.connState = 'probing';
        probeDev.serialProbe.phase = 'boot_window';
        probeDev.serialProbe.bootWindowRemainingSec = 15;
      }
      toast('已打开 /dev/ttyUSB2 Boot 300ms 窗口捕获（固定 115200）', 'warn');
      render();
      return;
    }

    if (action === 'modal-close' || action === 'modal-backdrop') {
      state.modal = null;
      renderModal();
      return;
    }

    if (action === 'modal-confirm' && state.modal && state.modal.onConfirm) {
      const fn = state.modal.onConfirm;
      state.modal = null;
      fn();
      render();
      return;
    }

    if (!dev) return;

    /* 模式切换 */
    if (action === 'reboot-to-boot' || action === 'reboot-to-boot-and-slots') {
      state.modal = {
        title: '确认进入 Boot Recovery 模式',
        bodyHtml: `<p>将向 <strong>${esc(dev.name)}</strong> 发送 <span class="mono">FWUP REBOOT(1)</span>。</p>
          <p style="color:var(--text-secondary)">${dev.transport === 'serial' ? '设备复位后上位机将自动把串口切换至 Boot 固定 115200 bps 并握手。' : '设备将重新枚举为 USB Boot PID 0x0001。'}</p>`,
        confirmLabel: '发送 REBOOT(1)',
        onConfirm: function () {
          dev.mode = 'boot';
          dev.baudRate = dev.transport === 'serial' ? 115200 : undefined;
          dev.fwupCaps = FWUP_CAP.TEST_UPGRADE | FWUP_CAP.READBACK_CRC | FWUP_CAP.STRICT_DATA | FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT | (dev.productId === 'usbhost' ? FWUP_CAP.SLOT_INFO : FWUP_CAP.ADMIN);
          dev.dbgCaps = 0;
          dev.dbgUnlocked = false;
          dev.modeEvidence = dev.transport === 'serial' ? 'HELLO Cap 0x5F (已切 115200 Boot)' : 'USB PID 0x0001 (Boot Recovery)';
          if (action === 'reboot-to-boot-and-slots') state.activePage = 'slots';
          toast(`${dev.name} 已进入 Boot Recovery 模式`, 'warn');
        },
      };
      renderModal();
      return;
    }

    if (action === 'reboot-to-app') {
      dev.mode = 'app';
      dev.fwupCaps = FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT;
      dev.dbgCaps = dev.productId === 'usbhost' ? 0x000001f7 : 0x0000003f;
      dev.modeEvidence = dev.transport === 'serial' ? 'HELLO Cap 0x18 (App 运行态)' : 'USB PID 0x0002 (App 模式)';
      const templateDevs = createInitialDevices();
      if (dev.productId === 'usbhost') {
        if (!dev.configs || !dev.configs.length) dev.configs = createUsbHostConfigs(115200);
        if (!dev.usbHostTelemetry) dev.usbHostTelemetry = templateDevs[0].usbHostTelemetry;
        if (!dev.rtcm) dev.rtcm = templateDevs[0].rtcm;
        if (!dev.logs || !dev.logs.length) dev.logs = templateDevs[0].logs;
        const uartCfg = dev.configs.find(function (c) { return c.key === 10; });
        dev.baudRate = uartCfg ? uartCfg.current : 115200;
      } else {
        if (!dev.configs || !dev.configs.length) dev.configs = templateDevs[3].configs;
        if (!dev.slamTelemetry) dev.slamTelemetry = templateDevs[3].slamTelemetry;
        if (!dev.logs || !dev.logs.length) dev.logs = templateDevs[3].logs;
      }
      toast(`${dev.name} 已重启并进入 App 运行态`, 'ok');
      render();
      return;
    }

    /* 波特率自动匹配演练 */
    if (action === 'probe-demo-match' && dev.serialProbe) {
      dev.serialProbe.phase = 'locked';
      dev.serialProbe.activeBaud = 57600;
      dev.serialProbe.candidates.forEach(function (c) {
        if (c.baud === 57600) { c.status = 'matched'; c.detail = '主动命中 FWUP HELLO'; }
      });
      dev.connState = 'connected';
      dev.baudRate = 57600;
      dev.baudCached = true;
      dev.modeEvidence = 'HELLO Cap 0x18 (自动匹配 57600)';
      dev.usbHostTelemetry = createInitialDevices()[0].usbHostTelemetry;
      dev.rtcm = createInitialDevices()[0].rtcm;
      toast('串口 /dev/ttyUSB2 自动匹配成功：57600 bps（已写入本地记忆）', 'ok');
      render();
      return;
    }

    if (action === 'probe-demo-fail' && dev.serialProbe) {
      dev.serialProbe.phase = 'failed';
      dev.serialProbe.candidates.forEach(function (c) {
        c.status = 'failed';
        c.detail = '被动 1.2s / 主动 150ms 均无应答';
      });
      render();
      return;
    }

    if (action === 'probe-start-boot-window' && dev.serialProbe) {
      dev.serialProbe.phase = 'boot_window';
      dev.serialProbe.bootWindowRemainingSec = 15;
      render();
      return;
    }

    if (action === 'probe-sim-reset-catch' && dev.serialProbe) {
      dev.connState = 'connected';
      dev.mode = 'boot';
      dev.baudRate = 115200;
      dev.fwupCaps = FWUP_CAP.TEST_UPGRADE | FWUP_CAP.READBACK_CRC | FWUP_CAP.STRICT_DATA | FWUP_CAP.PRODUCT_CONFIG | FWUP_CAP.REBOOT | FWUP_CAP.SLOT_INFO;
      dev.dbgCaps = 0;
      dev.modeEvidence = '115200 捕获 Boot 300ms 窗口成功 (Cap 0x5F)';
      dev.slots = createInitialDevices()[1].slots;
      state.activePage = 'slots';
      toast('已在 300ms 监听窗口捕获 Boot Recovery！', 'ok');
      render();
      return;
    }

    if (action === 'probe-demo-reset' && dev.serialProbe) {
      dev.connState = 'probing';
      dev.serialProbe = createInitialDevices()[2].serialProbe;
      render();
      return;
    }

    /* 升级操作 */
    if (action === 'select-image') {
      state.selectedImageId[dev.id] = target.value;
      render();
      return;
    }

    if (action === 'toggle-skip-prov') {
      state.skipProvisionCheck = target.checked;
      render();
      return;
    }

    if (action === 'pick-image-hint') {
      toast('原型提示：正式版将调用 Wails 系统原生文件对话框选择 .bin 镜像', 'info');
      return;
    }

    if (action === 'start-upgrade') {
      startUpgradeJob(dev);
      return;
    }

    if (action === 'abort-upgrade') {
      const job = state.upgradeJobs[dev.id];
      if (job && job.canAbort) {
        stopUpgradeTimer(dev.id);
        job.running = false;
        job.failed = true;
        job.steps[job.stepIndex].status = 'failed';
        job.logs.push('[ABORT] 已向设备发送 ABORT (0x14)，会话返回 IDLE，Primary 槽未受影响');
        toast('已安全中止升级（ABORT）', 'warn');
        render();
      }
      return;
    }

    if (action === 'sim-upgrade-disconnect') {
      stopUpgradeTimer(dev.id);
      const job = state.upgradeJobs[dev.id];
      if (job) {
        job.running = false;
        if (job.commitSent && !job.afterCommit) {
          job.commitUnknown = true;
          job.logs.push('[WARN] COMMIT 已发出但未收到应答即断开 — 进入「结果未知」态，禁止自动重发');
        }
      }
      state.scenario = 'disconnected';
      render();
      return;
    }

    /* 槽信息操作 */
    if (action === 'switch-slot-scenario') {
      state.slotScenario = target.value;
      if (target.value === 'pending_swap') {
        dev.slots = {
          primary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 1, copyDone: 1, version: '1.2.0+20261203', imageSize: 88696, headerAndProtTlvSize: 560, hashPrefix: 'A4 7E 1C 90' },
          secondary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 0, copyDone: 0, version: '1.3.0+20261205', imageSize: 91248, headerAndProtTlvSize: 560, hashPrefix: '8F 4C 21 A9' },
        };
      } else if (target.value === 'confirmed') {
        dev.slots = {
          primary: { state: 1, validFlags: 0x07, swapMagic: 1, imageOk: 1, copyDone: 1, version: '1.3.0+20261205', imageSize: 91248, headerAndProtTlvSize: 560, hashPrefix: '8F 4C 21 A9' },
          secondary: { state: 0, validFlags: 0x00, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
        };
      } else {
        dev.slots = {
          primary: { state: 0, validFlags: 0x00, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
          secondary: { state: 0, validFlags: 0x00, swapMagic: 0, imageOk: 0, copyDone: 0, version: '0.0.0', imageSize: 0, headerAndProtTlvSize: 0, hashPrefix: '—' },
        };
      }
      render();
      return;
    }

    if (action === 'refresh-slots') {
      state.slotLoading = true;
      render();
      setTimeout(function () {
        state.slotLoading = false;
        dev.sessionSeq += 1;
        toast('SLOT_INFO (0x06) 刷新完成，双槽签名校验耗时 1.4s', 'ok');
        render();
      }, 900);
      return;
    }

    /* 产测操作 */
    if (action === 'prov-input') {
      const field = target.getAttribute('data-field');
      if (!state.provisionDraft[dev.id]) {
        state.provisionDraft[dev.id] = { sn: dev.productConfig.deviceSerial || '', hw: dev.productConfig.hardwareVersion || '1.1', pid: '0002' };
      }
      state.provisionDraft[dev.id][field] = target.value;
      // 保留焦点：仅在非输入态或需要更新按钮时轻量重绘会丢焦点，这里在 onchange 或失去焦点外直接更新状态
      return;
    }

    if (action === 'submit-provision') {
      const d = state.provisionDraft[dev.id];
      const pidInt = parseInt(d.pid, 16);
      if (dev.productConfig.provisioned) {
        state.provisionMsg[dev.id] = { kind: 'ok', text: 'already provisioned — 设备配置与输入完全一致，幂等校验通过。' };
        toast('产测幂等核对通过 (already provisioned)', 'ok');
        render();
        return;
      }
      state.modal = {
        title: '确认写入一次性产品配置',
        bodyHtml: `<p>写入后 <strong>product_kv 将永久锁定</strong>，Boot 不允许二次修改（仅管理员出厂擦除可清除）：</p>
          <div class="kv-row"><span class="kv-key">设备序列号</span><span class="kv-val mono">${esc(d.sn)}</span></div>
          <div class="kv-row"><span class="kv-key">硬件版本</span><span class="kv-val mono">${esc(d.hw)}</span></div>
          <div class="kv-row"><span class="kv-key">应用 PID</span><span class="kv-val mono">${fmtHex4(pidInt)}</span></div>`,
        confirmLabel: '确认写入',
        onConfirm: function () {
          dev.productConfig = { provisioned: true, deviceSerial: d.sn, hardwareVersion: d.hw, applicationPid: pidInt };
          state.provisionMsg[dev.id] = { kind: 'ok', text: `写入成功并回读校验通过：SN=${d.sn}, HW=${d.hw}` };
          toast('产品配置写入成功！', 'ok');
        },
      };
      renderModal();
      return;
    }

    /* 管理员操作 */
    if (action === 'admin-get-challenge') {
      const bytes = [];
      for (let i = 0; i < 32; i++) bytes.push(Math.floor(Math.random() * 256).toString(16).toUpperCase().padStart(2, '0'));
      state.adminState[dev.id] = { challenge: bytes.join(' '), authenticated: false, keyFile: 'admin_ecdsa_p256.pem (本地)' };
      toast('已获取 32 字节 TRNG 挑战（单次有效）', 'info');
      render();
      return;
    }

    if (action === 'admin-auth') {
      if (state.adminState[dev.id]) {
        state.adminState[dev.id].authenticated = true;
        toast('ECDSA-P256 管理员认证通过（当前会话有效）', 'ok');
        render();
      }
      return;
    }

    if (action === 'admin-open-erase') {
      state.modal = {
        title: '高危确认：执行出厂擦除 (FACTORY_ERASE)',
        danger: true,
        bodyHtml: `<p style="color:var(--status-err);font-weight:600">此操作将不可逆擦除 Secondary、Scratch、Primary 与 product_kv（保留 app_kv）并复位设备！</p>
          <p>请输入目标设备序列号 <strong class="mono">${esc(dev.productConfig.deviceSerial)}</strong> 确认执行：</p>
          <input id="erase-confirm-input" class="input mono" placeholder="${esc(dev.productConfig.deviceSerial)}" />`,
        confirmLabel: '确认出厂擦除',
        onConfirm: function () {
          const inp = document.getElementById('erase-confirm-input');
          if (!inp || inp.value.trim() !== dev.productConfig.deviceSerial) {
            toast('序列号输入不一致，已取消出厂擦除', 'err');
            return;
          }
          dev.productConfig = { provisioned: false, deviceSerial: '', hardwareVersion: '', applicationPid: 0x0002 };
          dev.deviceInfo.appVersion = '0.0.0';
          state.adminState[dev.id].authenticated = false;
          state.adminState[dev.id].challenge = '';
          toast('FACTORY_ERASE 已完成，设备已回到未产测 Recovery 状态', 'warn');
        },
      };
      renderModal();
      return;
    }

    /* Debug 公共与 USBHost/SLAM 操作 */
    if (action === 'dbg-unlock') {
      dev.dbgUnlocked = true;
      dev.dbgUnlockRemainingSec = 60;
      toast(`已通过序列号 ${dev.productConfig.deviceSerial} 解锁维护模式（60 s 无操作自动回锁）`, 'ok');
      render();
      return;
    }

    if (action === 'dbg-lock') {
      dev.dbgUnlocked = false;
      dev.dbgUnlockRemainingSec = 0;
      toast('已主动锁定维护模式', 'info');
      render();
      return;
    }

    if (action === 'dbg-toggle-stream') {
      const kind = target.getAttribute('data-kind');
      if (kind === 'telemetry') dev.dbgStreamTelemetry = target.checked;
      if (kind === 'logs') dev.dbgStreamLogs = target.checked;
      toast(`已下发 STREAM_SET (period=${dev.dbgStreamPeriodMs}ms, mask=${(dev.dbgStreamTelemetry ? 1 : 0) | (dev.dbgStreamLogs ? 2 : 0)})`, 'info');
      render();
      return;
    }

    if (action === 'dbg-set-period') {
      dev.dbgStreamPeriodMs = Number(target.value);
      toast(`遥测周期已设为 ${dev.dbgStreamPeriodMs} ms`, 'info');
      render();
      return;
    }

    if (action === 'dbg-manual-pull') {
      dev.sessionSeq += 1;
      if (dev.dbgUnlocked) dev.dbgUnlockRemainingSec = 60;
      toast('TELEMETRY_GET (0x02) 已刷新最新快照', 'ok');
      render();
      return;
    }

    if (action === 'dbg-reboot') {
      state.modal = {
        title: '确认执行正常软复位 (DBG1 REBOOT 0)',
        bodyHtml: `<p>设备将重启并加载最新已保存的 <span class="mono">uart.baud</span> 与系统配置。解锁状态将被清除。</p>`,
        confirmLabel: '立即复位',
        onConfirm: function () {
          dev.dbgUnlocked = false;
          dev.dbgUnlockRemainingSec = 0;
          const uartCfg = dev.configs.find(function (c) { return c.key === 10; });
          if (uartCfg && dev.transport === 'serial') dev.baudRate = uartCfg.current;
          state.uartRebootPending[dev.id] = false;
          toast(`设备复位完成，当前串口波特率：${dev.baudRate || 'USB'}`, 'ok');
        },
      };
      renderModal();
      return;
    }

    if (action === 'toggle-downstream-usb' && dev.usbHostTelemetry) {
      dev.usbHostTelemetry.portConnected = !dev.usbHostTelemetry.portConnected;
      dev.usbHostTelemetry.baudProbe.state = dev.usbHostTelemetry.portConnected ? 1 : 3;
      toast(dev.usbHostTelemetry.portConnected ? '下游 CH340 (1A86:7523) 已枚举并锁定 115200' : '下游 USB 串口已拔除', 'info');
      render();
      return;
    }

    if (action === 'usb-reprobe' && dev.usbHostTelemetry) {
      state.reprobeRunning = true;
      dev.dbgUnlockRemainingSec = 60;
      dev.usbHostTelemetry.baudProbe.state = 0;
      dev.usbHostTelemetry.baudProbe.candidates = [
        { baud: 115200, result: 3 },
        { baud: 230400, result: 0 },
        { baud: 460800, result: 0 },
        { baud: 921600, result: 0 },
        { baud: 57600, result: 0 },
        { baud: 38400, result: 0 },
        { baud: 19200, result: 0 },
        { baud: 9600, result: 0 },
      ];
      toast('已发送 REPROBE (0x44)，探测期间暂停转发…', 'info');
      render();
      setTimeout(function () {
        state.reprobeRunning = false;
        dev.usbHostTelemetry.baudProbe.state = 1;
        dev.usbHostTelemetry.baudProbe.baud = 115200;
        dev.usbHostTelemetry.baudProbe.candidates[0].result = 1;
        toast('USB 侧自动探测完成：已重新锁定 115200 8N1', 'ok');
        render();
      }, 1100);
      return;
    }

    if (action === 'usb-pin-fixed' && dev.usbHostTelemetry) {
      const lockedBaud = dev.usbHostTelemetry.baudProbe.baud;
      const cMode = dev.configs.find(function (c) { return c.key === 1; });
      const cBaud = dev.configs.find(function (c) { return c.key === 2; });
      if (cMode) cMode.current = 1;
      if (cBaud) cBaud.current = lockedBaud;
      dev.usbHostTelemetry.baudProbe.mode = 1;
      toast(`已将当前锁定波特率 ${lockedBaud} bps 设为固定值（下次 USB 会话生效）`, 'ok');
      render();
      return;
    }

    if (action === 'sim-overflow' && dev.usbHostTelemetry) {
      dev.usbHostTelemetry.stats.overflowCount += 1;
      dev.usbHostTelemetry.stats.dropBytes += 256;
      toast('已注入模拟溢出事件：overflow +1，drop +256 B', 'err');
      render();
      return;
    }

    if (action === 'clear-stats' && dev.usbHostTelemetry) {
      dev.usbHostTelemetry.stats.rxToRing = 0;
      dev.usbHostTelemetry.stats.txSent = 0;
      dev.usbHostTelemetry.stats.dropBytes = 0;
      dev.usbHostTelemetry.stats.overflowCount = 0;
      dev.usbHostTelemetry.stats.usbErrors = 0;
      dev.usbHostTelemetry.logDropped = 0;
      dev.dbgUnlockRemainingSec = 60;
      toast('CLEAR_STATS (0x42) 执行成功，计数已清零', 'ok');
      render();
      return;
    }

    /* 配置编辑与保存 */
    if (action === 'cfg-set' || action === 'cfg-set-select') {
      const key = Number(target.getAttribute('data-key'));
      const val = action === 'cfg-set' ? Number(target.getAttribute('data-val')) : Number(target.value);
      setDraftValue(dev, key, val);
      render();
      return;
    }

    if (action === 'cfg-bit') {
      const key = Number(target.getAttribute('data-key'));
      const bit = Number(target.getAttribute('data-bit'));
      const cfg = dev.configs.find(function (c) { return c.key === key; });
      if (cfg) {
        const cur = getDraftValue(dev, cfg);
        const next = target.checked ? (cur | (1 << bit)) : (cur & ~(1 << bit));
        setDraftValue(dev, key, next);
        render();
      }
      return;
    }

    if (action === 'cfg-port-mode') {
      const key = Number(target.getAttribute('data-key'));
      const m = target.value;
      if (m === 'first') setDraftValue(dev, key, 0);
      else if (m === 'hub') setDraftValue(dev, key, 1);
      else setDraftValue(dev, key, (0x1a86 << 16) | 0x7523);
      render();
      return;
    }

    if (action === 'cfg-discard') {
      state.configDrafts[dev.id] = {};
      render();
      return;
    }

    if (action === 'cfg-save') {
      const drafts = state.configDrafts[dev.id] || {};
      let touchedUart = false;
      Object.keys(drafts).forEach(function (kStr) {
        const k = Number(kStr);
        const cfg = dev.configs.find(function (c) { return c.key === k; });
        if (cfg) {
          cfg.current = drafts[k];
          if (k === 10) touchedUart = true;
        }
      });
      state.configDrafts[dev.id] = {};
      dev.dbgUnlockRemainingSec = 60;

      if (dev.productId === 'usbhost') {
        const cUsb = dev.configs.find(function (c) { return c.key === 2; });
        const cUart = dev.configs.find(function (c) { return c.key === 10; });
        if (cUsb && cUart && cUsb.current > cUart.current) {
          state.baudWarningBanner[dev.id] = `已保存：usb.baud (${cUsb.current}) > uart.baud (${cUart.current})，持续流量可能超过串口吞吐，请在统计页关注 overflow 计数。`;
          toast('配置已写入 app_kv（设备返回吞吐告警 TLV 67 01 01）', 'warn');
        } else {
          delete state.baudWarningBanner[dev.id];
          toast('配置已写入 app_kv 并发布 RAM 快照', 'ok');
        }
        if (touchedUart) state.uartRebootPending[dev.id] = true;
      } else {
        toast('SLAM 配置已写入并应用', 'ok');
      }
      render();
      return;
    }

    if (action === 'cfg-reset') {
      state.modal = {
        title: '确认恢复默认配置 (CONFIG_RESET 0x13)',
        bodyHtml: `<p>将把全部配置项恢复为固件出厂默认值。</p>
          <p style="color:var(--text-secondary)">${dev.productId === 'usbhost' ? '注意：已保存的 usb.learned_baud 自动学习记录（最多 4 条 VID:PID）将予以保留。' : 'led_override 同时恢复为 0（正常指示）。'}</p>`,
        confirmLabel: '确认恢复默认',
        danger: true,
        onConfirm: function () {
          dev.configs.forEach(function (c) { c.current = c.defaultVal; });
          state.configDrafts[dev.id] = {};
          delete state.baudWarningBanner[dev.id];
          toast('CONFIG_RESET 执行成功', 'ok');
        },
      };
      renderModal();
      return;
    }

    /* 日志与寄存器与 RTCM */
    if (action === 'toggle-log-level') {
      const lv = target.getAttribute('data-level');
      state.logLevels[lv] = !state.logLevels[lv];
      render();
      return;
    }

    if (action === 'toggle-log-pause') {
      state.logPaused = !state.logPaused;
      if (!state.logPaused && state.logPending[dev.id] && state.logPending[dev.id].length) {
        dev.logs = dev.logs.concat(state.logPending[dev.id]).slice(-200);
        state.logPending[dev.id] = [];
      }
      render();
      return;
    }

    if (action === 'export-logs') {
      const pending = state.logPending[dev.id] || [];
      const allLogs = pending.length ? dev.logs.concat(pending) : dev.logs;
      const lines = allLogs.map(function (l) {
        return `[${(l.uptimeMs / 1000).toFixed(3)}s] [${l.level}] ${l.text}`;
      }).join('\n');
      try {
        const blob = new Blob([lines + '\n'], { type: 'text/plain;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = `${dev.id}_${dev.productConfig.deviceSerial || 'device'}.log`;
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        URL.revokeObjectURL(url);
        toast(`已导出 ${allLogs.length} 条日志至 .log 文件${pending.length ? '（含暂停期间缓存的 ' + pending.length + ' 条）' : ''}`, 'ok');
      } catch (_) {
        toast('当前环境不支持直接下载文件', 'warn');
      }
      return;
    }

    if (action === 'clear-logs') {
      dev.logs = [];
      state.logPending[dev.id] = [];
      render();
      return;
    }

    if (action === 'reg-chip') {
      state.regChip = Number(target.value);
      return;
    }

    if (action === 'reg-read') {
      const len = Math.max(1, Math.min(32, Number(state.regLen) || 16));
      const vals = [];
      for (let i = 0; i < len; i++) {
        vals.push(((state.regChip + 1) * 37 + i * 19 + Math.floor(Math.random() * 16)) & 0xff);
      }
      state.regValues = vals;
      toast(`REG_READ (0x30) 成功读取 ${len} 字节`, 'ok');
      render();
      return;
    }

    if (action === 'rtcm-toggle' && dev.rtcm) {
      dev.rtcm.enabled = !dev.rtcm.enabled;
      render();
      return;
    }

    if (action === 'rtcm-window' && dev.rtcm) {
      dev.rtcm.windowSec = Number(target.getAttribute('data-val'));
      render();
      return;
    }

    if (action === 'rtcm-clear' && dev.rtcm) {
      dev.rtcm.crcOk = 0;
      dev.rtcm.crcErr = 0;
      dev.rtcm.protoFramesStripped = 0;
      dev.rtcm.types.forEach(function (t) { t.totalFrames = 0; });
      toast('RTCM 统计已清零', 'info');
      render();
      return;
    }

    if (action === 'rtcm-record' && dev.rtcm) {
      dev.rtcm.recording = !dev.rtcm.recording;
      if (dev.rtcm.recording) {
        dev.rtcm.recordedBytes = 0;
        toast('开始录制原始 RTCM3 流（原型模拟）', 'warn');
      } else {
        toast(`录制已停止，共写入 ${fmtBytes(dev.rtcm.recordedBytes)}`, 'ok');
      }
      render();
      return;
    }

    if (action === 'select-rtcm-row') {
      state.selectedRtcmType = Number(target.getAttribute('data-type'));
      render();
      return;
    }
  }

  /* ==================== 全局事件委托 ==================== */
  document.addEventListener('click', function (e) {
    const el = e.target.closest('[data-action]');
    if (!el) return;
    const action = el.getAttribute('data-action');
    if (el.tagName === 'SELECT' || (el.tagName === 'INPUT' && el.type !== 'checkbox')) return;
    if (action === 'modal-backdrop' && e.target !== el) return;
    handleAction(action, el);
  });

  document.addEventListener('change', function (e) {
    const el = e.target.closest('[data-action]');
    if (!el) return;
    const action = el.getAttribute('data-action');
    if (el.tagName === 'SELECT') {
      handleAction(action, el);
    } else if (action === 'cfg-input') {
      const dev = getSelectedDevice();
      if (!dev) return;
      const key = Number(el.getAttribute('data-key'));
      const cfg = dev.configs.find(function (c) { return c.key === key; });
      let v = Number(el.value);
      if (cfg && cfg.min != null && v < cfg.min) v = cfg.min;
      if (cfg && cfg.max != null && v > cfg.max) v = cfg.max;
      setDraftValue(dev, key, v);
      render();
    } else if (action === 'prov-input') {
      handleAction(action, el);
      render();
    } else if (action === 'reg-addr') {
      state.regAddr = el.value;
    } else if (action === 'reg-len') {
      state.regLen = Number(el.value);
    }
  });

  document.addEventListener('input', function (e) {
    const el = e.target.closest('[data-action]');
    if (!el) return;
    const action = el.getAttribute('data-action');
    if (action === 'log-search') {
      state.logQuery = el.value;
      const dev = getSelectedDevice();
      const box = document.getElementById('debug-logs-live');
      if (dev && box) {
        const q = state.logQuery.trim().toLowerCase();
        const filtered = dev.logs.filter(function (entry) {
          return state.logLevels[entry.level] && (!q || entry.text.toLowerCase().indexOf(q) !== -1);
        });
        box.innerHTML = filtered.length === 0
          ? '<div style="color:var(--text-muted);padding:12px 0;text-align:center;">暂无匹配日志</div>'
          : filtered.map(function (l) {
              return `<div class="log-line"><span style="color:var(--text-muted)">${(l.uptimeMs / 1000).toFixed(3)}s</span><span class="log-lvl log-lvl-${l.level}">${l.level}</span><span>${esc(l.text)}</span></div>`;
            }).join('');
      }
    } else if (action === 'prov-input') {
      const dev = getSelectedDevice();
      if (!dev) return;
      const field = el.getAttribute('data-field');
      if (!state.provisionDraft[dev.id]) {
        state.provisionDraft[dev.id] = { sn: dev.productConfig.deviceSerial || '', hw: dev.productConfig.hardwareVersion || '1.1', pid: '0002' };
      }
      state.provisionDraft[dev.id][field] = el.value;
      const d = state.provisionDraft[dev.id];
      const pc = dev.productConfig;
      const snValid = /^[A-Za-z0-9]{1,32}$/.test(d.sn);
      const hwValid = /^[A-Za-z0-9.]{1,16}$/.test(d.hw);
      const pidInt = parseInt(d.pid, 16);
      const pidValid = !isNaN(pidInt) && pidInt >= 0x0002 && pidInt <= 0x00ff;
      const isExactMatch = pc.provisioned && d.sn === pc.deviceSerial && d.hw === pc.hardwareVersion && pidInt === pc.applicationPid;
      const isConflict = pc.provisioned && !isExactMatch;
      const canWrite = dev.mode === 'boot' && snValid && hwValid && pidValid && !isConflict && state.scenario !== 'disconnected';

      const snErr = document.getElementById('prov-sn-err');
      if (snErr) snErr.style.display = d.sn && !snValid ? 'block' : 'none';
      const hwErr = document.getElementById('prov-hw-err');
      if (hwErr) hwErr.style.display = d.hw && !hwValid ? 'block' : 'none';
      const btn = document.getElementById('prov-submit-btn');
      if (btn) {
        btn.disabled = !canWrite;
        btn.textContent = isExactMatch ? '幂等核对配置' : '写入产品配置（一次性）';
      }
      const fb = document.getElementById('prov-feedback-zone');
      if (fb) {
        fb.innerHTML = isExactMatch
          ? `<div class="banner banner-ok"><div><div class="banner-title">已配置且值完全一致（already provisioned）</div><div class="banner-desc">点击按钮将执行幂等核对并返回成功，不会重复擦写 Flash。</div></div></div>`
          : isConflict
            ? `<div class="banner banner-err"><div><div class="banner-title">配置值冲突，已拦截写入</div><div class="banner-desc">Boot 只允许写入一次。当前设备已锁定为 SN=<span class="mono">${esc(pc.deviceSerial)}</span> / HW=<span class="mono">${esc(pc.hardwareVersion)}</span>，禁止覆盖。</div></div></div>`
            : '';
      }
    } else if (action === 'reg-addr') {
      state.regAddr = el.value;
    } else if (action === 'reg-len') {
      state.regLen = Number(el.value);
    }
  });

  /* ==================== 1s 后台实时流模拟（绝不抢占输入框焦点） ==================== */
  setInterval(function () {
    if (state.scenario !== 'normal') return;
    const dev = getSelectedDevice();

    state.devices.forEach(function (d) {
      if (d.dbgUnlocked && d.dbgUnlockRemainingSec > 0) {
        d.dbgUnlockRemainingSec -= 1;
        if (d.dbgUnlockRemainingSec === 0) {
          d.dbgUnlocked = false;
          if (dev && dev.id === d.id) {
            toast('维护解锁 60 s 无操作已过期，自动回锁', 'warn');
            render();
          }
        }
      }

      if (d.usbHostTelemetry && d.mode === 'app' && d.connState === 'connected') {
        d.usbHostTelemetry.uptimeMs += 1000;
        if (d.usbHostTelemetry.portConnected && d.usbHostTelemetry.baudProbe.state === 1) {
          const delta = 950 + Math.floor(Math.random() * 170);
          d.usbHostTelemetry.stats.rxToRing += delta;
          d.usbHostTelemetry.stats.txSent += delta;
          d.usbHostTelemetry.stats.rateHistoryBps.push(delta);
          if (d.usbHostTelemetry.stats.rateHistoryBps.length > 20) d.usbHostTelemetry.stats.rateHistoryBps.shift();
        }
        if (d.dbgStreamLogs && Math.floor(d.usbHostTelemetry.uptimeMs / 1000) % 5 === 0) {
          const newLog = {
            uptimeMs: d.usbHostTelemetry.uptimeMs,
            level: 'I',
            text: `stats: rx=${fmtBytes(d.usbHostTelemetry.stats.rxToRing)} tx=${fmtBytes(d.usbHostTelemetry.stats.txSent)} ovf=${d.usbHostTelemetry.stats.overflowCount}`,
          };
          if (state.logPaused && dev && dev.id === d.id) {
            if (!state.logPending[d.id]) state.logPending[d.id] = [];
            state.logPending[d.id].push(newLog);
          } else {
            d.logs.push(newLog);
            if (d.logs.length > 200) d.logs.shift();
          }
        }
      }

      if (d.rtcm && d.rtcm.enabled && d.mode === 'app' && d.connState === 'connected') {
        const okPort = !d.usbHostTelemetry || d.usbHostTelemetry.portConnected;
        if (okPort) {
          let secBytes = 0;
          d.rtcm.types.forEach(function (t) {
            if (t.hz >= 1.0 || Math.random() < t.hz) {
              t.totalFrames += 1;
              t.lastAgoMs = 60 + Math.floor(Math.random() * 190);
              secBytes += t.avgLen;
              d.rtcm.crcOk += 1;
            } else {
              t.lastAgoMs += 1000;
            }
          });
          if (d.dbgStreamTelemetry) d.rtcm.protoFramesStripped += 1;
          if (d.rtcm.recording) d.rtcm.recordedBytes += secBytes;
          d.rtcm.rateHistoryBps.push(secBytes || 1005);
          if (d.rtcm.rateHistoryBps.length > 24) d.rtcm.rateHistoryBps.shift();
        }
      }
    });

    // 局部刷新倒计时文本
    document.querySelectorAll('[data-unlock-timer]').forEach(function (el) {
      if (dev) el.textContent = String(dev.dbgUnlockRemainingSec);
    });

    // 局部刷新 RTCM 或统计页（避免打断任意输入框焦点）
    const activeTag = document.activeElement ? document.activeElement.tagName : '';
    if (activeTag === 'INPUT' || activeTag === 'SELECT' || activeTag === 'TEXTAREA') return;

    if (dev && state.activePage === 'rtcm' && dev.mode === 'app' && dev.connState === 'connected' && dev.rtcm && dev.rtcm.enabled) {
      const rtcmRoot = document.getElementById('rtcm-live-root');
      if (rtcmRoot) rtcmRoot.innerHTML = renderRtcmLiveInner(dev);
    } else if (dev && state.activePage === 'debug' && dev.mode === 'app' && state.debugSubTab[dev.productId] === 'stats') {
      const statsRoot = document.getElementById('debug-stats-live');
      if (statsRoot && statsRoot.parentNode) {
        const wrap = document.createElement('div');
        wrap.innerHTML = renderUsbHostStatsTab(dev);
        statsRoot.replaceWith(wrap.firstElementChild);
      }
    } else if (dev && state.activePage === 'debug' && dev.mode === 'app' && state.debugSubTab[dev.productId] === 'logs') {
      if (!state.logPaused) {
        const box = document.getElementById('debug-logs-live');
        if (box) {
          const q = state.logQuery.trim().toLowerCase();
          const filtered = dev.logs.filter(function (entry) {
            return state.logLevels[entry.level] && (!q || entry.text.toLowerCase().indexOf(q) !== -1);
          });
          box.innerHTML = filtered.length === 0
            ? '<div style="color:var(--text-muted);padding:12px 0;text-align:center;">暂无匹配日志（elog 环最多保留 20 条、每条 ≤ 200 B）</div>'
            : filtered.map(function (l) {
                return `<div class="log-line"><span style="color:var(--text-muted)">${(l.uptimeMs / 1000).toFixed(3)}s</span><span class="log-lvl log-lvl-${l.level}">${l.level}</span><span>${esc(l.text)}</span></div>`;
              }).join('');
          box.scrollTop = box.scrollHeight;
        }
      } else {
        const pauseBtn = document.querySelector('[data-action="toggle-log-pause"]');
        const pendingCount = (state.logPending[dev.id] || []).length;
        if (pauseBtn) pauseBtn.textContent = '恢复滚动' + (pendingCount ? ' (+' + pendingCount + ')' : '');
      }
    }
  }, 1000);

  render();
})();
