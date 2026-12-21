---
version: alpha
name: DeviceTool
description: "Precision-instrument engineering workbench in the spirit of Google Settings and Pixel system utilities: calm tonal surfaces, dense tabular data, one confident blue derived from seed #1a73e8."
colors:
  primary: "#005bc0"
  surfaceTint: "#005bc0"
  onPrimary: "#ffffff"
  primaryContainer: "#d8e2ff"
  onPrimaryContainer: "#004493"
  secondary: "#565e71"
  onSecondary: "#ffffff"
  secondaryContainer: "#dae2f9"
  onSecondaryContainer: "#3f4759"
  tertiary: "#715574"
  onTertiary: "#ffffff"
  tertiaryContainer: "#fbd7fc"
  onTertiaryContainer: "#583e5b"
  error: "#ba1a1a"
  onError: "#ffffff"
  errorContainer: "#ffdad6"
  onErrorContainer: "#93000a"
  background: "#f9f9ff"
  onBackground: "#1a1b20"
  surface: "#f9f9ff"
  onSurface: "#1a1b20"
  surfaceVariant: "#e1e2ec"
  onSurfaceVariant: "#44474f"
  outline: "#74777f"
  outlineVariant: "#c4c6d0"
  shadow: "#000000"
  scrim: "#000000"
  inverseSurface: "#2f3036"
  inverseOnSurface: "#f0f0f7"
  inversePrimary: "#adc7ff"
  primaryFixed: "#d8e2ff"
  onPrimaryFixed: "#001a41"
  primaryFixedDim: "#adc7ff"
  onPrimaryFixedVariant: "#004493"
  secondaryFixed: "#dae2f9"
  onSecondaryFixed: "#131b2c"
  secondaryFixedDim: "#bec6dc"
  onSecondaryFixedVariant: "#3f4759"
  tertiaryFixed: "#fbd7fc"
  onTertiaryFixed: "#29132e"
  tertiaryFixedDim: "#debce0"
  onTertiaryFixedVariant: "#583e5b"
  surfaceDim: "#d9d9e0"
  surfaceBright: "#f9f9ff"
  surfaceContainerLowest: "#ffffff"
  surfaceContainerLow: "#f3f3fa"
  surfaceContainer: "#ededf4"
  surfaceContainerHigh: "#e8e7ee"
  surfaceContainerHighest: "#e2e2e9"
  success: "#006c49"
  onSuccess: "#ffffff"
  successContainer: "#8af8c2"
  onSuccessContainer: "#005236"
  warning: "#8d4f00"
  onWarning: "#ffffff"
  warningContainer: "#ffdcc0"
  onWarningContainer: "#6b3b00"
typography:
  display-large:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 32px
    fontWeight: 400
    lineHeight: 1.1
  display-medium:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 28px
    fontWeight: 400
    lineHeight: 1.1
  display-small:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 25px
    fontWeight: 400
    lineHeight: 1.1
  headline-large:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 22px
    fontWeight: 400
    lineHeight: 1.2
  headline-medium:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 20px
    fontWeight: 400
    lineHeight: 1.2
  headline-small:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 18px
    fontWeight: 400
    lineHeight: 1.2
  title-large:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 16px
    fontWeight: 500
    lineHeight: 1.2
  title-medium:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 14px
    fontWeight: 500
    lineHeight: 1.2
  title-small:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 12px
    fontWeight: 500
    lineHeight: 1.2
  body-large:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.5
  body-medium:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 12px
    fontWeight: 400
    lineHeight: 1.5
  body-small:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 11px
    fontWeight: 400
    lineHeight: 1.5
  label-large:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 12px
    fontWeight: 500
    lineHeight: 1.4
  label-medium:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 11px
    fontWeight: 500
    lineHeight: 1.4
  label-small:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 10px
    fontWeight: 500
    lineHeight: 1.4
  data-numeric:
    fontFamily: Roboto, Noto Sans SC, sans-serif
    fontSize: 14px
    fontWeight: 400
    lineHeight: 1.4
    fontFeature: "\"tnum\" 1"
  code-large:
    fontFamily: Roboto Mono, Noto Sans Mono CJK SC, monospace
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.5
    fontFeature: "\"tnum\" 1, \"zero\" 1"
  code-medium:
    fontFamily: Roboto Mono, Noto Sans Mono CJK SC, monospace
    fontSize: 12px
    fontWeight: 400
    lineHeight: 1.5
    fontFeature: "\"tnum\" 1, \"zero\" 1"
  code-small:
    fontFamily: Roboto Mono, Noto Sans Mono CJK SC, monospace
    fontSize: 11px
    fontWeight: 400
    lineHeight: 1.4
    fontFeature: "\"tnum\" 1, \"zero\" 1"
rounded:
  xs: 4px
  sm: 8px
  md: 12px
  lg: 16px
  xl: 24px
  full: 9999px
