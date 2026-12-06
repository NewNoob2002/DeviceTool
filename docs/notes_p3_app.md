# DeviceTool P3 桌面外壳交接

## 构建与使用

在 DeviceTool 根目录运行 `wails3 build` 或 `task build`，两者都执行 `Taskfile.yml` 的 `build` 任务。构建先生成 TypeScript bindings，再按 `frontend/package-lock.json` 安装前端依赖、构建 Vite 资源，最后将资源嵌入 `bin/devicetool-desktop`。Go CLI 入口仍为 `./cmd/devtool`。

左栏扫描 SLAM USB 与本机串口，支持按 `全部 / USB / 串口` 筛选。打开串口需要用户选择连接，或者明确选择以固定 115200 捕获 Boot 窗口。桌面端每次管理一条活动连接。重新扫描可保留已有连接，也会显示能够枚举到的部分结果及错误。仅当前产品声明的页面可见，模式不匹配的页签带 `↔` 标记并提供一键切换引导。切换要求设备能够执行 `REBOOT`，且具备用于重连核对的设备序列号。

## 已完成功能（SLAM & USBHost 全功能页）

### core 门面与协议扩展
- **管理员认证与出厂擦除**：`core/protocol/fwup/admin.go` 提供 ECDSA-P256 私钥 PEM（PKCS#8 / SEC1）解析、`SHA-256("HC32-FWUP-ADMIN-V1" || challenge)` 域分隔签名/验签与公钥指纹；`core/session` 与 `core.Connection` 暴露 `AdminChallenge`、`AdminAuth`（同一会话不重发 HELLO，单次尝试不重试）与 `FactoryErase`。
- **RTCM 监视控制与原始流录制**：`core/rtcm` 补充 `Enabled`/`SetEnabled`/`Reset`、`Summary`/`SummaryAt`（支持 1 s / 5 s / 10 s 滑动窗口、CRC24Q 错误计数、非 RTCM 旁路字节、最近一帧预览与每类型 B/s）；`core/session.Stats` 增加已剥离的 `MaintenanceFrames` 计数；`core.Connection` 暴露 `RTCMEnabled`/`SetRTCMEnabled`、`ResetRTCMStats`、`RTCMSummary`、`StartRTCMRecording`/`StopRTCMRecording`/`RTCMRecordingStats` 与 `SessionStats`。
- **遥测 TLV `0x40` 丢弃计数与设备 Uptime**：`core/protocol/dbg1/telemetry.go` 提供 `ExtractTelemetryMeta`、`EncodeConfigGet`、`EncodeRegRead`、`EncodeReboot`、`DecodeUnlockResponse`、`USBHostDriverName`；`core.Connection` 暴露 `Telemetry`、`Stats` 与 `TelemetryState`，在 `TELEMETRY_GET`/`STATS` 与异步 `EVT_TELEMETRY`/`EVT_LOG` 时持续更新设备 `uptime_ms`（TLV `0x01` 及日志事件）与固件事件/日志丢弃计数（TLV `0x40`）。

