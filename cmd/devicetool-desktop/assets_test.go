package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestAssetsAreNeverCachedAcrossVersions(t *testing.T) {
	original := version
	t.Cleanup(func() { version = original })
	handler := noStore(application.AssetFileServerFS(fstest.MapFS{
		"index.html":    {Data: []byte("<html></html>")},
		"assets/app.js": {Data: []byte("app")},
	}))
	seen := map[string]bool{}
	for _, version = range []string{"dev", "0.1.0", "0.2.0", "0.3.0-rc.1+build 5"} {
		start := startURL()
		parsed, err := url.Parse(start)
		if err != nil || parsed.Path != "/" || parsed.Query().Get("v") != version || seen[start] {
			t.Fatalf("start URL for %q = %q, %v", version, start, err)
		}
		seen[start] = true
		for target, status := range map[string]int{start: http.StatusOK, "/assets/app.js": http.StatusOK, "/missing.js": http.StatusNotFound} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
			if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s: status=%d Cache-Control=%q", target, rec.Code, rec.Header().Get("Cache-Control"))
			}
		}
	}
}