spacing:
  xs: 4px
  sm: 8px
  md: 16px
  lg: 24px
  xl: 48px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.onPrimary}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.md}"
    height: "40px"
  button-primary-hover:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.onPrimary}"
    stateLayer: "{colors.onPrimary}"
    stateLayerOpacity: "8%"
  button-primary-pressed:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.onPrimary}"
    stateLayer: "{colors.onPrimary}"
    stateLayerOpacity: "10%"
  button-primary-disabled:
    backgroundColor: "{colors.onSurface}"
    backgroundOpacity: "12%"
    textColor: "{colors.onSurface}"
    textOpacity: "38%"
  button-secondary:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.onSecondaryContainer}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.md}"
    height: "40px"
  button-secondary-hover:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.onSecondaryContainer}"
    stateLayer: "{colors.onSecondaryContainer}"
    stateLayerOpacity: "8%"
  button-text:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.sm}"
    height: "40px"
  button-text-hover:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
    stateLayer: "{colors.primary}"
    stateLayerOpacity: "8%"
  input-field:
    backgroundColor: "{colors.surfaceContainerHighest}"
    textColor: "{colors.onSurface}"
    typography: "{typography.body-large}"
    rounded: "{rounded.xs}"
    padding: "{spacing.md}"
    height: "56px"
    outlineColor: "{colors.outline}"
    outlineWidth: "1px"
  input-field-focused:
    backgroundColor: "{colors.surfaceContainerHighest}"
    textColor: "{colors.onSurface}"
    outlineColor: "{colors.primary}"
    outlineWidth: "2px"
  input-field-error:
    backgroundColor: "{colors.surfaceContainerHighest}"
    textColor: "{colors.error}"
    outlineColor: "{colors.error}"
    outlineWidth: "2px"
  input-field-disabled:
    backgroundColor: "{colors.onSurface}"
    backgroundOpacity: "4%"
    textColor: "{colors.onSurface}"
    textOpacity: "38%"
    outlineColor: "{colors.onSurface}"
    outlineOpacity: "12%"
    outlineWidth: "1px"
  card:
    backgroundColor: "{colors.surfaceContainerLow}"
    textColor: "{colors.onSurface}"
    rounded: "{rounded.md}"
    padding: "{spacing.md}"
  chip:
    backgroundColor: "{colors.surfaceContainerLow}"
    textColor: "{colors.onSurfaceVariant}"
    typography: "{typography.label-large}"
    rounded: "{rounded.sm}"
    padding: "{spacing.sm}"
    height: "32px"
  chip-selected:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.onSecondaryContainer}"
  tooltip:
    backgroundColor: "{colors.inverseSurface}"
    textColor: "{colors.inverseOnSurface}"
    typography: "{typography.body-small}"
    rounded: "{rounded.xs}"
    padding: "{spacing.sm}"
  button-outlined:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.md}"
    height: "36px"
    outlineColor: "{colors.outline}"
    outlineWidth: "1px"
  button-outlined-hover:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
    stateLayer: "{colors.primary}"
    stateLayerOpacity: "8%"
    outlineColor: "{colors.outline}"
    outlineWidth: "1px"
  button-danger:
    backgroundColor: "{colors.error}"
    textColor: "{colors.onError}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.md}"
    height: "36px"
  button-danger-hover:
    backgroundColor: "{colors.error}"
    textColor: "{colors.onError}"
    stateLayer: "{colors.onError}"
    stateLayerOpacity: "8%"
  button-warning:
    backgroundColor: "{colors.warningContainer}"
    textColor: "{colors.onWarningContainer}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.md}"
    height: "36px"
  icon-button:
    backgroundColor: "transparent"
    textColor: "{colors.onSurfaceVariant}"
    rounded: "{rounded.full}"
    height: "40px"
    width: "40px"
  icon-button-selected:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
    rounded: "{rounded.full}"
    height: "40px"
    width: "40px"
  input-field-dense:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    typography: "{typography.body-large}"
    rounded: "{rounded.xs}"
    padding: "12px"
    height: "40px"
    outlineColor: "{colors.outline}"
    outlineWidth: "1px"
  input-field-dense-focused:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    outlineColor: "{colors.primary}"
    outlineWidth: "2px"
  input-field-dense-error:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    outlineColor: "{colors.error}"
    outlineWidth: "2px"
  input-field-dense-disabled:
    backgroundColor: "{colors.onSurface}"
    backgroundOpacity: "4%"
    textColor: "{colors.onSurface}"
    textOpacity: "38%"
    outlineColor: "{colors.onSurface}"
    outlineOpacity: "12%"
    outlineWidth: "1px"
  top-app-bar:
    backgroundColor: "{colors.surfaceContainer}"
    textColor: "{colors.onSurface}"
    typography: "{typography.title-large}"
    height: "48px"
    padding: "{spacing.md}"
  device-pane:
    backgroundColor: "{colors.surfaceContainerLow}"
    textColor: "{colors.onSurface}"
    width: "276px"
  device-list-item:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    typography: "{typography.title-medium}"
    rounded: "{rounded.md}"
    padding: "12px"
  device-list-item-selected:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.onSecondaryContainer}"
  log-pane:
    backgroundColor: "{colors.surfaceContainerLow}"
    textColor: "{colors.onSurface}"
    typography: "{typography.code-small}"
    width: "360px"
  tabs:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.onSurfaceVariant}"
    typography: "{typography.title-small}"
    height: "40px"
  tabs-active:
    textColor: "{colors.primary}"
    outlineColor: "{colors.primary}"
    outlineWidth: "3px"
  segmented-button:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    height: "32px"
    outlineColor: "{colors.outline}"
    outlineWidth: "1px"
  segmented-button-selected:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.onSecondaryContainer}"
  list-item:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    typography: "{typography.body-large}"
    height: "48px"
    padding: "{spacing.md}"
  list-item-selected:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.onSecondaryContainer}"
  settings-group:
    backgroundColor: "{colors.surfaceContainerLowest}"
    textColor: "{colors.onSurface}"
    rounded: "{rounded.lg}"
    padding: "{spacing.xs}"
  data-table-header:
    backgroundColor: "{colors.surfaceContainer}"
    textColor: "{colors.onSurfaceVariant}"
    typography: "{typography.label-large}"
    height: "36px"
    padding: "12px"
  data-table-row:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    typography: "{typography.data-numeric}"
    height: "32px"
    padding: "12px"
    outlineColor: "{colors.outlineVariant}"
    outlineWidth: "1px"
  data-table-row-selected:
    backgroundColor: "{colors.primaryContainer}"
    textColor: "{colors.onPrimaryContainer}"
  status-chip-success:
    backgroundColor: "{colors.successContainer}"
    textColor: "{colors.onSuccessContainer}"
    typography: "{typography.label-medium}"
    rounded: "{rounded.sm}"
    height: "24px"
  status-chip-warning:
    backgroundColor: "{colors.warningContainer}"
    textColor: "{colors.onWarningContainer}"
    typography: "{typography.label-medium}"
    rounded: "{rounded.sm}"
    height: "24px"
  status-chip-error:
    backgroundColor: "{colors.errorContainer}"
    textColor: "{colors.onErrorContainer}"
    typography: "{typography.label-medium}"
    rounded: "{rounded.sm}"
    height: "24px"
  status-chip-info:
    backgroundColor: "{colors.primaryContainer}"
    textColor: "{colors.onPrimaryContainer}"
    typography: "{typography.label-medium}"
    rounded: "{rounded.sm}"
    height: "24px"
  status-chip-neutral:
    backgroundColor: "{colors.surfaceContainerHigh}"
    textColor: "{colors.onSurfaceVariant}"
    typography: "{typography.label-medium}"
    rounded: "{rounded.sm}"
    height: "24px"
  banner-warning:
    backgroundColor: "{colors.warningContainer}"
    textColor: "{colors.onWarningContainer}"
    typography: "{typography.body-large}"
    rounded: "{rounded.md}"
    padding: "12px"
  banner-error:
    backgroundColor: "{colors.errorContainer}"
    textColor: "{colors.onErrorContainer}"
    typography: "{typography.body-large}"
    rounded: "{rounded.md}"
    padding: "12px"
  banner-success:
    backgroundColor: "{colors.successContainer}"
    textColor: "{colors.onSuccessContainer}"
    typography: "{typography.body-large}"
    rounded: "{rounded.md}"
    padding: "12px"
  inline-confirm:
    backgroundColor: "{colors.warningContainer}"
    textColor: "{colors.onWarningContainer}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.xs}"
  log-console:
    backgroundColor: "{colors.surfaceContainerLowest}"
    textColor: "{colors.onSurface}"
    typography: "{typography.code-medium}"
    rounded: "{rounded.sm}"
    padding: "{spacing.sm}"
    outlineColor: "{colors.outlineVariant}"
    outlineWidth: "1px"
  hex-dump:
    backgroundColor: "{colors.surfaceContainerLowest}"
    textColor: "{colors.onSurfaceVariant}"
    typography: "{typography.code-medium}"
    rounded: "{rounded.sm}"
    padding: "{spacing.sm}"
  progress-indicator:
    backgroundColor: "{colors.secondaryContainer}"
    textColor: "{colors.primary}"
    rounded: "{rounded.full}"
    height: "4px"
  switch-selected:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.onPrimary}"
    rounded: "{rounded.full}"
    height: "32px"
    width: "52px"
  dialog:
    backgroundColor: "{colors.surfaceContainerHigh}"
    textColor: "{colors.onSurface}"
    typography: "{typography.headline-medium}"
    rounded: "{rounded.xl}"
    padding: "{spacing.lg}"
  menu:
    backgroundColor: "{colors.surfaceContainer}"
    textColor: "{colors.onSurface}"
    typography: "{typography.body-large}"
    rounded: "{rounded.xs}"
    padding: "{spacing.xs}"
  snackbar:
    backgroundColor: "{colors.inverseSurface}"
    textColor: "{colors.inverseOnSurface}"
    typography: "{typography.body-large}"
    rounded: "{rounded.xs}"
    padding: "{spacing.md}"
  status-bar:
    backgroundColor: "{colors.surfaceContainer}"
    textColor: "{colors.onSurfaceVariant}"
    typography: "{typography.code-small}"
    height: "28px"
    padding: "{spacing.sm}"
