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

## 2. 历史缺陷 → 性质/回归测试映射

- `24e17f2`（ESP32 ROM 响应解析与同步加固）→ [esprom_property_test.go](../core/updater/esprom/esprom_property_test.go) + [esprom_test.go](../core/updater/esprom/esprom_test.go)
- `017e296`（DBG1 遥测流恢复与单次连接丢包计数）→ [telemetry_invariants_test.go](../core/telemetry_invariants_test.go) + [debug_stream_test.go](../app/debug_stream_test.go)
- `6e94d29`（状态变更前重发 HELLO 与连接心跳）→ [expired_test.go](../core/session/expired_test.go) + [heartbeat_test.go](../app/heartbeat_test.go)
- `aaf7250`（遵守串口 `auto_baud` 与安装前关闭会话）→ [core_test.go](../core/core_test.go) + [upgrade_test.go](../app/upgrade_test.go)
- `9c403a5`（Debug 首次加载串行化避免设备锁争用）→ [debugInit.test.ts](../frontend/tests/debugInit.test.ts)
- ExtSpeaker `DEVICE_ERROR (7)` 仅充电模式适配 → [debug_extspeaker_test.go](../app/debug_extspeaker_test.go) + [extspeaker.test.ts](../frontend/tests/extspeaker.test.ts)

## 3. 热路径性能优化基准（i7-13700KF, Linux amd64）

| 基准项 | 优化前 | 优化后 | 提升 | 关键改动 |
|---|---|---|---|---|
| `BenchmarkParserNoisyBypass` (64 KB) | 171,646 ns/op (382 MB/s, 66 KB/op) | **4,733 ns/op (13.85 GB/s, 576 B/op)** | **36.3x 速度 / 115x 内存** | `bytes.IndexByte` SIMD 跳扫 + 零拷贝快路径 + 读游标替代 $O(N^2)$ `copy` |
| `BenchmarkParserLargeMixedStream` (500 帧 + 噪声) | 1,074,016 ns/op (98.7 MB/s, 188 KB/op) | **226,227 ns/op (468.6 MB/s, 81 KB/op)** | **4.75x 速度 / 2.3x 内存** | 消除每帧 `copy` 搬移与逐字节扫描 |
| `BenchmarkCRC24Q` (1 KB) | 998.5 ns/op (1.03 GB/s) | **165.0 ns/op (6.20 GB/s)** | **6.05x 速度** | 256 项预计算查表替代按位循环 |
| `BenchmarkRTCMParserStream` (200 帧) | 235,397 ns/op (114 MB/s, 211 allocs) | **65,439 ns/op (410 MB/s, 10 allocs)** | **3.60x 速度 / 21x 分配** | 查表 CRC24Q + `parse()` 按需跳过 `raw` 拷贝 + 零拷贝快路径 |
| `BenchmarkEncodeSLIP` (16 KB) | 49,638 ns/op (330 MB/s, 2 allocs) | **14,169 ns/op (1.16 GB/s, 1 alloc)** | **3.50x 速度 / 2.2x 内存** | 精确预分配 + `bytes.IndexByte` 批量拷贝 |
| `BenchmarkSLIPDecode` (16 KB) | 87,278 ns/op (189 MB/s, 18 allocs) | **35,294 ns/op (468 MB/s, 2 allocs)** | **2.47x 速度 / 9x 分配** | `bytes.IndexByte` 批量拷贝 + 容量预估 |
