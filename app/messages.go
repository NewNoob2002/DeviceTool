package app

import (
	"encoding/json"
	"errors"
	"strings"
)

const i18nPrefix = "i18n:"

type messageArgs map[string]any

func i18nMessage(key string, args ...messageArgs) string {
	if len(args) == 0 {
		return i18nPrefix + `["` + key + `"]`
	}
	data, err := json.Marshal([2]any{key, args[0]})
	if err != nil {
		panic(err) // 参数由调用方提供，只包含 JSON 字符串和数字。
	}
	return i18nPrefix + string(data)
}

func i18nError(key string, args ...messageArgs) error {
	return errors.New(i18nMessage(key, args...))
}

type localizedError struct {
	text  string
	cause error
}

func (e *localizedError) Error() string { return e.text }
func (e *localizedError) Unwrap() error { return e.cause }

func wrapI18nError(key string, cause error) error {
	return &localizedError{text: i18nMessage(key, messageArgs{"error": cause.Error()}), cause: cause}
}

type localizedJoinedError struct {
	text   string
	causes []error
}

func (e *localizedJoinedError) Error() string   { return e.text }
func (e *localizedJoinedError) Unwrap() []error { return e.causes }

func joinI18nErrors(first, second error) error {
	if first == nil || second == nil {
		return errors.Join(first, second)
	}
	firstText, secondText := first.Error(), second.Error()
	if !strings.HasPrefix(firstText, i18nPrefix) && !strings.HasPrefix(secondText, i18nPrefix) {
		return errors.Join(first, second)
	}
	// 两个错误合并后仍保留完整的消息格式，以及 Go 的多错误解包语义。
	return &localizedJoinedError{
		text:   i18nMessage("backend.errors.joined", messageArgs{"first": firstText, "second": secondText}),
		causes: []error{first, second},
	}
}

// SetLocale 更新下次打开原生对话框时使用的语言，默认使用简体中文。
func (s *Service) SetLocale(locale string) {
	language, _, _ := strings.Cut(strings.ToLower(locale), "-")
	s.mu.Lock()
	s.english = language == "en"
	s.mu.Unlock()
}

func (s *Service) dialogLabels(zhTitle, zhFilter, enTitle, enFilter string) (string, string) {
	s.mu.Lock()
	english := s.english
	s.mu.Unlock()
	if english {
		return enTitle, enFilter
	}
	return zhTitle, zhFilter
}

// plainMessage 将主机日志转换为原先的中文纯文本；固件日志直接写入文件。
func plainMessage(text string) string {
	code, ok := strings.CutPrefix(text, i18nPrefix)
	if !ok {
		return text
	}
	var tuple []json.RawMessage
	if err := json.Unmarshal([]byte(code), &tuple); err != nil || len(tuple) == 0 || len(tuple) > 2 {
		return text
	}
	var key string
	if err := json.Unmarshal(tuple[0], &key); err != nil {
		return text
	}
	template, ok := plainMessages[key]
	if !ok {
		return text
	}
	if len(tuple) == 1 {
		return template
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(tuple[1], &args); err != nil {
		return text
	}
	replacements := make([]string, 0, 2*len(args))
	for name, raw := range args {
		value := string(raw)
		var decoded string
		if len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &decoded) == nil {
			value = plainMessage(decoded)
		}
		replacements = append(replacements, "{"+name+"}", value)
	}
	return strings.NewReplacer(replacements...).Replace(template)
}