---

# DeviceTool

## Overview

DeviceTool 是面向嵌入式研发、产线烧录作业员与现场维护工程师的桌面硬件维护与调试工作台（Wails v3 + Go + Svelte 5），统一管理 **SLAM**（USB Bulk）、**USBHost**（RS232 / UART）与 **ExtSpeaker**（串口 DBG1 / ESP 烧录）三类设备。这里的用户整天面对固件槽、波特率探测、TLV 遥测与协议日志，他们需要的是一台冷静、可预测的精密仪器，而不是花哨的营销界面。视觉语言承袭 Google Settings 与 Pixel 系统工具的秩序感：克制的色调分层表面、清晰的分组列表，以及一种源自种子色 `#1a73e8` 的自信蓝色；蓝色只用于标明“下一步可以执行什么”，不承担装饰功能。

系统以 **M3 工程密度（density -1 至 -2）** 作为明确取舍：正文基准 14px、数据表格行高 32px、密集按钮 36px，让设备身份、链路参数与协议状态在一屏内完整呈现，而不必频繁翻页。所有数值、版本号、寄存器地址、CRC、字节计数与时间戳统一采用等宽或 `tabular-nums` 字形，保证高频刷新时列对齐零抖动。风险必须显性化而非藏进菜单：Boot Recovery 与 App 运行态的边界、不可逆产测写入、出厂擦除、非幂等命令超时（`COMMIT` / `CONFIG_SET` / `ADMIN_AUTH`）以及 `usb.baud > uart.baud` 吞吐风险，都必须通过语义色、明确后果文案与二次确认直接呈现。

