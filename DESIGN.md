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
  button-danger:
    backgroundColor: "{colors.error}"
    textColor: "{colors.onError}"
    typography: "{typography.label-large}"
    rounded: "{rounded.full}"
    padding: "{spacing.md}"
    height: "36px"
  input-field-dense:
    backgroundColor: "transparent"
    textColor: "{colors.onSurface}"
    typography: "{typography.body-large}"
    rounded: "{rounded.xs}"
    padding: "12px"
    height: "40px"
    outlineColor: "{colors.outline}"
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
    typography: "{typography.headline-small}"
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

DeviceTool 是面向嵌入式研发、产线测试和现场维护的专业硬件设备管理与通信调试工作台。这里的用户每天要盯着串口、USB、固件槽和协议帧，他们要的是一台可靠的仪器，不需要营销页面。界面风格沿用 Google Settings 和 Pixel 系统工具的气质：冷静的色调分层表面、清晰的分组列表，配合一种自信的蓝色。这种蓝色（种子 `#1a73e8`）只用来指明“下一步能做什么”，不承担装饰作用。

系统在信息密度上做了明确取舍，偏向**紧凑和克制**。正文基准为 14px，表格行高 32px，单屏展示完整的设备上下文。所有数值、地址、CRC、字节计数、时间戳和协议数据统一使用等宽或 `tabular-nums` 字形，确保实时刷新时字符不跳动。风险必须显性化：不可逆写入、出厂擦除、重启和 Boot/App 模式差异都要通过语义色（`warning`、`error`）、明确的文案和二次确认来呈现，不能埋进菜单深处。

整体语气像一份写得好的系统设置页：短句、动词开头、直接说明后果，例如“擦除后无法恢复”，不说“请谨慎操作”。界面中不使用插画、渐变或照片，视觉层次完全由色调层级、字重和间距建立。

- **Main color scheme:** Light（浅色为 `colors:` 中的主方案；深色方案为一等公民，完整映射见 Colors 章节）
- **Design framework:** Material Design 3
- **Iconography:** Material Symbols, Rounded（weight 400，grade 0；以内联 SVG 子集提供，不引入图标字体，标准 20px，密集区 18px）
- **Image style:** 不使用摄影图片；只允许单色线性设备示意图、接线和拓扑图，以及数据驱动的图表

## Colors

调色板以同一色相的蓝为轴心，周围是带极低蓝色倾向的中性色，另外补充两组工程语义色（`success`、`warning`），与 M3 的 `error` 组成完整的状态语言。主色调色板保留了种子色 `#1a73e8` 的色相与饱和度（它恰好落在 primary tone 50 = `#1b73e8`）。辅色和第三色取自种子色经 Tonal Spot 推导出的低饱和调色板，目的是让主色在界面中保持唯一的视觉焦点。

- **信号蓝**（`primary`，浅色 `#005bc0` / 深色 `#adc7ff`）：用于主操作、选中态、焦点环、进度条和链接。每个视图最多出现一个 filled 主按钮。
- **雾蓝灰**（`secondary` / `secondaryContainer`，`#565e71` / `#dae2f9`）：用于导航选中指示器、选中的 chip、分段按钮和 tonal 按钮，承担“已选中但不紧急”的语义。
- **淡紫灰**（`tertiary`，`#715574`）：低频强调色，只用于需要和蓝色区分的次要维度，例如多通道图表的第二序列、录制/回放标记。不得用于按钮。
- **冷白表面**（`surface`，浅色 `#f9f9ff` / 深色 `#111318`）：作为页面底色。设置分组卡片抬升到 `surfaceContainerLowest`（`#ffffff`），侧栏和导航放在 `surfaceContainerLow`（`#f3f3fa` / `#1a1b20`），表头和顶栏使用 `surfaceContainer`（`#ededf4` / `#1e1f25`）。
- **运行绿**（`success`，`#006c49` / `#6ddba7`）：表示已连接、校验通过、升级完成和 App 模式正常运行。
- **Boot 琥珀**（`warning`，`#8d4f00` / `#ffb875`）：表示 Boot Recovery 模式、波特率失配、吞吐风险和解锁倒计时。工程师一眼看到琥珀色，就应该知道“当前不在常规运行态”。
- **故障红**（`error`，`#ba1a1a` / `#ffb4ab`）：只用于断开、超时、CRC 失败等故障，以及不可逆的破坏性操作。

