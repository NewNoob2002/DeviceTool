# DeviceTool P3 GUI 静态可点击原型

本目录为 [docs/ui_design.md](../docs/ui_design.md) 对应的自包含交互原型，**零外部网络依赖、无需安装依赖或启动构建服务**，可直接在浏览器中审阅视觉风格、亮/暗主题与全流程交互。

## 使用方式

直接用任意现代浏览器（Chrome / Edge / Firefox）打开 `index.html`（支持 `file://` 直接双击打开，也可用任意静态 HTTP 服务打开）：

- **亮/暗主题切换**：右上角按钮实时切换并持久化。
- **异常与空态演练**：右上角「场景」下拉框可在「正常多设备 / 无设备空状态 / 意外断开连接 / 命令超时与非幂等保护」间一键切换。
- **核心流程可点击演练**：
  1. **设备列表与波特率自动匹配**：选中 `串口端口 ttyUSB2` 演示 §4.3 被动 1.2s → 主动 HELLO 150ms → 失败回退至 115200 Boot 300ms 窗口捕获。
  2. **跨模式固件升级**：选中 `USBHost V1.1` → `固件升级`，切换兼容/不兼容/超容量镜像验证预检，点击「开始升级」逐步演练 `App → REBOOT(1) → Boot 115200 → BEGIN/DATA/END/COMMIT → 切回 App 核对序列号` 全链路，并可测试中途 `ABORT` 或断线安全提示。
  3. **槽信息**：选中 `USBHost V1.1 (产线板)` 查看 Primary/Secondary 双槽及三种引导态切换；或在 App 态下测试一键进 Boot 查槽信息。
  4. **产测配置**：实时校验 SN/HW 格式、一次性写入二次确认、幂等核对与冲突拦截。
  5. **管理员（SLAM Boot 专用）**：选中 `SLAM Recovery` 演练 32B TRNG 挑战、本地 ECDSA-P256 签名认证与出厂擦除序列号双确认。
  6. **Debug**：USBHost 覆盖链路（下游设备/波特率自动探测矩阵/重新探测/设为固定值/6 驱动表）、统计（overflow 红框告警/清零）、12 项配置（`usb.baud > uart.baud` 实时警告与保存 TLV `67 01 01` 回执/生效时机/UNLOCK 60s 倒计时）、日志；SLAM 覆盖双 BQ40Z50 + MP2762A + HUSB238 遥测、6 项配置与 4 芯片只读寄存器 Hex/Bit 矩阵。
  7. **RTCM 监视**：实时跳动的按消息类型速率表（1005/1077/1087/1097/1127/1230）、CRC24Q、与 FWUP/DBG1 混合分流计数、SVG 实时速率曲线及帧十六进制检查器。

## 文件清单

- `index.html`：入口骨架
- `styles.css`：亮色/暗色主题 Token 与工程高密度样式
- `app.js`：浏览器直接可运行的无构建交互实现（规避 `file://` 下 ES Module CORS 限制）
- `src/types.ts`、`src/mockData.ts`、`src/app.ts`、`tsconfig.json`：对应 TypeScript 领域类型、Mock 数据与核心状态逻辑参考（供后续搭建 Wails v3 `frontend/` 时复用）
