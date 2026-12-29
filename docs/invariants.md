# DeviceTool 隐式不变量、性质测试与性能基准报告

本文档汇总 DeviceTool 核心层的隐式不变量、形式化证明思路、性质测试（Property Tests）以及热路径性能优化基准。

## 1. 核心隐式不变量与验证

| # | 模块 | 隐式不变量 | 验证方式与结论 |
|---|---|---|---|
| I1 | `core/framing` | **字节守恒与分片无关性**：对任意输入流 $S$ 和任意分片 $S = c_1 \Vert \dots \Vert c_k$，逐片 `Feed` + `Flush` 产出的合法帧序列与旁路字节拼接结果，与一次性 `Feed(S)` + `Flush()` 完全一致；且 $\sum (\text{HeaderSize} + |\text{Payload}| + \text{CRCSize}) + |\text{Bypass}| = |S|$，`Flush()` 后 `BufferedLen() == 0`。 | **已通过 400 轮随机混合流（含单字节分片、坏头、坏 CRC、部分魔数前缀）验证**，未发现反例（[framing_property_test.go](../core/framing/framing_property_test.go)）。证明要点：状态机仅在确认完整帧（魔数+头+CRC32）或排除首字节后推进读指针，零字节丢失。 |
| I2 | `core/rtcm` | **CRC-24Q 查表等价性与 RTCM3 分片无关性**：256 项预计算表 `CRC24Q` 与按位多项式 `0x1864CFB` 数学等价；任意分片 + `Flush()` 与单次解析产出完全一致的 `[]Message`。 | **已通过 1000 轮随机载荷 CRC 等价测试 + 300 轮分片无关测试**，未发现反例（[rtcm_property_test.go](../core/rtcm/rtcm_property_test.go)）。 |
| I3 | `core/updater/esprom` | **SLIP 往返恒等性与噪声恢复（对应修复 `24e17f2`）**：任意含大量 `0xC0/0xDB/0xDC/0xDD` 的多帧 SLIP 流在任意分片下无损还原；任意随机噪声、非法转义、超长帧后不 panic 且在下一个 `0xC0` 边界恢复同步。 | **已通过 300 轮多帧分片往返 + 500 轮噪声恢复测试**，未发现反例（[esprom_property_test.go](../core/updater/esprom/esprom_property_test.go)）。 |
| I4 | `core/baud` | **波特率候选唯一性与优先序**：对任意 `last`（含负数、0、越界值），`Candidates(last)` 无重复、必含全部 6 档标准波特率；当 $9600 \le \text{last} \le 230400$ 时 `Candidates(last)[0] == last`，否则首档为 `115200`。 | **已通过 513 组边界与随机值验证**，未发现反例（[match_property_test.go](../core/baud/match_property_test.go)）。 |
| I5 | `core.Connection` | **遥测丢包计数单调性与复位回滚不变量（对应修复 `017e296`）**：在任意设备复位（`uptime_ms` 回退）与计数器清零/回绕序列下，`DebugEventsDroppedSinceConnect <= DebugEventsDropped`，绝不发生 `uint32` 下溢。 | **已通过 1000 步随机复位/回滚序列验证**，未发现反例（[telemetry_invariants_test.go](../core/telemetry_invariants_test.go)）。 |
| I6 | `core/image` | **MCUboot / Intel HEX 解析安全性**：任意随机二进制与类 Intel HEX 输入不 panic，且任何通过校验的镜像均满足 `len(Bytes) >= 32` 与合法保护 TLV 结构。 | **已通过 1000 轮随机输入验证**，未发现反例（[mcuboot_property_test.go](../core/image/mcuboot_property_test.go)）。 |

## 2. 历史缺陷 → 性质测试映射

下表性质均做过变异验证：把原缺陷重新注入代码后，对应测试失败。示例测试继续保留，用于说明具体场景。