界面在 M3 Expressive 上保持高度克制：日常表单、配置与遥测表维持沉着安静，仅在强状态边界（如 `Boot Recovery` 琥珀色横幅、升级步骤线性推进、模态高危确认框）提供清晰的视觉信号。文案遵循“不道歉、不模糊、动词开头、直接说明后果”的工程语气——写“擦除后无法恢复，将清除两槽固件与产测配置”，不写“请谨慎操作”。界面不使用摄影图片、渐变或装饰性插画，层次完全由色调表面、字重、间距与语义图标建立。

### 与标准移动 M3 的刻意偏离

为适配桌面端长时间高密度工程操作，本规范相对移动端默认 M3 做了四项有据可查的工程收紧：
1. **字号与行高收紧一档**：`body-large` 取 `14px`（比例 `1.125`），替代移动端 `16px / 1.2`，保证双列参数表与 16 字节 HEX dump 在 1024–1280px 窗口内不换行。
2. **桌面密集控件尺寸**：常规按钮取 `36px`（工具栏小按钮 `32px`，标准 `button-primary` 基准仍保留 `40px` 令牌），数据表行高 `32px`，密集表单输入框 `40px`，顶栏 `48px`，底部状态栏 `28px`。
3. **扩展调和工程语义色**：在标准 49 个 M3 颜色角色之外，补充经 M3 种子色相调和的 `success`（运行绿）与 `warning`（Boot 琥珀）两套 4 角色容器，与 `error` 构成四态设备语言。
4. **桌面三栏无 Compact 折叠**：最低支持窗口 `1024×680`（Expanded / Large 桌面档），不提供手机单栏底导航形态。

- **Main color scheme:** Light（`colors:` frontmatter 定义浅色主方案；深色方案为一等公民，运行时支持浅色 / 深色 / 跟随系统，完整映射见 Colors）
- **Design framework:** Material Design 3
- **Iconography:** Material Symbols, Rounded（weight 400、grade 0、内联 SVG 子集，不引入图标字体；标准 20px、密集控件 18px、chip 内 14px）
- **Image style:** 不使用摄影图片或装饰插画；仅允许单色线性设备示意图、接线/拓扑图与数据驱动的实时折线/吞吐图表

## Colors

调色板以 `#1a73e8` 的色相与饱和度为轴心（采用 M3 Tonal Spot 算法，三原色输入 `--primary "#1a73e8" --secondary "#565e71" --tertiary "#715574"`，完整保留主色高辨识度，同时保持中性表面极低蓝色倾向），并补充两组向种子色相调和过的工程语义色（`success`、`warning`），与 `error` 组成清晰的状态体系。色彩只传递语义与焦点，不做装饰。

- **信号蓝**（`primary`，浅色 `#005bc0` / 深色 `#adc7ff`，原色板 tone 50 为 `#1b73e8`）：唯一的交互主焦点，用于主按钮、激活页签指示条、焦点环、线性进度条与协议 INFO 级别；每个视图的直接操作组中最多出现一个 `primary` 实心按钮。
- **雾蓝灰**（`secondary` / `secondaryContainer`，浅色 `#565e71` / `#dae2f9`，深色 `#bec6dc` / `#3f4759`）：承担“已选中但不紧急”的语义，用于设备列表选中项、分段按钮选中项、选中过滤 chip 与 tonal 次操作按钮。
- **淡紫灰**（`tertiary`，浅色 `#715574` / 深色 `#debce0`）：低频对比辅助色，仅用于需要与主蓝色区分的第二维度（如多通道实时趋势曲线的第二序列、录制/回放标记）；禁止用于按钮或导航。
- **冷白表面 / 石墨夜色**（`surface`，浅色 `#f9f9ff` / 深色 `#111318`）：带有微弱主色倾向的中性基底，避免死灰与刺眼纯白。浅色下设置分组抬升至纯白 `surfaceContainerLowest`（`#ffffff`）；深色下日志控制台与 HEX 视图下沉至 `surfaceContainerLowest`（`#0c0e13`），长时间盯屏不刺眼。
- **运行绿**（`success`，浅色 `#006c49` / 深色 `#6ddba7`；容器 `#8af8c2` / `#005236`）：表示 App 正常运行、校验通过、波特率已锁定、维护模式已解锁与升级验证完成。
- **Boot 琥珀**（`warning`，浅色 `#8d4f00` / 深色 `#ffb875`；容器 `#ffdcc0` / `#6b3b00`）：表示 `Boot Recovery` 模式、波特率吞吐预警（`usb.baud > uart.baud`）、未产测、模式切换门控与非幂等命令结果未知；工程师一眼见到琥珀色即能判别“当前不在常规运行态”。
- **故障红**（`error`，浅色 `#ba1a1a` / 深色 `#ffb4ab`；容器 `#ffdad6` / `#93000a`）：仅用于意外断开、超时、CRC 失败、字段冲突等真实错误，以及出厂擦除等不可逆高危操作。

### 浅色 / 深色完整角色映射与对比度保障

所有核心前景/背景组合均已通过 WCAG 2.1 AA 实测验证：正文与标签组合对比度均 ≥ `5.84:1`（`onSurface` 在 `surface` 上浅色 `16.39:1`、深色 `14.41:1`；所有 `*Container` 与 `on*Container` 组合 ≥ `7.19:1`）；`outline` 在 `surface` 上浅色 `4.27:1`、深色 `5.84:1`，满足非文本控件边界 ≥ `3:1` 要求。

