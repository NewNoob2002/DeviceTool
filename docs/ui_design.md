# DeviceTool（P3 Wails v3 GUI）界面与交互设计规范

> 本文保留 SLAM 与 USBHost 的 P3 界面设计和接口草案。当前产品、页面注册和 Wails 绑定见 [工程架构](architecture.md) 与 [产品插件指南](product-plugin-guide.md)。

状态：评审修订版，2026-12-05（已对齐 `core.Client` / `core.Connection` 门面接口）  
适用仓库：`HC32_PROJ/DeviceTool`  
设计依据：
- `USBHost/docs/design/maintenance_and_host_tool.md`（§3、§4、§5、§6、§7）
- `USBHost/docs/notes_p2.md`（DBG1 线上约定、配置项 1–12、TLV `0x60`–`0x66`、波特率警告 `67 01 01`）
- `USBHost/docs/spec/requirements.md`（`FR-USB-*`、`FR-BAUD-*`、`FR-FWD-*`、`FR-MNT-*`、`FR-CFG-*`、`FR-BOOT-*`）
- `DeviceTool/docs/notes.md` & `DeviceTool/docs/notes_p3_core.md`（P0/P1/provision 与 P3 Go `core` 门面交接）
- `DeviceTool/core/core.go`、`DeviceTool/core/connection.go`、`DeviceTool/products/`
- `HC32F460xE_MCUBoot_SLAM/docs/protocol/PROTOCOL_V1.md` & `DEBUG_LINK_V1.md`

> **已确认的实现范围**：采用三栏布局。模式不匹配的页签保留，并提供一键切换引导。未知串口默认不自动打开。本期暂不实现产线连续扫码模式。正式 `frontend/` 采用 Svelte 5 + TypeScript，由 Vite 构建。

---

## 1. 设计目标与工程风格定位

DeviceTool 是面向 **嵌入式研发、产线烧录作业员与现场维护工程师** 的统一桌面维护工作台（Wails v3 + Go + TypeScript），同时支持 **SLAM（USB）** 与 **USBHost（UART/RS232）** 两类产品，不要求修改既有 SLAM 固件。

核心设计原则：
1. **精密仪器级高信息密度**：单屏呈现完整上下文，避免装饰性大留白与通用营销卡片；同类数据用紧凑表格与键值对并排呈现，数值、版本号、地址、CRC、字节计数与时间戳统一使用等宽字体与 `tabular-nums`，实时刷新零抖动。
2. **模式边界强视觉防呆**：`Boot Recovery`（琥珀色态）与 `App`（蓝/绿色态）在设备卡片、顶部上下文条与功能区形成一眼可辨的视觉区分，防止工程师误判当前可执行的维护操作。
3. **能力驱动，不写死产品分支**：所有功能页与操作按钮的显隐/可用状态由 `产品描述（core/product） × 当前运行态（Boot/App） × 协议 Capability 位（FWUP / DBG1）` 三层共同决定。
4. **安全显性化**：一次性不可逆写入（`PRODUCT_CONFIG_SET`）、设备重置（`REBOOT`）、出厂擦除（`FACTORY_ERASE`）、配置解锁（`UNLOCK` 60 s 超时）以及 `usb.baud > uart.baud` 吞吐风险均以明确状态与后果说明呈现，不隐匿风险。
5. **可解释的故障与空态**：断开、超时、未配置序列号、波特率失联、非幂等命令禁止自动重试等场景，均给出精确原因与下一步恢复动作。

---

## 2. 信息架构与导航

### 2.1 窗口骨架（1280×800 基准，最低适配 1024×680）

```text
+----------------------------------------------------------------------------------+
| [顶部工具栏 44px]  DeviceTool | 当前设备上下文条(产品/模式/通道/SN) | 快捷重启 | 主题 |
+------------------------+---------------------------------------------------------+
| [左侧设备栏 276px]     | [设备功能导航条 40px]                                    |
| 筛选: 全部 | USB | 串口 | 信息 | 产品功能 | 参数配置 | 升级 | 产测 … | Debug   |
| [扫描] [捕获 Boot 窗口] +---------------------------------------------------------+
|                        |                                                         |
| +--------------------+ | [主工作区 - 独立垂直滚动，宽度 ~1000px]                  |
| | 设备卡片 (选中态)   | |                                                         |
| | 通道 / 状态 / SN    | |  按当前导航页展示（Debug 内含二级子标签：                |
| | 波特率/匹配进度条   | |  USBHost: 系统状态 / USB 驱动 / 日志；                  |
| +--------------------+ |  SLAM:    系统状态 / 寄存器 / 日志）                     |
| | 设备卡片 ...        | |                                                         |
| +--------------------+ |                                                         |
|                        +---------------------------------------------------------+
|                        | [底部状态栏 28px] 分流态 | Session seq/timeout | 解锁倒计时 |
+------------------------+---------------------------------------------------------+
```

### 2.2 导航层次设计

- **一级导航（左侧设备列表）**：选择目标物理设备。每台设备在 Go `core/session` 中拥有独立工作 goroutine 与会话上下文；切换设备立即切换工作区上下文，不中断后台其他设备的只读遥测或正在进行的固件升级任务（正在升级的设备卡片上持续显示紧凑进度百分比与禁止误关闭提示）。
- **二级导航（主工作区顶部标签条）**：按「设备信息 → 产品功能 → 参数配置 → 维护 → Debug」排列，页面随产品声明的能力出现：

  | 产品 | 页面顺序 |
  | --- | --- |
  | SLAM | 设备信息、**电源**、参数配置、固件升级、产测配置、管理员、Debug |
  | USBHost | 设备信息、**USB 链路**、**RTCM 监视**、参数配置、固件升级、槽信息、产测配置、Debug |
  | ExtSpeaker | 设备信息、**扬声器**、参数配置、固件升级、产测配置、Debug |

  归属规则：使用设备时要看或要调的内容放产品功能页，会写入设备的参数统一放「参数配置」，只有排查固件或硬件问题才需要的原始值、计数、寄存器和日志放 Debug。同一项数据只在一处展示。
- **三级导航（Debug 页内分段标签）**：
  - SLAM：`系统状态`（含电源原始数据）| `寄存器` | `日志`
  - USBHost：`系统状态` | `USB 驱动` | `日志`
  - ExtSpeaker：`系统状态`（含蓝牙连接计数）| `寄存器` | `日志`

  后文 §4 中 USBHost 的「链路」「统计」子页现合并为「USB 链路」页，各产品的「配置」子页现为「参数配置」页，SLAM「遥测」中的电池与充电信息现为「电源」页。
- **全局快捷操作（顶栏右侧）**：
  - 模式切换快捷按钮：App 态显示「进入 Boot Recovery」（`FWUP REBOOT(1)`），Boot 态显示「重启至 App」（`FWUP REBOOT(0)`），均带二次确认；
  - 主题切换按钮：亮色 / 暗色 / 跟随系统；
  - 快捷键建议：`F5` 扫描设备、`Ctrl+1..9` 切换功能页、`Ctrl+T` 切换主题、`Esc` 关闭确认框。

---

## 3. 设备列表、状态判别与波特率自动匹配

### 3.1 设备分组与条目信息密度

左侧设备栏支持按传输类型过滤（`全部` / `USB (SLAM)` / `串口 (USBHost)`），并在顶部提供两个常驻操作：
- **扫描设备**：刷新 USB（VID `0xCAFE`）与系统可用串口列表（含 USB-Serial 描述与序列号）。
- **捕获 Boot 窗口**：针对串口 App 失联/卡死/波特率配错场景，打开串口选择面板并启动 `115200` / `25 ms` 周期 `HELLO(seq=0)` 监听（对应 CLI `hello --catch-window`），提示用户给设备上电或按复位键以抓住 Boot 的 `300 ms` 监听窗口。

单条设备卡片展示字段：

| 字段 | SLAM（USB） | USBHost（串口） |
| --- | --- | --- |
| 标题与产品标签 | `SLAM`（或产品描述名称） | `USBHost`（或未识别串口端口名） |
| 传输通道 | `USB 0xCAFE:0002`（含总线/地址） | `/dev/ttyUSB0` / `COM4`（附 USB-Serial 桥片描述） |
| 运行态徽章 | `App`（绿/蓝）或 `Boot Recovery`（琥珀） | `App` / `Boot Recovery` / `匹配波特率` / `未连接` |
| 状态判别依据（悬浮/次要行） | `PID 0x0001 → Boot`；`PID 0x0002..0x00FF → App`；同时展示完整 `FWUP caps`（典型 SLAM Boot `0x3F`、App `0x18`） | `Boot` 判别式 `(caps & 0x07) == 0x07`；界面展示完整 `FWUP caps`（典型 USBHost Boot `0x5F`、App `0x18`） |
| 设备身份（序列号） | USB 描述符序列号（与 `PRODUCT_CONFIG_GET` 核对） | `PRODUCT_CONFIG_GET` 设备序列号；未配置时显示琥珀徽章「未产测」 |
| 线路/接口状态 | `IF0:FWUP · IF1:DBG1`（Boot 仅 `IF0:FWUP`） | 当前波特率如 `115200 8N1` + 缓存命中标记（如「已记忆」） |

