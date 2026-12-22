package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"photo-rotator/internal/release"
)

const ghLatest = "https://api.github.com/repos/tymfr/WallpaperFlow/releases/latest"
const ghAssets = "https://github.com/tymfr/WallpaperFlow/releases/download/"

type githubVersion struct {
	release.Result
	size                 int64
	deltaName, deltaHash string
	deltaSize            int64
	incremental          bool
}

func decodeGithub(raw []byte, current string) (githubVersion, error) {
	var info struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct {
			Name, Digest, State string
			Size                int64
			URL                 string `json:"browser_download_url"`
		}
	}
	var out githubVersion
	if len(raw) > 1<<20 || json.Unmarshal(raw, &info) != nil || info.Draft || info.Prerelease || !strings.HasPrefix(info.Tag, "v") || strings.Contains(info.Tag, "-") {
		return out, errors.New("无效的 GitHub 正式版本信息。")
	}
	v := info.Tag[1:]
	name := "WallpaperFlow-" + v + "-x64.msi"
	for _, a := range info.Assets {
		if a.Name == "WallpaperFlow-"+v+"-x64.wfdiff" && a.State == "uploaded" && a.Size > 0 && a.Size <= 128<<20 && a.URL == ghAssets+info.Tag+"/"+a.Name && strings.HasPrefix(a.Digest, "sha256:") && len(a.Digest) == 71 {
			out.deltaName, out.deltaSize, out.deltaHash = a.Name, a.Size, strings.TrimPrefix(a.Digest, "sha256:")
		}
		if a.Name != name {
			continue
		}
		if out.size != 0 || a.State != "uploaded" || a.Size < 1 || a.Size > 128<<20 || a.URL != ghAssets+info.Tag+"/"+name || !strings.HasPrefix(a.Digest, "sha256:") {
			return githubVersion{}, errors.New("安装包地址、大小或摘要异常。")
		}
		manifest := release.Manifest{Product: "WallpaperFlow", Version: v, File: name, SHA256: strings.TrimPrefix(a.Digest, "sha256:")}
		b, err := json.Marshal(manifest)
		if err != nil {
			return out, err
		}
		out.Result, err = release.ReadManifest(bytes.NewReader(b), current)
		if err != nil {
			return githubVersion{}, err
		}
		out.size = a.Size
	}
	if out.size == 0 {
		return out, errors.New("此版本没有可校验的 x64 安装包。")
	}
	return out, nil
}
func githubRead(ctx context.Context, client *http.Client, url string, w io.Writer, limit int64) (int64, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return 0, e
	}
	req.Header.Set("User-Agent", "WallpaperFlow/"+productVersion)
	resp, e := client.Do(req)
	if e != nil {
		return 0, errors.New("无法连接 GitHub，请检查网络后重试。")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 || resp.StatusCode == 403 && (resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "") {
		if n, e := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); e == nil && n > 0 {
			return 0, fmt.Errorf("GitHub 暂时限流，请约 %d 分钟后重试。", (n+59)/60)
		}
		if n, e := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); e == nil && n > time.Now().Unix() {
			return 0, fmt.Errorf("GitHub 暂时限流，请在本地时间 %s 后重试。", time.Unix(n, 0).Format("01-02 15:04:05"))
		}
		return 0, errors.New("GitHub 暂时限流，请稍后重试。")
	}
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return 0, errors.New("更新文件过大")
	}
	n, e := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return n, errors.New("更新文件过大")
	}
	return n, e
}

