# 新增产品插件

产品接入有两个入口。Go 产品包提供连接与设备能力，Svelte 产品模块注册专用页面、Debug 子页和配置编辑器。两端通过同一个产品 ID 和功能 ID 对接。三个内建产品都能通过 `devtool catalog` 查看声明。

## 1. 声明产品描述

在 `products/<id>/descriptor.json` 填写 `id`、`name`、`transport`、`mode_source`、`identity_source` 和 `features`。按固件实际支持的协议、模式与能力定义功能。`features[].page` 对应一级页面 ID，`features[].id` 标识一项操作或可用能力，`mode` 可限定在 `boot` 或 `app`，`fwup` 和 `dbg1` 分别填写能力位掩码。当前模式和两套掩码都满足时，功能进入 `Available`。

| 产品示例 | 描述要点 |
| --- | --- |
| [SLAM](../products/slam/descriptor.json) | `kind: "usb"`，声明 VID 和 Boot/App PID 范围。`mode_source: "usb_pid"`、`identity_source: "usb_serial"`。 |
| [USBHost](../products/usbhost/descriptor.json) | `kind: "serial"`，启用 `auto_baud` 并声明 `boot_baud`。`mode_source: "fwup_hello"`、`identity_source: "product_config"`。按复位和镜像交换耗时设置重连延时。 |
| [ExtSpeaker](../products/extspeaker/descriptor.json) | 串口，`protocols: ["dbg1"]`，通过 `usb_bridges` 声明候选转接器的 VID/PID。成功建立仅 DBG1 连接后由 `core` 标记为 App。`speaker` 页面声明 `speaker_control`，`production` 页面声明 `identity`/`provision`（DBG1 bit 16，经 `IdentityProvisioner` 读写 `fctry` 分区 SN/PN/硬件版本），升级声明 `esp_flash`（8 MB，纯 app 镜像同时清空 `otadata`）。 |

`protocols` 省略或为空时同时启用 FWUP 与 DBG1。串口转接器 VID/PID 只用于筛选连接候选，实际产品由协议探测识别。只启用 DBG1 的新产品可在 `HELLO` 中上报 `ProductID`，使共用转接器的产品有明确的识别依据。`auto_baud` 按候选范围决定。一个候选同时匹配 USBHost 等启用自动波特率的产品时，即使另一份描述关闭了自动波特率，用户选择自动连接仍会进入探测。

字段和默认匹配规则见 [产品描述与能力](../core/product/product.go) 和 [注册表接口](../core/product/registry.go)。

## 2. 实现并注册 Go 产品

在 `products/<id>/product.go` 用 `//go:embed descriptor.json` 嵌入描述，`init()` 解码后调用 `product.Register(...)`。产品最小实现是 `Descriptor() product.Descriptor`。参考现有实现，在返回描述时复制 `Features`、`Transport.Protocols` 或 `Transport.USBBridges` 等已使用的切片，避免调用方修改注册值。然后在 `products/builtin/builtin.go` 增加该包的匿名导入 `_ "devicetool/products/<id>"`，CLI 与桌面端即可通过现有入口加载该产品。

| 扩展 | 接入方式和例子 |
| --- | --- |
| 连接识别 | 可实现 `product.Matcher` 的 `MatchPort` 和 `MatchProbe`，分别筛选候选和验证协议结果。SLAM 映射 USB VID/PID，并在探测报告固件硬件 ID 时补充校验；USBHost 结合 FWUP 能力和设备信息判断。SLAM 也实现 `USBInterfaceNamer` 声明专用接口字符串。 |
| 专用遥测 | 实现 `TelemetryTagProvider` 提供 `TelemetryTags()`，再通过 `TelemetrySnapshotBuilder` 把产品字段写入 `State.Telemetry.Product`，返回未消费的 TLV。ExtSpeaker 还用 `TelemetryIdentityProvider` 在转接器序列号缺失时提供备用标识。 |
| 配置和产品命令 | 公共配置页使用固件 `CONFIG_LIST`。需要专用编码或回执解码时实现 `DebugConfigEncoder` / `DebugConfigResultDecoder`，参照 USBHost 的配置校验和波特率告警。专用操作实现 `ActionHandler` 的 `DebugActionInfo` 与 `HandleAction`，通过传入的 `DebugRequester` 发送命令。可参考 USBHost 的 `driver_list` 和 ExtSpeaker 的 `bt_scan_results`、`set_volume`。 |
| 直接烧录 | 参照 ExtSpeaker，针对无 FWUP 的产品实现 `FirmwareInspector` 与 `FirmwareFlasher`，前者提供镜像预检元数据，后者在独占传输上执行烧录并报告进度。描述中声明 `esp_flash` 的串口产品还会出现在左侧的「空片 / 救砖烧录」入口：该入口不握手，由用户指定产品，镜像须为含引导程序和分区表的合并镜像（可用 `idf.py merge-bin` 生成）。标准 FWUP 升级使用公共 MCUboot 路径。 |
| 应用内升级（OTA） | 已实现直接烧录的产品可再实现 `FirmwareUpdater`。运行中的固件报告 `OTACapability()` 对应的能力位时，正常升级改用 `UpdateFirmware`，直接烧录只留给旧固件、空片和救砖；命令行用 `devtool install --rom` 强制直接烧录。实现须在新固件确认前保持串口打开，且不改变 DTR/RTS，否则复位会触发回滚。参照 [ExtSpeaker OTA](../products/extspeaker/ota.go)：平时 115200，仅在 OTA 期间切换到 921600，切换失败时自动退回。 |

