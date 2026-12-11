# DeviceTool P3 Go core 交接

> 本文记录 SLAM 与 USBHost 的 P3 实现。现行分层、产品扩展与 ExtSpeaker 接入见 [工程架构](architecture.md) 和 [产品插件指南](product-plugin-guide.md)。

实现依据为 [USBHost 维护与上位机设计 §4–5](../../USBHost/docs/design/maintenance_and_host_tool.md)、[P2 固件线上约定](../../USBHost/docs/notes_p2.md)、[DBG1 实现](../../USBHost/Vendor/HC32/Main/debug_link.cpp)、[维护任务](../../USBHost/Vendor/HC32/Main/maintenance.cpp) 和 [配置定义](../../USBHost/App/Bridge/Settings.h)。DeviceTool 使用 Go 标准库和已有传输依赖，系统 USB 仍通过 gousb/libusb。

## 模块

- [core/rtcm](../core/rtcm/rtcm.go) 按 0xD3、10 位长度和 CRC24Q 解析任意分片。将 `Monitor.Feed` 接到 `framing.Options.OnBypass` 或 `session.Options.OnBypass` 可跨维护帧还原 RTCM。快照按 12 位消息类型报告累计帧数、累计帧字节数和 Hz。速率按最近五个一秒桶计算，含当前秒，空闲五秒后归零。已知流结束或线路空闲时可用 `Flush` 从截断候选后恢复完整帧。
- [products](../products) 注册产品的传输、状态来源和身份规则。`Descriptor.VisibleFeatures` 将运行模式与 FWUP、DBG1 两套 capability 分别匹配。SLAM 由 USB PID 判定状态，身份为 USB 序列号。USBHost 由 FWUP HELLO 判定状态，身份为 PRODUCT_CONFIG_GET 的产品序列号。USBHost 的槽信息需 Boot 与 FWUP bit 6，现行寄存器子页由 SLAM 和 ExtSpeaker 声明。
- [core/image](../core/image/mcuboot.go) 的 `image.Parse` 从 MCUboot 头取版本，从保护 TLV `0x00A0` 取硬件 ID、板卡 ID 和板卡版本。返回 `Bytes` 和 FWUP BEGIN 的 `Meta`。CLI `install` 与 GUI 门面复用解析器，签名校验由 Boot 执行。
- [core/session](../core/session/session.go) 提供 `Options.PassiveReceive` 和 `SetPassiveReceive(ctx, enabled)`，默认关闭。空闲和在途请求共用同一个传输读者、分帧器与旁路回调。请求入队后中断空闲读，保留已读字节与分片状态。应答前后同一批数据中的 DBG1 事件均分发。空闲读取失败会通知 `OnReceiveError` 并停用被动模式，`OnPassiveReceiveChanged` 同时报告新状态和失败原因。Boot 窗口探测在处理读错误前解析该次读到的字节。回调在会话 goroutine 中执行，应快速返回，避免同步调用当前会话。
- [USBHost DBG1 扩展](../products/usbhost/debug.go) 支持 CLEAR_STATS、DRIVER_LIST、REPROBE 及 capability bits 6–8。DRIVER_LIST 的索引用 `EncodeDriverList`，成功体用 `DecodeDriverInfo`。清零、重探测按有副作用的命令处理，超时后由用户确认是否再次操作。产品标签表解码 USB 端口、USB 波特率探测和转发计数，未知字段保留原始字节。`DebugConfigDefinitions`、`DebugConfigChoices` 和 `EncodeDebugConfigSet` 提供静态定义、枚举或驱动位及写入校验，桌面端的当前值来自 CONFIG_LIST。`DecodeConfigSetResult` 读取已存值及附加 TLV，`BaudWarningUSBExceedsUART` 表示持续 USB 输入可能使转发缓冲区溢出。显示 `0x65` 可看到累计 overflow 次数，`uart.baud` 复位后生效。
- [core/baud](../core/baud/match.go) 先在最近验证的 App 波特率上发送一次 FWUP HELLO，无记录时使用 115200。快速探测未命中时，按候选顺序逐档被动监听 1.2 s，接受 CRC 正确的 RTCM3 或维护帧。全轮被动阶段无数据后按同一顺序逐档发送 FWUP HELLO。每次主动探测的发送和接收共用 150 ms 截止时间。候选为最近验证的 App 波特率、115200、230400、57600、38400、19200、9600，自动去重。打开真实串口和切换波特率时清理输入缓冲，fake 支持相同清理行为。单档切换或 I/O 失败会通过可选的 `OnAttemptError` 报告，随后继续探测。传输关闭或上下文取消会中止。全部候选失败时，可用 `errors.Is(err, baud.ErrNoMatch)` 判断并展示固定 115200 Boot Recovery 入口。探测期间的字节用于识别速率，RTCM 监视从连接会话开始。

