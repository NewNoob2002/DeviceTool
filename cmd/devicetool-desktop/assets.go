package main

import (
	"net/http"
	"net/url"
)

// version 由构建脚本通过 -ldflags "-X main.version=..." 写入。
var version = "dev"

func windowTitle() string { return "DeviceTool " + version + " · 设备维护" }

// startURL 带上版本号。各版本共用同一个 WebView2 数据目录，换版本后不得命中旧版首页的缓存。
func startURL() string { return "/?" + url.Values{"v": {version}}.Encode() }

// noStore 禁止 WebView 缓存内嵌资源。资源来自本地内存，重新读取没有网络开销；
// Wails 默认不带缓存头，由 WebView 自行决定，同版本重新打包后可能仍显示旧界面。
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
