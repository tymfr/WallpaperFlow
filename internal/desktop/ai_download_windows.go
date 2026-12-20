package desktop

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"
)

// The downloaded archive and each extracted model have independent, pinned
// checksums. A new release may host these same immutable 1.0.0 model assets.
type aiPackage struct {
	name, digest string
	size         int64
	files        []aiKitFile
}

var aiClipFile = aiKitFile{"vision_model_quantized.onnx", clipHash, clipBytes}

func aiPackageFor(kind string) (aiPackage, error) {
	switch kind {
	case "clip", "nima", "standard":
		files := []aiKitFile{aiClipFile, kitNima}
		if kind == "clip" {
			files = files[:1]
		}
		if kind == "nima" {
			files = files[1:]
		}
		return aiPackage{"WallpaperFlow-AI-standard-1.0.0.zip", "b5da40a4b9dd121082f927020b8999c3a77fade3213adf47520161da158e82ea", 101671578, files}, nil
	case "chinese":
		return aiPackage{"WallpaperFlow-AI-chinese-1.0.0.zip", "4952bb7eb9eb66e2d55c7ab61df6dd2e0e1f016be8453895d314dc6740c541d6", 82886529, aiKitFiles(kind)}, nil
	}
	return aiPackage{}, errors.New("未知模型")
}

func init() {
	for k, v := range map[string]string{
		"正在校验模型包…":                "Verifying the model package…",
		"模型包 SHA-256 校验失败。":       "Model package checksum mismatch.",
		"模型包大小与发布记录不符。":           "Unexpected package size.",
		"模型压缩包内容异常。":              "Unexpected archive contents.",
		"模型临时文件无效。":               "Invalid partial model file.",
		"已有模型包正在下载。":              "A model download is already running.",
		"无法连接 GitHub，请检查网络和代理设置。": "Check your connection and proxy settings.",
		"下载被中断。":                  "Download interrupted.",
		"模型服务器返回了错误的续传范围。":        "Invalid download range.",
		"模型下载未完成，重试可续传，也可离线导入。":   "Retry to resume, or import an offline model package.",
		"模型下载未完成，重试可续传，也可离线导入。无法连接 GitHub，请检查网络和代理设置。": "Cannot reach GitHub. Check your network or import the local package.",
		"模型下载未完成，重试可续传，也可离线导入。模型包 SHA-256 校验失败。":       "Checksum mismatch. Retry or import the local package.",
		"模型下载未完成，重试可续传，也可离线导入。下载被中断。":                  "Download interrupted. Retry to resume or import offline.",
	} {
		english[k] = v
	}
}
func githubAllowed(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Port() != "" && u.Port() != "443" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "api.github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com", "raw.githubusercontent.com":
		return true
	}
	return false
}

type githubTransport struct{ *http.Transport }

func (t githubTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !githubAllowed(r.URL) {
		return nil, errors.New("仅允许 GitHub 的 HTTPS 下载地址。")
	}
	return privateRoundTrip(t.Transport, r)
}

// Prefer an explicit HTTPS_PROXY. Otherwise honor the current user's
// Windows manual proxy and bypass list.
func githubHTTPClient() *http.Client {
	trans := http.DefaultTransport.(*http.Transport).Clone()
	trans.DisableCompression = true
	trans.ResponseHeaderTimeout = 25 * time.Second
	trans.TLSHandshakeTimeout = 15 * time.Second
	if os.Getenv("HTTPS_PROXY") == "" && os.Getenv("https_proxy") == "" {
		key, err := registry.OpenKey(registry.CURRENT_USER, "Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings", registry.QUERY_VALUE)
		if err == nil {
			defer key.Close()
			enabled, _, _ := key.GetIntegerValue("ProxyEnable")
			address, _, _ := key.GetStringValue("ProxyServer")
			skip, _, _ := key.GetStringValue("ProxyOverride")
			if proxy := githubProxy(address); enabled != 0 && proxy != nil {
				trans.Proxy = func(r *http.Request) (*url.URL, error) {
					for _, rule := range strings.Split(skip, ";") {
						if yes, _ := filepath.Match(strings.ToLower(strings.TrimSpace(rule)), strings.ToLower(r.URL.Hostname())); yes {
							return nil, nil
						}
					}
					return proxy, nil
				}
			}
		}
	}
	return &http.Client{Transport: githubTransport{trans}, Timeout: 30 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 7 || !githubAllowed(req.URL) {
				return errors.New("拒绝非 GitHub 下载或过多重定向。")
			}
			if len(via) == 0 || !strings.HasSuffix(strings.ToLower(req.URL.Hostname()), ".githubusercontent.com") {
				return errOffline
			}
			*req = *req.WithContext(context.WithValue(req.Context(), redirectContext{}, true))
			req.Header.Del("Referer")
			return nil
		}}
}

