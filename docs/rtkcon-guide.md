# `rtkcon` 使用指南 — RTK P2 Wi-Fi 维护终端工具

`rtkcon` 是配套 RTK P2 固件 **Wi-Fi 维护通道（`ws://192.168.10.12/ws/console`，ADR-0031）** 的命令行工具，用于：

- 在无法接入主板 UART0 串口时，通过设备 Wi-Fi 热点进行远程诊断、参数查看/配置与日志追踪；
- 在 `PRODUCTION` 量产固件上以 ECDSA P-256 管理员身份解锁完整终端命令集；
- 在客户忘记 Web 登录密码时，不依赖 Web Cookie、也不清空业务配置，直接通过 `factory web-reset` 重置 Web 密码（支持本地私钥直连与远程离线签名协助两种方式）。

---

## 1. 编译工具

在 `DeviceTool` 仓库根目录执行：

```bash
go build -o bin/rtkcon ./cmd/rtkcon
```

查看帮助：

```bash
./bin/rtkcon --help
```

---

## 2. 生成管理员密钥对与固件公钥注入（一次性准备）

> 固件里**只内置 65 字节未压缩公钥**（130 字符 hex，`04` 开头），私钥由管理员离线妥善保管，**切勿提交到任何 Git 仓库**。

### 2.1 生成 ECDSA P-256 私钥与公钥（OpenSSL）

```bash
# 1. 生成 NIST P-256 (prime256v1) 私钥（保管好 admin_key.pem）
openssl ecparam -name prime256v1 -genkey -noout -out admin_key.pem
chmod 600 admin_key.pem

# 2. 导出 130 字符未压缩公钥 hex（04 + 32B X + 32B Y）
openssl ec -in admin_key.pem -pubout -conv_form uncompressed -outform DER 2>/dev/null \
  | tail -c 65 | xxd -p -c 130
```

输出应为 `04` 开头的 130 位十六进制字符串。

### 2.2 编译携带公钥的固件

在 `RTK_Main/RTK_main` 下通过本地临时叠加文件注入公钥（不入库）：

```bash
cat > /tmp/maint_pub.defaults <<'EOF'
CONFIG_RTK_MAINT_PUBKEY_HEX="04<其余128位hex>"
EOF

# 编译量产（PRODUCTION）发行版：
idf.py -B builds/prod-maint \
  -D "SDKCONFIG_DEFAULTS=sdkconfig.defaults;sdkconfig.defaults.esp32;configs/production.defaults;/tmp/maint_pub.defaults" \
  build

# 或编译开发（DEV）版：
idf.py -B builds/dev-maint \
  -D "SDKCONFIG_DEFAULTS=sdkconfig.defaults;sdkconfig.defaults.esp32;/tmp/maint_pub.defaults" \
  build
```

> 若未配置 `CONFIG_RTK_MAINT_PUBKEY_HEX`（默认留空），固件仍正常编译运行，但 `/ws/console` 会自动禁用（返回 Close `4403`）。

---

## 3. 连接前准备

1. 将 P2 设备切入 **Wi-Fi 配置模式**（按键、OLED 菜单 `COMM -> Switch WiFi`，或蓝牙指令 `0x28`）。
2. 电脑连接设备热点 `P2-<SN>`（默认 IP `192.168.10.12`）。
3. （可选）将私钥路径写入环境变量，省去每次传 `--key`：

```bash
export RTK_MAINT_KEY=/path/to/admin_key.pem
```

---

## 4. 常用模式与命令示例

### 4.1 交互式长连接控制台（`shell`，排障主力）

建连认证一次后保持 WebSocket 长连接（每 15 s 自动心跳保活），所有命令复用同一条连接；若设备重启或短时断链，私钥模式下会自动退避重连：

```bash
./bin/rtkcon shell --host 192.168.10.12 --key /path/to/admin_key.pem
```

常用参数：

- `--no-log`：连接后默认不输出后台 `L` 异步日志（界面更干净）；
- `--log-file debug.log`：将 `O`（命令回显）和 `L`（后台日志）带毫秒时间戳同步落盘；
- `--no-reconnect`：断线后不自动重连。

进入 `shell` 后支持的**本地控制指令**（以冒号 `:` 开头，不发往设备）：

| 本地指令 | 作用 |
| --- | --- |
| `:log on` / `:log off` | 随时开关后台异步日志流（`L` 通道） |
| `:status` | 查看当前连接状态、设备 SN、固件档位（`dev`/`prod`）、公钥指纹与日志开关 |
| `:help` | 查看本地指令帮助 |
| `:quit` / `:exit` | 优雅断开并退出 |

