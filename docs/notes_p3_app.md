# DeviceTool P3 桌面外壳交接

## 构建与使用

在 DeviceTool 根目录运行 `wails3 build` 或 `task build`，两者都执行 `Taskfile.yml` 的 `build` 任务。构建先生成 TypeScript bindings，再按 `frontend/package-lock.json` 安装前端依赖、构建 Vite 资源，最后将资源嵌入 `bin/devicetool-desktop`。Go CLI 入口仍为 `./cmd/devtool`。

左栏扫描 SLAM USB 与本机串口。打开串口需要用户选择连接，或者明确选择捕获 Boot 窗口。桌面端每次管理一条活动连接。重新扫描可保留已有连接，也会显示能够枚举到的部分结果及错误。仅当前产品声明的页面可见，模式不匹配的页签提供切换入口。切换要求设备能够执行 `REBOOT`，且具备用于重连核对的设备序列号。

设备信息页读取 `DEVICE_INFO` 与可用的 `PRODUCT_CONFIG_GET`。固件页通过 core 解析 MCUboot 兼容性信息、检查容量和产品配置，并调用 `Connection.Install`。跨复位后通过 `ExpectedDeviceSerial` 核对原设备。App 下显式连接后自动订阅设备日志，暂停只冻结界面，导出包含仍保留的最新日志。面板报告订阅丢弃和本地日志保留上限导致的淘汰。

## 升级核对

升级前在 `os.UserConfigDir()/DeviceTool/upgrade/` 保存按产品与序列号索引的核对记录。COMMIT 无应答时，断开旧会话并保留核对记录，重新启动桌面端后连接原设备仍会阻止写入。核对时，Boot 有 `SLOT_INFO` 则先检查 Secondary，App 则读取当前运行版本。若确认无待交换的镜像且 App 仍运行旧版本，可重试。没有确认应答且升级前后版本号相同的镜像，无法仅凭 `DEVICE_INFO` 解除阻断。

在 App 版本无法区分同版本重装结果，或本地核对记录无法读取时，可独立核对实际设备状态。保持原设备连接，在固件升级页选择“清除核对记录”，输入同一个设备序列号，再确认解除阻断。DeviceTool 记录 WARN 日志，标明设备和手动解除操作。

## 后续页面与缺失接口

- 槽信息、产测配置、管理员、Debug 与 RTCM 页面保留能力提示与切换引导。产线连续扫码暂不实现。
- SLAM 的产品描述未声明 `SLOT_INFO`，当前可通过 App 目标版本核对升级。支持无待交换判定和同版本升级自动核对需要固件提供可查询的镜像状态或运行镜像标识。
- `core.Connection` 可订阅异步升级进度，但没有同步 COMMIT 边界回调。桌面端收到阶段事件后关闭取消按钮，以 `Install` 的返回值判定是否需要核对。
- 管理员挑战、签名认证与擦除已在 session 层实现，后续需由 core 门面暴露。RTCM 启停、清零与原始流录制需要数据入口或生命周期包装。
- 完整 Debug 日志页的过滤、关键字、设备 uptime 与固件丢弃计数尚未接入。固件丢弃计数来自遥测 TLV `0x40`。当前日志面板订阅日志，保持遥测关闭。
- 真机 USB/RS232、实际复位重连、真实镜像写入与非 Linux 打包留待实机验证。