// Only a publisher-owned, stable GitHub release with the exact asset URL and
// GitHub-computed SHA-256 is eligible. The API never supplies a command line.
func checkGithub(ctx context.Context, client *http.Client, dir, current string, download bool) (githubVersion, error) {
	var b bytes.Buffer
	probe, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if _, err := githubRead(probe, client, ghLatest, &b, 1<<20); err != nil {
		return githubVersion{}, err
	}
	result, err := decodeGithub(b.Bytes(), current)
	if err != nil || !result.Newer {
		return result, err
	}
	// Validate the signed inventory before accepting even a cached installer.
	if !release.Older(result.Version, "4.5.0") {
		var sums, sig bytes.Buffer
		base := ghAssets + "v" + result.Version + "/SHA256SUMS.txt"
		if _, err = githubRead(probe, client, base, &sums, 4096); err != nil {
			return githubVersion{}, err
		}
		if _, err = githubRead(probe, client, base+".sig", &sig, 128); err != nil {
			return githubVersion{}, err
		}
		hashes, e := release.Inventory(sums.Bytes(), sig.Bytes())
		if e != nil || !strings.EqualFold(hashes[result.File], result.SHA256) {
			return githubVersion{}, release.ErrSignature
		}
		if result.deltaName != "" && !strings.EqualFold(hashes[result.deltaName], result.deltaHash) {
			result.deltaName = ""
		}
	}
	path := filepath.Join(dir, result.File)
	if safeFolder(dir) == nil && release.VerifyFile(path, result.SHA256) == nil {
		result.Path = path
		return result, nil
	}
	if !download {
		return result, nil
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return result, err
	}
	if err = safeFolder(dir); err != nil {
		return result, err
	}
	if result.deltaName != "" && result.deltaSize < result.size {
		if downloadDelta(ctx, client, dir, current, result) == nil {
			result.Path = path
			result.incremental = true
			return result, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
	}
	f, err := os.CreateTemp(dir, "update-*.tmp")
	if err != nil {
		return result, err
	}
	defer os.Remove(f.Name())
	n, err := githubRead(ctx, client, ghAssets+"v"+result.Version+"/"+result.File, f, result.size)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return result, err
	}
	if n != result.size {
		return result, errors.New("安装包下载不完整。")
	}
	if err = release.VerifyFile(f.Name(), result.SHA256); err != nil {
		return result, err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return result, err
	}
	result.Path = path
	return result, nil
}
func launchGithubUpdate(h uintptr, v githubVersion) error {
	if !v.Newer || v.Path == "" || v.Path != dataPath(filepath.Join("updates", v.File)) {
		return errors.New(tr("请先检查并下载更新。"))
	}
	if _, err := os.Stat(portablePath()); err == nil {
		return openLocal(dataPath("updates"))
	}
	if !albumConfirm(h, fmt.Sprintf(tr("已核对 GitHub SHA-256。安装包可能未签名。退出拾景并打开 %s 的安装向导？"), v.Version)) || privateMode() || h != productCenterWindow() {
		return nil
	}
	if err := release.VerifyFile(v.Path, v.SHA256); err != nil {
		return err
	}
	if err := rememberVersion(); err != nil {
		return err
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	if err = exec.Command(filepath.Join(sys, "msiexec.exe"), "/i", v.Path, "/norestart").Start(); err != nil {
		return err
	}
	user.NewProc("PostMessageW").Call(mainWindow, wmCommand, idQuit, 0)
	return nil
}

func downloadDelta(ctx context.Context, client *http.Client, dir, current string, v githubVersion) error {
	baseName := filepath.Join(dir, "WallpaperFlow-"+current+"-x64.msi")
	if !privacyLocalPath(baseName) || filepath.Dir(baseName) != filepath.Clean(dir) {
		return errLocalOnly
	}
	base, err := os.Open(baseName)
	if err != nil {
		return err
	}
	defer base.Close()
	patch, err := os.CreateTemp(dir, "delta-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(patch.Name())
	n, e := githubRead(ctx, client, ghAssets+"v"+v.Version+"/"+v.deltaName, patch, v.deltaSize)
	if err = patch.Close(); err != nil {
		return err
	}
	if e != nil || n != v.deltaSize || release.VerifyFile(patch.Name(), v.deltaHash) != nil {
		return errors.New("增量包下载校验失败")
	}
	src, err := os.Open(patch.Name())
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.CreateTemp(dir, "update-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	err = release.ApplyDelta(ctx, base, src, out, v.size, v.SHA256)
	if e = out.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return os.Rename(out.Name(), filepath.Join(dir, v.File))
}
