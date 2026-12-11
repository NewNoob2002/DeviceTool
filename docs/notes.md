# DeviceTool P0 实现说明与备忘录

## 文档索引

- [项目说明与构建命令](../README.md)
- [当前工程架构](architecture.md)与[产品插件指南](product-plugin-guide.md)，覆盖 SLAM、USBHost 和 ExtSpeaker。
- [P3 Go core 交接](notes_p3_core.md)与[P3 桌面外壳交接](notes_p3_app.md)。
- [P4 打包与验收](notes_p4.md)与[便携包使用说明](../packaging/README.md)。
- [P3 界面与交互设计稿](ui_design.md)。

下文保留 P0、P1 与后续产测记录中的阶段性实现和验证结论。当前接口和构建方式请查阅上方的项目说明与工程架构。

设计依据：`/home/gtc/Desktop/workspace/HC32_PROJ/USBHost/docs/design/maintenance_and_host_tool.md`（第 5、6 节）  
协议权威来源：`/home/gtc/Desktop/workspace/HC32_PROJ/HC32F460xE_MCUBoot_SLAM`（`PROTOCOL_V1.md`、`DEBUG_LINK_V1.md`、`components/fw_update`、`Tests/Protocol/golden_vectors.csv`、`Tools/updater`）

---

## 1. 实现内容

已在 `/home/gtc/Desktop/workspace/HC32_PROJ/DeviceTool` 新建独立 Git 仓库与 Go Module（`devicetool`），完成 P0 阶段以下模块：

1. **`core/framing`**（`core/framing/framing.go`、`framing_test.go`）
   - 实现 `FWUP`（最大载荷 512 B）与 `DBG1`（最大载荷 256 B）共用 16 B 帧头 + N B 载荷 + 4 B CRC-32/ISO-HDLC 帧尾的流式分帧器 `Parser`。
   - 支持按魔数、包头结构（载荷长度上限、reserved=0、合法 flags）与 CRC-32 校验重新对齐。
   - 帧外噪声、RTCM/NMEA 等旁路数据、截断帧残余与 CRC 错误被跳过的数据均通过 `OnBypass` 回调输出；支持 `Flush()` 挽救被长伪造帧头遮蔽的后续完整帧。
2. **`core/protocol/fwup`**（`core/protocol/fwup/fwup.go`、`fwup_test.go`、`testdata/golden_vectors.csv`）
   - 完整实现 Protocol V1 帧编解码与状态机状态码（`OK`..`INTERNAL_ERROR`、`AdvancesSequence` 语义）。
   - 实现 `HELLO`、`DEVICE_INFO`、`PRODUCT_CONFIG_GET`/`SET`、`REBOOT`、`SLOT_INFO`（`0x06`）、`BEGIN`、`DATA`、`END`、`COMMIT`、`ABORT`、`ADMIN_CHALLENGE`/`AUTH`/`FACTORY_ERASE` 相关常量与载荷编解码。
   - 复制 SLAM `Tests/Protocol/golden_vectors.csv` 至 `testdata/golden_vectors.csv` 并注明来源，19 条黄金向量全部通过编解码与流式分帧往返校验。
3. **`core/protocol/dbg1`**（`core/protocol/dbg1/dbg1.go`、`dbg1_test.go`）
   - 完整实现 Debug Link V1 帧编解码（魔数 `DBG1`、版本 `1.0`、最大载荷 256 B、请求/响应/错误/事件标志、幂等性判断）。
   - 实现 `HelloInfo`、`StreamSet`、`ConfigPage`/`ConfigEntry` 分页与范围校验、`Unlock`、`RegRead`、`Reboot`、`Event`（`EVT_TELEMETRY`/`EVT_LOG`）及遥测 TLV 解码（`0x01`..`0x51`，未知 tag 保留原始字节）。
4. **`core/transport`**
   - `core/transport/transport.go`：定义 `Transport` 与可选 `BaudController` 接口及设备元数据 `Info`。
   - `core/transport/fake`：可脚本化内存传输（支持预设分片、延时、错误注入与动态 `Responder` 回调）。
   - `core/transport/serial`：基于 `go.bug.st/serial` 实现串口读写、上下文超时切片轮询与运行时 `SetBaudRate`。
   - `core/transport/usb`：基于 `github.com/google/gousb`（libusb-1.0）实现 VID `0xCAFE` 设备枚举与打开，支持 Boot PID `0x0001` 与 App PID `0x0002..0x00FF`，接口 0 = FWUP，接口 1 = DBG1，支持 OUT max-packet 对齐 ZLP 补发及 IN 包长对齐缓冲防溢出。
