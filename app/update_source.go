package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	updateRepository  = "NewNoob2002/DeviceTool"
	updateBaseURL     = "https://github.com/" + updateRepository
	updateHeaderLimit = 30 * time.Second
)

// 发布版本只有两种写法：正式版 0.3.1，测试版 0.3.1-test4。
// 其他标签不参与更新，避免无法排序的版本被推给用户。
var releaseVersion = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-test\.?(\d{1,6}))?$`)

type parsedVersion struct {
	numbers [4]int // 主、次、修订、测试序号
	test    bool
}

func parseVersion(value string) (parsedVersion, bool) {
	m := releaseVersion.FindStringSubmatch(value)
	if m == nil {
		return parsedVersion{}, false
	}
	var v parsedVersion
	for i := range v.numbers {
		v.numbers[i], _ = strconv.Atoi(m[i+1]) // 正则已限定为短数字；正式版没有序号，取 0。
	}
	v.test = m[4] != ""
	return v, true
}

// compare 按数字比较测试序号（test10 新于 test9）；同一版本号的正式版新于测试版。
func (v parsedVersion) compare(o parsedVersion) int {
	for i := range 3 {
		if c := cmp.Compare(v.numbers[i], o.numbers[i]); c != 0 {
			return c
		}
	}
	if v.test != o.test {
		if v.test {
			return -1
		}
		return 1
	}
	return cmp.Compare(v.numbers[3], o.numbers[3])
}

// updateSource 从 GitHub Releases 的公开网页查找更新包，不使用 api.github.com：
// 匿名 API 按出口 IP 限制每小时 60 次，共用代理或公司网络时很容易返回 403。
// Wails 自带的 GitHub 来源依赖该 API，因此这里只复用它的下载实现。
type updateSource struct {
	base        string // 仓库网页地址
	client      *http.Client
	download    *github.Provider
	prereleases atomic.Bool
	progress    func(written, total int64)
}

func newUpdateSource(base string, progress func(written, total int64)) (*updateSource, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = updateProxy
	transport.ResponseHeaderTimeout = updateHeaderLimit
	// 不设总超时：下载可能需要数分钟，时限由调用方的 context 决定。
	client := &http.Client{Transport: transport}
	download, err := github.New(github.Config{Repository: updateRepository, HTTPClient: client})
	if err != nil {
		return nil, err
	}
	return &updateSource{base: base, client: client, download: download, progress: progress}, nil
}

func (*updateSource) Name() string { return "github" }

// updateAssetName 是只含桌面程序的更新包；完整便携包含多个文件，不能用于替换自身。
// 名称与 packaging/package.sh 一致。
func updateAssetName(version, platform, arch string) string {
	extension := "tar.gz"
	if platform == "windows" {
		extension = "zip"
	}
	return fmt.Sprintf("devicetool-%s-%s-%s-update.%s", version, platform, arch, extension)
}

func (s *updateSource) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	current, ok := parseVersion(req.CurrentVersion)
	if !ok {
		return nil, fmt.Errorf("unsupported current version %q", req.CurrentVersion)
	}
	tags, err := s.tags(ctx)
	if err != nil {
		return nil, err
	}
	newer := func(tag string) bool {
		v, ok := parseVersion(tag)
		return ok && v.compare(current) > 0 && (!v.test || s.prereleases.Load())
	}
	tags = slices.DeleteFunc(tags, func(tag string) bool { return !newer(tag) })
	slices.SortFunc(tags, func(a, b string) int {
		va, _ := parseVersion(a)
		vb, _ := parseVersion(b)
		return vb.compare(va)
	})
	for _, tag := range tags {
		version := strings.TrimPrefix(tag, "v")
		name := updateAssetName(version, req.Platform, req.Arch)
		asset := s.base + "/releases/download/" + tag + "/" + name
		digest, err := s.digest(ctx, asset+".sha256", name)
		if err != nil {
			return nil, fmt.Errorf("release %s: %w", tag, err)
		}
		if digest == nil {
			continue // 订阅可能包含尚未传完附件的标签，改用较旧的版本。
		}
		return &updater.Release{
			Version:      version,
			Artifact:     updater.Artifact{Filename: name, Platform: req.Platform, Arch: req.Arch},
			Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest},
			Metadata:     map[string]any{"github.asset.url": asset},
		}, nil
	}
	return nil, nil
}

// tags 返回候选标签。最新正式版单独查询，因为订阅只含最近 10 个版本，可能全是测试版。
func (s *updateSource) tags(ctx context.Context) ([]string, error) {
	var tags []string
	resp, err := s.get(ctx, s.base+"/releases/latest", false)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode/100 == 3: // 没有正式版时重定向到不含标签的发布列表。
		if _, tag, ok := strings.Cut(resp.Header.Get("Location"), "/releases/tag/"); ok {
			tags = append(tags, tag)
		}
	case resp.StatusCode != http.StatusNotFound:
		return nil, fmt.Errorf("latest release: %s", resp.Status)
	}
	if !s.prereleases.Load() {
		return tags, nil
	}
	resp, err = s.get(ctx, s.base+"/releases.atom", true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release feed: %s", resp.Status)
	}
	var feed struct {
		Entries []struct {
			Links []struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&feed); err != nil {
		return nil, fmt.Errorf("release feed: %w", err)
	}
	for _, entry := range feed.Entries {
		for _, link := range entry.Links {
			if _, tag, ok := strings.Cut(link.Href, "/releases/tag/"); ok {
				tags = append(tags, tag)
			}
		}
	}
	return tags, nil
}

// digest 读取 sha256sum 格式的校验文件；文件不存在时返回 nil。
func (s *updateSource) digest(ctx context.Context, url, name string) ([]byte, error) {
	resp, err := s.get(ctx, url, true)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("checksum: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return nil, fmt.Errorf("checksum: %w", err)
	}
	fields := strings.Fields(string(body))
	if len(fields) != 2 || fields[1] != name {
		return nil, fmt.Errorf("checksum file does not describe %s", name)
	}
	digest, err := hex.DecodeString(fields[0])
	if err != nil || len(digest) != sha256.Size {
		return nil, fmt.Errorf("invalid SHA-256 for %s", name)
	}
	return digest, nil
}

func (s *updateSource) get(ctx context.Context, url string, follow bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "DeviceTool")
	client := *s.client
	if !follow {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client.Do(req)
}

func (s *updateSource) Download(ctx context.Context, rel *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	return s.download.Download(ctx, rel, dst, func(written, total int64) {
		s.progress(written, total)
		if onProgress != nil {
			onProgress(written, total)
		}
	})
}