> **串口连接策略**：系统枚举出的普通串口默认显示为「待连接 / 点击探测」，避免打开无关串口（如调试器或蓝牙虚拟口）造成干扰；曾成功匹配过的串口（按串口 USB 序列号本地记忆）置顶并支持「自动重连」开关。

### 3.2 状态判别与身份规则对照

| 维度 | SLAM（USB） | USBHost（UART） | UI 呈现要求 |
| --- | --- | --- | --- |
| 传输层 | USB Bulk（VID `0xCAFE`），IF0=FWUP，IF1=DBG1 | 串口 8N1（USART3 PB12/PB13 经 MAX3232） | 通道图标区分 USB 与串口 |
| 模式判别 | **PID**：`0x0001` 为 Boot Recovery，`0x0002..0x00FF` 为 App | **HELLO capability**：`(caps & 0x07) == 0x07` 为 Boot Recovery，否则结合 bit 3–4 判为 App | 设备详情头部与导航栏展示完整 `caps` 十六进制值（USBHost Boot `0x5F`、SLAM Boot `0x3F`、App `0x18`）及判别来源 |
| 设备身份 | USB 序列号 | `PRODUCT_CONFIG_GET` 返回的 `device_serial` | 重启/升级重连后强制核对身份，不一致则中止并报警 |
| Boot 波特率 | 不适用 | 固定 `115200`（不受 `app_kv` `uart.baud` 影响） | 切入 Boot 流程时显式标明「已切至 Boot 固定 115200」 |

### 3.3 RS232 侧波特率自动匹配过程展示（对应设计 §4.3）

当用户点击连接一个 USBHost 串口或从未知波特率恢复时，设备卡片底部展开紧凑进度条，同时主工作区顶部（或连接抽屉）显示 **波特率自动匹配流水线面板**：

1. **候选序列展示**（严格按 §4.3 顺序去重）：
   `[上次成功值] → 115200 → 230400 → 57600 → 38400 → 19200 → 9600`
   每个候选以状态胶囊呈现：
   - 排队中（中性灰）
   - 检测中（钴蓝脉冲边框 + 倒计时条）
   - 失败（灰删线，tooltip 标明原因：无字节 / CRC 无效 / 无应答）
   - 命中（绿色勾 + 命中的协议来源，如 `被动命中 RTCM3` 或 `主动命中 FWUP HELLO`）
2. **三阶段状态说明**：
   - **阶段 1 · 被动检测（每候选 1.2 s）**：只听不发，尝试解析 CRC 正确的 RTCM3 帧或 FWUP/DBG1 帧。说明“App 锁定下游时会持续输出 RTCM，通常无需发包即可找回波特率”。
   - **阶段 2 · 主动检测（每候选 150 ms）**：被动未命中（如 USB 侧无数据时）自动切入，依次发送 `FWUP HELLO(seq=0)` 等待 CRC 合法应答；标明“波特率不匹配时 MCU 会静默丢弃乱码，无副作用”。
   - **阶段 3 · 全失败回退（Boot 300 ms 窗口捕获）**：两轮均未命中时，转为醒目引导卡片：
     - 原因说明：可能设备卡死、双槽无效停在 Boot、或线缆未接好；
     - 操作按钮：**「启动 115200 Boot 窗口捕获」** —— 点击后持续以 `115200` 间隔 `25 ms` 发送 `HELLO(seq=0)`，提示“请立即给目标板重新上电或按复位键（捕获窗口 300 ms）”，提供总超时倒计时与取消按钮。
3. **本地缓存反馈**：匹配成功后，自动按「串口 USB 序列号 + 设备序列号」记录波特率，下次连接优先作为第 1 候选并在标题旁标注「记忆值」。同时保留「手动指定波特率」折叠选项供高级排查。

---

## 4. 各功能页详细设计

### 4.1 固件升级页（Upgrade）

#### 布局结构（上下双区）
1. **上方：镜像选择与兼容性预检区**
   - 拖拽或文件选择 `.bin`（MCUboot 签名镜像）。
   - 解析成功后并排展示 **镜像元数据** 与 **当前设备信息** 的校验对照表：
     - 镜像版本（`Major.Minor.Rev+Build`） vs 当前 App 版本 & Bootloader 版本
     - 镜像大小（精确字节） vs 设备逻辑 Secondary 容量（`ImageCapacity`，附占用百分比条；超限时标红阻断）
     - 保护兼容性 TLV `0x00A0`：`HardwareID`、`BoardID`、`BoardRevision` 逐项与 `DEVICE_INFO` 比对（全绿通过；任意不匹配标红阻断并解释原因）
     - 镜像 CRC-32（16 进制）与写入/擦除对齐参数（`WriteAlignment` / `EraseAlignment`）
     - 产测前置检查：若设备 `Provisioned == false`，顶部显示醒目警告并提供跳转「产测」页链接（高级选项允许开发者显式勾选「跳过产测检查」对应 CLI `--skip-provision-check`，默认关闭）。
2. **下方：升级流水线步骤器与执行控制区**
   - 根据传输类型与当前模式自动渲染精确步骤列表（支持纵向步骤时间线 + 当前活跃步骤明细面板）：

**USBHost 串口（从 App 态发起）完整 8 步流程：**
| 步骤 | 名称 | 展示细节与约束 |
| --- | --- | --- |
| 1 | 连接并校验 App | 确认串口当前 App 波特率（如 `230400`），读取并锁定基准设备序列号 `expected_sn` 与旧版本 |
| 2 | 请求进入 Recovery | 发送 `FWUP REBOOT(1)`，等待完整应答并待设备写入 `0x200F0FF0` 保留 RAM 复位 |
| 3 | 切换 Boot 115200 并握手 | 自动将串口波特率切至固定 `115200`，轮询 `HELLO(seq=0)` 确认 `CapBootInstallMask (0x07)` 就绪 |
| 4 | 核对设备身份与容量 | `PRODUCT_CONFIG_GET` 核对 `device_serial == expected_sn`；`DEVICE_INFO` 二次核对容量与硬件号 |
| 5 | 准备写入（BEGIN） | 发送 `BEGIN`（擦除 Secondary 槽，单独超时 `4 s`），显示擦除耗时 |
| 6 | 分片传输（DATA） | 每帧最多 508 B 镜像数据（载荷 512 B 含 4 B offset，整帧 532 B）；展示实时进度条、`已传 / 总字节`、当前帧序号、实测速率（KB/s）、重试次数、预计剩余时间（注：115200 下 200 KB 约 20–25 s） |
| 7 | 读回校验与提交（END → COMMIT） | `END`（超时 `3 s`）核对 `verified_size` 与 `image_crc32`；`COMMIT` 标记 MCUboot 试运行并触发复位（进入 `COMMIT` 后明确锁死「中止」按钮，标注“镜像已标记待升级，不可中止”） |
| 8 | 切回 App 波特率重连并核对 | 等待 Boot 执行 `boot_go()` 镜像交换（提示可能需要数秒）→ 切回原 App 波特率（或触发自动匹配）→ `HELLO` 确认进入 App 态 → **核对 `PRODUCT_CONFIG_GET` 序列号一致** → 核对 `DEVICE_INFO` 新版本号与自确认结果 |

**其他入口差异：**
- **USBHost 已处于 Boot Recovery 态**：只执行上表的步骤 4–8，界面也只列出这 5 步并从 1 编号；最后一步复位后尝试自动匹配 App 波特率并核对序列号。
- **SLAM（USB）从 App 态发起**：步骤 2–3 为「发送 `REBOOT(1)` → 等待 USB 重枚举为 Boot PID `0x0001` 并按 USB 序列号匹配」；步骤 8 为「等待 USB 重枚举为 App PID 并核对序列号与版本」。
- **交互控制**：主按钮「开始升级」、进行中（COMMIT 前）提供次要危险按钮「中止升级（ABORT）」；下方可折叠「协议交互明细日志」（记录每步关键帧、耗时与重试事件）。

---

### 4.2 槽信息页（Slot Info）

仅适用于支持 `FWUP Cap bit 6 (0x40)` 的产品（USBHost Boot 变体，协议版本保持 1.0）。

- **App 态进入时的友好引导**：因只有 Boot 提供 `SLOT_INFO`（App 返回 `UNSUPPORTED_COMMAND`），在 USBHost App 态点击本页时，不显示冷冰冰的报错，而是展示引导卡片：说明“槽信息需要由 Bootloader 直接校验两槽镜像头与签名”，提供一键主按钮 **「重启进入 Boot Recovery 并读取槽信息」**（`REBOOT(1)` → 切 `115200` → 自动查 `SLOT_INFO`）。
- **Boot 态完整视图**：
  - 顶部工具栏：「刷新槽信息」按钮（查询时显示加载状态与提示“正在由 Boot 执行双槽签名校验，Secondary 满时可能耗时约 2–3 s”，对应单次超时 `3 s`）、当前综合引导状态摘要条（由固件返回字段推算，如：「Primary 已确认正常运行，Secondary 为空」/「Secondary 存在待交换试运行镜像」/「两槽均无效，设备停留在 Recovery 等待恢复」）。
  - **Primary 槽（`0x00010000`, 200 KiB）** 与 **Secondary 槽（`0x00042000`, 200 KiB）** 左右双列对比卡片：
    - 槽状态徽章：`有镜像 (1)` / `空 (0)`
    - 校验标志三联灯（`valid_flags`）：
      - `bit0` 头部有效
      - `bit1` 签名有效
      - `bit2` 兼容性 TLV 匹配（单独作为兼容状态提示展示；MCUboot 启动路径不校验兼容性 TLV，因此槽引导有效性按 `(valid_flags & 0x03) == 0x03` 判定，若 `bit2 == 0` 额外高亮“兼容性 TLV 不匹配”告警而不误判为空/无效槽）
    - MCUboot Trailer 状态三元组：
      - `swap_magic`：`unset (0)` / `good (1)` / `bad (2)`
      - `image_ok`：`已确认 (1)`（绿） / `未确认·试运行 (0)`（琥珀）
      - `copy_done`：`已复制 (1)` / `未复制 (0)`
    - 镜像详情表：
      - 镜像版本（`Version`）
      - 镜像大小（`ih_img_size` + 相对槽容量占用条）
      - 头部 + 保护 TLV 大小（`HeaderAndProtTLVSize`）
      - SHA-256 哈希前 4 字节（`ImageHashPrefix`，例如 `A4 7E 1C 90`，若两槽均非空且前缀一致则高亮「哈希一致」徽章）
  - 当两槽均无效或 Primary 无效时，底部直接提供跳转按钮「前往升级页恢复固件」。

