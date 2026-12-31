# 功能门禁与 CI 规划

发布：修改 `VERSION` 并合入后，推送同名标签（`v0.3.1` 正式版，`v0.3.1-test4` 测试版），[release.yml](../.github/workflows/release.yml) 会检查、打包并发布，已安装的程序随后可在线更新。

状态：第一阶段已实现（`task check` 与 [ci.yml](../.github/workflows/ci.yml)），其余阶段为规划。截至 2026-12-22，`master` 尚无分支保护，CI 失败不会自动阻止合并。

目标：每个已修复的缺陷都有自动检查；PR 在几分钟内得到结果；随机搜索和打包不拖慢 PR；真机验证有明确入口，不由模拟结果代替。

## 1. 分层

耗时为开发机实测（i7-13700KF，编译缓存已热），CI 首次运行会更长。

| 层 | 触发 | 内容 | 本地实测 | 失败后果 |
|---|---|---|---|---|
| L0 静态 | PR、master（仅依赖变化时） | `gofmt -l`、`go vet ./...`、`go mod tidy -diff`、`svelte-check`、bindings 一致性 | 各项数秒内 | 阻止合并 |
| L1 功能 | PR、master（仅依赖变化时） | `go test -race ./...`（含固定种子的性质测试）、`npm test` | 约 5 s、不足 1 s | 阻止合并 |
| L2 构建 | PR、master（仅依赖变化时） | 桌面程序、`devtool`、`rtkcon`，以及 `devtool catalog` 和 `hello --transport fake` 冒烟 | 数秒 | 阻止合并 |
| L3 夜间 | 每日、手动 | 随机种子、20 倍试验次数的性质测试；Linux 与 Windows 打包 | 性质测试约 3 s | 建立 issue，不阻止合并 |
| L4 发布 | 版本标签 | L0–L3 全部通过、版本与标签一致、产物校验和、真机清单 | 人工 | 阻止发布 |

上述 L0 和 L1 在当前代码上全部通过，可以直接设为必过，没有存量问题需要豁免。

## 2. 功能门禁矩阵

改动某项功能时，对应测试必须通过。新增产品或协议能力时，在此表补一行。

| 功能 | 不可破坏的行为 | 自动门禁 | 仍需真机 |
|---|---|---|---|
| 连接与波特率 | 波特率优先级、静默设备可连、桥片识别 | `core`、`core/baud` | 线缆与适配器兼容性 |
| 会话与心跳 | 空闲后命令有效、连续 3 次失败才断线 | `core/session`、`app` | 设备实际空闲释放 |
| FWUP 升级 | 单次故障可恢复、COMMIT 只发一次、进度完整 | `core/session`、`core`、`app` | 镜像交换与回滚 |
| USB 双接口 | FWUP 与 DBG1 共用一个设备句柄；关闭一个不影响另一个；重新枚举后不复用旧句柄 | `core/transport/usb` | Windows WinUSB 上连接、刷新与重新插拔 |
| 重启后重连 | 等待描述符规定的时间、可取消、端口已释放 | `app`、`cmd/devtool` | Boot 监听窗口时序 |
| ESP32 ROM 烧录 | 状态解析、SYNC 重试、容量边界、MD5；擦除前拦截残缺镜像和不匹配的芯片；中途失败后以 115200 重写一次 | `core/updater/esprom` | 8 MB 烧录、otadata 清除、熔丝与 Flash ID 读取 |
| 空片烧录 | 不经应用握手；纯应用镜像须另行确认；不擦除镜像之后的分区；失败后可重试 | `app`、`products/extspeaker` | 空片首次启动、清除 Flash 后恢复 |
| 串口 OTA | 丢帧续传；921600 不可用时退回 115200；取消或失败后中止会话；识别回滚；不改变 DTR/RTS；合并镜像只发送应用 | `products/extspeaker`、`app` | 双向升级、崩溃固件回滚、传输中断开 |
| 产品信息写入 | 幂等、冲突拒绝、不可用提示 | `products/extspeaker`、`app` | 写入后断电保持 |
| Debug 与遥测 | 设置恢复、丢包增量、TLV 解码 | `app`、`core`、`products/*` | 长时间流稳定性 |
| 协议解析 | 分片无关、字节守恒、不 panic | `core/framing`、`core/rtcm`、`core/image` | 无 |
| 产品目录 | `catalog` 输出兼容 | `cmd/devtool` golden 文件 | 无 |
| 前端 | 类型、文案完整、提示规则、首次加载串行 | `svelte-check`、`npm test` | 视觉与 WebView 渲染 |