### 桌面端页面与主题（对齐 `docs/ui_design.md`）
- **设备信息页（DeviceInfo）**：读取 `DEVICE_INFO`、`PRODUCT_CONFIG_GET`、通道参数、波特率匹配依据与 FWUP/DBG1 能力位。
- **固件升级页（UpgradePanel）**：通过 core 解析 MCUboot 兼容性信息、检查容量和产品配置并调用 `Connection.Install`，支持跨复位重连与 `ExpectedDeviceSerial` 核对（详见下文「升级核对」）。
- **槽信息页（SlotInfoPanel）**：仅 USBHost 声明（SLAM 隐藏）；App 态提供「重启进入 Boot Recovery 并读取槽信息」一键引导；Boot 态校验并排展示 Primary/Secondary 的槽状态、三联校验标志（含 `bit2` 兼容性 TLV 告警）、Trailer 三元组（`swap_magic` / `image_ok` / `copy_done`）、版本号、槽占用率、头部+保护 TLV 大小、SHA-256 前缀与双槽哈希一致徽章。
- **产测配置页（ProvisionPanel）**：Boot 与 App 均只读展示当前配置；Boot 态开放一次性写入表单，实时校验序列号与硬件版本正则，内置幂等一致提示（`already_provisioned_match`）、已配置冲突对比拦截表与不可逆写入二次确认。
- **管理员页（AdminPanel）**：仅 SLAM 声明（USBHost 隐藏）；App 态引导进入 Boot Recovery；无 `FWUP bit 5` 时明确提示；支持获取并复制 32 字节 TRNG 挑战、本地 PEM 私钥内存签名或外部 64 字节 `r||s` 签名认证，认证后启用带序列号双确认的 `FACTORY_ERASE`（明示擦除顺序与保留 `app_kv`）。
- **Debug 页（DebugPanel / DebugConfigTab / DebugLogsTab）**：仅 App 态可用（Boot 态提供切换引导）。公共顶栏提供 `STREAM_SET` 遥测/日志流独立开关与 100–5000 ms 周期选择、单次 `TELEMETRY_GET`、`UNLOCK` 维护解锁及实时 60 s 倒计时、`DBG1 REBOOT(0)`、设备 `uptime_ms` 与固件丢弃计数（TLV `0x40`）徽章。
  - **USBHost 子页**：`链路`（下游 USB 端口 TLV `0x60`、USB 波特率自适应矩阵 TLV `0x61`、`REPROBE 0x44`、设为固定值、`DRIVER_LIST 0x43`）、`统计`（TLV `0x62`–`0x66` 与 `0x40`、实时 B/s、`overflow` 红色告警、近 60 点速率趋势图、完整解码 `RMU_RSTF0 (0x41)`、`CLEAR_STATS 0x42`）、`配置`（Key 1–12 分组、6 路驱动位掩码、`usb.port_select` 编辑器、`usb.baud > uart.baud` 编辑期预警与回执 TLV `67 01 01` 横幅、`uart.baud` 复位生效引导、`CONFIG_RESET` 保留学习表提示）、`日志`（多级徽章过滤、关键字搜索、来源过滤、暂停/恢复滚动、清空、导出 `.log`、固件 `0x40` 丢弃计数与 `[设备 uptime_ms]` 显示）。
  - **SLAM 子页**：`遥测`（电源探测掩码 `0x10`、双 BQ40Z50 电池包 `0x50`/`0x51` 与身份 `0x11`、MP2762A 状态与结温回读 `0x12`/`0x13`、充电决策 `0x14`、HUSB238 PD `0x15`、系统健康与复位原因）、`配置`（动态 `CONFIG_LIST` 含 100–179 mA 硬件下限与运行时 `led_override` 提示）、`寄存器`（受 `CapRegRead` 门控的白名单 4 芯片只读 Hex/Dec/ASCII/Bit7..0 矩阵）、`日志`（复用同一过滤日志组件）。
- **RTCM 监视页（RtcmPanel）**：仅 USBHost 声明（SLAM 隐藏，Boot 态提供切换引导）；提供启停监视、1 s / 5 s / 10 s 滑动窗口、清零统计、原始 `.rtcm3` 流录制启停（实时时长与已写字节）、混合分流健康指示器（有效 RTCM 帧、已剥离 FWUP/DBG1 维护帧、CRC24Q 错误帧、非 RTCM 旁路字节）、4 列 KPI、内置 RTCM3 字典的消息类型速率表与点击展开最近一帧 Hex 预览、60 s 总速率折线图，以及与下游探测状态联动的空态引导。
- **亮色 / 暗色主题与交互**：按 `docs/ui_design.md` §7 实现全套亮色与暗色设计 Token，支持 `暗色 / 亮色 / 跟随系统` 切换与本地持久化，提供顶部模式切换快捷按钮与快捷键（`F5`、`Ctrl+1..7`、`Ctrl+T`、`Esc`）。右侧常驻日志栏同步支持设备 uptime 显示、级别与关键字筛选、清空、导出与固件丢弃计数提示。

## 升级核对