---

### 4.3 产测 / 产品配置页（Provision）

对应 `PRODUCT_CONFIG_GET (0x03)` / `PRODUCT_CONFIG_SET (0x04)` 与 `devtool provision` 工序约束。

- **当前状态只读摘要卡片**（Boot 与 App 态均可读）：
  - 产测状态：`已配置（已锁定）`（绿）或 `未配置（待写入）`（琥珀）
  - 设备序列号（`DeviceSerial`）
  - 硬件版本（`HardwareVersion`）
  - 应用 PID（`ApplicationPID`，16 进制 `0x0002`；在 USBHost 产品下标注“沿用统一配置格式，串口产品保留值”）
- **一次性写入表单**（仅 Boot Recovery 且 `Cap bit 3` 可用；App 态下表单禁用并提示「产品参数仅可在 Boot Recovery 中写入」+ 一键进入 Recovery 按钮）：
  - `设备序列号`：实时校验 `1..32` 位 ASCII 字母数字（`^[A-Za-z0-9]{1,32}$`），超长或非法字符即时标红提示；
  - `硬件版本`：实时校验 `1..16` 位 ASCII 字母、数字或 `.`（`^[A-Za-z0-9.]{1,16}$`），如 `1.1`、`V1.1`；
  - `应用 PID`：仅 SLAM 显示可编辑（范围 `0x0002..0x00FF`，默认 `0x0002`）；USBHost 默认折叠在高级项中（默认 `0x0002`）；
  - **幂等与冲突处理**（对齐 `docs/notes.md` provision 规则）：
    - 若设备未配置：点击「写入产品配置」弹出二次确认框（强调“一次性写入，除管理员出厂擦除外不可更改”），确认后写入并回读验证。
    - 若设备已配置且表单输入与当前设备值 **完全一致**：提示绿色横幅「设备已配置且参数一致（already provisioned），无需重复写入」。
    - 若设备已配置且任一字段 **不一致**：主按钮禁用并显示红色冲突对比表（当前设备值 vs 输入值），明确说明“Boot 只允许写入一次，禁止覆盖”。
  - **产线连续扫码模式（待定）**：回车自动跳字段与接入新板自动清空序列号框的能力暂列为待定项，待产线作业确认后再行启用。

---

### 4.4 管理员页（Admin，仅 SLAM Boot 且 `FWUP Cap bit 5` 置位）

- **可见性**：仅当产品描述启用 `admin` 且当前连接设备为 Boot Recovery 且 `FWUP Cap bit 5 (0x20)` 置位时可用（App 态提示需进入 Boot；USBHost 产品描述不包含此页，直接隐藏）。
- **两步认证工作流**：
  1. **步骤 1 · 获取挑战与签名认证**：
     - 点击「获取 TRNG 挑战」（`ADMIN_CHALLENGE 0x20`），展示 32 字节十六进制 Challenge（支持一键复制）。
     - 签名方式：选择本地管理员 ECDSA-P256 私钥文件（说明“私钥仅在本地进程内签名 `SHA-256("HC32-FWUP-ADMIN-V1" || challenge)`，绝不发送给设备或落盘保存”）或粘贴外部工具生成的 64 字节 `r||s` 原始签名。
     - 点击「提交认证」（`ADMIN_AUTH 0x21`）；注明每次挑战仅允许一次尝试，失败（`VERIFY_ERROR`）需重新获取挑战。
     - 认证成功后顶部亮起「管理员已授权（当前会话有效）」状态条，说明断开、超时、`ABORT`、`BEGIN`、新 `HELLO` 或新的 `ADMIN_CHALLENGE` 均会自动撤销管理员权限。
  2. **步骤 2 · 出厂擦除（`FACTORY_ERASE 0x22`，高危区）**：
     - 未认证前禁用；认证后启用危险红色按钮。
     - 明确列出擦除范围与断电安全顺序：依次擦除 `Secondary → Scratch → Primary → product_kv` 并复位，**保留 `app_kv` 应用配置分区**；擦除后设备停留在 Recovery 并恢复未产测状态。
     - 点击后弹出高危双确认框：要求手动输入设备序列号确认执行。

---

### 4.5 Debug 页

Debug 仅存在于 **App 运行态**（Boot Recovery 无 DBG1 接口；若当前处于 Boot 态，页面显示引导说明并提供「重启至 App」按钮）。

#### 4.5.1 Debug 公共顶栏（SLAM 与 USBHost 共有）
- **流式推送控制**（`STREAM_SET 0x03`）：
  - 遥测流开关（`mask bit0`）与日志流开关（`mask bit1`）独立切换；
  - 遥测推送周期选择（`100 ms` / `250 ms` / `500 ms` / `1000 ms` / `2000 ms` / `5000 ms`，对应协议 `100..5000 ms`）；
  - 手动单次拉取按钮（`TELEMETRY_GET 0x02`）。
- **维护解锁状态条（`UNLOCK 0x20`）**：
  - 锁定态：琥珀锁图标 + 「配置与控制已锁定（只读）」+ 「解锁维护模式」按钮（自动填入 `PRODUCT_CONFIG_GET` 序列号；若未产测序列号为空，则按 `notes_p2.md` 约束禁用写解锁并提示「请先在 Boot Recovery 完成产测配置」，保留所有只读查看）。
  - 解锁态：绿色开锁图标 + **60 s 无操作自动回锁倒计时**（每次发 DBG1 请求重置计时，HELLO 或复位后失效）。
- **正常重启按钮**：`DBG1 REBOOT(0)`（需解锁，二次确认）。

#### 4.5.2 USBHost Debug 四子页（按 `notes_p2.md` 精确映射）

##### 子页 A：链路（Link）
1. **当前下游 USB 串口设备卡（TLV `0x60`）**：
   - 未连接下游 USB 设备（TLV `0x60` 省略）时，显示紧凑空态提示：“USBFS 根口/Hub 暂无活跃下游串口设备（V1.1 板不提供 VBUS，请确认外部 5V 供电已接通）”。
   - 已连接时双列展示：
     - Hub 拓扑路径：`根口直连 (hub_port=0)` 或 `外部 Hub · 下游口 N (1–4)`
     - 设备标识：`VID:PID`（如 `1A86:7523`）、`bcdDevice`（如 `0x0264`）
     - 匹配驱动：映射 `driver_index`（`ch34x` / `cp210x` / `ftdi` / `pl2303` / `cdc_acm` / `ch9102`）
     - 芯片版本：CH34x 显示十六进制（如 `0x31`）；其他驱动值为 `0` 时明确显示「未报告 (—)」
     - Bulk IN 最大包长：`bulk_in_mps`（如 `64 B`）
     - USB 字符串：厂商（Manufacturer）、产品（Product）、序列号（Serial），最长 43 B 原样显示
2. **USB 侧波特率自动适应面板（TLV `0x61`）**：
   - 顶部状态行：
     - 当前模式：`自动 (auto)` / `固定 (fixed)`
     - 探测状态徽章：`探测中 (probing)`（蓝脉冲） / `已锁定 (locked)`（绿） / `无数据 (no_data)`（琥珀） / `未连接 (disconnected)`（灰）
     - 当前生效波特率（大号等宽字，如 `115200 bps · 8N1`）
     - 两个显式操作按钮（符合设计 §4.2）：
       - **「重新探测」**（`0x44 REPROBE`，仅当 DBG1 `cap bit 8` 置位且已解锁且当前为 `auto` 活动端口时可用；否则悬浮说明不可用原因）
       - **「设为固定值」**（将当前锁定波特率写入 `usb.baud` 并将 `usb.baud_mode` 设为 `fixed`，需已锁定且已解锁，弹出简短确认说明“下次 USB 会话生效”）
   - **各候选波特率探测结果矩阵**（`count × (baud, result)`）：
     - 网格芯片样式展示所有探测候选（学习值 / 首选值 / 8 档常用值去重列表）及其状态颜色：
       - `0 untested`（灰·未测）
       - `1 locked`（绿·已锁定）
       - `2 no_data`（琥珀·无数据 3s）
       - `3 bad_data`（红·校验失败 2.5s）
       - `4 unsupported`（灰红·驱动不支持）
       - `5 lost`（橙·失锁重探 10s）
   - 折叠注释行：提示“仅输出 1 Hz 单句 NMEA 的设备可能达不到 500 ms 连续 2 帧锁定判据，请改用 fixed 模式”。