## 3. 现有缺口

1. **界面渲染**：`3545c46` 的滚动和窄屏问题只能在浏览器中检查。建议用 Playwright 加模拟 bindings，断言主区可滚动、360/1140 px 宽度无横向溢出。它会引入新依赖，放在第三阶段单独评估。启动白闪依赖真实 WebKitGTK，留在发布清单。
2. **Windows 运行时**：现有流程只能从 Linux 交叉编译，Windows EXE、WebView2 和 WinUSB 从未实际运行过（见 [notes_p4.md](notes_p4.md)）。CI 打包成功不等于可用。
3. **真机**：发布清单至少包含 USBHost 升级与重连、SLAM USB 升级、ExtSpeaker 的 8 MB 烧录、串口 OTA 与回滚、otadata 清除和产品信息写入，并记录固件版本与日志。
4. **覆盖率**：当前 Go 语句覆盖率为 68.9%。先只作报告，不设硬阈值，避免为数字补测试。

## 4. 工作流设计

| 文件 | 作业 | 要点 |
|---|---|---|
| `ci.yml` | `go`、`frontend`、`build` | 三个作业并行；同一 PR 的旧运行自动取消；汇总为单个必过检查 `gate` |
| `nightly.yml` | `property`、`package` | 种子取运行编号并写入日志；失败时附重放命令；上传安装包，保留 7 天 |
| `release.yml` | `release` | 由 `v*` 标签触发；核对标签与 `VERSION`；生成草稿发布，真机清单完成后人工发布 |

- **环境**：`ubuntu-24.04`。安装 `libusb-1.0-0-dev`、`libgtk-4-dev`、`libwebkitgtk-6.0-dev`、`pkg-config`；打包作业另需 `libarchive-tools` 和 `uv`。
- **版本**：Go 读取 `go.mod`；Node 固定为 24（README 要求；开发机当前是 26）；`wails3` 固定为 v3.1.0，与模块一致。
- **bindings 一致性**：运行 `wails3 generate bindings -ts -i ./cmd/devicetool-desktop`，随后 `git diff --exit-code frontend/bindings`。
- **测试入口**：核对 `npm test` 输出的测试数不为 0，防止 `13a1310` 那类入口失效后仍显示通过。
- **失败处理**：不自动重试。偶发失败按缺陷处理，先保存种子再修复。
- **安全**：仓库公开，工作流默认 `contents: read`，只有发布作业可写；第三方 action 固定到提交哈希；不使用 `pull_request_target`。

## 5. 缺陷修复规则

1. 先写能复现缺陷的测试，确认它在修复前失败。
2. 说明被破坏的不变量，加入对应包的 `regression_property_test.go`；输入空间很小时直接穷举。
3. 在 [invariants.md](invariants.md) 第 2 节登记修复提交、性质和测试。
4. 无法自动检查时，写明原因并加入发布真机清单。

夜间任务找到的失败种子，应改写为固定的示例测试，再按以上步骤修复。

## 6. 实施顺序

1. **第一阶段（已实现）**：`task check` 运行 L0 与 L1，`task check:bindings` 核对生成代码；`ci.yml` 覆盖 L0–L2。
2. **第二阶段**：连续若干 PR 稳定后，为 `master` 开启分支保护：必须经 PR 合并、`gate` 必过、禁止强制推送。
3. **第三阶段**：创建 `nightly.yml`，评估界面测试。
4. **第四阶段**：创建 `release.yml` 和真机清单模板。