其余任意输入都会直接作为固件 CLI 命令发送（例如 `status sys`、`gnss status`、`net status`、`mqtt status`、`ota status`、`help`）。

### 4.2 单条命令脚本化执行（`exec`）

适合自动化脚本或快速查询：连上认证 → 执行 1 条命令 → 仅将 `O` 通道输出打印到 `stdout` → 退出并把设备返回码 `rc` 映射为进程退出码：

```bash
./bin/rtkcon exec --host 192.168.10.12 --key /path/to/admin_key.pem "status sys"
./bin/rtkcon exec --host 192.168.10.12 --key /path/to/admin_key.pem "gnss status"
./bin/rtkcon exec --host 192.168.10.12 --key /path/to/admin_key.pem "factory web-reset"
```

### 4.3 纯日志实时追踪（`tail`）

只订阅后台异步日志流（`L` 通道），保持长连接与自动重连，可配合 `grep` 或 `--log-file`：

```bash
./bin/rtkcon tail --host 192.168.10.12 --key /path/to/admin_key.pem --log-file p2_async.log
```

---

## 5. 远程协助场景（客户忘记 Web 密码，无现场私钥）

当客户在现场忘记 Web 登录密码且手上没有管理员私钥时，可走 **5 分钟有效的一次性离线签名流程**：

### 步骤 1：现场申请离线挑战码（300 s 有效）

现场电脑连接设备热点后执行（不占用连接槽，拿到后设备自动断开）：

```bash
./bin/rtkcon challenge --host 192.168.10.12
```

终端会打印：

```text
SN=P2-1825L0001
CHALLENGE=<64位十六进制随机串>
TTL=300
Sign cmd: rtkcon sign --sn P2-1825L0001 --challenge <64位hex> --key <admin.pem>
```

现场人员将 `SN` 和 `CHALLENGE` 发给持有私钥的工程师。

### 步骤 2：工程师本地离线签出一次性授权签文

```bash
./bin/rtkcon sign --sn P2-1825L0001 --challenge <64位hex> --key /path/to/admin_key.pem
```

输出 128 位十六进制签名串，发回给现场人员。

### 步骤 3：现场凭签文登录并重置 Web 密码

- **方式 A（推荐：直接重置密码）**：

```bash
./bin/rtkcon exec --host 192.168.10.12 --sig <128位签文hex> "factory web-reset"
```

- **方式 B（进入交互 shell 排查）**：

```bash
./bin/rtkcon shell --host 192.168.10.12 --sig <128位签文hex>
```

- **方式 C（交互引导一步到位）**：直接运行 `./bin/rtkcon shell --offline`，工具会自动申请挑战码、打印签名命令并等待你粘贴 128 位签文后连入。

> 每次离线签文仅可使用 **1 次**（防重放）；`factory web-reset` 执行成功后会恢复默认 Web 密码、立即踢出所有旧 Web 会话（Close `4401`），并完整保留 GNSS/4G/NTRIP/MQTT/围栏配置。

---

## 6. 常见返回码与排查

| Close 码 / 提示 | 含义与处理 |
| --- | --- |
| `4401`（`bad signature` / `expired`） | 私钥与固件公钥不匹配、挑战已过期（在线 15 s / 离线 300 s）或重复使用了旧签文；核对密钥并重新发起 |
| `4403`（`maintenance authentication unavailable`） | 该固件编译时未注入 `CONFIG_RTK_MAINT_PUBKEY_HEX` |
| `4409`（`another maintenance session is active`） | 已有另一个维护客户端在线（单槽互斥）；关闭旧会话或等待 45 s 空闲超时释放 |
| `4429`（`authentication throttled`） | 连续 5 次验签失败触发 30 s 冷却保护；按提示等待 `retry_after` 秒后重试 |
| `1001`（`leaving Wi-Fi mode or restarting`） | 设备正在重启、OTA 升级完成重启或切回蓝牙模式；`shell`/`tail` 私钥模式会自动等待并重连 |
| `OTA is active and log streaming is paused` | 正在进行 Web OTA，设备已自动暂停 `L` 日志推流以保障烧录稳定，不影响命令通道 |
| 本机开了 HTTP 代理导致连不上 `192.168.10.12` | 执行前清理或绕过代理：`NO_PROXY=192.168.10.12 ./bin/rtkcon ...` |