| 修复 | 缺陷 | 性质 | 测试 |
|---|---|---|---|
| `267c928` | 静默串口重连的 4 s 超时早于主动 HELLO | 任意候选波特率下，首选档至多失败一次，随后一次自动匹配即重连成功 | [app](../app/regression_property_test.go) `SilentSerialReconnectAtAnyBaud` |
| `267c928` | COMMIT 应答超时 | 2 s 内任意延迟都成功，超时报告结果未知，COMMIT 始终只发一次 | [session](../core/session/regression_property_test.go) `CommitAckLatency` |
| `267c928` | 页面首次读取争用设备锁 | 任意页面组合、耗时和卸载时机下不并发且各执行一次 | [frontend](../frontend/tests/regression.property.test.ts) |
| `6e94d29` | 空闲 5 s 后会话过期，状态命令失败 | 任意命令与空闲间隔交错都成功；状态命令紧跟 HELLO(0) 且只发一次 | [session](../core/session/regression_property_test.go) `IdleSessionNeverBreaksCommands` |
| `6e94d29` | 心跳断线判定 | 仅连续 3 次失败才重连，任一成功清零 | [app](../app/regression_property_test.go) `HeartbeatReconnectsOnlyAfterConsecutiveMisses` |
| `017e296` | 数据流设置在重连后丢失 | 按序列号恢复最后设置，按设备能力裁剪，保留显式关闭 | [app](../app/regression_property_test.go) `DebugStreamRestoredPerSerial` |
| `017e296` | 丢包计数跨重启错误 | 增量与参考模型逐步相等 | [core](../core/regression_property_test.go) `DroppedSinceConnectMatchesModel` |
| `75683d3` | 静默设备匹配约需 7.2 s | 已知波特率一次 HELLO 命中；其他档位在 12 s 预算内；被动无数据不算失败 | [baud](../core/baud/regression_property_test.go) `SilentDeviceMatch` |
| `75683d3` | TLV `0x43` 未按 u32 解码 | 任意 u32 无损解码 | [slam](../products/slam/regression_property_test.go) |
| `13a1310` | 升级进度异步丢失、步骤乱序 | 安装返回前，回调已按序收到全部阶段和数据块；每次阶段变化恰好一条日志 | [core](../core/regression_property_test.go) `InstallProgressCompleteBeforeReturn`、[app](../app/regression_property_test.go) `UpgradeProgressIsAppliedSynchronously` |
| `a84a068` | 固件交换完成前重连串口 | 等待时间符合描述符，不占用 16 s 预算，可立即取消；CLI 自动等待不短于任一串口产品的需要 | [app](../app/regression_property_test.go) `ReconnectDelay*`、[CLI](../cmd/devtool/regression_property_test.go) `InstallWait` |
| `aaf7250` | 忽略 `auto_baud=false` | 显式值 > 自动匹配 > `boot_baud` > 115200，对所有协议组合一致 | [core](../core/regression_property_test.go) `ConnectHonorsBaudPolicy` |
| `aaf7250` | 等待固件交换时仍占用串口 | 开始等待时端口必已关闭 | [CLI](../cmd/devtool/regression_property_test.go) `InstallClosesPortBeforeWaiting` |
| `24e17f2` | ROM 状态字节定位错误 | 状态位置只由正文长度决定，与 SYNC 状态长度和分片无关 | [esprom](../core/updater/esprom/regression_property_test.go) `ROMStatusFollowsBody` |
| `24e17f2` | SYNC 偶发失败即放弃；慢数据块超时 | 每次复位后的多次 SYNC 中任一次成功即可完整烧录，全失败则不擦写；数据块接受 10 s 内的应答 | 同上 `FlashToleratesSyncFailures`、`FlashAcceptsSlowDataBlocks` |
| `4088810` | ExtSpeaker 设备错误、范围检查和模式提示 | 错误改写后保留原始原因；寄存器范围不回绕（穷举）；音量 0..100；模式提示优先 | [app](../app/regression_property_test.go)、[extspeaker](../products/extspeaker/regression_property_test.go)、[frontend](../frontend/tests/regression.property.test.ts) |
| `383dc3e` | USB-Serial 桥片产品显示成 RS232 | 任意传输描述下，徽标、指引与桥片信息一致 | [frontend](../frontend/tests/regression.property.test.ts) |
| P3 核心评审 | BEGIN/DATA/END 应答丢失、BAD_SEQUENCE | 任意位置的一次故障都能恢复完整镜像，COMMIT 只发一次 | [session](../core/session/regression_property_test.go) `InstallSurvivesAnySingleFault` |