5. **`core/session`**（`core/session/session.go`、`fwup_client.go`、`session_test.go`）
   - 每台设备对应一个专属工作 goroutine，串行执行全部请求，统一管理 FWUP/DBG1 sequence、重试（最多 3 次，幂等重发完全一致帧字节）与异步 DBG1 事件/旁路字节分流。
   - 实现串口超时公式 `SerialTimeout(frameBytes, baudRate, processing) = 帧字节 × 10 / 波特率 + 处理时间`，单次交互按 `txBytes + expectedRxBytes` 计算线传输时间并叠加命令处理时间（`BEGIN` 4s、`END` 3s、`SLOT_INFO` 3s，普通命令默认 200ms）。
   - 提供 `Hello`、`DeviceInfo`、`ProductConfigGet`/`Set`、`SlotInfo`、`Reboot`、`Abort`、`Install` 及 `RequestDBG1`。
6. **`cmd/devtool`**（`cmd/devtool/main.go`、`fake_device.go`、`main_test.go`，当前镜像解析见 [`core/image/mcuboot.go`](../core/image/mcuboot.go)）
   - CLI 支持 `hello`、`info`、`install`，支持 `--transport usb|serial|fake`。
   - `install` 支持解析带保护兼容性 TLV（`0x00A0`）的 MCUboot 镜像，并在 `--transport fake` 下通过内建模拟 Boot Recovery 设备完整测通。

---

## 2. 假设与未决问题

1. **`PRODUCT_CONFIG_GET/SET` 文档与源码差异**
   - `PROTOCOL_V1.md` 命令表未列出 `0x03`/`0x04`，但能力位 3 提及该功能，且 `protocol.h`/`manager.c` 与 `Tools/updater/src/lib.rs` 均已实装（format version = 3，6 字节头 + serial + hardware_version）。本实现以 SLAM 源码为准。
2. **`SLOT_INFO`（`0x06`）状态**
   - 依据 `maintenance_and_host_tool.md` §3.3 与 §7 已确认决定，协议版本保持 `1.0`，由 capability bit 6 表示支持；固件侧将在 P1 实现，目前仅在 `fwup` 与 `session` 完成上位机侧编解码和接口预留，尚未经真实固件向量验证。
3. **串口超时中的“帧字节”定义**
   - `SerialTimeout(frameBytes, baudRate, processing)` 按 `frameBytes × 10 / baudRate + processing` 计算；一次请求-应答往返同时占用 TX 与 RX 时间，因此 `ComputeTimeout` 传入 `txBytes + expectedRxBytes`。该保守值可避免半双工串口在长响应帧时误超时，后续可根据 P1/P2 实测调整各命令处理时间裕量。
4. **空闲态被动旁路读取（RTCM / DBG1 事件流）**
   - P0 中 `Session` 的 `tr.Recv` 仅在请求在途期间主动读取，避免空闲后台读消费 `fake.Transport` 预设步骤或与未启动的串口超时切片竞争。P2 接入 `core/rtcm` 持续监视与 DBG1 主动流式遥测时，需为 `Session` 增加可切换的空闲被动接收模式（收到新请求时中断空闲读）。
5. **`gousb` Windows 交叉编译与 WinUSB 打包**
   - `maintenance_and_host_tool.md` 第 5 节指出的 `gousb` + `libusb` 在 Windows 上交叉编译与分发风险，本次仅在 Linux x86_64 环境下验证编译与链接（`libusb-1.0`），Windows 交叉编译工具链与 WinUSB 实测尚未进行。
6. **USB 接口字符串在 Windows 单接口设备下的行为**
   - 参照 SLAM `Tools/updater/src/nusb_transport.rs` 的注释，`InterfaceStringMatches` 在接口字符串缺失时仅在 Windows + 接口 0 放行；该行为尚未在 Windows 真机上实测确认。

---

## 3. 测试结果

在 `/home/gtc/Desktop/workspace/HC32_PROJ/DeviceTool` 下执行（未连接任何真实硬件）：

- `gofmt -l .`：无格式问题。
- `go vet ./...`：通过，0 警告/错误。
- `go test -race ./...`：全部通过（9 个包，共 23 个测试用例）：
  - `core/framing`：流式逐字节分片/粘包、RTCM/NMEA 旁路分流、截断帧、非法包头与 CRC 错误重对齐、`Flush` 挽救、协议过滤。
  - `core/protocol/fwup`：SLAM `golden_vectors.csv` 全部 19 条向量编解码 + 分帧往返、类型化载荷编解码、错误状态与 sequence 递增语义。
  - `core/protocol/dbg1`：黄金 `HELLO` 帧、配置分页解码、事件帧、`DecodeTLVs`（含未知 tag 保留）、非法参数校验。
  - `core/transport/fake`：脚本分片、动态应答、超时与关闭行为。
  - `core/transport/serial`：基于 mock `serial.Port` 验证读写、波特率切换与上下文超时。
  - `core/transport/usb`：PID 模式映射、接口字符串匹配、多设备/序列号筛选逻辑（纯单元测试，未访问真机）。
  - `core/session`：串口超时公式验证、fake 传输下混入噪声字节 + 截断帧 + CRC 损坏重试、完整多片镜像 `Install` 流程、DBG1 异步事件与并发请求串行化。
  - `cmd/devtool`：`hello`、`info`、`install` 在 `--transport fake` 下端到端通过。