| 角色 | Light | Dark | 典型用途 |
| --- | --- | --- | --- |
| `primary` / `onPrimary` | `#005bc0` / `#ffffff` | `#adc7ff` / `#002e68` | 主 CTA、激活页签、焦点环、进度填充 |
| `primaryContainer` / `onPrimaryContainer` | `#d8e2ff` / `#004493` | `#004493` / `#d8e2ff` | 信息状态 chip、表格选中行、文字选区 |
| `secondary` / `onSecondary` | `#565e71` / `#ffffff` | `#bec6dc` / `#283042` | 辅助强调 |
| `secondaryContainer` / `onSecondaryContainer` | `#dae2f9` / `#3f4759` | `#3f4759` / `#dae2f9` | 设备选中态、分段按钮选中态、tonal 按钮、进度轨道 |
| `tertiary` / `onTertiary` | `#715574` / `#ffffff` | `#debce0` / `#402844` | 多序列图表的第二维度 |
| `tertiaryContainer` / `onTertiaryContainer` | `#fbd7fc` / `#583e5b` | `#583e5b` / `#fbd7fc` | 录制/次要标记容器 |
| `error` / `onError` | `#ba1a1a` / `#ffffff` | `#ffb4ab` / `#690005` | 破坏性按钮、校验错误边框、ERR 日志 |
| `errorContainer` / `onErrorContainer` | `#ffdad6` / `#93000a` | `#93000a` / `#ffdad6` | 错误横幅、故障状态 chip |
| `success` / `onSuccess` | `#006c49` / `#ffffff` | `#6ddba7` / `#003824` | 状态栏解锁/健康指示 |
| `successContainer` / `onSuccessContainer` | `#8af8c2` / `#005236` | `#005236` / `#8af8c2` | App 运行态 chip、兼容/通过横幅 |
| `warning` / `onWarning` | `#8d4f00` / `#ffffff` | `#ffb875` / `#4b2800` | 模式门控图标、对话框警示图标、WARN 日志 |
| `warningContainer` / `onWarningContainer` | `#ffdcc0` / `#6b3b00` | `#6b3b00` / `#ffdcc0` | Boot Recovery chip、吞吐/风险横幅、行内确认条 |
| `surface` / `onSurface` | `#f9f9ff` / `#1a1b20` | `#111318` / `#e2e2e9` | 主工作区底色、主文本 |
| `onSurfaceVariant` | `#44474f` | `#c4c6d0` | 次要说明、表头、时间戳、未选中图标 |
| `surfaceDim` / `surfaceBright` | `#d9d9e0` / `#f9f9ff` | `#111318` / `#37393e` | 环境明暗锚点 |
| `surfaceContainerLowest` | `#ffffff` | `#0c0e13` | 浅色设置分组卡；双主题日志终端与 HEX 视图 |
| `surfaceContainerLow` | `#f3f3fa` | `#1a1b20` | 左侧设备栏、右侧日志栏；深色设置分组卡 |
| `surfaceContainer` | `#ededf4` | `#1e1f25` | 顶栏、底部状态栏、表头、KPI 卡片、下拉菜单 |
| `surfaceContainerHigh` | `#e8e7ee` | `#282a2f` | 模态对话框、中性状态 chip |
| `surfaceContainerHighest` | `#e2e2e9` | `#33353a` | Filled 输入框轨道、未完成步骤轨道 |
| `outline` / `outlineVariant` | `#74777f` / `#c4c6d0` | `#8e9099` / `#44474f` | 控件边框、分段按钮外框 / 栏分割线与表格发丝线 |
| `inverseSurface` / `inverseOnSurface` | `#2f3036` / `#f0f0f7` | `#e2e2e9` / `#2f3036` | Snackbar、Tooltip |
| `inversePrimary` | `#adc7ff` | `#005bc0` | Snackbar 内的操作按钮文字 |

实现中所有颜色均通过语义 CSS 变量 `--md-sys-color-<role>`（kebab-case）引用，热路径禁用/悬浮态可使用按当前主题预计算的状态变量（如 `--md-state-disabled-fg`、`--md-comp-group-bg`），禁止在业务组件中写死十六进制色值。

## Typography

系统只有两种清晰分工的字体声音，均使用零打包系统回退栈以控制桌面安装包体积。界面文字使用 **Roboto** 配 **Noto Sans SC**（完整回退栈：`Roboto, 'Noto Sans SC', 'PingFang SC', 'Microsoft YaHei UI', system-ui, sans-serif`），保证中英文混排时的中性几何均衡；协议、寄存器与日志数据使用 **Roboto Mono** 配 **Noto Sans Mono CJK SC**（完整回退栈：`'Roboto Mono', 'Cascadia Mono', Consolas, ui-monospace, monospace`），确保十六进制与位掩码逐字对齐。

15 级 M3 字阶从 `14px` 基准按 `1.125` 几何比例推导，并在基础上扩展 4 个工程数据令牌：

- **展示与标题层**（`headline-medium` 20px、`headline-small` 18px、`title-large` 16px/500、`title-medium` 14px/500、`title-small` 12px/500）：页面标题用 `headline-small`，模态对话框标题用 `headline-medium`，顶栏品牌名用 `title-large`，分组标题与侧栏标题用 `title-medium`，主功能页签用 `title-small`。`display-*`（25–32px）在日常页面中极少使用，仅保留给大号核心状态数字（如单任务大字进度百分比或 KPI 主数字）。
- **正文层**（`body-large` 14px、`body-medium` 12px、`body-small` 11px）：表单标签、列表主文本、对话框说明与横幅正文使用 `body-large`；列表副文本、禁用原因与帮助提示使用 `body-medium` 配 `onSurfaceVariant`；辅助注释使用 `body-small`。
- **标签层**（`label-large` 12px/500、`label-medium` 11px/500、`label-small` 10px/500）：按钮、表头与分段控件使用 `label-large`；状态 chip 使用 `label-medium`。**中文字号硬下限为 11px**；`label-small`（10px）仅允许用于纯 ASCII 单位或角标（如 `ms`、`KiB/s`、`8N1`）。
- **数据与协议层**（`data-numeric` 14px、`code-large` 13px、`code-medium` 12px、`code-small` 11px）：所有数值列、计数器、版本号与倒计时必须启用 `font-variant-numeric: tabular-nums`（`tnum`）；协议帧、HEX dump、日志、序列号、VID:PID、Capability 掩码与 CRC 统一使用 `code-*`（同时启用 `"tnum" 1, "zero" 1` 斜杠零）。

