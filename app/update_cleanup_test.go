package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCleanReplacedPrograms(t *testing.T) {
	// 目录名含通配符字符，防止被当作匹配模式。
	dir := filepath.Join(t.TempDir(), "DeviceTool [test]")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	program := "devicetool-desktop.exe"
	keep := []string{program, program + ".bak", program + ".old", program + ".old.txt", program + ".old.1.zip", "devtool.exe.old.1"}
	for _, name := range append([]string{program + ".old.1766900000000000000", program + ".old.2"}, keep...) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, program+".old.3"), 0o700); err != nil {
		t.Fatal(err)
	}
	keep = append(keep, program+".old.3")
	cleanReplacedPrograms(t.Context(), filepath.Join(dir, program), time.Millisecond)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	slices.Sort(keep)
	if !slices.Equal(got, keep) {
		t.Fatalf("left %q, want %q", got, keep)
	}
}
