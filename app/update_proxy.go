package app

import (
	"net/http"
	"net/url"
	"strings"
)

// updateProxy 优先使用环境变量，其次使用系统代理。Go 默认不读取 Windows 的系统代理设置，
// 而代理软件通常只修改系统设置。
func updateProxy(req *http.Request) (*url.URL, error) {
	if proxy, err := http.ProxyFromEnvironment(req); proxy != nil || err != nil {
		return proxy, err
	}
	return parseSystemProxy(systemProxy(), req.URL.Scheme), nil
}

// parseSystemProxy 解析 Windows 的 ProxyServer 值："host:port" 或 "http=host:port;https=host:port"。
// 不支持的写法按直连处理。
func parseSystemProxy(value, scheme string) *url.URL {
	server := strings.TrimSpace(value)
	if strings.Contains(server, "=") {
		server = ""
		for entry := range strings.SplitSeq(value, ";") {
			if key, host, ok := strings.Cut(strings.TrimSpace(entry), "="); ok && strings.EqualFold(key, scheme) {
				server = strings.TrimSpace(host)
			}
		}
	}
	if server == "" {
		return nil
	}
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	proxy, err := url.Parse(server)
	if err != nil || proxy.Host == "" {
		return nil
	}
	return proxy
}
