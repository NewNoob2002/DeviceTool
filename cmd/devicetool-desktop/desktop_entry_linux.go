package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// registerDesktopEntry 为当前用户登记应用菜单项和图标。
//
// GTK 4 不能给窗口直接设置图标，桌面环境按窗口的应用 ID（applicationID）查找同名 .desktop 文件，
// 从中取得图标。在线更新只替换桌面程序，因此由程序在启动时登记，而不是由安装包附带；
// 程序移动位置后，下次启动会更新路径。
func registerDesktopEntry() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) { // 规范要求忽略相对路径。
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return writeDesktopEntry(data, executable)
}

func writeDesktopEntry(data, executable string) error {
	if strings.ContainsAny(data+executable, "\r\n") {
		return errors.New("path contains a line break")
	}
	iconPath := filepath.Join(data, "icons", "hicolor", "256x256", "apps", applicationID+".png")
	if err := writeIfChanged(iconPath, icon); err != nil {
		return err
	}
	// Icon 使用绝对路径，不受图标主题缓存影响。程序删除后，TryExec 会让菜单项自动隐藏。
	// X11 按窗口类名匹配，其值是程序名而不是应用 ID。
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=DeviceTool
Comment=Device maintenance workbench
Comment[zh_CN]=统一设备维护工作台
Exec=%s
TryExec=%s
Icon=%s
Terminal=false
Categories=Development;
StartupWMClass=%s
`, escapeValue(quoteExec(executable)), escapeValue(executable), escapeValue(iconPath), programName)
	return writeIfChanged(filepath.Join(data, "applications", applicationID+".desktop"), []byte(entry))
}

// quoteExec 按 Desktop Entry 规范引用 Exec 的程序路径，% 是字段代码的前缀，需要双写。
func quoteExec(path string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`).Replace(path) + `"`
}

// escapeValue 转义字符串值中的反斜杠，与 quoteExec 的转义是两层。
func escapeValue(value string) string { return strings.ReplaceAll(value, `\`, `\\`) }

func writeIfChanged(path string, content []byte) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}
