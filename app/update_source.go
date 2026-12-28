package app

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	updateRepository  = "NewNoob2002/DeviceTool"
	updateAPI         = "https://api.github.com"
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

type githubRelease struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		URL    string `json:"url"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

// updateSource 从 GitHub Releases 查找更新包。Wails 自带的查询按发布顺序取第一个预发布版，
// 并在缺少校验值时仍允许安装，因此这里只复用它的下载实现。
type updateSource struct {
	api         string
	client      *http.Client
	download    *github.Provider
	prereleases atomic.Bool
	progress    func(written, total int64)
}

func newUpdateSource(api string, progress func(written, total int64)) (*updateSource, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = updateProxy
	transport.ResponseHeaderTimeout = updateHeaderLimit
	// 不设总超时：下载可能需要数分钟，时限由调用方的 context 决定。
	client := &http.Client{Transport: transport}
	download, err := github.New(github.Config{Repository: updateRepository, HTTPClient: client})
	if err != nil {
		return nil, err
	}
	return &updateSource{api: api, client: client, download: download, progress: progress}, nil
}

func (*updateSource) Name() string { return "github" }

// updateAssetName 是只含桌面程序的更新包；完整便携包含多个文件，不能用于替换自身。
func updateAssetName(version, platform, arch string) string {
	return fmt.Sprintf("devicetool-%s-%s-%s-update.zip", version, platform, arch)
}

func (s *updateSource) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	current, ok := parseVersion(req.CurrentVersion)
	if !ok {
		return nil, fmt.Errorf("unsupported current version %q", req.CurrentVersion)
	}
	releases, err := s.releases(ctx)
	if err != nil {
		return nil, err
	}
	var best *githubRelease
	newest := current
	for i := range releases {
		r := &releases[i]
		v, ok := parseVersion(r.TagName)
		if !ok || r.Draft || (r.Prerelease || v.test) && !s.prereleases.Load() || v.compare(newest) <= 0 {
			continue
		}
		best, newest = r, v
	}
	if best == nil {
		return nil, nil
	}
	version := strings.TrimPrefix(best.TagName, "v")
	name := updateAssetName(version, req.Platform, req.Arch)
	for _, a := range best.Assets {
		if a.Name != name {
			continue
		}
		digest, err := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
		if err != nil || len(digest) != 32 || !strings.HasPrefix(a.Digest, "sha256:") {
			return nil, fmt.Errorf("release %s: %s has no SHA-256 digest", best.TagName, name)
		}
		return &updater.Release{
			Version: version, Notes: best.Body,
			Artifact:     updater.Artifact{Filename: name, Filetype: "zip", Size: a.Size, Platform: req.Platform, Arch: req.Arch},
			Verification: &updater.Verification{DigestAlgo: "sha256", Digest: digest},
			Metadata:     map[string]any{"github.asset.url": a.URL, "github.release.htmlURL": best.HTMLURL},
		}, nil
	}
	return nil, fmt.Errorf("release %s does not contain %s", best.TagName, name)
}

func (s *updateSource) releases(ctx context.Context) ([]githubRelease, error) {
	endpoint := s.api + "/repos/" + updateRepository + "/releases"
	prereleases := s.prereleases.Load()
	if prereleases {
		endpoint += "?per_page=30"
	} else {
		endpoint += "/latest" // 正式版单独查询，不会被大量测试版挤出列表。
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DeviceTool")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // 尚无正式版。
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API: %s", resp.Status)
	}
	body := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	list := make([]githubRelease, 1)
	if prereleases {
		err = body.Decode(&list)
	} else {
		err = body.Decode(&list[0])
	}
	return list, err
}

func (s *updateSource) Download(ctx context.Context, rel *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	return s.download.Download(ctx, rel, dst, func(written, total int64) {
		s.progress(written, total)
		if onProgress != nil {
			onProgress(written, total)
		}
	})
}
