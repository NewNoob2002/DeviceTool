# DeviceTool P4 打包与验收

验收来源为 [USBHost 维护与上位机设计 §6](../../USBHost/docs/design/maintenance_and_host_tool.md#6-阶段与验收)。本轮完成打包和离线验证，真机回归记为 `NOT_RUN`。

## 产物

`VERSION` 取 `0.1.0` 作为首个便携包版本。产物写入 Git 忽略的 `dist/`。

- `devicetool-0.1.0-windows-amd64.zip` 包含 `devicetool-desktop.exe`、`devtool.exe`、libusb 1.0.30 DLL 及对应源码和许可证。
- `devicetool-0.1.0-linux-amd64.tar.gz` 包含 `devicetool-desktop`、`devtool` 和 `70-devicetool.rules`。
- 两包均包含 `catalog.json`、`VERSION`、[README](../packaging/README.md) 和 `SHA256SUMS`，归档旁各有一个 `.sha256` 文件。构建按明确列出的文件打包，签名私钥不进入归档。

## 构建方法

在 DeviceTool 根目录运行以下命令。已有独立 Task 命令时，可对应运行 `task package:windows` 和 `task package:linux`。

```sh
wails3 task package:windows
wails3 task package:linux
```

两个任务共用 Wails bindings 和 Vite 生产构建。Windows 用 `uv` 运行固定版本 `ziglang==0.15.2`，通过 `x86_64-windows-gnu` 编译 amd64 cgo。`pkg-config` 定位目标 libusb 导入库。脚本下载上游 libusb 1.0.30 Windows 二进制和对应源码，核对固定的 SHA-256 后缓存到 `dist/.cache/`。本机已有 Go、Node.js、Wails、uv、curl、pkg-config 和 bsdtar，未安装系统级交叉编译器。Windows 桌面端运行需要 WebView2 Evergreen Runtime，SLAM 的 USB 接口需要 WinUSB。

Linux 在本机构建并动态链接系统库。Linux udev 规则对 SLAM 原生 USB（`cafe:0001` 和 `cafe:0002`–`cafe:00ff`）授予本地活动席位访问权限，USBHost 的 FWUP 走串口。规则覆盖固件列出的 CH34x（`1a86:7522/7523/5523/e523`、`4348:5523`）、WCH CH343/CH9102（`1a86:55d3/55d4`）和绑定 `cdc_acm` 驱动的 tty。ID 来源为 `core/product/catalog.json`、SLAM `Config/Product/ProductIdentity.env`、USBHost `External/cherryusb/class/serial/usbh_ch34x.c` 和 `Vendor/HC32/Ports/cherryusb/usbh_ch9102.c`。

## 校验方法和结果

在 `dist/` 可运行以下命令。解包后进入相应包目录，再运行 `sha256sum -c SHA256SUMS`。

```sh
sha256sum -c devicetool-0.1.0-windows-amd64.zip.sha256
sha256sum -c devicetool-0.1.0-linux-amd64.tar.gz.sha256
unzip -t devicetool-0.1.0-windows-amd64.zip
tar -tzf devicetool-0.1.0-linux-amd64.tar.gz
```

- **Windows PASS**。交叉构建及紧接着重构建均成功。`file` 和 `llvm-objdump -p` 确认两个 EXE 为 x86-64 PE32+，桌面端为 GUI、CLI 为控制台，均导入包内的 amd64 `libusb-1.0.dll`。`go version -m` 确认 Windows、amd64 和 cgo，桌面端使用 Wails v3.1.0。ZIP 完整性、归档 SHA-256 和包内清单通过。
- **Linux PASS**。两个程序为可执行的 x86-64 ELF，`ldd` 无缺失依赖，确认两者链接 libusb，桌面端还链接 GTK 4 与 WebKitGTK 6.0。发行包内 `./devtool hello --transport fake` 得到 HELLO 应答。归档 SHA-256 和包内清单通过。`udevadm verify` 验证源码和包内规则均通过，未安装到 `/etc`。
- **项目检查 PASS**。`go test ./...` 有 14 个测试包通过，`npm --prefix frontend test` 有 4 项通过，`npm --prefix frontend run check` 检查 164 个文件，0 错误、0 警告。Linux 构建输出 Wails 的 GTK/X11 API 弃用警告，构建成功。
- **运行时与 HIL NOT_RUN**。无 Windows 测试机，未启动 Windows EXE 或实测 WebView2 和 WinUSB。Linux 桌面端本轮仅作依赖检查，未安装规则或在设备上验证授权。USBHost 和 SLAM 真机回归未执行。未访问串口或 J-Link。
