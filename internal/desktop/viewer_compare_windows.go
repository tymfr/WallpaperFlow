package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
)

const viewerCompareTimer = 9705

type viewerCompareImage struct {
	pixels []byte
	size   renderSize
}
type viewerCompare struct {
	bounds        []rect
	paths, labels []string
	images        []viewerCompareImage
	results       chan viewerCompareImage
	stop, done    chan struct{}
}

func startViewerCompare(h uintptr, count int) error {
	s := &catViewer.sequence
	if (count != 2 && count != 4) || len(s.paths) < count {
		return errors.New(tr("当前列表图片数量不足"))
	}
	if catViewer.comparison != nil {
		return nil
	}
	if catViewer.loading != nil {
		return errors.New(tr("正在载入原图…"))
	}
	v := catViewer.canvas
	rows := int32(count / 2)
	w, height := (v.w-36)/2, (v.h-52)/rows-12
	if w < 50 || height < 50 {
		return errors.New(tr("窗口过小"))
	}
	c := &viewerCompare{results: make(chan viewerCompareImage, count), stop: make(chan struct{}), done: make(chan struct{})}
	for i := range count {
		path := s.paths[(s.index+i)%len(s.paths)]
		if !s.allowed(path) || viewerPending(path) {
			return errLocalOnly
		}
		x, y := 12+int32(i%2)*(w+12), 52+int32(i/2)*(height+12)
		c.bounds = append(c.bounds, rect{x, y, x + w, y + height})
		c.paths = append(c.paths, path)
		caption := filepath.Base(path)
		if src, ok := ratingSource(path); ok {
			caption = fmt.Sprintf("%d    ·    %s", src.Score, caption)
		}
		c.labels = append(c.labels, caption)
	}
	if timer, _, err := user.NewProc("SetTimer").Call(h, viewerCompareTimer, 32, 0); timer == 0 {
		return err
	}
	s.cancelNeighbors()
	catViewer.comparison = c
	go c.decode()
	return nil
}

func (c *viewerCompare) decode() {
	defer close(c.done)
	select {
	case studioDecoder <- struct{}{}:
		defer func() { <-studioDecoder }()
	case <-c.stop:
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	for i, path := range c.paths {
		select {
		case <-c.stop:
			return
		default:
		}
		if vaultHidden(path) || !privacyLocalPath(path) || viewerPending(path) {
			return
		}
		var im viewerCompareImage
		if img, err := renderOpen(path, true); err == nil {
			b := c.bounds[i]
			size := renderSize{int(b.Right - b.Left), int(b.Bottom-b.Top) - 36}.fit(1400)
			_, to := renderLayout(img.size, size, "fit")
			im.size = renderSize{to.w, to.h}
			im.pixels, _ = renderSample(img, img.size.box(), im.size)
			img.close()
		}
		select {
		case c.results <- im:
		case <-c.stop:
			return
		}
	}
}

func (c *viewerCompare) poll(h uintptr) {
	for _, path := range c.paths {
		if vaultHidden(path) || viewerPending(path) {
			endViewerCompare(h)
			return
		}
	}
	for {
		select {
		case im := <-c.results:
			c.images = append(c.images, im)
		default:
			select {
			case <-c.done:
				if len(c.results) == 0 {
					user.NewProc("KillTimer").Call(h, viewerCompareTimer)
					for len(c.images) < len(c.paths) {
						c.images = append(c.images, viewerCompareImage{})
					}
				}
			default:
			}
			catViewer.rating.redraw(h)
			return
		}
	}
}

func (c *viewerCompare) paint(dc uintptr) {
	v := catViewer.canvas
	box(dc, rect{0, 0, v.w, v.h}, 0x080d10, 0x080d10, 0)
	label(dc, rect{10, 0, v.w - 10, 50}, tr("单击图片查看原图    ·    Esc 返回"), font, 0x77ebd4, 1)
	for i, b := range c.bounds {
		if vaultHidden(c.paths[i]) || viewerPending(c.paths[i]) {
			continue
		}
		box(dc, b, 0x101d2c, 0x35465b, 10)
		label(dc, rect{b.Left + 12, b.Bottom - 34, b.Right - 12, b.Bottom}, c.labels[i], smallFont, 0xf2f7fc, 1|0x8000)
		b.Bottom -= 36
		if i >= len(c.images) {
			label(dc, b, tr("正在载入原图…"), smallFont, 0x77ebd4, 1)
			continue
		}
		im := c.images[i]
		if len(im.pixels) == 0 {
			label(dc, b, tr("无法读取"), font, white, 1)
			continue
		}
		drawViewerFit(dc, b, im.size, im.pixels)
	}
}
func endViewerCompare(h uintptr) {
	if c := catViewer.comparison; c != nil {
		close(c.stop)
		catViewer.comparison = nil
		user.NewProc("KillTimer").Call(h, viewerCompareTimer)
		catViewer.rating.reveal(h)
		catViewer.rating.redraw(h)
	}
}
func init() {
	english["当前列表图片数量不足"] = "Not enough photos in this list"
	english["单击图片查看原图    ·    Esc 返回"] = "Click a photo to inspect    ·    Esc to return"
}