`success` 与 `warning` 两组扩展色已用 M3 harmonize 向种子色相做过调和，与主色调色板共处时不会显得突兀。代码实现中，颜色一律以 CSS 变量引用：`--md-sys-color-<role>`（kebab-case，例如 `--md-sys-color-surface-container-low`、`--md-sys-color-on-warning-container`），禁止在组件中直接写十六进制值。

### 浅色 / 深色角色映射

| 角色 | Light | Dark |
| --- | --- | --- |
| `primary` / `onPrimary` | `#005bc0` / `#ffffff` | `#adc7ff` / `#002e68` |
| `primaryContainer` / `onPrimaryContainer` | `#d8e2ff` / `#004493` | `#004493` / `#d8e2ff` |
| `secondary` / `onSecondary` | `#565e71` / `#ffffff` | `#bec6dc` / `#283042` |
| `secondaryContainer` / `onSecondaryContainer` | `#dae2f9` / `#3f4759` | `#3f4759` / `#dae2f9` |
| `tertiary` / `onTertiary` | `#715574` / `#ffffff` | `#debce0` / `#402844` |
| `tertiaryContainer` / `onTertiaryContainer` | `#fbd7fc` / `#583e5b` | `#583e5b` / `#fbd7fc` |
| `error` / `onError` | `#ba1a1a` / `#ffffff` | `#ffb4ab` / `#690005` |
| `errorContainer` / `onErrorContainer` | `#ffdad6` / `#93000a` | `#93000a` / `#ffdad6` |
| `success` / `onSuccess` | `#006c49` / `#ffffff` | `#6ddba7` / `#003824` |
| `successContainer` / `onSuccessContainer` | `#8af8c2` / `#005236` | `#005236` / `#8af8c2` |
| `warning` / `onWarning` | `#8d4f00` / `#ffffff` | `#ffb875` / `#4b2800` |
| `warningContainer` / `onWarningContainer` | `#ffdcc0` / `#6b3b00` | `#6b3b00` / `#ffdcc0` |
| `surface` / `onSurface` | `#f9f9ff` / `#1a1b20` | `#111318` / `#e2e2e9` |
| `onSurfaceVariant` | `#44474f` | `#c4c6d0` |
| `surfaceContainerLowest` | `#ffffff` | `#0c0e13` |
| `surfaceContainerLow` | `#f3f3fa` | `#1a1b20` |
| `surfaceContainer` | `#ededf4` | `#1e1f25` |
| `surfaceContainerHigh` | `#e8e7ee` | `#282a2f` |
| `surfaceContainerHighest` | `#e2e2e9` | `#33353a` |
| `outline` / `outlineVariant` | `#74777f` / `#c4c6d0` | `#8e9099` / `#44474f` |
| `inverseSurface` / `inverseOnSurface` | `#2f3036` / `#f0f0f7` | `#e2e2e9` / `#2f3036` |
| `inversePrimary` | `#adc7ff` | `#005bc0` |

深色主题中，日志控制台和十六进制视图使用 `surfaceContainerLowest`（`#0c0e13`），比页面更深一级，长时间盯着数据流时不刺眼。主题跟随系统设置，同时支持手动切换浅色、深色和跟随系统三种模式。

## Typography

系统只有两种字体声音。**Roboto** 配 **Noto Sans SC**（缺失时回退到系统中文字体：Windows 用 Microsoft YaHei UI，macOS 用 PingFang SC）负责全部界面文字。字体不随程序打包，按系统字体栈回退（`Roboto, 'Noto Sans SC', 'PingFang SC', 'Microsoft YaHei UI', system-ui, sans-serif`），以控制安装包体积。**Roboto Mono**（回退 `'Cascadia Mono', Consolas, ui-monospace, monospace`） 配 Noto Sans Mono CJK SC 负责协议与原始数据。字号从 14px 基准按 1.125 比例生成，比 M3 默认值紧凑一档，以适配桌面工程软件的信息密度。

