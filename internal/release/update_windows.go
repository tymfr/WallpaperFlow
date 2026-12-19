package release

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Manifest struct {
	Product string
	Version string
	File    string
	SHA256  string
	Notes   string
}
type Result struct {
	Manifest
	Newer bool
	Path  string
}

func version(s string) ([4]int, error) {
	var n [4]int
	n[3] = 99
	bad := errors.New("不支持的版本格式")
	v, beta, test := strings.Cut(s, "-beta.")
	fields := strings.Split(v, ".")
	if len(fields) != 3 {
		return n, bad
	}
	if test {
		fields = append(fields, beta)
	}
	for i, field := range fields {
		x, err := strconv.Atoi(field)
		if err != nil || x < 0 || x > []int{255, 255, 654, 98}[i] || strconv.Itoa(x) != field {
			return n, bad
		}
		n[i] = x
	}
	return n, nil
}

func ReadManifest(r io.Reader, current string) (Result, error) {
	var result Result
	raw, err := io.ReadAll(io.LimitReader(r, 65537))
	if err != nil {
		return result, err
	}
	m := &result.Manifest
	if len(raw) > 65536 || json.Unmarshal(raw, m) != nil || m.Product != "WallpaperFlow" || len(m.Notes) > 160 || strings.ContainsRune(m.Notes, 0) {
		return result, errors.New("无效的拾景更新清单")
	}
	a, err := version(m.Version)
	if err != nil {
		return result, err
	}
	b, err := version(current)
	if err != nil {
		return result, err
	}
	if m.File != "WallpaperFlow-"+m.Version+"-x64.msi" {
		return result, errors.New("安装包名称与版本不符")
	}
	if digest, e := hex.DecodeString(m.SHA256); e != nil || len(digest) != sha256.Size {
		return result, errors.New("清单中的 SHA-256 无效")
	}
	for i := range a {
		if a[i] != b[i] {
			result.Newer = a[i] > b[i]
			break
		}
	}
	return result, nil
}
func VerifyFile(path, digest string) error {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "\\\\") {
		return errors.New("请使用本机安装包")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > 128<<20 {
		return errors.New("无效的安装包文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if !strings.EqualFold(fmt.Sprintf("%x", hash.Sum(nil)), digest) {
		return errors.New("安装包内容与清单不符，已拒绝更新")
	}
	return nil
}

func Check(source, feed, base, current string) (Result, error) {
	if source != "" && source == feed {
		return checkRemote(source, base, current)
	}
	if !filepath.IsAbs(source) || strings.HasPrefix(source, "\\\\") {
		return Result{}, errors.New("请选择本机更新清单")
	}
	f, err := os.Open(source)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	r, err := ReadManifest(f, current)
	if err != nil || !r.Newer {
		return r, err
	}
	r.Path = filepath.Join(filepath.Dir(source), r.File)
	return r, VerifyFile(r.Path, r.SHA256)
}