升级前在 `os.UserConfigDir()/DeviceTool/upgrade/` 保存按产品与序列号索引的核对记录。COMMIT 无应答时，断开旧会话并保留核对记录，重新启动桌面端后连接原设备仍会阻止写入。核对时，Boot 有 `SLOT_INFO` 则先检查 Secondary，App 则读取当前运行版本。若确认无待交换的镜像且 App 仍运行旧版本，可重试。没有确认应答且升级前后版本号相同的镜像，无法仅凭 `DEVICE_INFO` 解除阻断。

在 App 版本无法区分同版本重装结果，或本地核对记录无法读取时，可独立核对实际设备状态。保持原设备连接，在固件升级页选择“清除核对记录”，输入同一个设备序列号，再确认解除阻断。DeviceTool 记录 WARN 日志，标明设备和手动解除操作。

## 验证状态

| 验证项 | 状态 | 说明 |
| --- | --- | --- |
| `gofmt -l .` & `go vet ./...` | PASS | 无格式与静态检查问题 |
| `go test -race -count=1 ./...` | PASS | 全部 17 个包通过（含 fake 传输覆盖管理员挑战/签名/擦除、RTCM 启停/清零/录制、TLV `0x40` 丢弃计数与 uptime、槽信息、产测幂等/冲突、USBHost & SLAM Debug 全命令） |
| `npm --prefix frontend run check` | PASS | `svelte-check` 0 errors, 0 warnings |
| `wails3 build`（`Taskfile.yml` `build`） | PASS | bindings 生成、Vite 生产构建、`bin/devicetool-desktop` 与 `./cmd/devtool` 均编译通过 |
| USBHost 真机 P3 冒烟 | PASS | 2026-12-06，V1.1，`TEST0001`，App 1.0.1。原生文件选择见下文 |
| SLAM 真机（USB 枚举双接口、管理员挑战签名与出厂擦除、电源遥测/只读寄存器/配置、真实镜像升级） | NOT_RUN | 本轮未连接 SLAM 硬件，留待真机联调 |
| 非 Linux 打包（Windows WinUSB/libusb 便携版与跨平台构建） | NOT_RUN | 属于 P4 打包与 HIL 阶段 |

### USBHost 真机 P3 冒烟（2026-12-06）

Wails 生产构建启动成功。GUI 从 `/dev/ttyACM0` 自动识别 115200 8N1，连接 USBHost `TEST0001` 并展示 App 1.0.1 的 DEVICE_INFO。USBHost 未显示 SLAM 管理员页和寄存器子页。通过桌面端绑定的服务读取 Boot `SLOT_INFO`，确认两槽 SHA-256 前缀均为 `86 7B 10 AC`，校验位均为 `0x07`。产测配置仅做只读查询。

- **Debug**：UNLOCK 成功，`log.period_ms` 从 5000 改为 6000 并读回，再恢复 5000。遥测包含递增的 uptime 和值为 0 的 TLV `0x40`。清零与重新探测获应答。寄存器请求受 `CapRegRead` 拒绝。DBG1 重启后以同一序列号重连，uptime 从重新启动开始计算。GUI 的关键字和级别过滤使用真机日志验证。
- **RTCM**：CH9102 锁定 230400 后，从 `/dev/ttyUSB0` 注入 20 帧、3720 B，桌面监视计数一致，CRC 错误为 0，录制文件与注入内容逐字节相同。停止监视时计数冻结，恢复后重新计数，清零后计数归零。
- **升级**：通过桌面端绑定的 `Install` 安装同版本签名镜像 `usbhost_app-signed-1.0.1.bin`（90,222 B）。验证传输进度和 END 校验，串口在发出 COMMIT 后约 211 ms 收到 `OK`。设备自动重连并报告 App 1.0.1。进入 Boot 独立读槽，主槽 `valid=0x07`、`image_ok=1`、`copy_done=1`，次槽无待交换标记；随后返回 App。隔离的 XWayland 会话未显示原生文件选择窗口，镜像由真机测试驱动送入正式解析与安装流程。
- **台架恢复**：返回已确认 App 1.0.1，桌面服务和独立台架工具分别核对 12 项默认配置。独立短测混入 29 个维护帧，20 帧 RTCM（3720 B）转发逐字节一致，CRC、丢弃、溢出及 USB 错误均为 0。

