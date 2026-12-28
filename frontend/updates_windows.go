package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	repository = "MoeMion/PICOConnectProtector"
	latestAPI  = "https://api.github.com/repos/" + repository + "/releases/latest"
)

var releaseSources = []string{
	latestAPI,
	"https://gh-proxy.com/" + latestAPI,
	"https://gh-proxy.org/" + latestAPI,
}

type AppInfo struct {
	Version string
	GitHub  string
}

func (d *Desktop) AppInfo() AppInfo {
	return AppInfo{Version: d.version, GitHub: "https://github.com/" + repository}
}

type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func (r release) version() (string, error) {
	v := "v" + strings.TrimPrefix(r.Tag, "v")
	if r.Draft || r.Prerelease || !semver.IsValid(v) || semver.Prerelease(v) != "" || strings.Count(strings.SplitN(v, "+", 2)[0], ".") != 2 {
		return "", errors.New("无效的正式版标签")
	}
	return v, nil
}

// 镜像仅提供标签。页面地址由固定仓库和校验后的标签构造。
func fetchRelease(ctx context.Context, source string) (release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", title)
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return release{}, err
	}
	var r release
	if err := json.Unmarshal(data, &r); err != nil {
		return release{}, err
	}
	return r, nil
}

func (d *Desktop) CheckForUpdates(ctx context.Context) (string, error) {
	return checkSources(ctx, d.version, releaseSources)
}

func checkSources(ctx context.Context, current string, sources []string) (string, error) {
	if !semver.IsValid(current) {
		return "", errors.New("无法读取当前版本")
	}
	for _, source := range sources {
		r, err := fetchRelease(ctx, source)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			continue
		}
		v, err := r.version()
		if err != nil {
			continue
		}
		if semver.Compare(v, current) > 0 {
			return r.Tag, nil
		}
		return "", nil
	}
	return "", errors.New("检查失败，请稍后重试")
}