未转成性质测试的修复：

- `3545c46`（主区滚动、窄屏布局、对比度）和 `64340f0`（Linux 启动白闪）是渲染结果，当前没有浏览器测试环境，见[门禁规划](quality-gates.md)第 3 节。
- `13a1310` 中 `npm test` 的目录参数问题属于测试入口，由 CI 核对测试数量覆盖。
- `24e17f2` 中切换波特率后清空解码器没有单独的性质；SLIP 在下一个 `0xC0` 自动恢复，替身上观察不到差异。

### 编写与重放

Go 使用 [internal/proptest](../internal/proptest/proptest.go)，前端使用 [proptest.ts](../frontend/tests/proptest.ts)。时序性质用 `testing/synctest` 的虚拟时间，不真实等待。默认种子固定；失败信息会给出重放命令：

```sh
DEVICETOOL_PROP_SEED=<种子> DEVICETOOL_PROP_SCALE=0 go test ./core/session -run '^<测试名>$'   # 重放一次
DEVICETOOL_PROP_SEED=$RANDOM DEVICETOOL_PROP_SCALE=20 go test -run Property ./...            # 扩大搜索
```

## 3. 热路径性能优化基准（i7-13700KF, Linux amd64）

| 基准项 | 优化前 | 优化后 | 提升 | 关键改动 |
|---|---|---|---|---|
| `BenchmarkParserNoisyBypass` (64 KB) | 171,646 ns/op (382 MB/s, 66 KB/op) | **4,733 ns/op (13.85 GB/s, 576 B/op)** | **36.3x 速度 / 115x 内存** | `bytes.IndexByte` SIMD 跳扫 + 零拷贝快路径 + 读游标替代 $O(N^2)$ `copy` |
| `BenchmarkParserLargeMixedStream` (500 帧 + 噪声) | 1,074,016 ns/op (98.7 MB/s, 188 KB/op) | **226,227 ns/op (468.6 MB/s, 81 KB/op)** | **4.75x 速度 / 2.3x 内存** | 消除每帧 `copy` 搬移与逐字节扫描 |
| `BenchmarkCRC24Q` (1 KB) | 998.5 ns/op (1.03 GB/s) | **165.0 ns/op (6.20 GB/s)** | **6.05x 速度** | 256 项预计算查表替代按位循环 |
| `BenchmarkRTCMParserStream` (200 帧) | 235,397 ns/op (114 MB/s, 211 allocs) | **65,439 ns/op (410 MB/s, 10 allocs)** | **3.60x 速度 / 21x 分配** | 查表 CRC24Q + `parse()` 按需跳过 `raw` 拷贝 + 零拷贝快路径 |
| `BenchmarkEncodeSLIP` (16 KB) | 49,638 ns/op (330 MB/s, 2 allocs) | **14,169 ns/op (1.16 GB/s, 1 alloc)** | **3.50x 速度 / 2.2x 内存** | 精确预分配 + `bytes.IndexByte` 批量拷贝 |
| `BenchmarkSLIPDecode` (16 KB) | 87,278 ns/op (189 MB/s, 18 allocs) | **35,294 ns/op (468 MB/s, 2 allocs)** | **2.47x 速度 / 9x 分配** | `bytes.IndexByte` 批量拷贝 + 容量预估 |