本轮 DeviceTool 缺陷修复分别做了修复前失败、修复后通过的回归验证。

- **静默串口重连**：USBHost 自动波特率匹配需先监听全部候选档位。每次重连的 4 s 超时早于主动 HELLO，导致 DBG1 重启和 Boot 转 App 后无法重连。增加 USBHost 自动匹配的单次时间，真机复测通过。
- **Debug 首次加载**：遥测、驱动列表与配置同时请求，争用设备操作锁。改为顺序读取，修复后的 GUI 首次加载显示三项数据。
- **COMMIT 应答超时**：原串口等待约 204 ms，设备在 Flash 标记写完后才应答。为 COMMIT 单独留出 2 s 处理时间，保留单次发送和不确定结果核对。延迟应答回归测试和真机升级均通过。

证据在 [USBHost 台架记录](../../USBHost/hil_runs/2026-12-06/p3-smoke/)，包含 GUI 截图、回归日志、[COMMIT 串口记录](../../USBHost/hil_runs/2026-12-06/p3-smoke/upgrade-fixed-wire.log)、槽信息、RTCM 原始录制和[最终转发比对](../../USBHost/hil_runs/2026-12-06/p3-smoke/forward-final/comparison.json)。本轮验证通过生产构建、Svelte 类型检查，以及 app、core、session 和 CLI 的相关 Go 竞态测试。

### FWUP 会话与连接心跳（2026-12-06）

- 固件会在 5 s 无 FWUP 请求后释放会话。DeviceTool 在 `REBOOT`、安装 `BEGIN`、`PRODUCT_CONFIG_SET` 和 `ADMIN_CHALLENGE` 前，在同一个会话操作内实际发出 `HELLO(0)`，再发送命令。`ADMIN_AUTH` 与 `FACTORY_ERASE` 沿用挑战会话。`REBOOT` 单次发送，`COMMIT` 继续使用上文的升级核对规则。
- 桌面端在 App 和 Boot 每 2.5 s 通过 `DEVICE_INFO` 探测连接。USBHost 同时通过 `PRODUCT_CONFIG_GET` 核对设备序列号。心跳与用户操作共用设备访问锁，安装、切换与重连期间暂停。连续 3 次失败后通过现有状态事件通知前端并尝试重连。模式或序列号变化时重新读取设备状态，关闭应用时取消心跳并等待退出。
- USBHost 切换回 App 时，重连首次探测延迟 1 s，让固件完成镜像检查并越过 Boot 的 300 ms 监听窗口。台架首轮发现过早发送 `HELLO(0)` 会让设备进入 Boot Recovery，延迟后四次切换通过。
- 台架在两次 App→Boot 和两次 Boot→App 前分别空闲至少 7.200 s，四次均成功。另一次实际 `REBOOT` 后在主机屏蔽旧连接读回，心跳连续 3 次失败后服务状态变为断开，随后自动重连至 App。
- App 1.0.1 运行时从 `/dev/ttyUSB0` 注入，在 `/dev/ttyACM0` 录制转发。121.115 s 内完成 49 轮心跳，605 帧 RTCM3、112,530 B 逐字节一致，CRC、丢弃、溢出和 USB 错误均为 0。测试结束后设备保持 App 1.0.1。

`go test -race ./...`、`npm --prefix frontend test`、`npm --prefix frontend run check` 和 `wails3 build` 均通过。会话过期后的 `BEGIN` 由假设备验证。本次台架未执行固件写入、物理拔线或 SLAM 测试。串口时序、原始转发数据和比对结果见 [心跳台架证据](../../USBHost/hil_runs/2026-12-06/heartbeat/README.md)。

## 已知边界与后续项

- 产线连续扫码模式按 `docs/ui_design.md` 约定暂不实现。
- SLAM 的产品描述未声明 `SLOT_INFO`，升级核对依赖 App 目标版本；同版本升级自动核对仍需固件提供镜像状态标识。
- `core.Connection` 通过异步订阅上报升级阶段，桌面端收到 `committing` 后关闭取消按钮并以 `Install` 返回值判定是否进入核对态。
