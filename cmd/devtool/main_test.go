package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hc32-proj/devicetool/core/protocol/fwup"
)

func TestCLIHelloInfoAndInstallFake(t *testing.T) {
	var out, errOut bytes.Buffer

	if err := run([]string{"hello", "--transport", "fake"}, &out, &errOut); err != nil {
		t.Fatalf("hello failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "mode=boot-recovery") || !strings.Contains(out.String(), "max_payload=512") {
		t.Fatalf("unexpected hello output: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if err := run([]string{"info", "--transport", "fake"}, &out, &errOut); err != nil {
		t.Fatalf("info failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "hardware=0x00004600") || !strings.Contains(out.String(), "device_serial=HC32F460FAKE001") {
		t.Fatalf("unexpected info output: %s", out.String())
	}

	// 将构造的带兼容性 TLV 测试镜像写入临时文件并用 install 命令验证完整解析与安装流程。
	imgPath := filepath.Join(t.TempDir(), "app.bin")
	imgBytes := buildSyntheticTestImage(0x00004600, 1, 2, fwup.Version{Major: 2, Minor: 3, Revision: 4, Build: 5})
	if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
		t.Fatalf("write temp image: %v", err)
	}

	out.Reset()
	errOut.Reset()
	if err := run([]string{"install", "--transport", "fake", imgPath}, &out, &errOut); err != nil {
		t.Fatalf("install failed: %v (%s)", err, errOut.String())
	}
	if !strings.Contains(out.String(), "committing") || !strings.Contains(out.String(), "installed version=2.3.4+5") {
		t.Fatalf("unexpected install output: %s", out.String())
	}
}
