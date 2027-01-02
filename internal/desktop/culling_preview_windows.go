package desktop

import (
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"runtime"
	"sync"

	"photo-rotator/internal/culling"
)

type frameKey18 struct {
	path, digest string
	size         renderSize
}
type framePool18 struct {
	mu     sync.Mutex
	frames map[frameKey18]cullFrame
	queue  []frameKey18
}

func (p *framePool18) get(k frameKey18) (cullFrame, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, ok := p.frames[k]
	return f, ok
}
func (p *framePool18) put(k frameKey18, f cullFrame) {
	if len(f.pixels) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frames == nil {
		p.frames = map[frameKey18]cullFrame{}
	}
	if _, ok := p.frames[k]; ok {
		return
	}
	if len(p.queue) >= 20 {
		delete(p.frames, p.queue[0])
		p.queue = p.queue[1:]
	}
	p.frames[k] = f
	p.queue = append(p.queue, k)
}

type cullFrame struct {
	pixels []byte
	size   renderSize
	crop   renderBox
	note   string
}

type cullPreview struct {
	strip   []cullFrame
	film    chan []cullFrame
	frames  []cullFrame
	pending chan []cullFrame
	cancel  context.CancelFunc
}

func cullViewport(src, dst renderSize, x, y float64) renderBox {
	w, h := min(src.w, dst.w), min(src.h, dst.h)
	return renderBox{max(0, min(src.w-w, int(x*float64(src.w))-w/2)), max(0, min(src.h-h, int(y*float64(src.h))-h/2)), w, h}
}

func cullFrameFor(ctx context.Context, s culling.Shot, dst renderSize, zoom int, x, y float64, pools ...*framePool18) (out cullFrame) {
	out.note = "文件已变化或不可用"
	if !cullAllowed(s.Path) || sensitivePending(s.Digest) {
		return
	}
	raw, e := curationHash(ctx, s.Path)
	if e != nil || hex.EncodeToString([]byte(raw)) != s.Digest {
		return
	}
	if zoom == 0 && len(pools) > 0 {
		k := frameKey18{s.Path, s.Digest, dst}
		if f, ok := pools[0].get(k); ok {
			return f
		}
		defer func() { pools[0].put(k, out) }()
	}
	im, e := renderOpen(s.Path, true)
	if e != nil && rawFile13(s.Path) {
		return rawFrame15(ctx, s.Path, dst, zoom, x, y)
	}
	if e != nil {
		return
	}
	defer im.close()
	out.note = ""
	if rawFile13(s.Path) {
		out.note = "系统 RAW"
	}
	out.crop = im.size.box()
	if zoom == 3 {
		out.crop, _ = renderLayout(im.size, dst, "fill")
		out.size = dst
	} else if zoom == 0 {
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
	if u.desk.w > 0 {
		return u.desk.tile(i, u.cols)
	}
	cols := 2
	if u.cols == 1 {
		cols = 1
	}
	if u.cols == 9 {
		cols = 3
	}
	rows := u.cols / cols
	w, h := (730+u.dx+8)/int32(cols)-8, (423+u.dy+6)/int32(rows)-6
	x, y := 18+int32(i%cols)*(w+8), 89+int32(i/cols)*(h+6)
	return rect{x, y, x + w, y + h}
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
	var adjacent []culling.Shot
	if u.zoom == 0 {
		for _, j := range []int{u.first + u.cols, u.first - 1} {
			if j >= 0 && j < len(u.order) {
				adjacent = append(adjacent, u.set.shots[u.order[j]])
			}
		}
	}
	b := u.tile(0)
	size := renderSize{int(b.Right-b.Left) - 8, int(b.Bottom-b.Top) - 65}
	x, y, zoom := u.x, u.y, u.zoom
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan []cullFrame, 1)
	p.cancel, p.pending = cancel, ch
	frames := make([]cullFrame, u.cols)
	var strip []culling.Shot
	var film chan []cullFrame
	var filmSize renderSize
	if u.desk.film > 0 {
		strip = u.filmShots()
		film = make(chan []cullFrame, 1)
		p.film = film
		filmSize = renderSize{int(u.desk.pitch()) - 12, int(u.desk.film) - 12}
	}
	go func() {
		select {
		case flowDecoders <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-flowDecoders }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		sent := false
		defer func() {
			if !sent {
				ch <- frames
			}
		}()
		token, e := initGraphics()
		if e != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		for i, s := range shots {
			if ctx.Err() != nil {
				return
			}
			frames[i] = cullFrameFor(ctx, s, size, zoom, x, y, &u.cache18)
		}
		ch <- frames
		sent = true
		if film != nil {
			thumbnails := make([]cullFrame, len(strip))
			for i, s := range strip {
				if ctx.Err() != nil {
					return
				}
				f, ok := u.stripCache.get(frameKey18{s.Path, s.Digest, filmSize})
				if !ok {
					f = cullFrameFor(ctx, s, filmSize, 0, .5, .5, &u.stripCache)
				}
				thumbnails[i] = f
			}
			film <- thumbnails
		}
		for _, s := range adjacent {
			if ctx.Err() != nil {
				return
			}
			if _, ok := u.cache18.get(frameKey18{s.Path, s.Digest, size}); !ok {
				cullFrameFor(ctx, s, size, 0, x, y, &u.cache18)
			}
		}
	}()
}
func (u *cullStudio) click(p point) {
	if u.desk.w > 0 && u.filmClick(p) {
		return
	}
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