3. **固件已编入驱动列表（`0x43 DRIVER_LIST`，只读，需 DBG1 `cap bit 6`）**：
   - 紧凑表格：驱动索引、驱动名（`ch34x`、`cp210x`、`ftdi`、`pl2303`、`cdc_acm`、`ch9102`）、启用状态（对应 `usb.driver_enable`）、支持的 `VID:PID` 列表（`cdc_acm` 计数为 0 时显示「按 USB CDC ACM 接口类匹配」；`ch9102` 显示 `1A86:55D3 / 1A86:55D4` 等 WCH 指定表）。

##### 子页 B：统计（Stats）
- **核心计数器网格**（TLV `0x62`–`0x66`、`0x01`、`0x40`、`0x41`）：
  - `送往转发环（rx_to_ring, 0x62）`：累计字节 + 实时速率（B/s）
  - `已发送转发（tx_sent, 0x63）`：累计字节 + 实时速率（B/s）
  - `转发环丢弃字节（drop, 0x64）`：为 `0` 呈中性色，`> 0` 呈琥珀/红告警
  - **`转发环溢出次数（overflow, 0x65）`**：重点监控指标！`> 0` 时高亮红色边框与告警徽章，并提示检查 `usb.baud` 与 `uart.baud` 速率匹配
  - `USB 错误数（usb_errors, 0x66）`：STALL/控制请求拒绝等错误累计，`> 0` 告警
  - `调试/日志事件丢弃数（TLV 0x40）`：EasyLogger IN 事件丢弃与日志环形缓冲溢出之和
- **系统运行态摘要条**：
  - 设备运行时间 `uptime_ms`（格式化为 `Xd HH:MM:SS.mmm` + 原始 ms）
  - 上次复位原因 `RMU_RSTF0 (0x41)`：展示十六进制原始值，并按 HC32F460 `RMU_RSTF0` 完整位表逐位解码（标志在清除前保持锁存，可同时置位多个；未知位保留原始 hex 展示）：
    - `0x001 PORF`（上电复位）、`0x002 PINRF`（引脚复位）、`0x004 BORF`（欠压复位）、`0x008 PVD1RF`（PVD1 复位）、`0x010 PVD2RF`（PVD2 复位）、`0x020 WDRF`（通用看门狗复位）、`0x040 SWDRF`（专用看门狗复位）、`0x080 PDRF`（掉电唤醒复位）、`0x100 SWRF`（软件复位）
- **实时趋势迷你图**：近 60 秒转发速率曲线（B/s）与 overflow 事件竖线标记。
- **操作按钮**：「清零统计」（`0x42 CLEAR_STATS`，仅当 DBG1 `cap bit 7` 置位时显示，且需已解锁方可执行；清零转发/USB错误/日志溢出计数）。

##### 子页 C：配置（Config）
完整映射 `notes_p2.md` Key 1–12，按职责分为 4 组，每项行内包含：**配置名 & Key、当前值控件、默认值提示、生效时机徽章、修改脏标记（圆点）**。

| 分组 | Key | 配置项 | 控件类型与合法范围 | 生效时机徽章 |
| --- | ---: | --- | --- | --- |
| USB 串口参数 | 1 | `usb.baud_mode` | 分段切换：`auto (0)` / `fixed (1)` | 下次 USB 会话 |
| USB 串口参数 | 2 | `usb.baud` | 组合下拉/数字输入：`1200–921600` bps（附常用快捷档位） | 下次 USB 会话 |
| USB 串口参数 | 3 | `usb.data_bits` | 分段选择：`5` / `6` / `7` / `8`（`auto` 模式下标注“仅 fixed 生效”） | 下次 USB 会话 |
| USB 串口参数 | 4 | `usb.parity` | 分段选择：`none (0)` / `odd (1)` / `even (2)` | 下次 USB 会话 |
| USB 串口参数 | 5 | `usb.stop_bits` | 分段选择：`1` / `2` | 下次 USB 会话 |
| USB 串口参数 | 6, 7 | `usb.dtr` / `usb.rts` | 双独立开关：`off (0)` / `on (1)`（提示部分模块受 DTR/RTS 复位控制） | 下次 USB 会话 |
| 驱动与端口 | 8 | `usb.driver_enable` | 6 路复选框位掩码（bit0–5：`ch34x` / `cp210x` / `ftdi` / `pl2303` / `cdc_acm` / `ch9102`） | 下次 USB 枚举 |
| 驱动与端口 | 9 | `usb.port_select` | 模式下拉 + 参数输入：`first (0)` / `hub_port:1..4 (1..4)` / `vid_pid:XXXX:YYYY ((VID<<16)\|PID, VID≠0)` | 下次 USB 会话 |
| USART3 维护/输出 | 10 | `uart.baud` | 下拉/数字输入：`9600–230400` bps（注明 MAX3232 250 kbps 硬件上限） | **下次复位生效** |
| 监控日志 | 11 | `log.level` | 分段选择：`error (1)` / `warn (2)` / `info (3)` / `debug (4)` | 启动/下次会话 |
| 监控日志 | 12 | `log.period_ms` | 数字输入：`1000–60000` ms | 启动/下次会话 |

关键交互与告警规则：
1. **波特率吞吐告警（`usb.baud > uart.baud`）**：
   - **编辑期前置预警**：只要表单中 `usb.baud > uart.baud`（无论当前是 `auto` 还是 `fixed`），配置区顶部立即显示非阻断型琥珀色提示条：“当前 USB 波特率（如 460800）高于 USART3 波特率（115200），持续高流量输入会导致转发环溢出；RTCM 平均速率较低时仍可保存。”
   - **写入期协议回执告警**：后端收到 `CONFIG_SET` 成功体附加 TLV `67 01 01` 时，弹出/固定展示明确警告横幅（不标为失败！）：“配置已保存，设备返回吞吐告警（TLV 0x67）：持续流量可能超过串口吞吐，请在『统计』页观察 `overflow` 计数。”
2. **修改 `uart.baud` 后的引导**：保存成功后弹出提示条：“`uart.baud` 已写入 Flash，当前会话继续保持旧波特率不断开；下次复位后生效，上位机将自动重新匹配新波特率。”并提供快捷「立即复位生效」按钮。
3. **保存与重置**：
   - 未解锁时所有控件只读，顶部提示「点击解锁维护模式后可修改」；
   - 支持「保存全部修改（显示修改项数）」与「放弃修改」；注意 `CONFIG_SET` / `CONFIG_RESET` 属于 **非幂等命令**，请求在途期间禁用重复提交且超时绝不自动重发；
   - 「恢复默认配置」（`CONFIG_RESET`）：二次确认中明确说明“仅恢复 12 项运行配置为默认值，已学习的 `usb.learned_baud`（最多 4 条 VID:PID）将保留”。
4. **不可配置项声明**：底部灰色注释行明确注明“看门狗周期、`BulkTimeoutMs`、4096 B 缓冲容量与任务优先级为固件锁定参数，不开放配置”。

##### 子页 D：日志（Logs）
- 展示 `EVT_LOG`（EasyLogger 环形缓冲，20 条、每条 ≤ 200 B）。
- 顶部过滤栏：级别多选徽章（`A/Assert`、`E/Error`、`W/Warn`、`I/Info`、`D/Debug`、`V/Verbose`）、关键字搜索框、自动滚底/暂停滚动开关（暂停时冻结视图渲染并缓存在途新日志、显示待合并条数）、清空视图、导出 `.log` 文件、右侧常驻 **「事件/日志丢弃计数（TLV `0x40`，EasyLogger IN 丢弃 + 环形缓冲溢出之和）」** 徽章（`> 0` 标琥珀提示有条目丢失）。
- 日志列表使用等宽字体展示：`[设备 uptime_ms] [级别色块] 日志正文`。

#### 4.5.3 SLAM Debug 四子页（按 `DEBUG_LINK_V1.md` 对齐）
- **遥测（Telemetry）**：
  - 电源设备探测掩码（`0x10`：MP2762A / BQ `0x0B` / BQ `0x0C` / HUSB238 在线指示灯）；
  - 双 BQ40Z50 电池包对比卡（`0x50` SLAM 主板电池包 `0x0B`（仅监测）、`0x51` J2 手柄电池包 `0x0C`（由 MP2762A 充电））：电压（mV）、电流（mA，充正放负）、SoC（%）、温度（°C，由 0.1 K 换算）、剩余/满充容量、循环次数、请求充电电压/电流，及 `0x11` 身份块；缺包时明确标“未响应/未接入”；
  - MP2762A 充电器状态与回读（`0x12`/`0x13`）：充电阶段（未充电/预充/快充/完成）、故障位、换算后的 VBAT/VSYS/ICHG/VIN/IIN、结温 `T(°C) = (903 - code) / 2.578`；
  - 固件充电控制决策（`0x14`：模式 active/suspended/wake_probe、allowed、目标 mV/mA、输入限流、电源上限、结果码）与 HUSB238 PD 状态（`0x15`）；
  - 系统健康：`uptime_ms`、`loop_count`、`i2c_recoveries (0x42)`、`usb_update_errors (0x31)`、`last_reset_cause (0x41)`。