数据排版规则：表格数值列右对齐；十六进制统一大写并带 `0x` 前缀（如 `0x00A0`、`0x1EE8`）；HEX dump 每字节空格分隔、每行 16 字节；界面支持 `zh-CN` 与 `en` 切换，文本容器不得用固定像素高度截断长译文，换行与字号缩放时内容保持可读无重叠。

## Layout

整体信息架构采用 M3 桌面端规范的 **列表-详情 + 辅助窗格（list-detail + supporting pane）** 三栏骨架，严格区分“导航（切换当前所在位置）”与“动作（修改设备或会话状态）”：左侧设备栏为一级物理设备列表，主工作区顶部为当前设备的同级功能页签，右侧为可折叠的实时日志辅助窗格，底栏常驻链路与会话摘要。

### 区域与组件映射

| 区域 | M3 语义角色 | 尺寸约束 | 表面角色 |
| --- | --- | --- | --- |
| 顶栏：品牌、设备上下文条、模式切换、日志开关、主题、语言 | Small top app bar（`top-app-bar`） | 固定高 `48px` | `surfaceContainer` |
| 左侧设备栏：扫描、传输筛选（全部 / USB / 串口）、设备列表、连接/捕获区 | List pane（`device-pane`） | 固定宽 `276px` | `surfaceContainerLow` |
| 主功能页签：设备信息 / 升级 / 槽信息 / 产测 / 管理员 / Debug / 产品页（RTCM 监视 / 音箱控制） | Primary tabs（`tabs`） | 固定高 `40px`（含 3px 激活条） | `surface` |
| Debug 二级切换：遥测或链路 / 统计 / 配置 / 寄存器 / 日志 | Secondary segmented button（`segmented-button`） | 高 `32px` | `surface` + `outline` |
| 主工作区：设备详情、升级、产测、配置、遥测与监视 | Detail pane，独立垂直滚动 | 内容最大宽 `1040px` | `surface` |
| 右侧日志栏：状态徽章、暂停/清空/导出、关键字与级别筛选、日志终端、丢弃计数 | Supporting pane（`log-pane`），可折叠 | 固定宽 `360px` | `surfaceContainerLow` |
| 底部状态栏：FWUP/DBG1 能力位、设备运行时长、固件丢帧、解锁状态 / 快捷键提示 | 自定义工程状态栏（`status-bar`） | 固定高 `28px` | `surfaceContainer` |

### 自适应断点规则（按可用窗口宽度）

| 窗口宽度 | 布局行为 |
| --- | --- |
| `≥ 1280px`（Large / 基准 `1280×800`） | 三栏全部展开（`276px + 1fr + 360px`），顶栏展示完整品牌副标题；主工作区内容区限制最大宽 `1040px`，避免超宽屏拉长表单阅读行距。 |
| `1141px–1279px`（Expanded 上段） | 顶栏隐藏品牌分割线与副标题以保住中间设备上下文条；日志栏不再挤占主区列宽，展开时以 `360px` 右侧覆盖式辅助窗格浮于主区之上（`z-index: 2`）。 |
| `1024px–1140px`（Expanded 下段，最低 `1024×680`） | 日志栏默认自动折叠（仍可由顶栏按钮手动展开为覆盖窗格，并记住用户偏好）；双列详情/表单/配置行折叠为单列，4 列 KPI 网格折为 2 列，5 步以上升级步骤条折为 2 列。 |

窗口缩放时必须保留当前选中设备、激活页签、滚动位置与未提交表单输入；不得因断点变化改变页签顺序或隐藏核心操作。

### 间距节奏与分组模式

间距严格落在 4px 网格的 5 级令牌内：`spacing.xs`（4px）用于图标与文字、chip 内部与顶栏图标组间距；`spacing.sm`（8px）用于同类按钮、表单行与控件之间；`spacing.md`（16px）是卡片内边距、页面水平边距与分组内区块间距；`spacing.lg`（24px）用于分隔主工作区水平安全边与不同设置分组；`spacing.xl`（48px）仅用于空状态垂直留白。唯一允许的工程特例是 `12px`，仅限密集表单输入框、表格单元格与设备列表项内边距。

内容组织禁止“万物套卡片”：设置与键值对页面使用 `settings-group` 分组容器（内部承载 `48px` 高 `list-item`，项间无分割线，组间以 `16px–24px` 留白区分）；高频监控与寄存器数据使用 `32px` 行高 `data-table`，行间以 `outlineVariant` 1px 发丝线分隔，不使用嵌套卡片。

### 键盘导航与焦点流

桌面端键盘是一等输入方式：全局快捷键支持 `F5` 扫描设备、`Ctrl+1..7` 按当前可见顺序切换主功能页签、`Ctrl+T` 循环切换主题、`Esc` 关闭模态确认框。Tab 顺序沿“顶栏 → 左侧设备栏 → 主页签 → 主工作区 → 右侧日志栏（展开时）”线性流动；日志终端容器支持 `tabindex="0"` 供键盘聚焦滚动；日志栏折叠时同步设置 `aria-hidden="true"` 与 `inert` 防止焦点落入隐藏区域。