var plainMessages = map[string]string{
	"backend.debug.actionMAC":                     "请输入有效的蓝牙 MAC 地址，格式为 AA:BB:CC:DD:EE:FF。",
	"backend.debug.actionRange":                   "参数 {arg} 必须为 {min} 到 {max} 之间的整数。",
	"backend.upgrade.inspectFailed":               "无法识别固件镜像：{error}",
	"backend.upgrade.otaFailed":                   "OTA 升级失败，设备仍使用原固件：{error}",
	"backend.upgrade.otaSync":                     "正在连接设备应用",
	"backend.upgrade.otaErase":                    "正在擦除备用槽",
	"backend.upgrade.otaTransfer":                 "正在传输固件",
	"backend.upgrade.otaVerify":                   "设备正在校验新固件并切换启动槽",
	"backend.upgrade.otaReboot":                   "设备正在重启，等待新固件确认",
	"backend.upgrade.otaReconnectFailed":          "新固件已启动并确认，但设备未重连：{error}",
	"backend.upgrade.otaVerified":                 "新固件已启动并确认，设备已重连。",
	"backend.upgrade.flashFailed":                 "直接烧录失败：{error}",
	"backend.upgrade.flashAppBooted":              "设备启动了应用，没有进入下载模式，未擦写固件。请重试；如果板上有 BOOT 键（GPIO0），按住它再开始升级，开始写入后松开。",
	"backend.upgrade.flashReset":                  "正在复位并进入 ROM 下载模式",
	"backend.upgrade.flashSync":                   "正在与 ROM 下载器同步",
	"backend.upgrade.flashErase":                  "正在擦除目标 Flash 区域",
	"backend.upgrade.flashTransfer":               "正在写入压缩固件数据",
	"backend.upgrade.flashVerify":                 "正在校验 Flash 数据的 MD5",
	"backend.upgrade.flashReboot":                 "正在复位设备",
	"backend.upgrade.flashReconnect":              "正在等待设备应用重连",
	"backend.upgrade.flashReconnectFailed":        "固件已写入并校验，但设备未重连：{error}",
	"backend.upgrade.flashVersionMismatch":        "固件已写入，但设备报告的版本是 {observed}，不是目标版本 {target}",
	"backend.busy.restartUpdate":                  "正在重启以完成更新",
	"backend.update.unsupported":                  "此版本不支持在线更新",
	"backend.update.inProgress":                   "已有更新操作正在进行",
	"backend.update.checkFailed":                  "检查更新失败：{error}",
	"backend.update.downloadFailed":               "下载更新失败：{error}",
	"backend.update.directoryReadOnly":            "程序所在目录不可写，无法更新，请把程序移到可写目录：{error}",
	"backend.update.restartFailed":                "无法重启并更新：{error}",
	"backend.upgrade.flashVerified":               "固件已写入并通过 MD5 校验，设备已重连。",
	"backend.admin.authenticated":                 "管理员认证已通过（当前会话有效）",
	"backend.admin.authenticationFailed":          "管理员认证失败：{error}",
	"backend.admin.authenticationRequired":        "请先完成管理员签名认证",
	"backend.admin.bootRequired":                  "管理员操作仅可在 Boot Recovery 模式下执行",
	"backend.admin.capabilityRequired":            "当前 Boot 固件未启用管理员能力（FWUP bit 5）",
	"backend.admin.challengeReceived":             "已获取 32 字节管理员 TRNG 挑战",
	"backend.admin.challengeRequired":             "请先获取管理员 TRNG 挑战",
	"backend.admin.eraseConfirmationRequired":     "当前设备序列号为空，请输入 FACTORY_ERASE 以确认擦除",
	"backend.admin.eraseDisconnectFailed":         "出厂擦除后断开旧连接失败：{error}",
	"backend.admin.eraseFailed":                   "出厂擦除失败：{error}",
	"backend.admin.eraseSent":                     "已对设备 {serial} 发出出厂擦除（Secondary→Scratch→Primary→product_kv，保留 app_kv），设备将复位并停留在 Boot Recovery。",
	"backend.admin.eraseSerialMismatch":           "确认序列号与当前已连接设备不一致",
	"backend.admin.keyRequired":                   "请先选择本地 ECDSA-P256 管理员私钥文件",
	"backend.admin.signatureLength":               "签名必须为 64 字节（128 位十六进制）原始 r||s，当前解码长度 {actual}",
	"backend.connection.baudCache":                "波特率缓存：{error}",
	"backend.connection.candidateMissing":         "设备已不在扫描结果中，请重新扫描",
	"backend.connection.connected":                "已连接 {name} · {mode} · {serial}",
	"backend.connection.disconnected":             "已断开设备连接",
	"backend.connection.disconnectFirst":          "请先断开当前连接",
	"backend.connection.failed":                   "连接失败：{error}",
	"backend.connection.passiveInterrupted":       "被动接收中断：{error}",
	"backend.connection.required":                 "请先连接设备",
	"backend.debug.appRequired":                   "Debug 功能仅在 App 模式下可用",
	"backend.debug.capabilityRequired":            "当前固件未声明所需 DBG1 能力位（{capability}）",
	"backend.debug.configSaved":                   "配置 key={key} 已保存（值={value}）",
	"backend.busy.productAction":                  "正在执行产品操作",
	"backend.debug.actionUnsupported":             "当前产品不支持操作 {action}",
	"backend.debug.configSavedWithWarning":        "配置 key={key} 已保存（值={value}），{warning}",
	"backend.debug.countersReset":                 "已清零设备转发/错误统计计数",
	"backend.debug.defaultsRestored":              "已恢复默认配置",
	"backend.debug.provisionRequired":             "设备序列号为空，请先在 Boot Recovery 完成产测配置",
	"backend.debug.rebootSent":                    "已发送 DBG1 REBOOT(0)，等待设备复位重连",
	"backend.debug.registerLength":                "REG_READ 返回长度 {actual}，期望 {expected}",
	"backend.debug.reprobeStarted":                "已触发下游 USB 串口重新探测",
	"backend.debug.streamCapabilityRequired":      "当前固件未声明所选 DBG1 流能力",
	"backend.debug.streamRestoreFailed":           "无法恢复 DBG1 流：{error}",
	"backend.debug.telemetryPeriod":               "遥测周期必须在 100..5000 ms 之间",
	"backend.debug.unavailable":                   "DBG1 未连接：{error}",
	"backend.debug.unlocked":                      "已解锁维护模式（{seconds} s 无操作自动回锁）",
	"backend.errors.joined":                       "{first}\n{second}",
	"backend.heartbeat.deviceChanged":             "心跳检测到设备变化（{oldMode} / {oldSerial} → {mode} / {serial}）",
	"backend.heartbeat.deviceOffline":             "心跳连续 {count} 次失败，设备离线：{error}",
	"backend.heartbeat.reconnectFailed":           "自动重连失败：{error}",
	"backend.provision.alreadyConfigured":         "产品配置已存在且参数一致（{serial} / {hardware} / {pid}）",
	"backend.provision.bootRequired":              "产品配置仅可在 Boot Recovery 模式下写入",
	"backend.provision.capabilityRequired":        "当前固件未声明 PRODUCT_CONFIG 能力（bit 3）",
	"backend.provision.conflict":                  "设备已配置（序列号={serial}，硬件版本={hardware}，PID={pid}），Boot 只允许写入一次且禁止覆盖",
	"backend.provision.hardwareVersionFormat":     "硬件版本必须为 1..16 位 ASCII 字母、数字或 '.'",
	"backend.provision.serialFormat":              "设备序列号必须为 1..32 位 ASCII 字母或数字",
	"backend.provision.pidRange":                  "{name} 应用 PID 必须在 {min}..{max} 范围内",
	"backend.provision.written":                   "已写入产品配置：{serial} / {hardware} / {pid}",
	"backend.provision.speakerCapabilityRequired": "当前固件未声明产品信息能力（DBG1 bit 16）",
	"backend.provision.fctryUnavailable":          "设备缺少或无法打开 fctry 分区，无法配置产品信息",
	"backend.provision.speakerSerialFormat":       "设备序列号必须为 1..16 位 ASCII 字母或数字",
	"backend.provision.partNumberFormat":          "料号（PN）必须为 1..16 位 ASCII 字母、数字、'.' 或 '-'",
	"backend.provision.identityAlreadyConfigured": "产品信息已存在且参数一致（{serial} / {pn} / {hardware}）",
	"backend.provision.identityConflict":          "设备已配置（SN={serial}，PN={pn}，硬件版本={hardware}），fctry 只允许写入一次且禁止覆盖",
	"backend.provision.identityWritten":           "已写入产品信息：{serial} / {pn} / {hardware}",
	"backend.speaker.productConfigRejected":       "写入产品信息失败（需处于正常模式、存在 fctry 分区且未写入冲突值）",
	"backend.reconnect.capabilityRequired":        "当前固件未声明 REBOOT 能力",
	"backend.reconnect.noSerial":                  "设备没有可核对的序列号",
	"backend.reconnect.sameDeviceTimeout":         "同一设备未重连：{error}",
	"backend.reconnect.serialRequired":            "设备序列号缺失，无法在复位后确认身份",
	"backend.reconnect.stillInMode":               "设备仍处于 {mode} 模式",
	"backend.reconnect.unsupportedMode":           "不支持的目标模式",
	"backend.rtcm.monitorAppRequired":             "RTCM 监视仅在 App 模式下可用",
	"backend.rtcm.recordAppRequired":              "RTCM 原始流录制仅在 App 模式下可用",
	"backend.rtcm.recordingActive":                "RTCM 原始流录制已在进行中",
	"backend.rtcm.recordingInactive":              "当前未在录制 RTCM 原始流",
	"backend.rtcm.recordingStarted":               "开始录制 RTCM3 原始流：{path}",
	"backend.rtcm.recordingStopped":               "已停止 RTCM3 原始流录制：{path}（{bytes} B）",
	"backend.service.closing":                     "DeviceTool 正在退出",
	"backend.slots.bootRequired":                  "槽信息仅可在 Boot Recovery 模式下读取",
	"backend.slots.capabilityRequired":            "当前 Boot 固件未声明 SLOT_INFO 能力（bit 6）",
	"backend.upgrade.cancelled":                   "已取消升级，尚未提交更新。",
	"backend.upgrade.capacityExceeded":            "镜像超出设备槽容量",
	"backend.upgrade.capacityRequired":            "请先连接设备并读取镜像容量",
	"backend.upgrade.commitConfirmed":             "COMMIT 已确认，等待同一设备重连并核对 App 版本。",
	"backend.upgrade.commitDisconnectFailed":      "COMMIT 结果未知，关闭旧连接失败：{error}",
	"backend.upgrade.commitSaveFailed":            "无法保存 COMMIT 确认：{error}",
	"backend.upgrade.commitUnknown":               "COMMIT 结果未知，请核对。设备可能已提交并复位。",
	"backend.upgrade.commitUnknownDetail":         "{summary} {error}",
	"backend.upgrade.configUnavailable":           "设备未完成产品配置或无法读取配置：{error}",
	"backend.upgrade.confirmSerialMismatch":       "输入的序列号与已连接设备及核对记录不匹配",
	"backend.upgrade.guardCleared":                "用户手动清除了 {product} 设备 {serial} 的升级核对记录，升级结果未经确认。",
	"backend.upgrade.guardClearFailed":            "无法清除升级核对记录：{error}",
	"backend.upgrade.guardSaveFailed":             "无法保存升级核对记录：{error}",
	"backend.upgrade.hardwareMismatch":            "镜像硬件 ID、板卡 ID 或板卡修订与设备不匹配",
	"backend.upgrade.imageRequired":               "请先连接设备并选择固件",
	"backend.upgrade.infoUnavailable":             "无法读取设备信息：{error}",
	"backend.upgrade.installCapabilityRequired":   "Boot 未声明安装能力",
	"backend.upgrade.modeUnknown":                 "设备运行模式未知，无法核对升级结果",
	"backend.upgrade.noneToVerify":                "没有待核对的升级",
	"backend.upgrade.notSubmitted":                "尚未提交更新。{error}",
	"backend.upgrade.reconnectOriginal":           "请先重连原设备",
	"backend.upgrade.resultUnclear":               "当前 App 版本不足以确认升级结果，请继续核对。",
	"backend.upgrade.retryable":                   "已核对原设备仍运行旧版本，且 Secondary 未标记待交换。可重新发起升级。",
	"backend.upgrade.sameVersion":                 "升级前后版本号相同，当前 App 版本无法区分此次 COMMIT 是否生效。",
	"backend.upgrade.serialMismatch":              "序列号不匹配，请重连原设备",
	"backend.upgrade.serialRequired":              "设备序列号缺失，无法核对复位前后的设备身份",
	"backend.upgrade.started":                     "开始升级：{before} → {target}",
	"backend.upgrade.targetVerified":              "已核对设备序列号与目标 App 版本。",
	"backend.upgrade.verifyPrevious":              "请先核对前一次升级结果",

	"backend.debug.configWarning.baud_usb_exceeds_uart": "设备返回吞吐告警 TLV 0x67（usb.baud > uart.baud）",
}