- **配置（Config）**：`charge_enable`、`charge_current_limit`（100–2000 mA，标注“100–179 mA 因 MP2762A 硬件限制等同禁用充电”）、`charge_voltage_limit`（7425–8400 mV）、`input_current_limit`（100–3000 mA）、`telemetry_period`（100–5000 ms）、`led_override`（0–4，标注“仅运行时生效，不入 Flash”）。
- **寄存器（Registers，仅 DBG1 `cap bit 3` 置位）**：只读白名单工具——选择目标芯片（`0 MP2762A 0x5C`、`1 BQ40Z50 0x0B`、`2 BQ40Z50 0x0C`、`3 HUSB238 0x08`）、起始寄存器地址 `0x00–0xFF`、读取长度 `1–32` 字节，结果以标准 Hex + ASCII + Bit7..Bit0 二进制拆解表展示（明确标注只读无写入接口）。
- **日志（Logs）**：与 USBHost 日志子页复用同一组件。

---

### 4.6 RTCM 监视页（仅 USBHost App）

基于上位机 `core/framing` 旁路分流与 `core/rtcm` 解析器（`0xD3` 前导 + 10-bit 长度 + CRC24Q）。

- **顶部状态与控制栏**：
  - 监视开关（启动/暂停被动旁路接收）、统计窗口切换（`1 s` / `5 s` / `10 s` 滑动窗口）、清零统计、导出/录制原始 `.rtcm3` 文件（展示录制时长与已写字节）。
  - **混合传输分流健康指示器**（对应设计 D3 / `FR-FWD-03`）：并排展示「旁路 RTCM 有效帧数」、「已剥离 FWUP/DBG1 维护帧数」、「CRC24Q 错误帧数（`> 0` 标红）」、「非 RTCM 旁路字节（如 NMEA/噪声）」，直观验证维护应答插入时 RTCM 流零损坏。
- **总览 KPI 紧凑条（4 列）**：
  - 总消息速率（`msg/s`）
  - 净数据吞吐（`B/s` 与等效 `bps`，附与当前 `uart.baud` 理论上限的占比进度条，超过 70% 标琥珀预警）
  - 活跃消息类型数（如 `6 种`）
  - CRC24Q 校验通过率（如 `100.00%`）
- **核心视图：按 RTCM 消息类型速率表**：
  | 列 | 说明 |
  | --- | --- |
  | 消息类型 (ID) | 等宽加粗，如 `1005`、`1077`、`1087`、`1097`、`1127`、`1230` |
  | 语义说明 | 内置常见 RTCM3 消息字典，未知 ID 显示「自定义/未知消息」 |
  | 实时频率 | `Hz`（如 `1.00 Hz`、`0.20 Hz`），带轻量活跃度横向条 |
  | 字节速率 | `B/s` 与占总流量的百分比 |
  | 平均/最新帧长 | 如 `218 B`（含 3B 头 + 载荷 + 3B CRC24Q） |
  | 累计帧数 | `tabular-nums` |
  | 最近到达 | 距今毫秒数（如 `180 ms 前`；超过 5 s 未见自动置灰标注「超时」） |
- **辅助视图（底部或可折叠分栏）**：
  - 实时总速率（B/s）近 60 s 折线图；
  - 点击表格中任意消息类型，展开该消息最近一帧的载荷摘要与十六进制预览（供现场核对基准站 ID / 卫星数）。
- **无数据空态**：
  - 若下游 USB 串口未锁定（来自 DBG1 `0x61` 状态为 `probing` / `no_data` / `disconnected`），直接联动提示：“USBHost 下游当前处于『探测中 / 无数据』状态，探测期间固件静默不转发数据，锁定后此处将自动出现 RTCM 流”并提供跳转到 `Debug → 链路` 的快捷链接。

---

## 5. 按产品描述与 Capability 的显隐规则

### 5.1 产品描述模型（与 `devtool catalog` 对齐）

各产品从各自的 `descriptor.json` 注册静态描述，连接协商后直接调用 `Device.VisibleFeatures()` 将当前运行模式与 `FWUP`、`DBG1` 两套 capability 位分别匹配，按 `Feature.Page` 分组即可驱动前端装配：

```json
{
  "id": "usbhost",
  "name": "USBHost",
  "transport": { "kind": "serial", "auto_baud": true, "boot_baud": 115200 },
  "mode_source": "fwup_hello",
  "identity_source": "product_config",
  "features": [
    { "page": "upgrade", "id": "install", "mode": "boot", "fwup": 7 },
    { "page": "upgrade", "id": "enter_recovery", "mode": "app", "fwup": 16 },
    { "page": "slots", "id": "slot_info", "mode": "boot", "fwup": 64 },
    { "page": "production", "id": "identity", "fwup": 8 },
    { "page": "production", "id": "provision", "mode": "boot", "fwup": 8 },
    { "page": "debug", "id": "link", "mode": "app", "dbg1": 1 },
    { "page": "debug", "id": "logs", "mode": "app", "dbg1": 2 },
    { "page": "debug", "id": "config", "mode": "app", "dbg1": 4 },
    { "page": "debug", "id": "debug_reboot", "mode": "app", "dbg1": 16 },
    { "page": "debug", "id": "stats", "mode": "app", "dbg1": 32 },
    { "page": "debug", "id": "drivers", "mode": "app", "dbg1": 64 },
    { "page": "debug", "id": "clear_stats", "mode": "app", "dbg1": 128 },
    { "page": "debug", "id": "reprobe", "mode": "app", "dbg1": 256 },
    { "page": "rtcm", "id": "rtcm", "mode": "app" }
  ]
}
```

### 5.2 三层显隐决策矩阵

界面元素存在四种最终状态：
- **隐藏（Hidden）**：产品描述未声明该功能，用户永不看到无关入口；
- **模式引导（Mode-Gated）**：产品支持该功能，但设备当前处于另一运行态（如 App 下访问槽信息、Boot 下访问 Debug）；导航标签仍显示但带模式图标，点击后呈现清晰的「需切换模式 + 一键切换按钮」引导页；
- **禁用/只读（Capability/Lock-Gated）**：当前模式正确，但设备固件未声明对应 Capability 位或未 `UNLOCK`；保留可见以维持位置记忆，禁用操作并附精确原因提示；
- **可用（Active）**：完整交互。

| 功能页 / 关键动作 | 产品声明要求 | 所需运行态 | 所需协议 Capability / 状态 | 不满足时的 UI 行为 |
| --- | --- | --- | --- | --- |
| **升级页** | `pages.upgrade` | App 或 Boot | App：`FWUP bit4 (REBOOT)`；Boot：`bit0-2` | 始终可用（App 态自动编排 `REBOOT(1)→Boot→安装`） |
| **槽信息页** | `pages.slotInfo` | Boot | `FWUP bit6 (CapSlotInfo)` | SLAM 隐藏；USBHost App 态显示引导页 + 一键进 Boot；旧 Boot 无 bit6 时提示固件不支持 |
| **产测页（只读）** | `pages.provision` | App 或 Boot | `FWUP bit3 (CapProductConfig)` | App/Boot 均展示当前序列号与硬件版本 |
| **产测写入表单** | `pages.provision` | Boot | Boot + `FWUP bit3` + 未配置 | App 态置灰并引导进 Boot；已配置显示只读锁定/幂等提示 |
| **管理员页** | `pages.admin` | Boot | `FWUP bit5 (CapAdmin)` | USBHost 隐藏；SLAM App 态引导进 Boot；SLAM Boot 未编入公钥(bit5=0) 提示固件未启用管理员功能 |
| **Debug 页** | `pages.debug.enabled` | App | `DBG1 HELLO` 成功 | Boot 态显示引导页 + 一键重启至 App |
| Debug · 遥测/链路 | `tabs` 含 `telemetry`/`link` | App | `DBG1 bit0 (CapTelemetry)` | 未置位禁用 |
| Debug · 日志 | `tabs` 含 `logs` | App | `DBG1 bit1 (CapLogs)` | 未置位禁用 |
| Debug · 配置读取/修改 | `tabs` 含 `config` | App | 读取 `DBG1 bit2`；修改额外需 `UNLOCK` | 未解锁时只读 + 顶栏解锁提示 |
| Debug · 寄存器 | `tabs` 含 `registers` | App | `DBG1 bit3 (CapRegRead)` | USBHost 隐藏（`tabs` 不含且 bit3=0）；SLAM 可用 |
| Debug · 驱动列表 | USBHost `link` | App | `DBG1 bit6 (0x40)` | 无 bit6 隐藏驱动列表区 |
| Debug · 清零统计 | USBHost `stats` | App | `DBG1 bit7 (0x80)` + `UNLOCK` | 无 bit7 隐藏；未解锁置灰 |
| Debug · 重新探测 | USBHost `link` | App | `DBG1 bit8 (0x100)` + `UNLOCK` + `auto` 活动端口 | 无 bit8 隐藏；非 auto/无设备时置灰并 tooltip 解释 |
| **RTCM 监视页** | `pages.rtcmMonitor` | App | 串口旁路分流启用 | SLAM 隐藏；USBHost Boot 态显示引导页（Boot 不转发 RTCM） |

---

## 6. 错误、断开、超时与无设备空状态设计

遵循“不道歉、不模糊、说清发生了什么与下一步怎么做”的工程文案原则。