## Elevation & Depth

层级完全由 **M3 色调表面分层** 表达，常驻界面不使用投影。各区域在浅色与深色模式下的表面归属必须保持清晰对比：

- **基底**：主工作区坐落在 `surface`（浅色 `#f9f9ff` / 深色 `#111318`）。
- **侧栏与辅助窗格**：左侧设备栏与右侧日志栏位于 `surfaceContainerLow`（浅色 `#f3f3fa` / 深色 `#1a1b20`），边缘用 `outlineVariant` 1px 发丝线清晰界定。
- **常驻分组卡片（`settings-group`）**：浅色下使用 `surfaceContainerLowest`（`#ffffff`）相对冷白基底轻微提亮；深色下使用 `surfaceContainerLow`（`#1a1b20`）相对石墨基底轻微抬升，保证双主题层次一致。
- **工具条、状态栏与表头**：顶栏、底部状态栏、表头与 KPI 卡片位于 `surfaceContainer`（浅色 `#ededf4` / 深色 `#1e1f25`）。
- **数据沉降槽（`log-console` / `hex-dump`）**：无论浅色或深色均位于 `surfaceContainerLowest`（浅色 `#ffffff` 配 `outlineVariant` 边框；深色 `#0c0e13` 沉入页面之下），降低高频滚动日志的视觉干扰。
- **浮层与遮罩**：下拉菜单位于 `surfaceContainer`，模态对话框位于 `surfaceContainerHigh`（浅色 `#e8e7ee` / 深色 `#282a2f`），Snackbar 与 Tooltip 使用 `inverseSurface`。

投影严格限制在临时浮层（菜单、模态对话框、Snackbar）与极少数需要物理分离的覆盖窗格，采用两层环境光 + 关键光阴影：elevation level 2 为 `0 1px 2px rgba(0,0,0,.30), 0 2px 6px 2px rgba(0,0,0,.15)`；level 3 为 `0 1px 3px rgba(0,0,0,.30), 0 4px 8px 3px rgba(0,0,0,.15)`。模态对话框背景铺设 `scrim` 32% 不透明度遮罩（`rgba(0,0,0,.32)`）。

### 功能性动效规范

动效只用于解释状态变化与空间关系，不做装饰回弹：缓动曲线统一使用 M3 标准缓动 `cubic-bezier(0.2, 0, 0, 1)`，微状态切换（hover/status 进入）`120ms`，面板滑入/收起（日志辅助窗格）`220ms`。当系统开启 `prefers-reduced-motion: reduce` 时，所有面板位移与状态入场动画必须降级为即时切换（`transition: none; animation: none`），且不得仅依靠动画传达状态。

## Shapes

形状语言追求**柔和但克制**，用圆角语义直接区分“可按压命令”与“内容/数据容器”，而不是把每个元素都做成胶囊：

- **`rounded.full`（`9999px`）**：专用于按压类与切换类控件——所有按钮（filled / tonal / outlined / text / danger）、圆形图标按钮、分段按钮外框、开关、线性进度条与行内确认胶囊。看到胶囊形即意味着“可触发动作”。
- **`rounded.xl`（`24px`）**：模态对话框（`dialog`），柔和隔离高危或阻断式决策。
- **`rounded.lg`（`16px`）**：设置分组卡片（`settings-group`），容纳多项相关列表与表单。
- **`rounded.md`（`12px`）**：通用内容卡片（`card`）、设备列表选中项（`device-list-item`）、KPI 块与状态横幅（`banner-*`）。
- **`rounded.sm`（`8px`）**：状态与筛选 chip（`status-chip-*` / `chip`）、品牌图标底块、数据表格外框、日志终端与 HEX 视图外框。
- **`rounded.xs`（`4px`）**：输入/书写目标与轻量浮层——文本框、下拉选择框、菜单、Tooltip 与 Snackbar，明确区分于胶囊形的按压按钮。
- **直角（`0px`）**：数据表格内部单元格、日志行、HEX 字节单元与页签指示条底边一律直角，确保多列数据严格对齐。

## Components

所有交互控件严格按 **语义与行为** 选用标准 M3 组件（按工程密度收紧），不允许用 chip 冒充普通按钮或顶层导航，不允许在同一操作组里并排多个视觉权重相同的实心主按钮。

### 按钮、选择与输入映射

- **操作层级**：每个视图或分组底部最多一个实心主按钮（`button-primary`，`primary` + `onPrimary`）用于关键提交（如“进入 Boot 并升级”“保存修改”）；次要推进用 tonal（`button-secondary`）或 36px outlined（`button-outlined`）；取消/关闭用 text 按钮（`button-text`）；破坏性操作（出厂擦除、中止升级）用 `button-danger`（`error` + `onError`）；仅图标按钮（`icon-button`，`40×40px` 命中区，侧栏紧凑区最低 `32×32px`）必须配清晰 `aria-label` 与 `title`。
- **选择控件**：二元立即生效开关用 Switch（不另配多余保存按钮）；多选位掩码（如驱动启用）用 Checkbox；单选互斥用 Radio 或 Segmented button（如传输筛选 `全部 / USB / 串口`、Debug 二级子页切换）；过滤条件用 Filter chip。
- **表单与输入**：长表单或独立设置页可用 filled 输入框（`input-field`，56px），高密度工程表单与工具栏使用 40px outlined 输入框（`input-field-dense`）。十六进制、波特率、寄存器地址输入框使用 `code-large` / `code-medium` 等宽字体；校验失败时在输入框就近呈现具体修正指引（如 `1..32 位 ASCII 字母或数字`），禁止清空用户输入。

### 交互状态矩阵

每个重要控件必须完整覆盖以下状态，禁止漏定义：