- `go build -o /dev/null ./cmd/devtool`：可执行文件编译通过。

---

## 4. 未完成项

1. **SLAM 真机联调与验收**（按 P0 任务要求本次不连接或操作真实硬件）：需在接入真机后验证 USB 枚举、接口认领、ZLP 收发、`hello`/`info` 与真实镜像 `install`。
2. **Windows 交叉编译与 libusb 打包验证**：需确认 Windows amd64 交叉编译 `gousb` 与 WinUSB 驱动兼容性。
3. **管理员命令与恢复流程 CLI**：`ADMIN_CHALLENGE` / `ADMIN_AUTH` / `FACTORY_ERASE`、`PRODUCT_CONFIG_SET`、`wait` 重枚举轮询尚未加入 `cmd/devtool`（`REBOOT` 已于 P0 末尾加入，`SLOT_INFO` 与 `hello --catch-window` 已于 P1 加入）。
4. **后续阶段模块**（本次范围外）：`core/rtcm`、串口波特率自动匹配（设计 §4.3）、`core/product` 产品描述文件、Wails v3 `app/` 与 `frontend/`（P3）。

---

## 5. P1 补充实现与验证（USBHost 串口支持）

设计依据：`/home/gtc/Desktop/workspace/HC32_PROJ/USBHost/docs/design/maintenance_and_host_tool.md`（第 3.2、3.3、4.3、6 节）

1. **实现内容**
   - `core/protocol/fwup/fwup.go`：新增 `EncodeSlotRecord` / `EncodeSlotInfoResponse`，配合既有的 `DecodeSlotInfoResponse` 支持完整的 64 字节双槽响应编码与测试。
   - `core/session/session.go`、`core/session/fwup_client.go`：新增 `Session.CatchBootWindow(ctx, probeInterval)`，在串口支持 `BaudController` 时自动切换至 Boot 固定波特率 `115200`，按 `25 ms` 间隔持续发送 `sequence=0` 的 `HELLO` 帧并忽略噪声与非 Boot 应答，直到捕获 Boot 300 ms 监听窗口应答或总超时；`Session.SlotInfo` 沿用 `DefaultSlotInfoTimeout = 3s` 与串口公式 `帧字节 × 10 / 波特率 + 处理时间`。
   - `cmd/devtool/main.go`、`cmd/devtool/fake_device.go`：
     - `devtool slot-info`：Boot 专用子命令（单次请求超时 3 s），输出 Primary/Secondary 的 `state`、`valid_flags`、`swap_magic`、`image_ok`、`copy_done`、`version`、`image_size`、`hdr_prot_tlv` 与 `hash` 前 4 字节。
     - `devtool hello --catch-window`：提示用户重新上电/复位并以 `115200` 持续探测直到 Boot 窗口应答（受 `--timeout` 总超时控制）。
     - `fake_device.go` 补充 `CmdSlotInfo` 响应支持。
2. **假设与未决问题**
   - `hello --catch-window` 要求应答必须具备 Boot Recovery 能力位（`IsBootRecovery()`），避免复位前旧版 App 在同一串口上误应答导致提前退出监听；该行为基于设计 §3.4 状态判别规则，尚未在真机上联调确认。
   - `devtool slot-info` 会先经 `Session.Hello` 协商能力位 6 再发送 `SLOT_INFO`（处理超时 3 s + 线传输耗时约 9 ms @ 115200），因此 CLI 默认总超时保持 15 s 以避免包含重连与二次签名校验时过早截断。
3. **测试结果（未连接真实硬件）**
   - `gofmt -l .`：无输出（全部格式合规）。
   - `go vet ./...`：通过。
   - `go test -race ./...`：全部通过（9 个包，共 26 个测试用例，新增 `TestSessionSlotInfoAndAppRejection`、`TestSessionCatchBootWindow`、`TestCLISerialTransportCatchWindowAndSlotInfo` 及 `fake` 下 `slot-info`/`hello --catch-window` 端到端测试）。
   - `go build -o /dev/null ./cmd/devtool`：编译通过。

## provision（2026-12-03）

- `devtool provision --device-serial <sn> --hw-version <ver> [--app-pid 0002]`：工厂工序，烧 Boot 后、装 App 前写入一次性产品配置（PRODUCT_CONFIG_SET 0x04）。
- 主机侧先校验格式；设备已配置且值一致时输出 `already provisioned` 并返回成功，值不同则报错（Boot 只允许写一次）。
- USBHost 板（Release Boot、UART）实测：写入、重跑、冲突、复位后保持、无 `--skip-provision-check` 安装均通过。