- **标题层**（`headline-small` 18px、`title-large` 16px、`title-medium` 14px/500）：页面标题使用 `headline-small`，分组标题和对话框内小节使用 `title-medium`。`display-*` 在本产品中基本不用，仅保留给空状态的大号数字，例如升级进度百分比。
- **正文层**（`body-large` 14px、`body-medium` 12px）：表单、列表主文本和说明文字使用 `body-large`。列表的辅助行、帮助文本使用 `body-medium` 配 `onSurfaceVariant`。
- **标签层**（`label-large` 12px/500、`label-medium` 11px/500）：用于按钮、表头和状态 chip。中文标签不得小于 11px；`label-small`（10px）只能用于纯 ASCII 的单位或角标，例如 `ms`、`B/s`。
- **数据层**（扩展令牌）：`data-numeric` 是开启 `tnum` 的 Roboto，用于表格里的数值列和计数器。`code-medium`（12px Roboto Mono，开启 `tnum` 与斜杠零 `zero`）用于协议帧、HEX dump、日志、寄存器地址和 CRC。`code-small` 用于底部状态栏。

数值列右对齐，十六进制统一使用大写加 `0x` 前缀（如 `0x1A2B`），HEX dump 每字节以空格分隔、每行 16 字节。中英文混排时，英文与数字两侧不额外加空格，交给字体渲染处理。

## Layout

布局保留 DeviceTool 现有的三栏信息架构（见 `frontend/src/shell/App.svelte`），按 M3 的**列表-详情 + 辅助窗格（list-detail + supporting pane）**规范映射：

| 区域 | M3 组件 / 角色 | 尺寸 | 表面 |
| --- | --- | --- | --- |
| 顶栏：品牌、设备上下文、模式切换、日志开关、主题、语言 | Small top app bar | 高 48px | `surfaceContainer` |
| 设备栏：扫描、类型筛选、设备列表、连接区 | List pane（`device-pane`） | 宽 276px | `surfaceContainerLow` |
| 功能页签：设备信息 / 升级 / 槽信息 / 产测 / 管理员 / Debug / 产品页 | Primary tabs（`tabs`） | 高 40px | `surface` |
| Debug 二级页签：遥测 / 配置 / 寄存器 / 日志等 | Secondary tabs，或 segmented button | 高 36px | `surface` |
| 主工作区 | Detail pane，独立滚动 | 内容最大宽 1040px | `surface` |
| 日志栏 | Supporting pane（`log-pane`），可折叠 | 宽 360px | `surfaceContainerLow` |
| 状态栏：能力位、运行时长、丢帧、解锁状态 | 自定义（状态栏） | 高 28px | `surfaceContainer` |

自适应规则：窗口宽度 ≥ 1280px 时三栏全部展开；1024–1279px 时日志栏默认折叠，由顶栏开关展开为覆盖式辅助窗格；最小窗口 1024×680（桌面端不进入 Compact 档）。

间距严格遵循 4px 网格。`spacing.xs`（4px）用于图标与文字、chip 内部的间距；`spacing.sm`（8px）用于同组控件之间；`spacing.md`（16px）是卡片内边距和页面水平边距；`spacing.lg`（24px）用于分隔不同的设置分组；`spacing.xl`（48px）仅用于空状态的垂直留白。密集表单允许 12px 作为控件内边距的特例。顶栏 48px，二级标签条 40px，底部状态栏 28px，三者高度固定。主工作区独立垂直滚动，工具栏和状态栏始终可见。

设置类页面采用“分组卡片 + 列表项”的形式：每组是一张 `settings-group` 卡片，内部是 48px 的 `list-item`，行与行之间不画分割线，组与组之间用 24px 间距分开。数据类页面（遥测、统计、寄存器）使用 32px 行高的 `data-table`，行之间用 `outlineVariant` 发丝线分隔。

## Elevation & Depth