### 6.1 无设备 / 未连接空状态（Empty State）
主工作区居中呈现紧凑排查卡片（不出现夸张插画），按左侧扫描结果区分两类文案：
- **未扫描到设备或串口（`devices.length == 0`）**：标题为「未检测到已连接设备」，提示检查连接并重新扫描；
- **已扫描到设备或串口但未连接（`devices.length > 0`）**：标题为「尚未连接设备」，提示用户在左侧列表选择目标并点击连接，避免与“未扫描到设备”混淆；
- 并排两列检查清单：
  - **SLAM（USB）**：检查 USB 线连接与供电；Windows 确认 WinUSB 驱动已匹配（MS OS 2.0）；Linux 确认 `udev` 权限允许访问 VID `0xCAFE`。
  - **USBHost（RS232/串口）**：检查 USB 转 RS232 适配器与 TX/RX 交叉接线；确认端口未被其他串口助手占用。
- 主操作按钮：**「重新扫描设备」**；次操作按钮：**「串口捕获 Boot 300ms 窗口」**。

### 6.2 断开连接状态（Disconnected）
严格区分两类断开：
1. **预期内断开（Reconnecting）**：发生在 `REBOOT(0/1)`、`COMMIT` 或 `FACTORY_ERASE` 之后。
   - 顶栏与步骤器显示蓝色「等待设备重连」态 + 已等待秒数 / 剩余超时秒数（如“正在等待 USB 重枚举…”或“正在以 115200 握手 Boot…”），不弹出错误告警。
2. **意外断开（Unexpected Disconnect）**：线缆拔出、设备掉电、串口句柄失效。
   - 顶部插入红色不可忽视横幅：「连接已中断 — `/dev/ttyUSB0` 已拔出或无响应」+ 「重新扫描/重连」按钮；
   - **升级中途意外断开 / 超时的三态安全判定**：
     1. **未提交态（发生在 `COMMIT` 发出之前）**：明确告知“尚未提交更新，设备原有 Primary 固件未受影响，重新连接后可安全重试升级”；
     2. **结果未知态（`COMMIT` 已发出但应答丢失 / 超时 / 断开）**：严禁自动重发 `COMMIT` 或立即重复刷写！顶部提示琥珀/红告警「COMMIT 结果未知 — 设备可能已标记待升级并复位」，引导用户按以下核对步骤恢复：
        - 重新连接设备并核对设备序列号；
        - 若仍在 Boot Recovery，先调用 `SLOT_INFO` 检查 Secondary 是否为 pending（`swap_magic=good` 且 `image_ok=0`）；若已 pending，则等待复位完成镜像交换后再重连核对 App 版本（`DEVICE_INFO`）；
        - 若已进入 App，直接读取 `DEVICE_INFO` 核对当前运行版本：若为目标新版本即确认升级成功；若仍为旧版本且无 pending 槽，再安全重新发起升级；
     3. **已确认提交态（发生在 `COMMIT` 收到 `OK` 应答之后）**：明确告知“固件已成功提交为待升级状态；请重新上电/接回线缆后核对设备新版本与序列号，无需重复刷写”。

### 6.3 命令超时与协议错误状态（Timeout & Errors）
- **超时透明化**：串口超时按 `帧字节 × 10 / 波特率 + 处理时间` 动态计算（`BEGIN` 4 s、`END` 3 s、`SLOT_INFO` 3 s、常规 200 ms）。当命令超时后，错误详情折叠区展示具体上下文（例如：`CMD=SLOT_INFO, baud=115200, timeout=3009ms, retries=3`）。
- **幂等 vs 非幂等 / 有副作用命令恢复策略**：
  - **幂等只读/顺序命令**（`HELLO`、`DEVICE_INFO`、`PRODUCT_CONFIG_GET`、`SLOT_INFO`、`TELEMETRY_GET`、`STATS`、`CONFIG_LIST`、`CONFIG_GET`、`DRIVER_LIST`、`REG_READ`、`DATA` 等）：底层按策略自动重试（最多 3 次，重发完全一致帧字节），仍失败后提供「重试」按钮。
  - **非幂等 / 有副作用命令（严禁超时后自动盲目重发）**，超时或断开一律进入「结果未知」提示并按表执行重连核对：

| 命令 | 风险说明 | 重连 / 刷新核对步骤 |
| --- | --- | --- |
| `FWUP COMMIT (0x13)` | 设备可能已标记试运行并复位 | 重连核对序列号 → 若在 Boot 先查 `SLOT_INFO`（pending 则等待交换完成），随后查 App `DEVICE_INFO` 核对新版本；仅当确认无 pending 且仍为旧版本时才重新安装 |
| `FWUP PRODUCT_CONFIG_SET (0x04)` | 一次性写入 `product_kv`，不可覆盖 | 重连后调用 `PRODUCT_CONFIG_GET` 核对 `provisioned` 与字段值；若一致则视为成功，未写入再提交 |
| `FWUP ADMIN_AUTH (0x21)` | 单次挑战已消耗，重发同签名必失败或状态不确定 | 不重发旧签名；重新调用 `ADMIN_CHALLENGE (0x20)` 获取新挑战并重新签名认证 |
| `FWUP FACTORY_ERASE (0x22)` | 擦除多分区并复位，权限同步撤销 | 重新扫描连接 → 检查设备是否停留在 Boot Recovery 且 `PRODUCT_CONFIG_GET` 显示 `provisioned=false`、`DEVICE_INFO` App 版本为 `0.0.0` |
| `FWUP REBOOT (0x05)` / `DBG1 REBOOT (0x40)` | 设备可能已复位或切入 Recovery | 关闭旧连接并重新发现/连接（含串口波特率自动匹配或 115200 Boot 握手），检查当前运行模式与序列号 |
| `DBG1 CONFIG_SET (0x12)` / `CONFIG_RESET (0x13)` | 已落盘 `app_kv` 时重发可能覆写或引发预期外副作用 | 调用 `CONFIG_LIST` / `CONFIG_GET` 回读设备实际存储值，确认是否已生效后再决定是否重新提交 |
| `DBG1 CLEAR_STATS (0x42)` | 计数清零后再次执行会丢失新采集周期数据 | 调用 `STATS` / `TELEMETRY_GET` 观察计数器是否已归零，由用户决定是否再次清零 |
| `DBG1 REPROBE (0x44)` | 触发重探测会短时暂停下游转发 | 调用 `TELEMETRY_GET` 查看 TLV `0x61` 的 `state`（是否已进入 `probing` 或重新 `locked`），由用户决定是否再次触发 |
- **典型协议状态码人类可读映射**：
  - `FWUP UNSUPPORTED_COMMAND (3)` → “当前运行模式不支持此命令（如在 App 态执行安装或查槽信息），请先进入 Boot Recovery。”
  - `FWUP IMAGE_TOO_LARGE (7)` → “镜像超出目标槽容量上限，请检查编译链接脚本与目标板型。”
  - `FWUP VERIFY_ERROR (10)` → “镜像回读 CRC 或管理员签名校验失败，请重试或检查签名密钥。”
  - `DBG1 LOCKED (3)` → “维护模式已锁定或 60 s 超时已过期，请点击『解锁』后重试。”
  - `DBG1 OUT_OF_RANGE (5)` → “参数超出设备允许范围，已回退显示设备当前值。”
  - `DBG1 DEVICE_ERROR (7)`（`REPROBE` 返回）→ “当前无处于 auto 模式的活动下游 USB 串口设备，无法触发重新探测。”

---

## 7. 亮色 / 暗色主题设计 Token

主题通过根元素 `data-theme="light" | "dark"` 切换，默认跟随操作系统 `prefers-color-scheme` 并持久化用户偏好。所有正文与关键标签满足 WCAG AA 对比度（≥ 4.5:1），状态色兼顾色弱区分（配图标 + 文本，不单靠颜色传递信息）。

### 7.1 色彩 Token 表

