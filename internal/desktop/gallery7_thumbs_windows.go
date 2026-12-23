package desktop

import (
	"image"
	"runtime"
	"sync"
	"unsafe"
)

// A single decoder coalesces scroll bursts. It owns its GDI+ session and never
// touches the UI state or leaves a native file handle in the cache.
type galleryThumbs struct {
	mu           sync.Mutex
	cache        map[string]*image.RGBA
	keepPrevious bool
	wanted       map[string]bool
	queue        []string
	loading      string
	dirty        bool
	wake         chan struct{}
	stop         chan struct{}
	done         chan struct{}
}

func newGalleryThumbs() *galleryThumbs {
	t := &galleryThumbs{cache: map[string]*image.RGBA{}, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
	go t.run()
	return t
}
func (t *galleryThumbs) run() {
	defer close(t.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	for {
		select {
		case <-t.stop:
			return
		case <-t.wake:
		}
		for {
			select {
			case <-t.stop:
				return
			default:
			}
			t.mu.Lock()
			if len(t.queue) == 0 {
				t.mu.Unlock()
				break
			}
			path := t.queue[0]
			t.queue = t.queue[1:]
			t.loading = path
			t.mu.Unlock()
			img, _, _, _ := catThumbnail(path)
			if img != nil {
				for i := 0; i < len(img.Pix); i += 4 {
					img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
				}
			}
			t.mu.Lock()
			t.loading = ""
			if t.wanted[path] {
				t.cache[path] = img
				t.dirty = true
			}
			t.mu.Unlock()
		}
	}
}
func (t *galleryThumbs) update(paths []string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	previous := t.wanted
	t.wanted = make(map[string]bool, len(paths))
	t.queue = nil
	for _, p := range paths {
		if p == "" || t.wanted[p] {
			continue
		}
		t.wanted[p] = true
		if _, ok := t.cache[p]; !ok && t.loading != p {
			t.queue = append(t.queue, p)
		}
	}
	// Paged views can retain one previous page so reversing a scroll doesn't
	// replace every card with a placeholder. Never retain older pages as well.
	if len(t.cache) > max(64, len(t.wanted)) {
		for p := range t.cache {
			if !t.wanted[p] && !(t.keepPrevious && previous[p]) {
				delete(t.cache, p)
			}
		}
	}
	if len(t.queue) > 0 {
		select {
		case t.wake <- struct{}{}:
		default:
		}
	}
	return len(t.queue) > 0 || t.loading != "" || t.dirty
}
func (t *galleryThumbs) changed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	changed := t.dirty
	t.dirty = false
	return changed
}
func (t *galleryThumbs) get(path string) *image.RGBA {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cache[path]
}
func drawGalleryImage(dc uintptr, img *image.RGBA, b rect) {
	if img == nil || b.Left >= b.Right || b.Top >= b.Bottom {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	size := renderSize{int(b.Right - b.Left), int(b.Bottom - b.Top)}
	mode := "fill"
	if h >= w {
		mode = "portrait-blur"
	}
	crop, to := renderLayout(renderSize{w, h}, size, mode)
	if to != size.box() {
		box(dc, b, 0x18212b, 0x18212b, 0)
	}
	info := [10]int32{40, int32(w), -int32(h), 1 | 32<<16}
	gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("SetBrushOrgEx").Call(dc, 0, 0, 0)
	gdi.NewProc("StretchDIBits").Call(dc, uintptr(int(b.Left)+to.x), uintptr(int(b.Top)+to.y), uintptr(to.w), uintptr(to.h), uintptr(crop.x), uintptr(crop.y), uintptr(crop.w), uintptr(crop.h), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
}