## FWUP 失步恢复

可重试的命令在传输超时后重发同一帧，利用固件的上一请求缓存。COMMIT、REBOOT、FACTORY_ERASE、PRODUCT_CONFIG_SET、ADMIN_CHALLENGE 和 ADMIN_AUTH 每次调用只尝试发送一次。COMMIT 发出后若应答无法确认，`Connection.Install` 透传可用 `errors.Is(err, session.ErrCommitOutcomeUnknown)` 匹配的错误。core 随即丢弃旧会话，安装和关闭都跳过 ABORT。app 层应按原设备身份重连，根据运行模式用 SLOT_INFO 或 DEVICE_INFO 核对镜像和版本，再决定后续操作。

SLAM 和 USBHost Boot 的 FWUP 在会话未激活或完成时，返回 INVALID_STATE 且不推进序号。活动会话内部拒绝命令时，同一状态码可能已消耗序号。core 收到 BAD_SEQUENCE 或 INVALID_STATE 后用当前序号尝试 ABORT，遇到 BAD_SEQUENCE 再试下一序号，然后发送 HELLO(0)。只读查询最多重试一次。安装的 BEGIN、DATA 或 END 失步时最多从 BEGIN 和偏移 0 重来一次，新会话会重新上报初始化和擦除进度。

普通安装失败或调用方取消后，core 使用独立的 1 s 期限尽力清理并保留原安装错误。`Connection.Close()` 停止订阅并立即取消 FWUP 在途请求。若安装的 ABORT 已在执行，也会被取消，后续清理由同一工作 goroutine 在 Close 的同一个 1 s 期限内接管。随后等待读写退出并释放传输。DBG1 响应只丢弃旧序号，当前响应的命令不匹配或收到未来序号均返回协议错误。

## Wails 绑定入口

包路径为 `devicetool/core`。Wails service 持有 `*core.Client` 和活动的 `*core.Connection`，由 Go 消费订阅并转发事件给前端。测试和其他宿主可用 `core.New(backend, store)` 注入设备枚举、打开及波特率记录。

| 目的 | Go 接口 |
| --- | --- |
| 创建客户端并发现设备 | `core.NewLocal()`、`Client.Discover(ctx)`。发现结果可能随错误一起返回，展示已枚举部分 |
| 连接及核对身份 | `Client.Connect(ctx, candidate, options)`，`Connection.Device()` 读取连接时快照。USBHost 端口由用户选择，`BaudRate=0` 自动匹配，也可手工指定。连接 App 时自动协商 DBG1，SLAM 另开 USB 接口 1，USBHost 共用串口。调试协商失败记录到 `DebugError`，已连接的 FWUP 仍可使用 |
| 页面与命令 | `Device.VisibleFeatures()`、`Connection.DeviceInfo(ctx)`、`ProductConfig(ctx)`、`Provision(ctx, config)`、`SlotInfo(ctx)`、`RequestDBG1(ctx, cmd, payload)` 和 `RTCMStats()` |
| 接收实时事件和升级进度 | `Connection.Subscribe(ctx, capacity)` 返回 `Subscription.Events`。先订阅再发 STREAM_SET 或 Install。订阅容量缺省为 32，队列满时丢弃新事件并累加 `Dropped()`，事件数据按只读使用。通过 `PassiveReceive()` 获取当前状态，`SetPassiveReceive(ctx, enabled)` 切换或在空闲读失败后恢复。状态变化事件以 `Event.PassiveReceive` 报告，故障时同一事件附带 `ReceiveError` |
| 安装与关闭 | `Connection.Install(ctx, imageBytes)` 从 Boot 执行 FWUP 安装并发布进度，结果以返回值为准。`Connection.Close()` 取消在途操作并在 1 s 期限内尽力清理 FWUP。已有设备操作在途时，新设备操作返回 `core.ErrBusy` |

