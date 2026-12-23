# DeviceTool

DeviceTool 是面向嵌入式研发、产测和现场维护的设备工具，提供桌面工作台 `devicetool-desktop` 和命令行工具 `devtool`。两者共享 Go 传输、协议和产品注册代码，可按设备能力进行诊断、配置和固件升级。Go 模块为 `devicetool`，桌面端使用 Wails v3.1.0，前端使用 Svelte 5、TypeScript 和 Vite。版本以 [go.mod](go.mod) 和 [frontend/package.json](frontend/package.json) 为准。

## 支持的产品

| 产品 | 维护链路 | 功能 |
| --- | --- | --- |
| SLAM（`slam`） | 原生 USB，FWUP 和 DBG1 使用独立接口 | MCUboot 固件升级、产测、管理员操作，以及 App 电源遥测、配置、日志和寄存器读取 |
| USBHost（`usbhost`） | 串口，FWUP、DBG1 和 RTCM 共用链路，支持自动匹配波特率 | MCUboot 固件升级、产测、双槽查询，以及 App 链路统计、配置、日志和 RTCM 监视与录制 |
| ExtSpeaker（`extspeaker`） | USB 转串口，App 维护使用 DBG1，升级使用 ESP ROM 串口烧录 | 扬声器状态和控制、蓝牙扫描与配对、音量、产测产品信息（SN/PN/硬件版本，写一次到 `fctry`）、8 MB 烧录（纯 app 自动清空 `otadata`）、调试遥测、配置和寄存器读取 |

桌面端根据当前产品、运行模式和固件能力位决定可用操作。`devtool catalog` 导出两个入口共同注册的产品描述，`devtool --help` 列出 CLI 命令。

## 目录

| 路径 | 职责 |
| --- | --- |
| [`core/`](core/) | 设备发现与连接、传输、分帧、FWUP / DBG1 协议与会话、产品注册表、波特率匹配、RTCM、镜像和烧录 |
| [`app/`](app/) | Wails 服务、状态快照、日志、心跳、重连和多阶段升级编排 |
| [`products/`](products/) | 产品描述和专用协议扩展，`builtin` 将随程序提供的产品注册到两个入口 |
| [`cmd/devtool/`](cmd/devtool/) · [`cmd/devicetool-desktop/`](cmd/devicetool-desktop/) | 命令行和桌面端入口 |
| [`frontend/src/`](frontend/src/) · [`frontend/bindings/`](frontend/bindings/) | Svelte 桌面外壳、共享页面、产品组件以及生成的 Wails 绑定 |
| [`Taskfile.yml`](Taskfile.yml) · [`packaging/`](packaging/) | 构建、测试和便携包任务，发行包使用说明与 Linux 设备访问规则 |
| [`docs/`](docs/) | 工程文档、架构说明与阶段记录 |

## 本地开发

- 使用 `go.mod` 声明的 Go 1.27.4 工具链，以及与模块一致的 `wails3` v3.1.0。可用 `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0` 安装 CLI，确保它在 `PATH` 中。
- 使用 Node.js 24 和 npm，可满足锁定的 Vite 插件与 `node --test` 直接运行 TypeScript 测试的要求。前端依赖以 `frontend/package-lock.json` 为准。
- 下列命令使用 Task v3。也可通过 `wails3 task <任务名>` 执行同名任务。
- 原生 USB 依赖 cgo、可用的 C 编译器、`pkg-config` 和可匹配目标架构的 libusb 1.0 开发文件。Linux 默认桌面构建还需要 GTK 4、WebKitGTK 6.0 及其系统开发依赖，包括 X11、libsoup 3 和 GLib/GIO。启动桌面程序需要图形会话。

在仓库根目录执行。`task build` 先生成 TypeScript bindings，再执行 `npm ci` 和 Vite 生产构建，最后用 `production` 构建标签将 `frontend/dist/` 嵌入桌面程序。

```sh
task build
go build -o bin/devtool ./cmd/devtool
task test
npm --prefix frontend run check
```

`task test` 执行 `go test ./...` 和 `npm --prefix frontend test`。提交前运行 `task check`，它与 CI 使用相同的格式、静态分析、竞态和前端检查；修改 Go 服务接口后再运行 `task check:bindings`。门禁说明见 [`docs/quality-gates.md`](docs/quality-gates.md)。如只运行检查而跳过桌面构建，先执行 `npm --prefix frontend ci --no-audit --no-fund` 安装前端依赖。只需重新生成绑定时执行 `task bindings`。开发构建通过 `frontend/assets.go` 从运行目录下的 `frontend/dist/` 读取资源。

可用 CLI 内建模拟 Boot 设备验证协议流程，无需连接真机。

```sh
./bin/devtool catalog
./bin/devtool hello --transport fake
```

## 跨平台打包

在 Linux 主机的仓库根目录运行以下任务。

| 任务 | 目标及额外依赖 | 产物 |
| --- | --- | --- |
| `task package:linux` | 本机架构，使用系统开发库、`tar` 和 `sha256sum`。目标机提供兼容的系统运行库 | `dist/devicetool-<版本>-linux-<架构>.tar.gz` |
| `task package:windows` | Windows amd64。使用 `uv` 启动固定版本 `ziglang==0.15.2` 进行 cgo 交叉编译，并使用 `curl`、`pkg-config`、`bsdtar`、`tar` 和 `sha256sum`。脚本下载、校验并缓存 libusb 1.0.30 发行资产 | `dist/devicetool-<版本>-windows-amd64.zip` |

归档文件名使用 [`VERSION`](VERSION) 中的版本。两个归档均包含桌面端、`devtool`、`rtkcon`、`catalog.json`、`VERSION` 和 `SHA256SUMS`，归档旁另有 `.sha256` 校验文件。Linux 包附带 udev 规则。Windows 包静态链接 libusb，不需要 `libusb-1.0.dll`，并附带 libusb 源码和许可证。安装、权限和校验命令见 [便携包使用说明](packaging/README.md)。

在 Windows 原生编译时，使用与目标架构匹配的 cgo C 工具链和 libusb 开发文件，确认 `pkg-config` 能定位头文件与导入库。在具备这些依赖的 PowerShell 中执行以下命令。

```powershell
$env:CGO_ENABLED = '1'
task bindings
npm --prefix frontend ci --no-audit --no-fund
npm --prefix frontend run build
go build -tags production -ldflags "-X main.version=$(Get-Content VERSION) -H windowsgui" -o bin/devicetool-desktop.exe ./cmd/devicetool-desktop
go build -o bin/devtool.exe ./cmd/devtool
go build -o bin/rtkcon.exe ./cmd/rtkcon
```

若使用动态库链接，运行时须将 `libusb-1.0.dll` 放在可执行文件同目录。`task package:windows` 生成的便携包采用静态链接，不需要该文件。桌面端需要 WebView2 Evergreen Runtime，SLAM 的原生 USB 接口需要 WinUSB。仓库的两个便携包任务都由 `packaging/package.sh` 在 Linux 主机执行。

## 文档

- [系统架构与关键数据流](docs/architecture.md)
- [新增产品插件指南](docs/product-plugin-guide.md)
- [界面与交互设计稿](docs/ui_design.md)
- [阶段记录与验收索引](docs/notes.md)
- [便携包使用说明](packaging/README.md)
