package desktop

import (
	"fmt"
	"path/filepath"
	"photo-rotator/internal/photolab"
	"runtime"
	"strings"
	"time"
)

// A private mailbox per photo prevents a late result from replacing a newer
// panel after a rapid wheel gesture. The worker never reads live controls.
type viewerInfo struct {
	item   CatalogItem
	result <-chan viewerFacts
	cancel chan struct{}
	from   time.Time
	facts  viewerFacts
}
type viewerFacts struct {
	similar                  int
	composition, light, tone string
	colors                   []photolab.Swatch
}

func (d *viewerDeck) hideInfo() {
	if d.info != nil {
		close(d.info.cancel)
		d.info = nil
	}
}

func (d *viewerDeck) showInfo() {
	d.hideInfo()
	path := catViewer.rating.path
	if path == "" || !vaultGalleryAllowed() || catViewer.sequence.review != nil || viewerPending(path) || !catViewer.sequence.allowed(path) {
		return
	}
	it := viewerItem(path)
	pipe := make(chan viewerFacts, 1)
	cancel := make(chan struct{})
	d.info = &viewerInfo{item: it, result: pipe, cancel: cancel, from: time.Now()}
	go func() {
		var facts viewerFacts
		defer func() { pipe <- facts }()
		select {
		case studioDecoder <- struct{}{}:
			defer func() { <-studioDecoder }()
		case <-cancel:
			return
		}
		if vaultHidden(path) || viewerPending(path) || !privacyLocalPath(path) {
			return
		}
		if c := catalogLive.Load(); c != nil {
			group := it.SimilarTo
			if group == "" {
				group = path
			}
			c.mu.RLock()
			for _, r := range c.rows {
				select {
				case <-cancel:
					c.mu.RUnlock()
					return
				default:
				}
				if r.Path != path && (r.SimilarTo == group || r.Path == group) && !r.Broken && !vaultHidden(r.Path) && !sensitivePending(r.Digest) {
					facts.similar++
				}
			}
			c.mu.RUnlock()
		}
		source := it.Thumb
		if source == "" {
			source = path
		}
		if vaultHidden(source) || !privacyLocalPath(source) {
			return
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		token, e := initGraphics()
		if e != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		if thumb, _, _, _ := catThumbnail(source); thumb != nil {
			vision := photolab.Analyze(thumb)
			facts.composition, facts.light, facts.tone = vision.Composition, vision.Light, vision.Tone
			facts.colors = vision.Palette
		}
	}()
}

func (i *viewerInfo) poll() {
	select {
	case i.facts = <-i.result:
		i.result = nil
	default:
	}
}

func (i *viewerInfo) bounds() rect {
	v := catViewer.canvas
	w := min(int32(385), max(int32(260), v.w/3), v.w-24)
	x := v.w - w - 12
	if age := time.Since(i.from); age < 160*time.Millisecond && flowMotion() {
		x += int32(54 * (160*time.Millisecond - age) / (160 * time.Millisecond))
	}
	return rect{x, 12, x + w, v.h - 12}
}

func (i *viewerInfo) event(h uintptr, msg uint32, w, l uintptr, p point) bool {
	switch msg {
	case viewerCaptionReady:
		if catViewer.rating.caption.poll() {
			catViewer.rating.redraw(h)
		}
		return true
	case 0x100:
		switch w {
		case 'I', 27:
			if l&(1<<30) == 0 {
				catViewer.deck.command(h, 'I')
			}
			return true
		case vkFullscreen, 0x25, 0x27, 0x21, 0x22, 'N', 'G':
			return false
		}
		// Never operate covered rating/file controls while reading metadata.
		return true
	case 0x201, 0x203:
		if msg == 0x201 && (!i.bounds().contains(p) || p.Y < 72) {
			catViewer.deck.command(h, 'I')
		}
		return true
	case 0x200, 0x202:
		return true
	}
	return false
}

func (i *viewerInfo) paint(dc uintptr) {
	r := &catViewer.rating
	if !vaultGalleryAllowed() || i.item.Path != r.path || viewerPending(r.path) || vaultHidden(r.path) {
		return
	}
	b := i.bounds()
	box(dc, b, 0x0d1a29, 0x3b546a, 23)
	title := rect{b.Left + 18, b.Top + 4, b.Right - 54, b.Top + 52}
	label(dc, title, iqText("照片信息   /   I", "Photo info   /   I"), headingFont, 0x83eed6, 0x8000)
	label(dc, rect{b.Right - 57, b.Top + 4, b.Right - 5, b.Top + 51}, "×", headingFont, 0xe7efff, 1)
	const valueInk = 0xf0f6ff
	text := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		if s == "" {
			return "—"
		}
		return s
	}
	item, f := i.item, i.facts
	name := filepath.Base(r.path)
	origin := filepath.Dir(r.path)
	last := iqText("尚未展示", "Never")
	if item.LastPlayed > 0 {
		last = time.Unix(item.LastPlayed, 0).Format("2006-01-02 15:04")
	}
	score, mine := "", ""
	if r.ready {
		if r.source.AI {
			score = fmt.Sprint(r.source.Original)
		}
		if saved, ok := personalRating(r.source.Digest); ok {
			mine = fmt.Sprint(saved.Score)
		}
	}
	size := ""
	v := catViewer.canvas
	if catViewer.loading == nil {
		size = fmt.Sprintf("%d × %d", v.imageW, v.imageH)
	} else if item.Width > 0 {
		size = fmt.Sprintf("%d × %d", item.Width, item.Height)
	}
	if item.Size > 0 {
		size += fmt.Sprintf("  ·  %.1f MB", float64(item.Size)/(1<<20))
	}
	cam := r.caption.camera
	if cam == "" {
		cam = item.Camera
	}
	captured := r.caption.captured
	if captured == "" {
		captured = item.Captured
	}
	rows := [][2]string{
		{iqText("文件", "File"), name},
		{iqText("来源目录", "Folder"), origin},
		{iqText("尺寸", "Size"), size},
		{iqText("AI / 我的", "AI / Me"), text(score) + "    /    " + text(mine)},
		{iqText("器材", "Gear"), cam},
		{iqText("拍摄参数", "EXIF"), r.caption.settings},
		{iqText("拍摄日期", "Captured"), captured},
		{iqText("构图估计", "Framing*"), tr(f.composition)},
		{iqText("光线估计", "Light*"), tr(f.light)},
		{iqText("色彩估计", "Color*"), tr(f.tone)},
		{iqText("近似图片", "Similar"), fmt.Sprint(f.similar)},
		{iqText("展示次数", "Plays"), fmt.Sprint(item.Plays)},
		{iqText("最近展示", "Last seen"), last},
	}
	if i.result != nil {
		rows[10][1] = "…"
	}
	y := b.Top + 54
	step := min(int32(43), (b.Bottom-y-34)/int32(len(rows)))
	if step < 17 {
		step = 17
	}
	for j, row := range rows {
		if y+step > b.Bottom-6 {
			break
		}
		if j%2 == 0 {
			box(dc, rect{b.Left + 9, y, b.Right - 9, y + step}, 0x14263a, 0x14263a, 8)
		}
		label(dc, rect{b.Left + 18, y, b.Left + 101, y + step}, row[0], smallFont, 0x9cb4c9, 0x8000)
		flags := uintptr(0x8000)
		if j == 1 {
			flags = 0x4000
		}
		label(dc, rect{b.Left + 104, y, b.Right - 16, y + step}, text(row[1]), smallFont, valueInk, flags)
		y += step
	}
	if len(f.colors) > 0 && y+28 < b.Bottom {
		x := b.Left + 17
		step := (b.Right - x - 16) / int32(len(f.colors))
		for _, color := range f.colors {
			c := uintptr(color.R)<<16 | uintptr(color.G)<<8 | uintptr(color.B)
			box(dc, rect{x, y + 9, x + step - 3, y + 24}, c, c, 7)
			x += step
		}
	}
	delay := uintptr(115)
	if time.Since(i.from) < 160*time.Millisecond && flowMotion() {
		delay = 24
	} else if i.result == nil {
		return
	}
	user.NewProc("SetTimer").Call(catViewer.window, viewerPanelTimer, delay, 0)
}