层级完全依靠 **M3 色调分层**表达，不使用投影。页面底色是 `surface`；设备栏和日志栏位于 `surfaceContainerLow`；设置分组卡片抬升到 `surfaceContainerLowest`（浅色下为纯白，与冷白底形成轻微对比）；表头、顶栏、状态栏使用 `surfaceContainer`；菜单与对话框分别站在 `surfaceContainer` 和 `surfaceContainerHigh` 上。只有菜单、对话框这类临时浮层允许使用 M3 elevation level 2–3 的阴影（`shadow` 色，`0 2px 6px 2px` 加 `0 1px 2px` 两层，不透明度 15% / 30%）。模态对话框下方铺一层 `scrim` 32% 不透明度的遮罩。深色模式下层级反向，越高越亮，`surfaceContainerHigh` 为 `#282a2f`。

## Shapes

形状语言是**柔和但克制**的，介于 Pixel 系统工具的圆润和工程软件的规整之间。可点击的命令（按钮、导航指示器、分段按钮、开关）使用 `rounded.full` 胶囊形，表明“这是一次按压”。承载内容的容器使用较小的圆角：设置分组卡片用 `rounded.lg`（16px），普通卡片和横幅用 `rounded.md`（12px），chip 用 `rounded.sm`（8px），输入框、菜单、tooltip、snackbar 用 `rounded.xs`（4px），对话框用 `rounded.xl`（24px）。数据表格、日志控制台和 HEX 视图内部的单元格一律直角，只给外层容器加 `rounded.sm`，保证数据网格严格对齐。

## Components

组件全部采用标准 M3 组件，并按工程密度做了收紧（M3 density -1 到 -2）。主操作使用 filled 按钮（`button-primary`），例如“开始升级”“写入配置”。辅助操作使用 tonal（`button-secondary`）或 outlined（`button-outlined`，36px）。取消和关闭使用 text 按钮。破坏性操作（出厂擦除、一次性写入）使用 `button-danger`，并且必须先经过对话框二次确认，确认按钮的文案要复述动作本身，例如“擦除设备”，不能写“确定”。

输入框在设置页使用 filled 样式（`input-field`），在密集表单和工具栏中使用 40px 的 outlined 样式（`input-field-dense`）。十六进制和数值输入框使用 `code-medium` 字体。禁用状态统一按 M3 规则处理：容器透明度 12%，文字透明度 38%，并在附近用 `body-medium` 说明禁用的原因（例如“需要先进入 Boot 模式”），禁用控件不能没有任何解释。

设备与链路状态统一使用 `status-chip-*`：`success` 表示在线/App，`warning` 表示 Boot/风险，`error` 表示故障，`neutral` 表示空闲或未知。chip 内必须同时带图标和文字，不能只靠颜色区分。全局风险提示使用 `banner-warning`，例如“USB 波特率高于 UART，可能丢帧”。短暂的操作反馈使用 `snackbar`。长时间任务用线性 `progress-indicator`，并在旁边给出 `data-numeric` 百分比和速率。日志与协议数据使用 `log-console` 和 `hex-dump`，支持按严重级别着色：`error`、`warning`、`onSurfaceVariant`。

## Do's and Don'ts

- Do 每个视图最多使用一个 `button-primary`；其余操作降级为 tonal、outlined 或 text。
- Don't 用 `primary` 蓝色表示状态；状态只用 `success` / `warning` / `error` / `neutral` 四种 chip 表达，并且始终配图标和文字。
- Do 把所有地址、CRC、字节数、时间戳和协议帧设为 `code-*` 或 `data-numeric`（开启 `tnum`），数值列右对齐。
- Don't 在组件代码中写死十六进制颜色；一律引用 `--md-sys-color-*` 变量，并同时在浅色和深色下检查效果。
- Do 保证正文对比度 ≥ 4.5:1、大字号和图标 ≥ 3:1；中文文字不小于 11px。
- Don't 用阴影表达卡片层级；常驻容器只靠 `surfaceContainer*` 色调分层，阴影仅限菜单和对话框。
- Do 让 Boot Recovery 模式在顶部上下文条、设备卡片和功能区同时显示 `warning` 琥珀色标识。
- Don't 让破坏性或不可逆操作单击生效；必须经过对话框确认，确认按钮的文案要复述动作。
- Do 只使用 `spacing` 令牌（4/8/16/24/48），12px 仅限密集控件的内边距；不要随意取其他像素值。
