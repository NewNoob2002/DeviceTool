# DeviceTool 工程架构

DeviceTool 的 Go 模块路径为 `devicetool`。桌面入口以 Wails v3.1.0 挂载 `app.Service`，通过生成的 TypeScript bindings 与 Svelte 5 前端通信。CLI 直接使用 Go 设备接口。产品在 Go 程序启动时注册，产品页面在前端入口加载时注册。

```mermaid
flowchart TD
    Desktop["cmd/devicetool-desktop"] --> Wails["Wails · app.Service"]
    UI["Svelte · App / DebugPanel"] <-->|"bindings 调用、快照与事件"| Wails
    UI --> Pages["pageRegistry"]
    WebProducts["frontend/src/products"] --> Pages
    CLI["cmd/devtool"] --> Client["core.Client / Connection"]
    CLI --> Session["core/session"]
    Wails --> Client
    Desktop --> Builtin["products/builtin"]
    CLI --> Builtin
    Builtin --> Profiles["SLAM · USBHost · ExtSpeaker"]
    Profiles --> Registry["core/product 注册表"]
    Client --> Registry
    Client --> Baud["core/baud 波特率匹配"]
    Client --> Session
    Session --> Protocol["FWUP / DBG1 编解码"]
    Session --> Framing["core/framing 分帧"]
    Framing -->|"旁路字节"| RTCM["core/rtcm 监视"]
    Session --> Transport["core/transport · USB / 串口 / fake"]
    Baud --> Transport
    Client --> Raw["独占原始传输"]
    Profiles -->|"ExtSpeaker 烧录"| ESP["core/updater/esprom"]
    ESP --> Raw
    Raw --> Transport
```

## 各层职责

| 层 | 职责 |
| --- | --- |
| `core/transport` | `Transport` 统一收发、元数据和关闭，`BaudController` 提供可选的波特率切换。`usb` 通过 gousb/libusb 使用原生 USB 端点，`serial` 使用系统串口，`fake` 提供脚本化的内存传输。 |
| `core/framing`、`core/protocol` | `framing.Parser` 从流中重组、校验并分流 FWUP / DBG1 帧，将帧外字节交给旁路回调。`fwup` 和 `dbg1` 定义帧、命令、能力位和载荷编解码。`core/rtcm` 从旁路字节解析 RTCM3 并汇总统计。 |
| `core/session` | 每个 `Session` 由一个工作 goroutine 串行收发，管理序号、超时、重试与异步 DBG1 事件。空闲被动接收与请求共享同一个读者。串口可共用会话，SLAM 的 FWUP 和 DBG1 使用独立 USB 接口和会话。 |
| `core.Client`、`core.Connection` | `Client` 发现、打开并识别设备。`Connection` 持有协议会话、产品描述、连接时的设备快照和订阅，并提供诊断、配置、RTCM 和 FWUP 安装操作。测试可通过 `core.NewWithRegistry` 注入后端、波特率记录和产品注册表。 |
| `core/product`、`products/` | `Descriptor` 声明传输、身份、模式和功能；注册表保存静态编入程序的产品实现。产品可实现识别、遥测、配置、专用动作和烧录接口。 |
| `app/` | `Service` 管理一条活动连接，串行编排界面操作、心跳、跨复位重连和升级。服务维护 `State` 快照和日志，通过 Wails 绑定提供命令与查询。 |
| `frontend/src/` | `shell/App.svelte` 管理发现、连接、导航和快照刷新。`pages/` 注册公共页面及 Debug 子页，`products/` 注册产品组件与配置编辑器，`shell/pageRegistry.ts` 根据产品、功能声明及当前能力解析导航。 |
| `cmd/` | `cmd/devicetool-desktop` 注册 Wails 服务、加载前端资源并创建窗口。`cmd/devtool` 的 `catalog` 读取产品注册表，`scan` / `dbg` 使用 `core.Client`；`hello`、`info` 等协议命令也可直接使用 `session`。两个入口都导入 `products/builtin`。 |

源码入口见 [core 客户端](../core/core.go)、[连接接口](../core/connection.go)、[Wails 服务](../app/service.go)、[页面注册表](../frontend/src/shell/pageRegistry.ts) 和 [CLI 入口](../cmd/devtool/main.go)。

## 发现、连接与协议协商

