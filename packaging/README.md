# DeviceTool 便携包

`devicetool-desktop` 是桌面端，`devtool` 是命令行工具。`catalog.json` 随包提供，由宿主机上的 `devtool catalog` 导出两个程序共同注册的产品描述。`VERSION` 记录包版本。下载后先验证归档旁的 SHA-256 文件，解压后可用包内 `SHA256SUMS` 核对各文件。

## Windows x64

1. 解压整个 ZIP，保持 `libusb-1.0.dll` 和两个 `.exe` 在同一目录。双击 `devicetool-desktop.exe`，或在 PowerShell 中运行 `./devtool.exe --help`。
2. 桌面端需要 Microsoft Edge WebView2 Evergreen Runtime。缺少时，从 [Microsoft 下载页](https://developer.microsoft.com/microsoft-edge/webview2/#download-section) 安装 Evergreen Bootstrapper，或选 x64 Standalone Installer 离线安装。CLI 无需 WebView2。
3. SLAM 的原生 USB FWUP/DBG1 接口需要 WinUSB。在设备管理器中核对目标设备的接口驱动。USBHost 用适配器的 COM 口，缺少 COM 口时安装对应串口适配器的驱动。

PowerShell 可对 ZIP 运行 `Get-FileHash -Algorithm SHA256 <zip 文件>`，将结果与旁边的 `.sha256` 比对。包内 `NOTICE-libusb.txt` 和源码归档对应随包分发的 libusb 1.0.30 DLL。

## Linux

程序需要 libusb 1.0。桌面端还需要 GTK 4、WebKitGTK 6.0 和图形会话。包使用打包主机的系统库构建，目标机需提供兼容版本。解包前后可分别运行以下命令校验归档与内容，将 `<归档名>` 替换为实际 tar.gz 文件名。

```sh
sha256sum -c <归档名>.sha256
tar -xzf <归档名>
cd <解包目录>
sha256sum -c SHA256SUMS
```

需要访问设备时，以管理员身份安装规则，重新插拔设备，然后在当前本地图形登录会话运行程序。

```sh
sudo install -m 0644 70-devicetool.rules /etc/udev/rules.d/70-devicetool.rules
sudo udevadm control --reload-rules
./devicetool-desktop
./devtool --help
```

规则通过 `uaccess` 向活动本地席位授予权限。SSH、系统服务和无本地席位的环境需由管理员另行配置设备权限。

## 命令行发现与遥测

`devtool scan` 列出候选设备和可用的端口、产品、VID/PID、序列号。加 `--json` 输出 JSON 数组。`--probe` 向候选设备发送 HELLO 并读取运行模式和固件版本，每个候选的失败单独显示。串口探测可用 `--port` 限定目标，默认波特率为 115200。

```sh
./devtool scan --json
./devtool scan --probe --port /dev/ttyACM0
./devtool dbg --transport serial --port /dev/ttyACM0 --baud 115200
./devtool dbg --transport serial --port /dev/ttyACM0 --watch 1s --json
```

`devtool dbg` 默认读取一次 App 的 DBG1 遥测，包含设备运行时间，以及固件提供的 USB、桥接和事件丢弃计数。`--watch` 立即读取一次，再按指定间隔读取，按 Ctrl-C 退出。`--json` 每个样本输出一行 JSON。Boot 模式或固件缺少 DBG1 遥测支持时返回错误。Linux 使用 `/dev/ttyACM0` 等串口路径，Windows 使用 `COM3` 等端口名。原生 USB 设备使用默认的 `--transport usb`，可用 `--serial` 选定设备。
