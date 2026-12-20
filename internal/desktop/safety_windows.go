package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// These indirections allow testing the full fallback chain without changing
// a real desktop or requiring a particular Windows wallpaper installation.
var applySafetyGroup = applyGroup
var systemSafetyImage = func() string {
	return filepath.Join(os.Getenv("WINDIR"), "Web", "Wallpaper", "Windows", "img0.jpg")
}

type safetyStamp struct {
	size     int64
	modified time.Time
	err      error
}

var safetyChecks = struct {
	sync.Mutex
	cache map[string]safetyStamp
}{cache: make(map[string]safetyStamp)}

// The screen saver can request the safe image before it initializes GDI+.
// Decode into a tiny independent bitmap so a header-only file is not trusted.
func decodeSafetyImage(path string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return err
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	src, err := renderOpen(path, true)
	if err != nil {
		return err
	}
	defer src.close()
	_, err = renderSample(src, src.size.box(), renderSize{8, 8})
	return err
}

func validateSafeImage(path string) error {
	if !privacyLocalPath(path) || vaultHidden(path) {
		return errLocalOnly
	}
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return errors.New("请选择有效的安全图片路径。")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".bmp":
	default:
		return errors.New("安全壁纸支持 JPG、JPEG、PNG 和 BMP。")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("安全壁纸必须是非空图片文件。")
	}
	safetyChecks.Lock()
	defer safetyChecks.Unlock()
	if prior, ok := safetyChecks.cache[path]; ok && prior.size == info.Size() && prior.modified.Equal(info.ModTime()) {
		return prior.err
	}
	err = decodeSafetyImage(path)
	if err != nil {
		err = fmt.Errorf("无法解码安全壁纸（%w）", err)
	}
	if len(safetyChecks.cache) >= 8 {
		clear(safetyChecks.cache)
	}
	safetyChecks.cache[path] = safetyStamp{info.Size(), info.ModTime(), err}
	return err
}

// Always verify the bytes in our private fallback file, even if a valid
// photo has been copied over it. Never reuse arbitrary user image content.
func neutralSafetyImage() (string, error) {
	path := dataPath("safety-neutral.png")
	if path == "" {
		return "", errors.New("无法定位安全壁纸目录。")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	img := image.NewRGBA(image.Rect(0, 0, 128, 72))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{19, 51, 64, 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		return "", err
	}
	// Do not overwrite an unrelated file, even in the application's own
	// folder. A second process can safely choose a different name too.
	for i := 0; i < 32; i++ {
		if i > 0 {
			path = dataPath(fmt.Sprintf("safety-neutral-%d.png", i))
		}
		if info, err := os.Lstat(path); err == nil {
			if info.Mode().IsRegular() && info.Size() == int64(data.Len()) {
				if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data.Bytes()) {
					return path, nil
				}
			}
			continue
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data.Bytes())
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return "", err
		}
		return path, nil
	}
	return "", errors.New("安全壁纸缓存文件名冲突。")
}

type safetyDeliveryError struct{ cause error }

// Keep private paths out of dialog text, but preserve error inspection.
func (e safetyDeliveryError) Error() string {
	return "安全壁纸未能应用，请及时遮挡屏幕并检查系统壁纸设置。"
}
func (e safetyDeliveryError) Unwrap() error { return e.cause }

// Try delivery, not just validation. A decoded file can still be rejected
// by the desktop service. No normal-playback wallpaper is ever selected.
func trySafetyImages(deliver func(string) error) error {
	var failures []error
	tried := ""
	for _, path := range []string{prefs.SafeImage, systemSafetyImage()} {
		if path == "" || strings.EqualFold(path, tried) || pathIndex(prefs.Excluded, path) >= 0 {
			continue
		}
		tried = path
		if err := validateSafeImage(path); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := deliver(path); err == nil {
			return nil
		} else {
			failures = append(failures, err)
		}
	}
	path, err := neutralSafetyImage()
	if err == nil {
		err = deliver(path)
	}
	if err == nil {
		return nil
	}
	return safetyDeliveryError{errors.Join(append(failures, err)...)}
}

func safePath() string {
	var result string
	_ = trySafetyImages(func(path string) error { result = path; return nil })
	return result
}

func displaySafety() error {
	if displays.busy {
		return errors.New("正在切换壁纸，请稍后重试安全模式。")
	}
	displays.busy = true
	defer func() { displays.busy = false }()
	return trySafetyImages(func(path string) error {
		return applySafetyGroup(displays.screens, photoSet{path})
	})
}
