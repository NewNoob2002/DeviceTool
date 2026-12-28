# DeviceTool 便携包

`devicetool-desktop` 是桌面端，`devtool` 是设备命令行工具，`rtkcon` 是 RTK 设备的 Wi-Fi 维护控制台。`catalog.json` 随包提供，由宿主机上的 `devtool catalog` 导出两个程序共同注册的产品描述。`VERSION` 记录包版本。下载后先验证归档旁的 SHA-256 文件，解压后可用包内 `SHA256SUMS` 核对各文件。

## Windows x64

1. 解压 ZIP。各 `.exe` 可单独运行，不需要 `libusb-1.0.dll`。双击 `devicetool-desktop.exe`，或在 PowerShell 中运行 `./devtool.exe --help`。
2. 桌面端需要 Microsoft Edge WebView2 Evergreen Runtime。缺少时，从 [Microsoft 下载页](https://developer.microsoft.com/microsoft-edge/webview2/#download-section) 安装 Evergreen Bootstrapper，或选 x64 Standalone Installer 离线安装。CLI 无需 WebView2。
3. SLAM 的原生 USB FWUP/DBG1 接口需要 WinUSB。在设备管理器中核对目标设备的接口驱动。USBHost 用适配器的 COM 口，缺少 COM 口时安装对应串口适配器的驱动。

PowerShell 可对 ZIP 运行 `Get-FileHash -Algorithm SHA256 <zip 文件>`，将结果与旁边的 `.sha256` 比对。`devicetool-desktop.exe` 和 `devtool.exe` 静态链接了 libusb 1.0.30（LGPL-2.1），包内附有许可证 `NOTICE-libusb.txt` 和对应源码。对外分发时，须让接收方能够用修改后的 libusb 重新链接程序，例如提供本项目源码或目标文件。

### 升级后仍显示旧界面

窗口标题会显示当前版本，例如 `DeviceTool 0.3.0`。0.1.0 的标题没有版本号。如果看到的不是新版本：

1. 桌面端只允许运行一个实例。旧版仍在运行时，双击新版只会切换到旧窗口。先退出旧版；看不到窗口时，在任务管理器中结束 `devicetool-desktop.exe`。
2. 确认双击的是新解压目录中的程序，而不是指向旧目录的快捷方式。
3. 仍不正确时，退出程序后删除 `%APPDATA%\devicetool-desktop.exe` 目录。这是 WebView2 缓存，其中也包含主题和语言等界面偏好。

## Linux

程序需要 libusb 1.0。桌面端还需要 GTK 4、WebKitGTK 6.0 和图形会话。包使用打包主机的系统库构建，目标机需提供兼容版本。解包前后可分别运行以下命令校验归档与内容，将 `<归档名>` 替换为实际 tar.gz 文件名。

```sh
sha256sum -c <归档名>.sha256
tar -xzf <归档名>
cd <解包目录>
sha256sum -c SHA256SUMS
```

桌面端启动时会为当前用户登记应用菜单项和图标（`~/.local/share/applications/io.devicetool.DeviceTool.desktop` 与 `~/.local/share/icons/hicolor/256x256/apps/io.devicetool.DeviceTool.png`），任务栏据此显示图标。移动程序后重新运行一次即可更新路径；不再使用时可删除这两个文件。

需要访问设备时，以管理员身份安装规则，重新插拔设备，然后在当前本地图形登录会话运行程序。

```sh
sudo install -m 0644 70-devicetool.rules /etc/udev/rules.d/70-devicetool.rules
sudo udevadm control --reload-rules
./devicetool-desktop
./devtool --help
```

规则通过 `uaccess` 向活动本地席位授予权限。SSH、系统服务和无本地席位的环境需由管理员另行配置设备权限。

## 在线更新

Windows 和 Linux 桌面端启动时检查一次新版本，有新版本时顶栏的下载图标会出现红点。点开后可下载，校验 SHA-256 通过后点“重启并更新”。设备操作进行中不能重启。勾选“接收测试版”后还会收到 `-testN` 版本。

- 程序所在目录需要可写，不要放在 `Program Files` 下。
- 更新从 GitHub 下载，依次使用代理环境变量和 Windows 系统代理中的固定地址，不支持 PAC 脚本。
- 只更新桌面程序。`devtool`、`rtkcon`、`VERSION` 和 `SHA256SUMS` 保持原样，需要新版时请下载完整包。
- Windows 更新后，目录中会短暂出现 `devicetool-desktop.exe.old.<数字>`，新程序启动后自动删除。由 0.3.1 及更早版本留下的文件，会在升级到带此清理功能的版本后一并删除。
- Windows 0.3.0 及更早、Linux 0.3.1 及更早版本没有此功能，需要手动下载一次。
- Linux 发布包为 amd64，在 Ubuntu 24.04 上构建，需要 glibc 2.39 或更新版本。

## Wi-Fi 维护控制台

`rtkcon` 通过 WebSocket 连接 RTK 设备，不依赖 libusb 和 WebView2。运行 `./rtkcon` 查看子命令，详见仓库中的 `docs/rtkcon-guide.md`。

## 命令行发现与遥测

`devtool scan` 列出候选设备和可用的端口、产品、VID/PID、序列号。加 `--json` 输出 JSON 数组。`--probe` 向候选设备发送 HELLO 并读取运行模式和固件版本，每个候选的失败单独显示。串口探测可用 `--port` 限定目标，默认波特率为 115200。

```sh
./devtool scan --json
./devtool scan --probe --port /dev/ttyACM0
./devtool dbg --transport serial --port /dev/ttyACM0 --baud 115200
./devtool dbg --transport serial --port /dev/ttyACM0 --watch 1s --json
```

`devtool dbg` 默认读取一次 App 的 DBG1 遥测，包含设备运行时间，以及固件提供的 USB、桥接和事件丢弃计数。`--watch` 立即读取一次，再按指定间隔读取，按 Ctrl-C 退出。`--json` 每个样本输出一行 JSON。Boot 模式或固件缺少 DBG1 遥测支持时返回错误。Linux 使用 `/dev/ttyACM0` 等串口路径，Windows 使用 `COM3` 等端口名。原生 USB 设备使用默认的 `--transport usb`，可用 `--serial` 选定设备。
