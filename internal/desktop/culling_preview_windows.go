package desktop

import (
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"runtime"

	"photo-rotator/internal/culling"
)

type cullFrame struct {
	pixels []byte
	size   renderSize
	crop   renderBox
	note   string
}

type cullPreview struct {
	frames  []cullFrame
	pending chan []cullFrame
	cancel  context.CancelFunc
}

func cullViewport(src, dst renderSize, x, y float64) renderBox {
	w, h := min(src.w, dst.w), min(src.h, dst.h)
	return renderBox{max(0, min(src.w-w, int(x*float64(src.w))-w/2)), max(0, min(src.h-h, int(y*float64(src.h))-h/2)), w, h}
}

func cullFrameFor(ctx context.Context, s culling.Shot, dst renderSize, zoom int, x, y float64) (out cullFrame) {
	out.note = "文件已变化或不可用"
	if !cullAllowed(s.Path) || sensitivePending(s.Digest) {
		return
	}
	raw, e := curationHash(ctx, s.Path)
	if e != nil || hex.EncodeToString([]byte(raw)) != s.Digest {
		return
	}
	if rawFile13(s.Path) {
		return rawFrame15(ctx, s.Path, dst, zoom, x, y)
	}
	im, e := renderOpen(s.Path, true)
	if e != nil {
		return
	}
	defer im.close()
	out.note = ""
	out.crop = im.size.box()
	if zoom == 0 {
		_, fit := renderLayout(im.size, dst, "fit")
		out.size = renderSize{fit.w, fit.h}
	} else {
		if zoom == 2 {
			out.note = "未定位眼睛 · 显示中心"
			x, y = .5, .5
			faces, err := detectSubjectPoints(im, nil, true)
			if err != nil {
				out.note = "模型不可用 · 显示中心"
			}
			best := 0.
			for _, f := range faces {
				cx, cy := (f.points[0][0]+f.points[1][0])/(2*float64(im.size.w)), (f.points[0][1]+f.points[1][1])/(2*float64(im.size.h))
				if cx > 0 && cx < 1 && cy > 0 && cy < 1 && f.w*f.h > best {
					x, y, best = cx, cy, f.w*f.h
					out.note = "眼部 · 100%"
					span := min(640, int(math.Abs(f.points[0][0]-f.points[1][0])))
					if span > 8 {
						sample := cullViewport(im.size, renderSize{span * 2, span / 2}, cx, cy)
						if px, e := renderSample(im, sample, renderSize{sample.w, sample.h}); e == nil {
							out.note = fmt.Sprintf("眼部纹理 %.1f", cullDetail(px, sample.w))
						}
					}
				}
			}
		}
		out.crop = cullViewport(im.size, dst, x, y)
		out.size = renderSize{out.crop.w, out.crop.h}
	}
	out.pixels, e = renderSample(im, out.crop, out.size)
	if e != nil {
		out.note = "无法读取预览"
	}
	return
}

// Mean absolute horizontal green-channel gradient. A texture cue to compare
// similar exposures, never a claim about expressions or whether eyes are open.
func cullDetail(px []byte, width int) float64 {
	if width < 2 || len(px) < 4*width {
		return 0
	}
	sum, n := 0, 0
	for i := 5; i < len(px); i += 4 {
		if (i/4)%width != 0 {
			sum += int(math.Abs(float64(px[i]) - float64(px[i-4])))
			n++
		}
	}
	return float64(sum) / float64(max(1, n))
}
func (u *cullStudio) tile(i int) rect {
	if u.cols == 9 {
		x, y := int32(18+246*(i%3)), int32(89+143*(i/3))
		return rect{x, y, x + 238, y + 137}
	}
	x, y := int32(18+i%2*370), int32(89)
	h := int32(423)
	if u.cols == 4 {
		h = 208
		y += int32(i/2) * 215
	}
	return rect{x, y, x + 362, y + h}
}
func (u *cullStudio) index(i int) int {
	j := u.first + i
	if j >= len(u.order) {
		return -1
	}
	return u.order[j]
}
func (u *cullStudio) preview() {
	p := &u.view
	if p.cancel != nil {
		p.cancel()
	}
	*p = cullPreview{frames: make([]cullFrame, u.cols)}
	if len(u.order) == 0 {
		return
	}
	var shots []culling.Shot
	for i := 0; i < u.cols; i++ {
		if idx := u.index(i); idx >= 0 {
			shots = append(shots, u.set.shots[idx])
		}
	}
	b := u.tile(0)
	size := renderSize{int(b.Right-b.Left) - 8, int(b.Bottom-b.Top) - 65}
	x, y, zoom := u.x, u.y, u.zoom
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan []cullFrame, 1)
	p.cancel, p.pending = cancel, ch
	frames := make([]cullFrame, u.cols)
	go func() {
		select {
		case flowDecoders <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-flowDecoders }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		defer func() { ch <- frames }()
		token, e := initGraphics()
		if e != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		for i, s := range shots {
			if ctx.Err() != nil {
				return
			}
			frames[i] = cullFrameFor(ctx, s, size, zoom, x, y)
		}
	}()
}
func (u *cullStudio) click(p point) {
	for i := 0; i < u.cols; i++ {
		b := u.tile(i)
		idx := u.index(i)
		if idx < 0 || !b.contains(p) {
			continue
		}
		u.pos = u.first + i
		if u.zoom == 1 {
			frame := u.view.frames[i]
			a := frame.crop
			dx := int(p.X-b.Left) - (int(b.Right-b.Left)-a.w)/2
			dy := int(p.Y-b.Top) - 33 - (int(b.Bottom-b.Top)-65-a.h)/2
			info := u.set.info[idx]
			if dx >= 0 && dx < a.w && dy >= 0 && dy < a.h {
				u.x, u.y = float64(a.x+dx)/float64(info.width), float64(a.y+dy)/float64(info.height)
				u.preview()
			}
		}
		u.refresh()
		return
	}
}
