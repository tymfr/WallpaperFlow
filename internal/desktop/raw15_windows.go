package desktop

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var noPreview15 = errors.New("未找到可用的内嵌 JPEG")

// Camera formats use different offset tables. Bound both candidate work and
// decoded image sizes, and never extract the preview to a temporary file.
func embedded15(ctx context.Context, r io.Reader) (image.Image, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	data, err := io.ReadAll(io.LimitReader(r, 48<<20))
	if err != nil {
		return nil, err
	}
	var best image.Image
	area := 0
	budget := 64_000_000
	for attempt := 0; attempt < 64 && len(data) > 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		i := bytes.Index(data, []byte{255, 216, 255})
		if i < 0 {
			break
		}
		src := data[i:]
		data = src[3:]
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(src[:min(len(src), 512<<10)]))
		if err != nil || cfg.Width < 64 || cfg.Height < 64 {
			continue
		}
		n := cfg.Width * cfg.Height
		if n <= area || n > 32_000_000 || n > budget {
			continue
		}
		budget -= n
		im, err := jpeg.Decode(bytes.NewReader(src))
		if err == nil {
			best = im
			area = n
		}
	}
	if best == nil {
		return nil, noPreview15
	}
	return best, nil
}
func readRaw15(ctx context.Context, path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return embedded15(ctx, f)
}
func sampleRaw15(im image.Image, c renderBox, d renderSize) *image.RGBA {
	a := image.NewRGBA(image.Rect(0, 0, d.w, d.h))
	for y := 0; y < d.h; y++ {
		for x := 0; x < d.w; x++ {
			a.Set(x, y, im.At(c.x+x*c.w/d.w, c.y+y*c.h/d.h))
		}
	}
	return a
}
func thumb15(ctx context.Context, path string, row *catalogRow) (*image.RGBA, int, int, error) {
	if !rawFile13(path) {
		return catThumbnail(path, row)
	}
	if thumb, w, h, err := catThumbnail(path, row); err == nil {
		return thumb, w, h, nil
	}
	im, err := readRaw15(ctx, path)
	if err != nil {
		return nil, 0, 0, err
	}
	size := renderSize{im.Bounds().Dx(), im.Bounds().Dy()}
	_, fit := renderLayout(size, renderSize{352, 264}, "fit")
	return sampleRaw15(im, size.box(), renderSize{fit.w, fit.h}), size.w, size.h, nil
}
func rawFrame15(ctx context.Context, path string, d renderSize, zoom int, x, y float64) cullFrame {
	im, err := readRaw15(ctx, path)
	if err != nil {
		return cullFrame{note: "内嵌图不可用"}
	}
	s := renderSize{im.Bounds().Dx(), im.Bounds().Dy()}
	crop := s.box()
	note := "内嵌图"
	if zoom == 0 {
		_, fit := renderLayout(s, d, "fit")
		d = renderSize{fit.w, fit.h}
	} else {
		if zoom == 2 {
			x, y = .5, .5
			note = "内嵌图中心 · 无眼部检测"
		}
		crop = cullViewport(s, d, x, y)
		d = renderSize{crop.w, crop.h}
	}
	a := sampleRaw15(im, crop, d)
	for i := 0; i < len(a.Pix); i += 4 {
		a.Pix[i], a.Pix[i+2] = a.Pix[i+2], a.Pix[i]
	}
	return cullFrame{pixels: a.Pix, size: d, crop: crop, note: note}
}
func parseXMP15(r io.Reader) int {
	const ns = "http://ns.adobe.com/xap/1.0/"
	d := xml.NewDecoder(io.LimitReader(r, 2<<20))
	n := -1
	depth := 0
	take := func(s string) bool {
		v, e := strconv.Atoi(strings.TrimSpace(s))
		if e != nil || v < 1 || v > 5 || n != -1 && n != v {
			return false
		}
		n = v
		return true
	}
	for {
		t, e := d.Token()
		if e == io.EOF && n > 0 && depth == 0 {
			return n
		}
		if e != nil {
			return 0
		}
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name == (xml.Name{Space: ns, Local: "Rating"}) {
				var s string
				if d.DecodeElement(&s, &t) != nil || !take(s) {
					return 0
				}
				continue
			}
			depth++
			if depth > 64 {
				return 0
			}
			for _, a := range t.Attr {
				if a.Name.Space == ns && a.Name.Local == "Rating" && !take(a.Value) {
					return 0
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}
func readStars15(raw string) int {
	if raw == "" {
		return 0
	}
	p := strings.TrimSuffix(raw, filepath.Ext(raw)) + ".xmp"
	if !cullAllowed(p) {
		return 0
	}
	st, e := os.Lstat(p)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 2<<20 {
		return 0
	}
	f, e := os.Open(p)
	if e != nil {
		return 0
	}
	defer f.Close()
	return parseXMP15(f)
}
func (u *cullStudio) importStars15() {
	if !albumConfirm(u.h, "从本次扫描的 XMP 导入 1–5 星？包括筛选外照片，只填补空白星级，保留已有评分和所有文件。") || cullUI != u || privateMode() || !vaultGalleryAllowed() || u.stop != nil {
		return
	}
	b := u.book
	b.Stars = maps.Clone(b.Stars)
	if b.Stars == nil {
		b.Stars = map[string]int{}
	}
	n := 0
	for i, v := range u.set.info {
		s := u.set.shots[i]
		if v.external15 > 0 && b.Stars[v.key] == 0 && cullAllowed(s.Path) && !sensitivePending(s.Digest) {
			b.Stars[v.key] = v.external15
			n++
		}
	}
	if n > 0 {
		if b.save() != nil {
			u.notice = "星级保存失败，未更改原有评分。"
			return
		}
		u.book = b
		u.undo105 = nil
	}
	u.notice = "已从扫描快照导入 " + strconv.Itoa(n) + " 个星级。外部文件变化后请重新扫描。"
}