1. `app.Service.Scan()` 调用 `Client.Discover()`。系统后端按产品描述检查 USB VID/PID 和维护接口，并枚举匹配的串口。串口候选携带可能的产品标识和可用的转接器元数据，待用户选择连接后再打开和探测。单个后端出错时仍可返回部分发现结果。CLI 的 `scan --probe` 则明确要求额外执行协议探测。
2. `Client.Connect()` 根据候选范围和选项决定传输、初始波特率及需要协商的协议。USB 无波特率匹配。串口在候选允许自动匹配且 `BaudRate` 为 `0` 时，由 `core/baud` 独占探测。它先在最近记录或缺省的 115200 快速尝试 HELLO，再逐档被动监听有效 RTCM 或维护帧，最后逐档主动尝试 HELLO。默认每档被动窗口为 1.2 秒，每次主动探测为 150 毫秒。手动波特率跳过该步骤，显式捕获 Boot 窗口使用固定 115200。
3. 会话建立后，FWUP `HELLO` 协商维护能力，App 连接进一步尝试 DBG1 `HELLO`。只声明 DBG1 的候选可直接进行 DBG1 协商；同一串口同时匹配 FWUP 与仅 DBG1 产品时，FWUP 探测失败后可尝试 DBG1。DBG1 `HELLO` 上报的 `ProductID` 优先参与识别，并须匹配候选范围。其余探测按产品匹配规则识别，存在多个匹配时可通过 FWUP `DEVICE_INFO` 进一步区分。
4. 连接确定产品、模式与身份，并计算 `VisibleFeatures()`。SLAM 用 USB PID 判定 Boot / App，使用 USB 序列号。USBHost 用 FWUP 能力判定模式，从 `PRODUCT_CONFIG_GET` 取得产品序列号。ExtSpeaker 连接成功后视为 App，优先用转接器 USB 序列号，缺失时可从遥测取得备用标识。复位后连接可用 `ExpectedDeviceSerial` 核对原设备。成功自动匹配的 App 波特率保存在 `os.UserConfigDir()/DeviceTool/rs232-baud.json`。

对应实现见 [系统发现](../core/system.go)、[波特率匹配](../core/baud/match.go) 和 [连接协商](../core/core.go)。

## 遥测、配置与界面更新

- **遥测与日志**。前端可调用 `FetchTelemetry()` 单次获取遥测，或用 `SetDebugStream()` 请求固件输出事件。`Connection.Subscribe()` 提供 DBG1 日志、遥测及接收故障等事件。`app.Service` 消费订阅，更新快照与日志。产品可为遥测提供 TLV 标签表和结构化视图，未消费的字段在快照中保留原始十六进制值。
- **快照和事件**。服务通过约 150 毫秒定时器合并状态更新，发出 `devicetool:changed` 通知，前端收到后调用 `Snapshot()` 和 `ReadLogs(after)`。串口探测通过 `serial:baud_probe` 直接携带探测阶段和候选状态。USBHost 的 RTCM 页面定时调用 `GetRTCMSnapshot()`，监视与录制使用分帧后的旁路数据。
- **配置与动作**。DBG1 配置由 `ListDebugConfig()` 分页读取，写入经 `SetDebugConfig()`。USBHost 可自定义写入载荷和告警解码。产品专用动作经 `InvokeProductAction()` 按 App 模式和能力位分派给插件。FWUP 的 `ProductConfig` / `Provision` 用于产测身份配置。
- **导航与能力**。`app.Device.Features` 是产品声明，`Available` 是当前模式和实际能力匹配后的功能。`resolvePages()` 依据 `Features` 和产品 ID 形成导航，通用 `info` 和 `upgrade` 始终注册显示。`resolveDebugSubtabs()` 用产品和声明过滤子页，并根据 `Available` 计算可用状态。服务端仍校验模式与能力。

对应实现见 [事件与日志](../app/logs.go)、[串口进度](../app/baud_probe.go)、[Debug 服务](../app/debug.go)、[RTCM 页面](../frontend/src/products/usbhost/RtcmPanel.svelte) 和 [桌面外壳](../frontend/src/shell/App.svelte)。

## 固件升级与重连

- **SLAM、USBHost**。桌面服务解析 MCUboot 镜像并校验设备信息、镜像容量与身份。由 App 发起时先切到 Boot Recovery，再以同一设备身份重连，通过 FWUP 执行 `BEGIN → DATA → END → COMMIT`。SLAM 按 USB 序列号匹配重新枚举的设备，USBHost 用串口 Boot 速率并核对产品序列号。`COMMIT` 只发送一次。应答无法确认时保留本地核对记录，阻止重复安装，并按设备能力和模式读取槽信息或运行版本核对。
- **ExtSpeaker**。产品通过 `FirmwareInspector` 解析镜像，通过 `FirmwareFlasher` 调用 `core/updater/esprom`。服务关闭 DBG1 会话并打开独占串口，报告 ROM 同步、写入、校验和重启进度，烧录后再重连 App。CLI 的 `install` 也支持产品专用路径。
- **连接维护**。固件升级和模式切换由服务持续更新 `State.Upgrade` 或忙碌状态。空闲时由心跳检查连接，FWUP 设备探测设备信息，ExtSpeaker 使用 DBG1 `HELLO`。连续失败或检测到模式、身份变化时，服务尝试重连。

对应实现见 [桌面升级](../app/upgrade.go)、[重连](../app/reconnect.go)、[心跳](../app/heartbeat.go)、[FWUP 客户端](../core/session/fwup_client.go) 和 [ESP ROM 烧录](../core/updater/esprom/esprom.go)。新增产品见 [产品插件指南](product-plugin-guide.md)，构建入口见 [README](../README.md)。
