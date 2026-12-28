package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteDesktopEntry(t *testing.T) {
	data := t.TempDir()
	entryPath := filepath.Join(data, "applications", applicationID+".desktop")
	iconPath := filepath.Join(data, "icons", "hicolor", "256x256", "apps", applicationID+".png")
	read := func() string {
		t.Helper()
		content, err := os.ReadFile(entryPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}

	for _, test := range []struct{ executable, exec, tryExec string }{
		{"/opt/devicetool/devicetool-desktop", `"/opt/devicetool/devicetool-desktop"`, "/opt/devicetool/devicetool-desktop"},
		// 程序移动到含特殊字符的目录后，登记的路径随之更新。
		{`/opt/a b/100%/$x\y"`, `"/opt/a b/100%%/\\$x\\\\y\\""`, `/opt/a b/100%/$x\\y"`},
	} {
		if err := writeDesktopEntry(data, test.executable); err != nil {
			t.Fatal(err)
		}
		entry := read()
		for _, line := range []string{"Exec=" + test.exec, "TryExec=" + test.tryExec, "Icon=" + iconPath, "StartupWMClass=" + programName} {
			if !strings.Contains(entry, "\n"+line+"\n") {
				t.Errorf("entry lacks %q:\n%s", line, entry)
			}
		}
	}
	if content, err := os.ReadFile(iconPath); err != nil || !bytes.Equal(content, icon) {
		t.Fatalf("icon not written: %v", err)
	}

	// 换行会注入额外的键，必须拒绝且不改动已有文件。
	before := read()
	if err := writeDesktopEntry(data, "/opt/x\nExec=evil"); err == nil || read() != before {
		t.Fatalf("line break accepted: %v", err)
	}
}
