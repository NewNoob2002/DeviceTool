package app

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestLocalizedErrorPreservesNestedDiagnostics(t *testing.T) {
	cause := &os.PathError{Op: "open", Path: `firmware "测试".bin`, Err: os.ErrNotExist}
	wrapped := wrapI18nError("backend.reconnect.sameDeviceTimeout", cause)
	joined := joinI18nErrors(wrapped, context.DeadlineExceeded)

	var pathErr *os.PathError
	if errors.Unwrap(wrapped) != cause || !errors.As(joined, &pathErr) || pathErr != cause ||
		!errors.Is(joined, os.ErrNotExist) || !errors.Is(joined, context.DeadlineExceeded) {
		t.Fatalf("original causes are missing: %v", joined)
	}
	wire := `i18n:["backend.errors.joined",{"first":"i18n:[\"backend.reconnect.sameDeviceTimeout\",{\"error\":\"open firmware \\\"测试\\\".bin: file does not exist\"}]","second":"context deadline exceeded"}]`
	if got := joined.Error(); got != wire {
		t.Fatalf("joined wire message = %s, want %s", got, wire)
	}
	text := plainMessage(joined.Error())
	if strings.Contains(text, i18nPrefix) || !strings.Contains(text, cause.Error()+"\n"+context.DeadlineExceeded.Error()) {
		t.Fatalf("export lost nested diagnostics: %q", text)
	}
	for _, raw := range []string{"固件日志", `i18n:["vendor.raw"]`, `i18n:[broken`} {
		if got := plainMessage(raw); got != raw {
			t.Errorf("raw text %q changed to %q", raw, got)
		}
	}
}

func TestDialogLocale(t *testing.T) {
	var service Service
	check := func(title, filter string) {
		t.Helper()
		gotTitle, gotFilter := service.dialogLabels("选择文件", "镜像", "Choose file", "Images")
		if gotTitle != title || gotFilter != filter {
			t.Fatalf("dialog labels = (%q, %q), want (%q, %q)", gotTitle, gotFilter, title, filter)
		}
	}

	check("选择文件", "镜像")
	service.SetLocale("EN-us")
	check("Choose file", "Images")
	service.SetLocale("fr-FR")
	check("选择文件", "镜像")
	service.SetLocale("en")
	check("Choose file", "Images")
	service.SetLocale("zh-CN")
	check("选择文件", "镜像")
}