| Token 名称 | 暗色主题（Dark，研发夜班默认推荐） | 亮色主题（Light，产线强光默认推荐） | 用途 |
| --- | --- | --- | --- |
| `--bg-canvas` | `#0E1116` | `#F3F5F8` | 应用最底层画布、左侧设备栏底色 |
| `--bg-surface` | `#151A22` | `#FFFFFF` | 主面板、表格容器、表单卡片 |
| `--bg-elevated` | `#1C232E` | `#F8FAFC` | 悬浮工具条、表头、次级输入框、选中态底色 |
| `--bg-inset` | `#0B0E13` | `#ECEFF4` | 日志终端、Hex 寄存器矩阵、代码/帧检查器底色 |
| `--border-subtle` | `#242D3B` | `#E2E8F0` | 网格线、面板分隔线 |
| `--border-strong` | `#344155` | `#CBD5E1` | 输入框边框、按钮边框、高密度分割 |
| `--text-primary` | `#E6EDF3` | `#111827` | 标题、主要数值、正文 |
| `--text-secondary` | `#9AA7B8` | `#475569` | 字段标签、表头、次要描述 |
| `--text-muted` | `#8494A7`（对 `#1C232E` 实测 `5.10:1`） | `#526075`（对 `#ECEFF4` 实测 `5.54:1`） | 占位符、单位、不可用提示 |
| `--accent-primary` | `#2563EB`（配 `#FFFFFF` 实测 `5.17:1`） | `#1D4ED8`（配 `#FFFFFF` 实测 `6.70:1`） | 主操作按钮背景、焦点环 |
| `--accent-primary-hover` | `#1D4ED8` | `#1E40AF` | 主按钮悬停 |
| `--accent-fg` | `#60A5FA`（对 `#151A22` 实测 `6.87:1`） | `#1D4ED8`（对 `#FFFFFF` 实测 `6.70:1`） | 导航激活态文字、链接与折线描边 |
| `--accent-soft` | `rgba(37, 99, 235, 0.18)` | `rgba(29, 78, 216, 0.09)` | 选中行、活跃步骤底色 |
| `--status-ok` | `#22C55E` | `#15803D` | App 正常、RTCM/波特率锁定、签名通过、已配置 |
| `--status-ok-bg` | `rgba(34, 197, 94, 0.13)` | `#ECFDF3` | 成功徽章/横幅底色 |
| `--status-warn` | `#F59E0B` | `#B45309` | **Boot Recovery 态**、试运行未确认、波特率吞吐警告、未解锁 |
| `--status-warn-bg` | `rgba(245, 158, 11, 0.14)` | `#FFFBEB` | 警告与 Boot 模式底色 |
| `--status-err` | `#F87171`（叠 `--status-err-bg` 在 surface/elevated/inset 上实测 `5.49 / 4.97 / 6.16:1`） | `#B91C1C` | 错误文字、徽章、浅底危险按钮、日志 E/A 级别 |
| `--status-err-solid` | `#DC2626`（配 `#FFFFFF` 实测 `4.83:1`） | `#B91C1C`（配 `#FFFFFF` 实测 `6.47:1`） | 实心高危确认按钮背景（如 `FACTORY_ERASE`） |
| `--status-err-bg` | `rgba(239, 68, 68, 0.14)` | `#FEF2F2` | 错误与高危浅底色 |
| `--status-info` | `#38BDF8` | `#0369A1` | 探测中、传输中、重连等待 |
| `--status-info-bg` | `rgba(56, 189, 248, 0.14)` | `#F0F9FF` | 信息与进行态底色 |

### 7.2 排版、间距与圆角 Token

```css
:root {
  /* 字体栈：全本地系统字体，零外部网络请求 */
  --font-sans: "Inter", "Noto Sans SC", "PingFang SC", "Microsoft YaHei", system-ui, -apple-system, sans-serif;
  --font-mono: "JetBrains Mono", "Cascadia Mono", "SF Mono", "Consolas", ui-monospace, monospace;

  /* 字号阶梯（紧凑桌面密度） */
  --text-xs: 11px;   /* 徽章、表头、时间戳、状态栏 */
  --text-sm: 12px;   /* 表单标签、紧凑表格单元格、辅助说明 */
  --text-base: 13px; /* 正文、输入框、按钮 */
  --text-md: 15px;   /* 卡片区标题 */
  --text-lg: 18px;   /* 页面主标题、关键指标大号数值 */
  --text-xl: 22px;   /* 核心速率/波特率数字 */

  /* 间距基数 4px */
  --space-1: 4px;
  --space-2: 8px;
  --space-3: 12px;
  --space-4: 16px;
  --space-5: 20px;

  /* 克制工业圆角 */
  --radius-sm: 4px;  /* 徽章、输入框、小按钮 */
  --radius-md: 6px;  /* 面板、卡片、主按钮 */
  --radius-lg: 8px;  /* 模态确认框 */

  /* 极轻投影（亮色微弱，暗色以 1px 描边为主） */
  --shadow-modal: 0 12px 32px rgba(0, 0, 0, 0.32);
}
```

---

## 8. 前端与 Go 后端的事件/绑定接口映射（基于 `core.Client` / `core.Connection`）