| 状态 | 视觉与交互规则 |
| --- | --- |
| **Default** | 按组件基础令牌渲染，确保前景与容器对比度 ≥ `4.5:1`。 |
| **Hover** | 在当前背景上叠加 `8%` 不透明度的当前前景/内容色状态层（`stateLayer`），不额外变色。 |
| **Pressed** | 叠加 `10%–12%` 状态层，提供即时按压反馈。 |
| **Focus-visible** | `3px solid` `primary` 外焦点环，`outline-offset: 2px`；输入框聚焦为 `2px` `primary` 实线边框（`padding` 内缩 1px 防止抖动）。 |
| **Selected** | 容器切换至 `secondaryContainer` + `onSecondaryContainer`（表格选中行可用 `primaryContainer`），且必须配合勾选图标、粗体或 3px 激活下划线等非色彩标识。 |
| **Disabled** | 实心按钮容器采用 `onSurface` 12% 不透明度、文字 38%；输入框背景 4%、边框 12%、文字 38%；**必须在控件旁以 `body-medium` 说明禁用原因**（如“请先勾选核对序列号”“需先解锁维护模式”）。 |
| **Loading / Busy** | 可度量任务（固件擦除/写入/校验）使用确定型 4px `progress-indicator` 配 `data-numeric` 字节数与速率；不可度量任务（双槽签名校验 `SLOT_INFO`、串口探测）保持当前上下文不整屏白屏，并锁定非幂等操作防止重复提交。 |

### 反馈、状态通信与三层门控

- **非色彩状态通信**：设备与链路状态统一使用 24px `status-chip-*`（`success` / `warning` / `error` / `info` / `neutral`），**每个状态 chip 必须同时携带语义图标与文字标签**（例如勾选图标 + `App 运行`、电源/Boot 图标 + `Boot Recovery`、三角警示 + `离线`），严禁仅用颜色圆点区分含义。
- **反馈层级按打断程度分级**：
  - **行内横幅（`banner-warning` / `banner-error` / `banner-success`）**：用于持久化上下文风险与可恢复错误（如进入 Boot 提示、`usb.baud > uart.baud` 吞吐告警、意外断开重连入口、非幂等 `COMMIT` 结果未知核对指引），附带直接恢复动作。
  - **Snackbar（`snackbar`）**：用于短暂非阻塞操作回执（如“日志已导出”“已进入 Boot Recovery”），最多 1 个动作，不用于必须确认的错误。
  - **模态对话框（`dialog`，原生 `<dialog>`）**：仅用于高危或阻断式决策（切换 Boot/App、恢复默认配置、一次性产测写入、出厂擦除）。打开时自动聚焦到安全按钮（`取消`），确认按钮文案必须复述动作本身（如“进入 Boot”“擦除设备”），禁止笼统写“确定”；高危出厂擦除须要求手动输入设备序列号二次核对。
- **空状态规范**：严格区分“未扫描到任何设备（给 USB 驱动/udev 与 RS232 交叉线排查清单 + 重新扫描主按钮）”与“已发现候选但尚未连接（引导在左侧列表选择并连接）”，不放无关插画。
- **三层能力显隐门控**：遵循 `产品描述 × 运行态 × Capability/解锁位` 驱动——未声明功能**隐藏**；模式不匹配（如 App 态点槽信息、Boot 态点 Debug）保留页签并标注 `warning` 色 `swap` 图标，页内提供一键切换模式引导；缺少 Capability 位或未 `UNLOCK` 保持可见但禁用并说明原因。

## Do's and Don'ts

- Do 每个视图的同一操作组最多使用一个 `button-primary`（信号蓝）；其余操作降级为 tonal、outlined 或 text。
- Don't 用 `primary` 蓝色表达设备健康、警告或故障状态；状态只用 `success` / `warning` / `error` / `neutral` 语义 chip，且始终同时提供图标和文字。
- Do 将所有序列号、版本号、地址、CRC、字节数、时间戳、Capability 掩码与协议帧设为 `code-*` 或 `data-numeric`（开启 `tnum`），表格数值列统一右对齐。
- Don't 在组件代码中写死十六进制颜色或套用外部图标字体；颜色一律引用 `--md-sys-color-*` 变量并在浅色/深色双主题下核查，图标一律以内联 Material Symbols Rounded SVG 提供。
- Do 保证所有正文与标签对比度 ≥ `4.5:1`、大字与控件边框 ≥ `3:1`、中文字号 ≥ `11px`，并为每个仅图标按钮提供 `aria-label` 与清晰的 `3px` 键盘焦点环。
- Don't 用阴影表达常驻卡片或侧栏层级，也不要把每一行列表都包进卡片；常驻容器只靠 `surfaceContainer*` 色调分层，阴影仅限菜单、对话框、Snackbar 与覆盖式辅助窗格。
- Do 让 `Boot Recovery` 模式在顶栏上下文条、左侧设备卡片与主区横幅三处同步呈现 `warning` 琥珀色标识，与 `App` 态一眼区分。
- Don't 让不可逆或非幂等高危操作（模式切换、产测写入、恢复默认、出厂擦除）单击生效，也不要在非幂等命令超时后自动重发；必须经模态对话框确认且确认按钮复述具体动词。
- Do 严格按 `spacing` 令牌（4 / 8 / 16 / 24 / 48px，密集控件内边距特例 12px）排版，并使 `prefers-reduced-motion: reduce` 完整关闭过渡与状态动画。
- Don't 仅用 `disabled` 禁用按钮而不解释原因；任何因未核对、未解锁或能力位缺失导致的禁用，必须在就近位置给出 `body-medium` 恢复条件。
