package desktop

import (
	"os"
	"photo-rotator/internal/photolab"
	"strings"
)

// A separate mailbox per photo prevents a slow disk from replacing the
// caption of a newer photo. No file is opened from the paint callback.
const viewerCaptionReady = 0x8000 + 586

type viewerCaption struct {
	camera, settings, captured string
	pending                    <-chan photolab.EXIF
}

func (c *viewerCaption) start(h uintptr, path string) {
	if h == 0 || path == "" || catViewer.sequence.review != nil || !catViewer.sequence.allowed(path) {
		return
	}
	result := make(chan photolab.EXIF, 1)
	*c = viewerCaption{pending: result}
	go func() {
		var metadata photolab.EXIF
		if f, err := os.Open(path); err == nil {
			metadata, _ = photolab.ReadEXIF(f)
			f.Close()
		}
		result <- metadata
		user.NewProc("PostMessageW").Call(h, viewerCaptionReady, 0, 0)
	}()
}

func (c *viewerCaption) poll() bool {
	select {
	case e := <-c.pending:
		c.pending = nil
		c.camera = strings.Join(strings.Fields(e.Camera), " ")
		if c.camera == "" {
			c.camera = strings.Join(strings.Fields(e.Make), " ")
		}
		if lens := strings.Join(strings.Fields(e.Lens), " "); lens != "" {
			if c.camera != "" {
				c.camera += "   /   "
			}
			c.camera += lens
		}
		c.settings = e.Summary()
		c.captured = e.Captured
		return true
	default:
		return false
	}
}

func focusPill(w, h int32, focus bool) rect {
	if w < 380 || h < 330 {
		return rect{}
	}
	if focus {
		return rect{w - 245, 20, w - 80, 64}
	}
	if w < 830 {
		return rect{22, 132, 142, 170}
	}
	return rect{205, 20, 325, 64}
}

func (v *viewerRating) paintFocus(dc uintptr) bool {
	s := &catViewer.sequence
	if s.review != nil {
		return false
	}
	w, h := catViewer.canvas.w, catViewer.canvas.h
	pill := focusPill(w, h, s.focus)
	if pill.Right == 0 {
		return false
	}
	color := uintptr(0x93f3e6)
	t := tr("欣赏  M")
	if s.focus {
		t = tr("全部工具  M")
	}
	box(dc, pill, 0x101d2c, 0x375362, 21)
	label(dc, pill, t, smallFont, color, 1)
	if !s.focus {
		return false
	}
	s.paint(dc)
	r := v.layout()
	box(dc, r.exit, 0x101d2c, 0x375362, 22)
	label(dc, r.exit, "×", headingFont, white, 1)
	left := max(int32(14), (w-686)/2)
	b := rect{left, h - 143, w - left, h - 22}
	box(dc, b, 0x0c1827, 0x375362, 22)
	title, detail := v.caption.camera, v.caption.settings
	if title == "" {
		title = flowCaption(v.path)
	}
	if detail == "" && v.caption.pending == nil {
		detail = tr("未记录拍摄参数")
	}
	if v.notice != "" {
		detail = v.notice
	}
	label(dc, rect{left + 12, b.Top + 7, b.Right - 12, b.Top + 38}, title, boldFont, white, 1|0x8000)
	label(dc, rect{left + 12, b.Top + 38, b.Right - 12, b.Top + 65}, detail, smallFont, color, 1|0x8000)
	for _, tool := range focusTools(w, h) {
		fg := viewerActionColor(tool.action, 0xdce8f6)
		if tool.action == viewFavorite && pathIndex(prefs.Favorites, v.path) >= 0 {
			fg = 0xffd58a
		}
		box(dc, tool.box, 0x182e42, 0x29435b, 17)
		label(dc, tool.box, tool.text, smallFont, fg, 1|0x8000)
	}
	return true
}

func focusTools(w, h int32) []viewerTool {
	items := []viewerTool{{action: viewFavorite, text: tr("收藏")}, {action: viewExplain, text: tr("推荐解释")}, {action: viewStudy, text: tr("摄影  P")}, {action: viewMentor, text: tr("复拍  T")}}
	items = append(items, viewerTool{action: viewExclude, text: iqText("排除", "Exclude")}, viewerTool{action: viewRecycle, text: iqText("删除", "Delete")})
	width := min(int32(108), (w-48)/int32(len(items)))
	if pathIndex(prefs.Favorites, catViewer.rating.path) >= 0 {
		items[0].text = tr("已收藏")
	}
	for i := range items {
		x := (w-int32(len(items))*width)/2 + int32(i)*width
		items[i].box = rect{x + 4, h - 71, x + width - 4, h - 36}
	}
	return items
}

// Return true when the focus layer handled this message. A covered control
// must never receive a click, particularly the rating and file actions.
func focusViewerEvent(h uintptr, msg uint32, w, l uintptr, p point) bool {
	s, v := &catViewer.sequence, &catViewer.rating
	if msg == viewerCaptionReady {
		if v.caption.poll() && s.focus && !v.hidden {
			v.redraw(h)
		}
		return true
	}
	if s.review != nil || catViewer.comparison != nil {
		return false
	}
	cw, ch := catViewer.canvas.w, catViewer.canvas.h
	pill := focusPill(cw, ch, s.focus)
	if pill.Right == 0 {
		return false
	}
	click := msg == 0x201 || msg == 0x203
	if (msg == 0x100 && w == 'M') || (click && !v.hidden && pill.contains(p)) {
		if msg != 0x203 && (msg != 0x100 || l&(1<<30) == 0) && !v.sliding && !catViewer.dragging {
			s.focus = !s.focus && !v.changed()
			v.reveal(h)
			v.redraw(h)
		}
		return true
	}
	if !s.focus {
		return false
	}
	if msg == 0x100 && (w >= '0' && w <= '9' || w >= 0x60 && w <= 0x69 || w == 0x26 || w == 0x28 || w == 'V' || w == 'Z' || w == 'S' || w == 'D' || w == 13 || w == 0x2e || w == 8 || w == 'R' || w == 0x24 || w == 0x23 || w == 0xbd || w == 0xbb || w == 0x6b || w == 0x6d || (len(s.paths) < 2 && (w == 0x25 || w == 0x27))) {
		s.focus = false
		v.redraw(h)
	}
	if click && !v.hidden {
		if s.click(h, p) {
			return true
		}
		if v.layout().exit.contains(p) {
			requestViewerExit(h)
			return true
		}
		for _, a := range focusTools(cw, ch) {
			if a.box.contains(p) {
				if msg == 0x201 {
					viewerAction(h, a.action)
				}
				return true
			}
		}
	}
	return false
}
