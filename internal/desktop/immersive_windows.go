package desktop

import (
	"fmt"
	"time"
	"unsafe"
)

const (
	idJournalCover = 4778
	idJournal      = 4779
	immersiveTheme = 0x8000 + 353
)

var immersiveFrame struct {
	window, style uintptr
	bounds        rect
}

func immersiveDark() bool {
	if privateMode() {
		return true
	}
	for i, c := range desk.previews {
		if flowPanelIndex(i) != desk.selected || len(c.mist) < 4 {
			continue
		}
		var light, n int
		for k := 0; k+3 < len(c.mist); k += 4 * 17 {
			light += 19*int(c.mist[k]) + 183*int(c.mist[k+1]) + 54*int(c.mist[k+2])
			n++
		}
		return light < 128*256*n
	}
	return true
}

// Keep the client coordinates of transport controls unchanged while
// removing the non-client title bar. Restore the original outer bounds.
func immersiveChrome(on bool) {
	h := mainWindow
	if h == 0 {
		return
	}
	if on {
		style, _, _ := user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
		if style&0xc00000 == 0 {
			return
		}
		immersiveFrame.window, immersiveFrame.style, immersiveFrame.bounds = h, style, windowBounds(h)
		var p point
		user.NewProc("ClientToScreen").Call(h, uintptr(unsafe.Pointer(&p)))
		user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), style&^0xcf0000|wsPopup)
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(p.X), uintptr(p.Y), uintptr(board.Right), uintptr(board.Bottom), 0x34)
	} else if immersiveFrame.window == h {
		r := immersiveFrame.bounds
		user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), immersiveFrame.style)
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x34)
		immersiveFrame.window = 0
	}
}

func immersiveTools(on bool) {
	immersiveChrome(on)
	for i, item := range []struct {
		id      uintptr
		x, y, h int32
	}{{idPrev, 491, 366, 44}, {idNext, 607, 366, 44}, {idPickStar, hero.Right - 103, hero.Top + 12, 40}} {
		if on {
			item.x, item.y, item.h = board.Right-204+48*int32(i), 20, 40
		}
		user.NewProc("SetWindowPos").Call(controlID(item.id), 0, uintptr(item.x), uintptr(item.y), 40, uintptr(item.h), 4|swpNoActivate|swpShow)
	}
}

// Score the current original, not the rendered wallpaper temporary file.
// Never load a model or a feature vector on the paint path.
func journalPhoto(path string) (aiCard, bool) {
	c := catalogLive.Load()
	if c == nil || path == "" {
		return aiCard{}, false
	}
	c.mu.RLock()
	p := c.rows[catKey(path)]
	if p == nil || p.Broken {
		c.mu.RUnlock()
		return aiCard{}, false
	}
	r := *p
	c.mu.RUnlock()
	if r.AI != nil && r.AI.Version == aiVersion {
		return aiMakeCard(&r, dnaMatch(r.Digest, r.AutoTags, tasteInterest(tasteFor(r.AutoTags), nil, r.Digest, aiAffinity(r.AutoTags)))), true
	}
	if rating, ok := personalRating(r.Digest); ok {
		return aiCard{Item: catItem(&r), Score: rating.Score, Rated: true, Tags: r.Tags}, false
	}
	return aiCard{Item: catItem(&r), Score: r.Quality, Tags: r.Tags}, false
}
func journalScore(score int, ai bool) string {
	if ai {
		return fmt.Sprintf("AI  %d", score)
	}
	return fmt.Sprintf(tr("画质  %d"), score)
}
func immersiveBadge(dc uintptr, path string, x, y int32) {
	drawScoreBadge(dc, path, rect{x, y, x + 105, y + 33})
}
func drawScoreBadge(dc uintptr, path string, b rect) {
	if path == "" || privateMode() || vaultHidden(path) {
		return
	}
	c, ai := journalPhoto(path)
	text := journalScore(c.Score, ai)
	if c.Rated {
		text = fmt.Sprintf(tr("我  %d"), c.Score)
	} else if c.Score <= 0 && !ai {
		return
	}
	box(dc, b, 0x0d2130, 0x375362, 16)
	fg := uintptr(studioTeal)
	if c.Score >= 90 {
		fg = 0xffd985
	}
	label(dc, b, text, smallFont, fg, 1)
}

func paintImmersive(dc uintptr) {
	if privateMode() || flowFocusFade() == 0 {
		return
	}
	path := flowPath(desk.selected)
	if path == "" {
		return
	}
	c := &desk.previews[0]
	// Only darken the bottom strip while captions are visible.
	if c.w == board.Right && c.h == board.Bottom && len(c.pixels) == int(c.w*c.h*4) {
		const rows = 134
		if c.shaded == nil {
			c.shaded = append([]byte(nil), c.pixels[(c.h-rows)*c.w*4:]...)
			flowShade(c.shaded, int(c.w), rows, false)
		}
		flowBlit(dc, 0, c.h-rows, c.w, rows, c.shaded)
	}
	immersiveBadge(dc, path, 24, 23)
	label(dc, rect{33, board.Bottom - 101, board.Right - 200, board.Bottom - 53}, flowCaption(path), headingFont, white, 0x8000)
	label(dc, rect{34, board.Bottom - 52, board.Right - 180, board.Bottom - 19}, tr("移动鼠标显示工具  ·  Esc 退出沉浸"), smallFont, 0xe7f1ff, 0)
	if rotating() {
		timer, _ := flowProgress()
		label(dc, rect{board.Right - 194, board.Bottom - 93, board.Right - 28, board.Bottom - 50}, timer, desk.number, white, 2)
	}
}

// Scale the decoded thumbnail inside its clip. No extra source decoding.
func immersiveHover(dc uintptr, b rect, c *deskPreview, started time.Time, window uintptr) bool {
	if c.protected || !flowMotion() || privateMode() || len(c.pixels) == 0 || c.w < 2 || c.h < 2 {
		return false
	}
	n := max(int64(0), min(int64(160), time.Since(started).Milliseconds()))
	if n < 160 {
		flowWakeButton(window)
	}
	dx, dy := int32(n*int64(c.w)/3200), int32(n*int64(c.h)/3200)
	info := [10]int32{40, c.w, -c.h, 1 | 32<<16}
	flowRound(dc, b, 11, func() {
		gdi.NewProc("SetStretchBltMode").Call(dc, 4)
		gdi.NewProc("StretchDIBits").Call(dc, uintptr(b.Left), uintptr(b.Top), uintptr(b.Right-b.Left), uintptr(b.Bottom-b.Top), uintptr(dx), uintptr(dy), uintptr(c.w-2*dx), uintptr(c.h-2*dy), uintptr(unsafe.Pointer(&c.pixels[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
	})
	return true
}
