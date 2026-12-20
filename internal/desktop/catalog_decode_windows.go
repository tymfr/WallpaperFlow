package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// GDI+ decodes JPEG, PNG and BMP. This code never touches the viewer's
// active image or device context. Each invocation owns its native handles.
var (
	catGDIPlus     = syscall.NewLazyDLL("gdiplus.dll")
	catLoad        = catGDIPlus.NewProc("GdipLoadImageFromFile")
	catWidth       = catGDIPlus.NewProc("GdipGetImageWidth")
	catHeight      = catGDIPlus.NewProc("GdipGetImageHeight")
	catDispose     = catGDIPlus.NewProc("GdipDisposeImage")
	catBitmap      = catGDIPlus.NewProc("GdipCreateBitmapFromScan0")
	catCtx         = catGDIPlus.NewProc("GdipGetImageGraphicsContext")
	catFreeCtx     = catGDIPlus.NewProc("GdipDeleteGraphics")
	catClear       = catGDIPlus.NewProc("GdipGraphicsClear")
	catDraw        = catGDIPlus.NewProc("GdipDrawImageRectI")
	catInterpolate = catGDIPlus.NewProc("GdipSetInterpolationMode")
)

func catTextProperty(img, id uintptr) string {
	var n uint32
	rc, _, _ := catGDIPlus.NewProc("GdipGetPropertyItemSize").Call(img, id, uintptr(unsafe.Pointer(&n)))
	type property struct {
		id, length uint32
		kind       uint16
		data       unsafe.Pointer
	}
	if rc != 0 || n < uint32(unsafe.Sizeof(property{})) || n > 4096 {
		return ""
	}
	buf := make([]byte, n)
	rc, _, _ = catGDIPlus.NewProc("GdipGetPropertyItem").Call(img, id, uintptr(n), uintptr(unsafe.Pointer(&buf[0])))
	p := (*property)(unsafe.Pointer(&buf[0]))
	if rc != 0 || p.kind != 2 || p.length == 0 || p.length > n || p.data == nil {
		return ""
	}
	start, addr := uintptr(unsafe.Pointer(&buf[0])), uintptr(p.data)
	if addr < start || addr-start > uintptr(n-p.length) {
		return ""
	}
	return strings.Trim(string(buf[addr-start:addr-start+uintptr(p.length)]), "\x00 \r\n\t")
}

func catThumbnail(path string, meta ...*catalogRow) (*image.RGBA, int, int, error) {
	var canvas, g uintptr
	source, e := renderOpen(path, true)
	if e != nil {
		return nil, 0, 0, e
	}
	defer source.close()
	img := source.h
	width, height := source.size.w, source.size.h
	if len(meta) > 0 {
		meta[0].Camera = catTextProperty(img, 0x110)
		meta[0].Captured = catTextProperty(img, 0x9003)
	}
	scale := min(1.0, 352/float64(width), 264/float64(height))
	w, h := max(1, int(float64(width)*scale+.5)), max(1, int(float64(height)*scale+.5))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	var pin runtime.Pinner
	pin.Pin(&out.Pix[0])
	defer pin.Unpin()
	rc, _, _ := catBitmap.Call(uintptr(w), uintptr(h), uintptr(out.Stride), 0x26200a, uintptr(unsafe.Pointer(&out.Pix[0])), uintptr(unsafe.Pointer(&canvas)))
	if rc != 0 {
		return nil, 0, 0, fmt.Errorf("创建缩略图失败 (%d)", rc)
	}
	defer catDispose.Call(canvas)
	rc, _, _ = catCtx.Call(canvas, uintptr(unsafe.Pointer(&g)))
	if rc != 0 {
		return nil, 0, 0, fmt.Errorf("创建画布失败 (%d)", rc)
	}
	catClear.Call(g, 0xff202630)
	catInterpolate.Call(g, 3)
	rc, _, _ = catDraw.Call(g, img, 0, 0, uintptr(w), uintptr(h))
	catFreeCtx.Call(g)
	if rc != 0 {
		return nil, 0, 0, fmt.Errorf("缩放图像失败 (%d)", rc)
	}
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i], out.Pix[i+2] = out.Pix[i+2], out.Pix[i]
	}
	return out, int(width), int(height), nil
}

func catWriteThumb(dir, digest string, img *image.RGBA) (string, error) {
	dest := filepath.Join(dir, digest+".jpg")
	if localProtection.Load() {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
			return "", err
		}
		key, err := thumbCipher(dir)
		if err != nil {
			return "", err
		}
		return dest, saveProtectedThumb(dest, key, b.Bytes())
	}
	if stat, err := os.Stat(dest); err == nil && stat.Size() > 0 {
		return dest, nil
	}
	f, err := os.CreateTemp(dir, ".index-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	err = jpeg.Encode(f, img, &jpeg.Options{Quality: 85})
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), dest)
	}
	if err != nil {
		if _, other := os.Stat(dest); other == nil {
			return dest, nil
		}
		return "", err
	}
	return dest, nil
}

func catBuild(dir string, entry catFile) (catalogRow, error) {
	r := catalogRow{CatalogItem: CatalogItem{Path: entry.path, Size: entry.size, Added: entry.added, Modified: entry.stamp / 1e9}, Stamp: entry.stamp}
	file, err := os.Open(entry.path)
	if err != nil {
		return r, err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	file.Close()
	if err != nil {
		return r, err
	}
	r.Digest = hex.EncodeToString(hash.Sum(nil))
	r.Version = catVersion
	img, w, h, err := catThumbnail(entry.path, &r)
	if err != nil {
		r.Broken = true
		r.Category = "无法读取"
		if assetFormat(entry.path) {
			r.Category = "无法读取 · 请检查文件或 Windows 解码扩展"
		}
		return r, nil
	}
	r.Width, r.Height = w, h
	q := qualityAnalyze(img, renderSize{w, h}, []renderSize{{1920, 1080}}, qualityDefaults)
	r.Quality = q.Score
	r.HealthDetail = uint8(q.Parts[1] + 1)
	r.HealthMark = strings.Contains(q.Notes, "水印")
	r.Balance = aiBalance(img)
	catDescribe(&r, img)
	r.Thumb, err = catWriteThumb(dir, r.Digest, img)
	return r, err
}
