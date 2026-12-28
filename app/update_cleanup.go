package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	replacedCleanupInterval = time.Second
	replacedCleanupAttempts = 60
)

var replacedSuffix = regexp.MustCompile(`^\.old\.\d+$`)

// cleanReplacedPrograms 删除在线更新留下的 "<程序>.old.<数字>"。
//
// Windows 上负责替换的助手由旧程序文件启动，不能删除自己，只能改名；Wails 到下次更新才清理。
// 新程序启动时助手可能仍在收尾，所以失败后重试。放弃后下次启动会再清理。
func cleanReplacedPrograms(ctx context.Context, executable string, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range replacedCleanupAttempts {
		if removeReplacedPrograms(executable) == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func removeReplacedPrograms(executable string) error {
	dir, name := filepath.Split(executable)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return nil // 目录不可读，重试没有意义。
	}
	var failures []error
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), name)
		if ok && entry.Type().IsRegular() && replacedSuffix.MatchString(suffix) {
			failures = append(failures, os.Remove(filepath.Join(dir, entry.Name())))
		}
	}
	return errors.Join(failures...)
}