func githubProxy(raw string) *url.URL {
	for _, s := range strings.Split(raw, ";") {
		s = strings.TrimSpace(s)
		if scheme, host, ok := strings.Cut(s, "="); ok {
			if !strings.EqualFold(scheme, "https") {
				continue
			}
			s = strings.TrimSpace(host)
		}
		if s == "" {
			continue
		}
		if !strings.Contains(s, "://") {
			s = "http://" + s
		}
		p, e := url.Parse(s)
		if e == nil && p.Hostname() != "" && (p.Scheme == "http" || p.Scheme == "https" || p.Scheme == "socks5") {
			return p
		}
	}
	return nil
}

func installAISelection(ctx context.Context, kind, source string, progress func(string)) error {
	if privateInput(source) != nil {
		return errLocalOnly
	}
	if !filepath.IsAbs(source) {
		return errors.New("请选择模型包所在目录。")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if kind == "standard" || kind == "clip" {
		file := filepath.Join(source, aiClipFile.name)
		if err := verifyClip(file); err != nil {
			return err
		}
		if kind == "standard" {
			if err := verifyKitFile(filepath.Join(source, kitNima.name), kitNima); err != nil {
				return err
			}
		}
		_, prior := os.Lstat(clipPath())
		if err := installClipWithFormat(ctx, clipPath(), file, false, progress, clipDownloadFormat); err != nil {
			return err
		}
		if kind == "clip" {
			return nil
		}
		err := installAIKit(ctx, "nima", source, progress)
		if err != nil && os.IsNotExist(prior) {
			return errors.Join(err, uninstallClip(clipPath()))
		}
		return err
	}
	return installAIKit(ctx, kind, source, progress)
}

var aiPackageLock sync.Mutex

func downloadAIKit(ctx context.Context, kind string, progress func(string)) error {
	client := githubHTTPClient()
	defer client.CloseIdleConnections()
	return downloadAIWithClient(ctx, client, kind, progress)
}

func downloadAIWithClient(ctx context.Context, client *http.Client, kind string, progress func(string)) error {
	spec, err := aiPackageFor(kind)
	if err != nil {
		return err
	}
	if !aiPackageLock.TryLock() {
		return errors.New("已有模型包正在下载。")
	}
	defer aiPackageLock.Unlock()
	dir := dataPath(filepath.Join("models", "downloads"))
	if dir == "" {
		return errors.New("无法访问模型目录。")
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if checkRecycleFolder(dir) != nil || checkRecycleFolder(filepath.Dir(dir)) != nil {
		return errors.New("模型目录不能为链接。")
	}
	target := filepath.Join(dir, spec.name+"."+spec.digest[:12]+".part")
	for _, tag := range []string{"v1.1.0", "v1.0.0"} {
		addr := "https://github.com/tymfr/WallpaperFlow/releases/download/" + tag + "/" + spec.name
		err = fetchAIArchive(ctx, client, addr, target, spec, progress)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("模型下载未完成，重试可续传，也可离线导入。%w", err)
	}
	defer os.Remove(target)
	return unpackAIArchive(ctx, target, spec, kind, progress)
}

func fetchAIArchive(ctx context.Context, client *http.Client, addr, target string, spec aiPackage, progress func(string)) error {
	var offset int64
	if fi, e := os.Lstat(target); e == nil {
		if !fi.Mode().IsRegular() || fi.Size() > spec.size {
			return errors.New("模型临时文件无效。")
		}
		offset = fi.Size()
	} else if !os.IsNotExist(e) {
		return e
	}
	if offset < spec.size {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept-Encoding", "identity")
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Avoid exposing time-limited redirect queries or proxy credentials.
			return errors.New("无法连接 GitHub，请检查网络和代理设置。")
		}
		defer resp.Body.Close()
		flag := os.O_WRONLY | os.O_CREATE
		switch resp.StatusCode {
		case http.StatusOK:
			flag |= os.O_TRUNC
			offset = 0
		case http.StatusPartialContent:
			if resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, spec.size-1, spec.size) {
				return errors.New("模型服务器返回了错误的续传范围。")
			}
			flag |= os.O_APPEND
		default:
			return fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
		}
		if resp.ContentLength >= 0 && resp.ContentLength != spec.size-offset {
			return errors.New("模型包大小与发布记录不符。")
		}
		f, err := os.OpenFile(target, flag, 0600)
		if err != nil {
			return err
		}
		var last time.Time
		buf := make([]byte, 64<<10)
		for offset < spec.size {
			if err = ctx.Err(); err != nil {
				break
			}
			n, readErr := resp.Body.Read(buf[:min(int64(len(buf)), spec.size-offset)])
			if n > 0 {
				if _, err = f.Write(buf[:n]); err != nil {
					break
				}
				offset += int64(n)
				if progress != nil && (time.Since(last) > 250*time.Millisecond || offset == spec.size) {
					last = time.Now()
					progress(fmt.Sprintf("GitHub  ·  %d%%  ·  %.1f / %.1f MB", offset*100/spec.size, float64(offset)/1e6, float64(spec.size)/1e6))
				}
			}
			if readErr != nil {
				if readErr != io.EOF || offset != spec.size {
					err = errors.New("下载被中断。")
				}
				break
			}
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if progress != nil {
		progress("正在校验模型包…")
	}
	f, err := os.Open(target)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, spec.size+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if n != spec.size || fmt.Sprintf("%x", h.Sum(nil)) != spec.digest {
		_ = os.Remove(target)
		return errors.New("模型包 SHA-256 校验失败。")
	}
	return nil
}

func unpackAIArchive(ctx context.Context, archive string, spec aiPackage, kind string, progress func(string)) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	dir, err := os.MkdirTemp(filepath.Dir(archive), "unpack-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	for _, f := range spec.files {
		if err = ctx.Err(); err != nil {
			return err
		}
		var item *zip.File
		for _, entry := range z.File {
			if entry.Name == f.name {
				if item != nil || entry.UncompressedSize64 != uint64(f.size) || !entry.Mode().IsRegular() {
					return errors.New("模型压缩包内容异常。")
				}
				item = entry
			}
		}
		if item == nil {
			return fmt.Errorf("模型包缺少 %s", f.name)
		}
		// Never construct a filesystem path from an archive entry.
		path := filepath.Join(dir, f.name)
		input, e := item.Open()
		if e != nil {
			return e
		}
		output, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			input.Close()
			return e
		}
		defer os.Remove(path)
		for remaining := f.size; remaining > 0; {
			if e = ctx.Err(); e != nil {
				break
			}
			n, copyErr := io.CopyN(output, input, min(int64(1<<20), remaining))
			if copyErr != nil {
				e = copyErr
				break
			}
			remaining -= n
		}
		if e = errors.Join(e, output.Close(), input.Close()); e != nil {
			return e
		}
	}
	return installAISelection(ctx, kind, dir, progress)
}
