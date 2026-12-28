package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func TestReleaseVersionOrder(t *testing.T) {
	ordered := []string{"0.3.0", "0.3.1-test3", "v0.3.1-test9", "0.3.1-test10", "0.3.1", "0.3.2-test.1", "0.10.0"}
	for i := range ordered {
		for j := range ordered {
			a, okA := parseVersion(ordered[i])
			b, okB := parseVersion(ordered[j])
			if want := max(-1, min(1, i-j)); !okA || !okB || a.compare(b) != want {
				t.Errorf("%s vs %s = %d, want %d", ordered[i], ordered[j], a.compare(b), want)
			}
		}
	}
	for _, bad := range []string{"dev", "", "0.3", "0.3.1-rc1", "0.3.1-test", "nightly-0.3.1", "0.3.1+5"} {
		if _, ok := parseVersion(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseSystemProxy(t *testing.T) {
	for value, want := range map[string]string{
		"":                                   "",
		"127.0.0.1:7890":                     "http://127.0.0.1:7890",
		"http=127.0.0.1:1;https=127.0.0.1:2": "http://127.0.0.1:2",
		"http=127.0.0.1:1":                   "",
		"http://proxy:8080":                  "http://proxy:8080",
	} {
		got := ""
		if proxy := parseSystemProxy(value, "https"); proxy != nil {
			got = proxy.String()
		}
		if got != want {
			t.Errorf("%q = %q, want %q", value, got, want)
		}
	}
}

type updateHost struct{ quits int }

func (*updateHost) Emit(string, ...any) bool                              { return true }
func (*updateHost) OnEvent(string, func(any)) func()                      { return func() {} }
func (*updateHost) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (h *updateHost) Quit()                                               { h.quits++ }

type updateServer struct {
	*httptest.Server
	latest     string
	feed       []string
	checksums  map[string]string // 版本 -> 校验文件内容，不存在表示附件未上传
	payload    []byte
	onDownload func()
}

func newUpdateServer(t *testing.T) *updateServer {
	t.Helper()
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	f, err := w.Create("devicetool-desktop.exe")
	if err == nil {
		_, err = f.Write([]byte("new program"))
	}
	if err != nil || w.Close() != nil {
		t.Fatal(err)
	}
	s := &updateServer{payload: archive.Bytes(), checksums: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		target := s.URL + "/releases"
		if s.latest != "" {
			target += "/tag/" + s.latest
		}
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/releases.atom", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><link href="https://github.com/x/releases"/>`)
		for _, tag := range s.feed {
			_, _ = fmt.Fprintf(w, `<entry><link rel="alternate" href="https://github.com/x/releases/tag/%s"/></entry>`, tag)
		}
		_, _ = fmt.Fprint(w, `</feed>`)
	})
	mux.HandleFunc("/releases/download/{tag}/{name}", func(w http.ResponseWriter, r *http.Request) {
		version := strings.TrimPrefix(r.PathValue("tag"), "v")
		checksum, ok := s.checksums[version]
		switch name := updateAssetName(version, "windows", "amd64"); {
		case !ok || r.PathValue("name") != name && r.PathValue("name") != name+".sha256":
			w.WriteHeader(http.StatusNotFound)
		case r.PathValue("name") != name:
			_, _ = fmt.Fprint(w, checksum)
		case s.onDownload != nil:
			s.onDownload()
			<-r.Context().Done()
		default:
			_, _ = w.Write(s.payload)
		}
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *updateServer) publish(versions ...string) {
	for _, version := range versions {
		s.checksums[version] = fmt.Sprintf("%x  %s\n", sha256.Sum256(s.payload), updateAssetName(version, "windows", "amd64"))
	}
}

func newUpdateService(t *testing.T, server *updateServer, version string) *Service {
	t.Helper()
	// 避免开发机的代理环境变量影响本地服务器。
	t.Setenv("NO_PROXY", "127.0.0.1")
	s := &Service{ctx: t.Context()}
	cfg := updater.Config{Platform: "windows", Arch: "amd64"}
	if err := enableUpdates(s, updater.New(&updateHost{}), version, true, cfg, server.URL); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s.update.executable = func() (string, error) { return filepath.Join(dir, "devicetool-desktop.exe"), nil }
	return s
}

func TestUpdateChannels(t *testing.T) {
	server := newUpdateServer(t)
	server.latest = "v0.3.1"
	server.publish("0.3.1", "0.3.2-test9", "0.3.2-test10")
	// 顺序与版本无关；test11 只有标签没有附件，rc1 是无法识别的标签。
	server.feed = []string{"v0.3.2-test11", "v0.3.2-test9", "v0.3.2-test10", "v9.9.9-rc1", "v0.3.1"}
	for _, tc := range []struct {
		current     string
		prereleases bool
		want        string
	}{
		{"0.3.1-test4", false, "0.3.1"},
		{"0.3.1", false, ""},
		{"0.3.1", true, "0.3.2-test10"},
		{"0.3.2-test10", true, ""},
		{"0.3.2-test10", false, ""}, // 不降级到较旧的正式版
	} {
		s := newUpdateService(t, server, tc.current)
		if err := s.CheckUpdate(tc.prereleases); err != nil {
			t.Fatal(err)
		}
		got := s.Snapshot().Update
		if status := map[bool]UpdateStatus{true: UpdateLatest, false: UpdateAvailable}[tc.want == ""]; got.Version != tc.want || got.Status != status || got.Current != tc.current {
			t.Errorf("%+v: update = %+v", tc, got)
		}
	}
	server.latest = ""
	s := newUpdateService(t, server, "0.3.1")
	if err := s.CheckUpdate(false); err != nil || s.Snapshot().Update.Status != UpdateLatest {
		t.Fatalf("no release: err = %v, update = %+v", err, s.Snapshot().Update)
	}
}

func TestUpdateDownload(t *testing.T) {
	server := newUpdateServer(t)
	server.latest = "v0.4.0"
	server.publish("0.4.0")
	s := newUpdateService(t, server, "0.3.1")
	if err := s.DownloadUpdate(); err == nil {
		t.Fatal("download accepted before a check")
	}
	if err := s.CheckUpdate(false); err != nil {
		t.Fatal(err)
	}
	if err := s.DownloadUpdate(); err != nil {
		t.Fatal(err)
	}
	got := s.Snapshot().Update
	if size := int64(len(server.payload)); got.Status != UpdateReady || got.Written != size || got.Total != size || got.Error != "" {
		t.Fatalf("update = %+v", got)
	}
	// 助手用这个文件替换正在运行的程序，它必须是文件而不是解压目录。
	staged := s.update.updater.DownloadedPath()
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(staged)) })
	if data, err := os.ReadFile(staged); err != nil || string(data) != "new program" || filepath.Base(staged) != "devicetool-desktop.exe" {
		t.Fatalf("staged %s = %q, err = %v", staged, data, err)
	}
	end, err := s.begin("device operation")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RestartToUpdate(); err == nil {
		t.Fatal("restart accepted during a device operation")
	}
	end()
	if got := s.Snapshot().Update.Status; got != UpdateReady {
		t.Fatalf("status after refused restart = %q", got)
	}
	s.update.restart = func(context.Context) error { return errors.New("helper failed") }
	if err := s.RestartToUpdate(); err == nil {
		t.Fatal("helper failure not reported")
	}
	if got := s.Snapshot(); got.Busy != "" || got.Update.Status != UpdateReady || got.Update.Error == "" {
		t.Fatalf("after failed restart = %+v", got.Update)
	}
	// Wails 的 Quit 会在 Restart 返回前同步执行 ServiceShutdown。
	s.stop = func() {}
	s.update.restart = func(context.Context) error { return s.ServiceShutdown() }
	done := make(chan error, 1)
	go func() { done <- s.RestartToUpdate() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("restart deadlocks with shutdown")
	}
}

func TestUpdateRejectsUnverifiedPackage(t *testing.T) {
	server := newUpdateServer(t)
	s := newUpdateService(t, server, "0.3.1")
	server.latest = "v0.4.0"
	name := updateAssetName("0.4.0", "windows", "amd64")
	for _, bad := range []string{"", "00  " + name, strings.Repeat("00", 32) + "  other.zip", "<html>sign in</html>"} {
		server.checksums["0.4.0"] = bad
		if err := s.CheckUpdate(false); err == nil || s.Snapshot().Update.Error == "" {
			t.Fatalf("checksum %q: err = %v", bad, err)
		}
	}
	server.checksums["0.4.0"] = strings.Repeat("00", 32) + "  " + name
	if err := s.CheckUpdate(false); err != nil {
		t.Fatal(err)
	}
	if err := s.DownloadUpdate(); err == nil || s.update.updater.DownloadedPath() != "" {
		t.Fatalf("wrong digest: err = %v", err)
	}
	if got := s.Snapshot().Update; got.Status != UpdateAvailable || got.Error == "" {
		t.Fatalf("update = %+v", got)
	}
}

func TestUpdateCancelAndReadOnlyFolder(t *testing.T) {
	server := newUpdateServer(t)
	server.latest = "v0.4.0"
	server.publish("0.4.0")
	s := newUpdateService(t, server, "0.3.1")
	if err := s.CheckUpdate(false); err != nil {
		t.Fatal(err)
	}
	server.onDownload = s.CancelUpdate
	if err := s.DownloadUpdate(); err != nil {
		t.Fatalf("cancel reported as failure: %v", err)
	}
	if got := s.Snapshot().Update; got.Status != UpdateAvailable || got.Error != "" {
		t.Fatalf("after cancel = %+v", got)
	}
	s.update.executable = func() (string, error) { return filepath.Join(t.TempDir(), "missing", "x.exe"), nil }
	if err := s.DownloadUpdate(); err == nil || !strings.Contains(err.Error(), "directoryReadOnly") {
		t.Fatalf("unwritable folder: err = %v", err)
	}
}

func TestUpdateDisabledForDevelopmentBuild(t *testing.T) {
	for _, tc := range []struct {
		version   string
		supported bool
	}{{"dev", true}, {"0.3.1", false}} {
		s := &Service{ctx: t.Context()}
		if err := EnableUpdates(s, updater.New(&updateHost{}), tc.version, tc.supported); err != nil {
			t.Fatal(err)
		}
		if got := s.Snapshot().Update; got.Supported || got.Current != tc.version || s.CheckUpdate(false) == nil {
			t.Fatalf("update = %+v", got)
		}
	}
}
