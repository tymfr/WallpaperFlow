package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const thumbHeader = "WF-THUMB-1\n"

func protectedThumbPath(path string) bool {
	n := filepath.Base(path)
	return len(n) == 68 && strings.HasSuffix(n, ".jpg") && strings.Trim(n[:64], "0123456789abcdef") == "" && filepath.Base(filepath.Dir(path)) == "thumbs-v1"
}
func thumbCipher(dir string) (*indexCipher, error) {
	if c := catalogLive.Load(); c != nil && c.thumbs == dir && c.thumbKey != nil {
		return c.thumbKey, nil
	}
	return loadIndexCipher(filepath.Dir(dir), false)
}

// Equal source digests share a cache entry. A concurrent reader may hold
// it without FILE_SHARE_DELETE. Reuse only authenticated, identical bytes.
func matchingThumb(path string, key *indexCipher, jpg []byte) bool {
	b, e := thumbData(path)
	if e != nil || !bytes.HasPrefix(b, []byte(thumbHeader)) {
		return false
	}
	plain, e := openBytes(key, b[len(thumbHeader):], thumbHeader+filepath.Base(path))
	defer clear(plain)
	return e == nil && bytes.Equal(plain, jpg)
}

func saveProtectedThumb(path string, key *indexCipher, jpg []byte) error {
	if !protectedThumbPath(path) || !privacyLocalPath(path) {
		return errLocalOnly
	}
	if matchingThumb(path, key, jpg) {
		return nil
	}
	raw, e := sealBytes(key, jpg, thumbHeader+filepath.Base(path))
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".index-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(append([]byte(thumbHeader), raw...))
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	for attempt := 0; ; attempt++ {
		e = os.Rename(f.Name(), path)
		if e == nil {
			return nil
		}
		if !errors.Is(e, windows.ERROR_ACCESS_DENIED) && !errors.Is(e, windows.ERROR_SHARING_VIOLATION) && !errors.Is(e, windows.ERROR_LOCK_VIOLATION) {
			return e
		}
		if matchingThumb(path, key, jpg) {
			return nil
		}
		if attempt >= 6 {
			return e
		}
		time.Sleep((10 * time.Millisecond) << attempt)
		if !privacyLocalPath(path) {
			return errLocalOnly
		}
	}
}

func thumbData(path string) ([]byte, error) {
	if !privacyLocalPath(path) {
		return nil, errLocalOnly
	}
	st, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, errPrivateData
	}
	return os.ReadFile(path)
}

// During the first upgrade readers may encounter either representation.
// Never materialize a decrypted JPEG in TEMP or the renderer cache.
func readProtectedThumb(path string) (renderBitmap, error) {
	raw, e := thumbData(path)
	if e != nil {
		return renderBitmap{}, e
	}
	if bytes.HasPrefix(raw, []byte(thumbHeader)) {
		key, e := thumbCipher(filepath.Dir(path))
		if e != nil {
			return renderBitmap{}, e
		}
		raw, e = openBytes(key, raw[len(thumbHeader):], thumbHeader+filepath.Base(path))
		if e != nil {
			return renderBitmap{}, e
		}
	}
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width > 352 || cfg.Height > 264 {
		return renderBitmap{}, errPrivateData
	}
	img, e := jpeg.Decode(bytes.NewReader(raw))
	if e != nil {
		return renderBitmap{}, e
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Bounds(), img, image.Point{}, draw.Src)
	for i := 0; i < len(rgba.Pix); i += 4 {
		rgba.Pix[i], rgba.Pix[i+2] = rgba.Pix[i+2], rgba.Pix[i]
	}
	b, e := renderCanvas(renderSize{cfg.Width, cfg.Height})
	if e != nil {
		return b, e
	}
	if _, e = b.pixels(rgba.Pix); e != nil {
		b.close()
		return renderBitmap{}, e
	}
	return b, nil
}

func (c *localCatalog) upgradeCache(base string) {
	defer close(c.upgradeDone)
	// Databases that may otherwise never be opened, e.g. after disabling AI.
	for _, name := range []string{"ai-features.sqlite3", "curation.sqlite3"} {
		select {
		case <-c.stop:
			return
		default:
		}
		file := filepath.Join(base, name)
		if !privacyLocalPath(file) {
			c.upgradeFailed.Store(true)
			continue
		}
		if _, e := os.Lstat(file); os.IsNotExist(e) {
			continue
		}
		d, e := openCatDatabase(file)
		if e != nil {
			c.upgradeFailed.Store(true)
			continue
		}
		d.close()
	}
	marker := filepath.Join(base, "thumb-protection.dat")
	if b, e := privacyReadFile(marker); e == nil && string(b) == c.thumbKey.token("thumbs", "v1") {
		return
	}
	if !privacyLocalPath(c.thumbs) {
		c.upgradeFailed.Store(true)
		return
	}
	files, e := os.ReadDir(c.thumbs)
	if e != nil {
		c.upgradeFailed.Store(true)
		return
	}
	for i, f := range files {
		select {
		case <-c.stop:
			return
		default:
		}
		path := filepath.Join(c.thumbs, f.Name())
		if !protectedThumbPath(path) || !privacyLocalEntry(f) {
			continue
		}
		if i%32 == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		data, e := thumbData(path)
		if os.IsNotExist(e) || bytes.HasPrefix(data, []byte(thumbHeader)) {
			continue
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if e != nil || err != nil || cfg.Width > 352 || cfg.Height > 264 || saveProtectedThumb(path, c.thumbKey, data) != nil {
			c.upgradeFailed.Store(true)
		}
	}
	if !c.upgradeFailed.Load() && writePrivateBytes(marker, []byte(c.thumbKey.token("thumbs", "v1")), false) != nil {
		c.upgradeFailed.Store(true)
	}
}

func indexStatus() string {
	c := catalogLive.Load()
	if c == nil || c.upgradeDone == nil {
		return "图库未启动，暂时无法确认索引保护状态。"
	}
	if c.upgradeFailed.Load() {
		return "部分本机数据未完成加密，请检查可用空间并重启重试。"
	}
	select {
	case <-c.upgradeDone:
		return "图库、甄选记录、AI 特征及缩略图已加密。系统壁纸缓存除外。"
	default:
		return "后台升级旧索引和缩略图，可继续使用。退出后下次启动续接。"
	}
}