示例见 [SLAM 产品](../products/slam/product.go)、[USBHost 产品](../products/usbhost/product.go)、[USBHost Debug 扩展](../products/usbhost/debug.go)、[ExtSpeaker 产品](../products/extspeaker/product.go)、[ExtSpeaker 遥测](../products/extspeaker/telemetry.go)、[ExtSpeaker 操作](../products/extspeaker/protocol.go) 和 [内建注册入口](../products/builtin/builtin.go)。

## 3. 注册前端页面和 Debug 子页

在 `frontend/src/products/<id>/registration.ts` 定义注册元数据，再由同目录的 `index.ts` 引入 Svelte 组件并调用注册函数。ExtSpeaker 采用这种写法，纯元数据可供 Node 测试直接导入。SLAM 和 USBHost 则在各自的 `index.ts` 内直接注册。最后在 `frontend/src/products/index.ts` 添加 `import './<id>'`，使 `frontend/src/main.ts` 加载产品模块时执行注册。

ExtSpeaker 的注册代码如下。`speakerPage` 的页面 ID 是 `speaker`，两个 Debug 子页分别是 `telemetry` 和 `registers`。

```ts
registerPage({ ...speakerPage, component: SpeakerPanel });
registerDebugSubtab({ ...telemetryTab, component: ExtSpeakerTelemetryTab });
registerDebugSubtab({ ...registersTab, component: ExtSpeakerRegistersTab });
```

- 一级页面以 `registerPage({ id, product, title, order, component })` 注册。`product` 与描述中的 `id` 一致，页面 `id` 与某项 `features[].page` 一致。页面 ID 在注册表中全局唯一。组件接收 `PageProps`，可用 `state.Device.Available` 判断操作是否可用。SLAM 的 `power`、USBHost 的 `link` 和 `rtcm`、ExtSpeaker 的 `speaker` 均使用此机制。使用设备时要看或要调的内容放一级页面，原始值、计数和寄存器放 Debug 子页，划分规则见 [界面设计](ui_design.md) §2.2。需要 DBG1 的页面用 `pages/AppGate.svelte` 处理 Boot 模式，用 `pages/TelemetryBar.svelte` 提供刷新、实时更新和首次读取，需要写入时加 `pages/MaintenanceLock.svelte`。
- Debug 子页使用 `registerDebugSubtab(...)`，在描述中为相应能力声明 `page: "debug"`。默认以子页 `id` 匹配功能 ID。设置 `features` 可指定多个匹配项，当前连接具备其中任意一项即启用子页。`requiresDeclaration` 要求描述中声明与子页同名的 Debug 功能，SLAM 和 ExtSpeaker 用它门控寄存器子页。`keepMounted` 可保留子页状态，`load.feature` 和 `load.fetch` 可给额外数据加载加能力门控，参见 USBHost 的 `drivers`。
- 共享的 `settings` 参数配置页和 Debug `logs` 子页由 `frontend/src/pages/index.ts` 注册。产品声明 `{"page":"settings","id":"config"}` 即可使用参数配置页，用 `registerConfigEditor(product, editor)` 补充产品提示、选项、分组和写入限制提示等，或像 USBHost 一样提供专用编辑组件。页面和子页标题使用 `MessageKey`，在对应的 `frontend/src/messages/` 模块加入中英文文案，必要时在 `i18n.ts` 合并词典。
- 产品专用按钮可通过已有绑定 `Service.InvokeProductAction(action, args)` 调用 Go 侧 `ActionHandler`。普通 DBG1 配置和遥测继续使用共享服务。若修改 Wails 公开方法或绑定模型，执行 `task bindings` 生成相应 TypeScript 文件。

完整示例见 [ExtSpeaker 注册元数据](../frontend/src/products/extspeaker/registration.ts)、[ExtSpeaker 组件入口](../frontend/src/products/extspeaker/index.ts)、[SLAM 注册](../frontend/src/products/slam/index.ts)、[USBHost 注册](../frontend/src/products/usbhost/index.ts)、[产品加载入口](../frontend/src/products/index.ts) 和 [页面注册表](../frontend/src/shell/pageRegistry.ts)。

## 4. 验证接入

1. 运行 `go run ./cmd/devtool catalog`，核对导出的产品 ID、传输和功能声明。新增产品或修改描述时同步 [catalog 黄金文件](../cmd/devtool/testdata/catalog.golden.json)，并运行 [catalog 测试](../cmd/devtool/catalog_test.go)。
2. 运行 `task test` 和 `npm --prefix frontend run check`。后端可参照 [产品识别测试](../core/identify_test.go) 用 fake 传输覆盖 `HELLO`、候选重叠和身份匹配。前端可参照 [页面注册测试](../frontend/tests/pageRegistry.test.ts) 核对页面顺序、产品范围与能力门控。
3. 运行 `task build` 验证绑定生成和生产构建。真机验收再分别确认实际端口枚举及权限、协议协商、重连前后的身份、配置回执和固件升级。

连接与事件流见 [工程架构](architecture.md)，依赖和打包命令见 [README](../README.md)。