本地保存路径为 `os.UserConfigDir()/DeviceTool/rs232-baud.json`。按转接器 USB 序列号和设备产品序列号查找，已知两项时使用精确匹配。尚不知道目标设备序列号时，用转接器的最近记录作为首选，继续以帧校验和身份核对为准。发现不到转接器 USB 序列号时仍可按已知的产品序列号查找。自动匹配后只保存已连通的 App 波特率。记录读写错误通过 `Device.BaudCacheError` 提供。

USBHost 从 App 升级时，保存当前产品序列号并调用 `Reboot(ctx, fwup.RebootRecovery)`。关闭 App 连接，在同一串口以 `BaudRate: 115200` 和 `ExpectedDeviceSerial` 连接 Boot，再用 `Install`。若常规连接失败并准备重新上电，使用独立的带期限 context 和 `CatchBootWindow: true`，以 25 ms 间隔捕获 Boot。安装并复位后，关闭旧连接，按自动匹配或原 App 波特率重连，继续设置 `ExpectedDeviceSerial`。SLAM 在重枚举后按同一 USB 序列号选择新地址。前端根据连接和安装返回值更新流程状态。

## 验证与未决事项

- `gofmt -l .` 无输出，`go vet ./...` 通过。
- `go test -race -count=1 ./...` 通过。
- fake 测试覆盖分片和坏 CRC、RTCM 与维护帧混流、空闲读取消时保留字节、同批应答后仍分发事件、USBHost TLV 和配置警告、波特率候选顺序与身份键、镜像边界校验、SLAM 接口路由、升级进度与会话互斥。
- 评审回归用例注入了 BEGIN、DATA、END 应答丢失及 BAD_SEQUENCE，并验证重新协商和从偏移 0 重传、重新 HELLO 失败后仍尝试清理、COMMIT 明确失败和安装取消时的 ABORT。fake 还验证了关闭前清理、被动读恢复、串口开档清缓冲、失败候选跳过、150 ms 共用截止时间和 Boot 读取同时返回数据与错误。
- 回归测试覆盖 COMMIT 无应答时只发一次且不发 ABORT、安装与 Close 共用截止时间、两种 INVALID_STATE 序号恢复行为，以及 DBG1 旧序号与协议错误。
- `Close()` 的 1 s 上界适用于 FWUP 协议清理。实际返回还可能等待正在执行的底层调用退出、独立 DBG1 会话停止和传输释放。常规串口读的默认时间片是 50 ms。`go.bug.st/serial.Port.Write` 是同步调用，context 无法中断阻塞在驱动内的单次 Write，此时 `Close()` 无固定墙钟上界。
- 真机 USB/RS232、实际复位切波特率、长时间 RTCM 流与 Windows WinUSB/libusb 打包待验证。RS232 任意自定义波特率只有已记录时才进入自动候选，否则使用手工输入。转接器缺少 USB 序列号、目标身份也未知时，首次自动匹配按默认候选运行。
- 后续 Wails 负责端口和镜像选择、串行调用、事件转发、跨复位重连、管理员流程与界面呈现。管理员页面的显隐能力已建模。