> 本节的服务名、TypeScript 签名、事件表和待办是 P3 设计记录。现行服务位于 `devicetool/app`，前端使用 Svelte 5 和 Wails v3.1.0 bindings。当前操作与事件以 [生成的 Service 绑定](../frontend/bindings/devicetool/app/service.ts)、[事件定义](../frontend/bindings/events/index.ts) 和 [工程架构](architecture.md#遥测配置与界面更新) 为准。

### 8.1 `core` 门面与 Wails `app/` 服务层映射

| GUI 场景 / Wails Service 方法 | 底层 `core` 门面调用 | 关键语义与错误处理 |
| --- | --- | --- |
| 初始化与设备扫描 `DeviceService.Discover()` | `core.NewLocal()` → `Client.Discover(ctx)` | 可能同时返回已枚举 `[]core.Candidate` 与部分后端错误；UI 展示已发现设备并以非阻断提示条报告局部错误 |
| 连接 USB / 串口 `DeviceService.Connect(candidate, opts)` | `Client.Connect(ctx, candidate, core.ConnectOptions{BaudRate, CatchBootWindow, ExpectedDeviceSerial})` → `Connection.Device()` | 串口 `BaudRate=0` 触发 `core/baud` 自动匹配（被动 1.2s → 主动 150ms），`ErrNoMatch` 时引导用户使用 `CatchBootWindow: true`；展示 `Device.BaudEvidence`、`Device.BaudCacheError`；App 连接自动协商 DBG1，失败写入 `Device.DebugError` 但 FWUP 仍可用；身份不符返回 `core.ErrIdentityMismatch` |
| 断开连接 `DeviceService.Disconnect(connId)` | `Connection.Close()` | 释放传输、取消在途操作并关闭所有 `Subscription` |
| 页面与能力显隐 `Device.VisibleFeatures()` | `Connection.Device().VisibleFeatures()` | 直接按 `product.Feature{Page, ID}` 分组驱动页面/动作显隐 |
| 查询设备信息 / 产测 / 槽信息 | `Connection.DeviceInfo(ctx)` / `Connection.ProductConfig(ctx)` / `Connection.SlotInfo(ctx)` | 同设备存在在途请求时返回 `core.ErrBusy`，前端禁用并发重复点击 |
| 产测写入 `ProvisionService.Provision(connId, cfg)` | `Connection.Provision(ctx, fwup.ProductConfig)` | 仅 `product.ModeBoot` 允许（否则 `session.ErrCapability`）；成功后需重新连接或刷新 `Device()` 快照以更新身份 |
| 跨模式固件升级 `FirmwareService.StartUpgrade(connId, req)` / `AbortUpgrade(connId, jobId)` | 镜像预检：`image.Parse(data)`；App 态编排：`Connection.Reboot(ctx, fwup.RebootRecovery)` → `Close()` → `Client.Connect(BaudRate:115200, ExpectedDeviceSerial)` → `Subscribe()` → `Connection.Install(ctx, data)` → `Close()` → 重连 App（`ExpectedDeviceSerial`）；中止升级通过取消 `Install` 的 `ctx` 实现 | 必须先 `Subscribe` 再调用 `Install`；`Install` 发送进度事件 `Event.Upgrade`。`core` 的 `Install` 在任何失败（含 `ctx` 取消）时均通过 `fwup_client.go` 的 `defer execAbort` 尝试有界 `ABORT`（设备已提交/复位时由 `INVALID_STATE` 兜底），保证取消后设备安全留在 Boot；`BEGIN`/`DATA`/`END` 失步时自动 `ABORT → HELLO → 从偏移 0 重试一次`；`COMMIT` 绝不重发，若在 `COMMIT` 阶段应答丢失/超时/断开，`app/` 层持久化标记为 §6.2「结果未知态」并禁用重复升级直至完成 `SLOT_INFO + DEVICE_INFO` 核对；最终结果以 `Install` 返回值为准 |
| 正常/恢复重启 `DeviceService.Reboot(connId, target)` | `Connection.Reboot(ctx, fwup.RebootTarget)` | 成功后由 `app/` 关闭旧连接并驱动重新发现、重连与 `ExpectedDeviceSerial` 核对 |
| 空闲被动接收开关 `DeviceService.GetPassiveReceive` / `SetPassiveReceive` | `Connection.PassiveReceive()` / `Connection.SetPassiveReceive(ctx, bool)` | 控制串口/USB DBG1 通道的空闲被动读；当空闲读失败导致 `Event.PassiveReceive=false` 且附带 `Event.ReceiveError` 时，前端提示中断并提供「重新启用被动接收」按钮 |
| Debug Link 命令（遥测/配置/解锁/清零/重探测/驱动列表/寄存器） | `Connection.RequestDBG1(ctx, cmd, payload)` 配合 `core/protocol/dbg1` 编解码器（`EncodeDriverList`/`DecodeDriverInfo`、`USBHostConfigDefinitions`/`EncodeUSBHostConfigSet`/`DecodeConfigSetResult`、`DecodeTLVs`） | `CONFIG_SET` 解析附加 TLV `BaudWarningUSBExceedsUART`（`67 01 01`）；`STREAM_SET` 前必须先 `Connection.Subscribe`；`UNLOCK` 的 `serial` 必填；`CLEAR_STATS`/`REPROBE`/`CONFIG_SET`/`CONFIG_RESET`/`REBOOT` 均按 §6.3 非幂等处理 |
| RTCM 监视快照 `RtcmService.GetSnapshot(connId)` | `Connection.RTCMStats()` | 返回按 12 位消息类型聚合的 `[]rtcm.TypeStats`（最近 5 个 1 秒桶计算 Hz，空闲 5 秒归零）；由 `app/` 定时器（250 ms）推送 `rtcm:snapshot` 事件 |
| 实时事件消费（Go → Frontend） | `sub := Connection.Subscribe(ctx, 32)` 读取 `sub.Events`（`Event{Debug, Upgrade, PassiveReceive, ReceiveError}`）与 `sub.Dropped()` | `Debug` 分流 `EVT_TELEMETRY` / `EVT_LOG`；`PassiveReceive (*bool)` 同步空闲接收开关状态，`ReceiveError` 通知前端空闲被动读异常中断并提供恢复入口；`sub.Dropped() > 0` 在状态栏提示前端背压丢弃 |

> **需后续在 `app/` 或 `core` 补充的薄封装项**：`ADMIN_CHALLENGE` / `ADMIN_AUTH` / `FACTORY_ERASE` 在 `core/protocol/fwup` 与 `core/session` 已有协议支撑，当前 `core.Connection` 尚未暴露对应方法；RTCM 监视的启停开关 `SetMonitorEnabled`、统计清零 `ClearStats` 与原始 `.rtcm3` 录制落盘需在 `app/` 层包装（或为 `core.Connection` 增加薄方法）。

### 8.2 Wails Service 绑定接口（TypeScript 签名示意）

```ts
// 1. 设备发现与连接（映射到 core.Client / core.Connection）
interface DeviceService {
  Discover(): Promise<{ candidates: Candidate[]; partialError?: string }>;
  Connect(candidate: Candidate, opts?: {
    baudRate?: number;            // 0 或省略表示自动匹配
    catchBootWindow?: boolean;    // 固定 115200 捕获 300ms Boot 窗口
    expectedDeviceSerial?: string;
  }): Promise<DeviceSessionSnapshot>; // 含 Device、VisibleFeatures、BaudEvidence、BaudCacheError、DebugError
  Disconnect(connId: string): Promise<void>;
  RefreshDeviceInfo(connId: string): Promise<DeviceInfoResponse>;
  Reboot(connId: string, target: 'app' | 'recovery'): Promise<void>;
  GetPassiveReceive(connId: string): Promise<boolean>;                 // 映射到 Connection.PassiveReceive()
  SetPassiveReceive(connId: string, enabled: boolean): Promise<void>;  // 映射到 Connection.SetPassiveReceive(ctx, enabled)
}

// 2. 固件镜像预检、升级编排与槽信息（映射到 image.Parse / Connection.Install / SlotInfo）
interface FirmwareService {
  PickImageFile(): Promise<string>;
  InspectImage(filePath: string, connId?: string): Promise<ImageInspection>;
  StartUpgrade(connId: string, req: {
    imagePath: string;
    skipProvisionCheck?: boolean;
  }): Promise<{ jobId: string }>;
  AbortUpgrade(connId: string, jobId: string): Promise<void>; // 取消 Install ctx，由 core 执行有界 ABORT 并留在 Boot
  GetSlotInfo(connId: string): Promise<SlotInfoResponse>;
}

// 3. 产测配置（映射到 Connection.ProductConfig / Provision）
interface ProvisionService {
  GetProductConfig(connId: string): Promise<ProductConfig>;
  Provision(connId: string, cfg: {
    deviceSerial: string;
    hardwareVersion: string;
    applicationPid: number;
  }): Promise<{ result: 'written' | 'already_provisioned_match'; config: ProductConfig }>;
}

// 4. 管理员认证与出厂擦除（仅具备 CapAdmin 的 Boot；需在 core.Connection 或 app/ 补暴露）
interface AdminService {
  RequestChallenge(connId: string): Promise<{ challengeHex: string }>;
  AuthenticateWithKeyFile(connId: string, keyPath: string): Promise<void>;
  AuthenticateWithSignature(connId: string, signatureHex: string): Promise<void>;
  FactoryErase(connId: string, confirmSerial: string): Promise<void>;
}

// 5. Debug Link V1 服务（映射到 Connection.RequestDBG1 + core/protocol/dbg1）
interface DebugService {
  SetStream(connId: string, periodMs: number, telemetry: boolean, logs: boolean): Promise<void>;
  GetTelemetrySnapshot(connId: string): Promise<DbgTelemetrySnapshot>;
  GetDriverList(connId: string): Promise<UsbDriverInfo[]>; // 0x43
  ClearStats(connId: string): Promise<void>;               // 0x42 (DBG1 cap bit7)
  TriggerUsbReprobe(connId: string): Promise<void>;        // 0x44 (DBG1 cap bit8)
  ListConfig(connId: string): Promise<DbgConfigEntry[]>;
  SetConfig(connId: string, key: number, value: number): Promise<{
    storedValue: number;
    baudWarningUSBExceedsUART: boolean; // DecodeConfigSetResult 附加 TLV 67 01 01
  }>;
  ResetConfig(connId: string): Promise<void>;
  Unlock(connId: string, serial: string): Promise<{ timeoutSec: number }>; // serial 必填
  ReadRegisters(connId: string, chip: number, startReg: number, length: number): Promise<number[]>; // SLAM 0x30
}

// 6. RTCM 监视服务（GetSnapshot 映射到 Connection.RTCMStats；SetMonitorEnabled/清零/录制由 app/ 薄封装）
interface RtcmService {
  GetSnapshot(connId: string): Promise<RtcmTypeStats[]>;
  SetMonitorEnabled(connId: string, enabled: boolean): Promise<void>; // app/ 层启停推送/过滤薄封装
  ClearStats(connId: string): Promise<void>;
  StartRecording(connId: string, savePath: string): Promise<void>;
  StopRecording(connId: string): Promise<{ bytesWritten: number; path: string }>;
}
```

### 8.3 后端推送事件（Wails `app/` 消费 `Subscription.Events` 后 Emit）

| 事件名 | 来源与节流策略 | Payload 关键字段 |
| --- | --- | --- |
| `device:candidates` | `Client.Discover` / 热插拔轮询 | `{ candidates: Candidate[], partialError? }` |
| `device:state` | 连接、重连、空闲被动读变更（`Event.PassiveReceive` / `Event.ReceiveError`） | `{ connId, state: 'connected'\|'reconnecting'\|'disconnected'\|'probing', mode, passiveReceive?: boolean, receiveError?, baudCacheError?, debugError?, subDropped? }` |
| `serial:baud_probe` | 连接探测状态更新 | `{ connId, port, phase: 'passive'\|'active'\|'boot_window'\|'locked'\|'failed', currentBaud, candidates, evidence? }` |
| `upgrade:progress` | `Event.Upgrade`（`session.InstallProgress`）+ `app/` 跨复位步骤（≤ 150 ms 节流） | `{ connId, jobId, stepIndex, steps, stage, bytesSent, bytesTotal, speedBps, retries, canAbort, logLine? }` |
| `upgrade:done` | `StartUpgrade` 结束返回值 | `{ connId, jobId, outcome: 'success'\|'aborted'\|'failed'\|'commit_unknown', error?, verifiedSerial?, newVersion? }` |
| `dbg:telemetry` | `Event.Debug (EVT_TELEMETRY)`（≤ 10 Hz 聚合） | `{ connId, timestampMs, common, usbhost?, slam? }` |
| `dbg:log` | `Event.Debug (EVT_LOG)`（100 ms 批量） | `{ connId, logDropped, entries: DbgLogEntry[] }` |
| `dbg:unlock` | 解锁成功 / 60 s 倒计时到期 / `HELLO` 复位 | `{ connId, unlocked, remainingSec }` |
| `rtcm:snapshot` | 定时拉取 `Connection.RTCMStats()`（250 ms） | `{ connId, totalHz, totalBytesPerSec, byType: RtcmTypeStats[], subDropped? }` |

---

## 9. 可点击原型对应清单

> 注：早期静态 HTML/CSS/TS 原型目录 `prototype/` 已被正式 Svelte 5 前端 [`frontend/`](../frontend/) 完全取代并于后续清理中移除，下文保留当时交互审查的设计记录。

- 覆盖两类产品共 5 台模拟设备（USBHost App / USBHost Boot / USBHost 波特率匹配中 / SLAM App / SLAM Boot）；
- 覆盖全部 6 个功能页与 Debug 全部子页，完整演练：
  - RS232 波特率自动匹配流水线（含被动/主动/失败转 Boot 300 ms 窗口捕获）；
  - USBHost 跨模式升级 8 步进度（`App → REBOOT(1) → Boot 115200 → 安装 → 切回 App 核对序列号`）；
  - 双槽信息检验与场景切换；
  - 产测写入校验、幂等与冲突拦截；
  - SLAM 管理员认证与出厂擦除双确认；
  - USBHost Debug 链路（自动探测矩阵/重新探测/设为固定值/6 驱动表）、统计（overflow 高亮/清零）、12 项配置（`usb.baud > uart.baud` 警告与 TLV `67 01 01` 回执/生效时机/UNLOCK 60 s 倒计时）、elog 日志；
  - SLAM Debug 遥测（双 BQ40Z50 + MP2762A + HUSB238）、6 项配置、4 芯片只读寄存器 Hex/Bit 矩阵；
  - RTCM 实时监视（按消息类型速率、CRC24Q、与 FWUP/DBG1 混合分流计数、实时折线图）；
  - 顶部“异常/空态演练”切换器（无设备空态、意外断开、命令超时与非幂等恢复提示）；
  - 亮色 / 暗色主题即时切换。
