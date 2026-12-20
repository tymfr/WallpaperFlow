package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

// Every request owns its own buffered result. Superseded decodes never write
// into a new view, even if the user changes screen while a file is loading.
func flowLoad(c *deskPreview, path string, w, h int32, tile bool) {
	if privateMode() {
		*c = deskPreview{}
		return
	}
	if path != c.file || c.w != w || c.h != h {
		var old []byte
		if !tile && !flow.focus && w == c.w && h == c.h && path != "" && flowMotion() {
			old = flowFrame(c)
		}
		*c = deskPreview{file: path, w: w, h: h, old: old}
	}
	if path == "" || c.pixels != nil || c.failed || renderer == nil {
		return
	}
	if c.ready == nil {
		key := path
		if tile {
			if item, ok := catalogLookup(path); ok && item.Thumb != "" {
				key = item.Thumb
			}
		}
		c.ready = originalPreview(key, w, h, !tile)
	}
	select {
	case photo := <-c.ready:
		p := photo.image
		c.ready = nil
		if len(p) != int(w*h*4) {
			c.failed = true
			c.old = nil
			return
		}
		c.protected = photo.protected
		c.tone = flowSample(p)
		c.mist = photo.mist

		c.pixels = p
		if c.old != nil {
			c.since = time.Now()
			c.blend = make([]byte, len(p))
			flowWake()
		}
	default:
		flowWake()
	}
}
func transitionAmount(ms int) int {
	t := float64(min(320, max(0, ms))) / 320
	return int(256 * t * t * (3 - 2*t))
}
func flowFrame(c *deskPreview) []byte {
	if privateMode() {
		return nil
	}
	if len(c.old) == 0 {
		return c.pixels
	}
	if c.pixels == nil {
		return c.old
	}
	span := int(time.Since(c.since) / time.Millisecond)
	if span >= 320 || !flowMotion() {
		c.old = nil
		c.blend = nil
		return c.pixels
	}
	renderMix(c.blend, c.old, c.pixels, transitionAmount(span))
	flowWake()
	return c.blend
}
func flowShade(p []byte, w, h int, tile bool) {
	depth := min(h, 148)
	if tile {
		depth = min(h, 48)
	}
	for y := h - depth; y < h; y++ {
		a := int(232 * math.Pow(float64(y-h+depth)/float64(depth), .57))
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			p[i] = byte((int(p[i])*(255-a) + a*21) / 255)
			p[i+1] = byte((int(p[i+1])*(255-a) + a*10) / 255)
			p[i+2] = byte((int(p[i+2])*(255-a) + a*5) / 255)
		}
	}
}
func flowPhoto(dc uintptr, r rect, c *deskPreview, rad int32, tile bool) {
	p := flowFrame(c)
	if len(p) > 0 {
		flowRound(dc, r, rad, func() {
			flowBlit(dc, r.Left, r.Top, c.w, c.h, p)
			if tile && flow.hot != 0 && childID(flow.hot) >= idFlowTile && childID(flow.hot) < idFlowTile+flowQueueSize && c == &flow.queue[childID(flow.hot)-idFlowTile] {
				rows := min(int32(144), c.h)
				if c.shaded == nil || len(c.old) > 0 {
					c.shaded = append(c.shaded[:0], p[(c.h-rows)*c.w*4:]...)
					flowShade(c.shaded, int(c.w), int(rows), true)
				}
				flowBlit(dc, r.Left, r.Bottom-rows, c.w, rows, c.shaded)
				if len(c.old) > 0 {
					c.shaded = nil
				}
			}
		})
		return
	}
	box(dc, r, 0x182638, 0x233348, rad)
	msg := tr("选择图片目录开始轮换")
	if tile {
		msg = tr("等待壁纸")
		if flowLocked() {
			msg = tr("已锁定")
		}
	}
	if c.file != "" {
		msg = tr("正在读取缩略图")
	} else if done, total, _ := catalogTaskStatus(); total > done {
		msg = tr("正在索引")
	}
	if c.failed {
		msg = tr("无法读取图片")
	}
	if privateMode() {
		msg = tr("安全模式")
	}
	label(dc, r, msg, smallFont, 0xdae8f7, 1|0x8000)
}
func flowRing(dc uintptr, x, y int32, f float64) {
	const n = 32
	pix := make([]byte, n*n*4)
	// Blend onto the photo without painting an opaque control background.
	color := flowAccent()
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			dx, dy := float64(i)-15.5, float64(j)-15.5
			dist := math.Abs(math.Hypot(dx, dy) - 13.5)
			if dist > 1.65 {
				continue
			}
			c := color
			if math.Mod(math.Atan2(dx, -dy)/(2*math.Pi)+1, 1) > f {
				c = 0x5c6c7c
			}
			k := (j*n + i) * 4
			pix[k], pix[k+1], pix[k+2] = byte(c), byte(c>>8), byte(c>>16)
		}
	}
	flowRound(dc, rect{x, y, x + n, y + n}, 16, func() {
		saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
		inner, _, _ := gdi.NewProc("CreateEllipticRgn").Call(uintptr(x+4), uintptr(y+4), uintptr(x+n-4), uintptr(y+n-4))
		gdi.NewProc("ExtSelectClipRgn").Call(dc, inner, 4)
		gdi.NewProc("DeleteObject").Call(inner)
		flowBlit(dc, x, y, n, n, pix)
		gdi.NewProc("RestoreDC").Call(dc, saved)
	})
}
func prepareDashboard() {
	flowCheckHover()
	panels := flowPanels()
	var selected *deskPreview
	for i, r := range panels {
		idx := flowPanelIndex(i)
		c := &desk.previews[i]
		flowLoad(c, wallpaperImage(idx), r.Right-r.Left, r.Bottom-r.Top, false)
		if idx == desk.selected {
			selected = c
		}
	}
	for i := len(panels); i < len(desk.previews); i++ {
		desk.previews[i] = deskPreview{}
	}
	glass.update(selected, time.Now())
	if appearance.Theme == 3 && !flow.focus && selected != nil && len(selected.mist) > 0 && immersiveDark() != darkUI && mainWindow != 0 {
		user.NewProc("PostMessageW").Call(mainWindow, immersiveTheme, 0, 0)
	}
}

// Three columns leave less room on the last monitor beside the favorite
// and focus buttons. Keep all badges aligned within the same row of panels.
func overviewScoreBounds(panel rect) rect {
	x, y := panel.Left+127, panel.Top+15
	if panel.Right-panel.Left < 335 {
		x, y = panel.Left+13, panel.Top+52
	}
	return rect{x, y, x + 105, y + 31}
}

func paintOverview(dc uintptr) {
	panels := flowPanels()
	if flow.focus {
		box(dc, rect{0, 0, panelW, panelH}, 0x080d15, 0x080d15, 0)
	}
	if !glass.visible() && !flow.focus && !appearance.Minimal && !appearance.NoGlow && !privateMode() && !productLowEffects() {
		for j := int32(10); j > 0; j-- {
			c := flowMix(themeColor(bg), flowAccent(), uintptr(2*(11-j)))
			box(dc, flowInset(hero, -j), c, c, 16+j)
		}
	}
	for i, r := range panels {
		c := &desk.previews[i]
		radius := int32(16)
		if flow.focus {
			radius = 0
		}
		flowPhoto(dc, r, c, radius, false)
		if len(panels) > 1 {
			fg := uintptr(0xecf1ff)
			idx := flowPanelIndex(i)
			if idx == desk.selected {
				fg = flowAccent()
			}
			badge := rect{r.Left + 13, r.Top + 15, r.Left + 119, r.Top + 46}
			box(dc, badge, 0x0c192b, 0x314055, 16)
			text := fmt.Sprintf(tr("显示器 %d"), idx+1)
			if idx == desk.selected {
				text = "✓ " + text
			}
			label(dc, badge, text, smallFont, fg, 1)
			drawScoreBadge(dc, flowPath(idx), overviewScoreBounds(r))
		}
	}
	if flow.focus {
		paintImmersive(dc)
		return
	}
	flowPrepare()
	left := hero.Left
	dx := (left - 201) / 2
	state := tr("已暂停")
	if rotating() {
		state = tr("正在轮换")
	}
	if flowLocked() {
		state = tr("已锁定")
	}
	if privateMode() {
		state = tr("安全模式")
	}
	if len(panels) == 1 {
		box(dc, rect{left + 17, 83, left + 128, 116}, 0x102335, 0x334959, 17)
		box(dc, rect{left + 30, 97, left + 37, 104}, flowAccent(), flowAccent(), 4)
		label(dc, rect{left + 43, 83, left + 120, 116}, state, smallFont, white, 1)
		if p := flowPath(desk.selected); p != "" {
			immersiveBadge(dc, p, left+136, 83)
		}
	}
	if !flow.hidden {
		deck := rect{left + 16, 395, hero.Right - 16, 465}
		box(dc, deck, deckColor(), flowMix(deckColor(), 0xfefefe, 55), 25)
		if !productLowEffects() {
			deck = flowInset(deck, 1)
			w, h := deck.Right-deck.Left, deck.Bottom-deck.Top
			p := make([]byte, w*h*4)
			deckSurface(p, deck)
			flowRound(dc, deck, 24, func() { flowBlit(dc, deck.Left, deck.Top, w, h, p) })
		}
		if p := flowPath(desk.selected); p != "" {
			label(dc, rect{left + 37, 400, 431 + dx, 434}, flowCaption(p), desk.title, white, 0x8000)
			dir := albumPlayingName()
			if dir == "" {
				dir = filepath.Base(filepath.Dir(p))
			}
			if desk.selected < len(displays.screens) {
				b := displays.screens[desk.selected].bounds
				label(dc, rect{left + 38, 432, 306 + dx, 457}, dir, smallFont, 0xe1e9f5, 0x8000)
				label(dc, rect{308 + dx, 432, 441 + dx, 457}, fmt.Sprintf("/  %d × %d", b.Right-b.Left, b.Bottom-b.Top), smallFont, 0xe1e9f5, 0x8000)
			}
		}
		timer, remaining := flowProgress()
		caption := tr("下次切换")
		if !rotating() || flowLocked() {
			caption = state
			timer = "—"
			remaining = 0
		}
		label(dc, rect{705, 400, 852, 435}, timer, desk.number, white, 2)
		label(dc, rect{705, 432, 852, 458}, caption, smallFont, 0xe1e9f5, 2)
		flowRing(dc, 868, 414, remaining)
		if remaining > 0 {
			width := int(919 - left - 20)
			studioBar(dc, rect{left + 20, 474, 919, 477}, int((1-remaining)*float64(width)), width, 0x405265, flowAccent())
		}
	}
	label(dc, rect{left + 1, 489, left + 90, 523}, tr("接下来"), boldFont, ink, 0)
	if note := homeNotice(); note != "" {
		label(dc, rect{left + 89, 490, 696, 523}, note, smallFont, glassText(), 0x8000)
		return
	}
	if len(panels) > 1 {
		label(dc, rect{left + 91, 490, 690, 523}, pairCaption(), smallFont, flowInk(), 0x8000)
		return
	}
	if !privateMode() {
		total, curated := catalogStats()
		info := fmt.Sprintf("%s %d   ·   %s %d   ·   %s %d   ·   %s %d", tr("今日已欣赏"), playedToday(time.Now()), tr("图库"), total, tr("收藏"), len(prefs.Favorites), tr("已甄选"), curated)
		label(dc, rect{left + 89, 490, 696, 523}, info, smallFont, glassText(), 0x8000)
	}
}
func homeNotice() string {
	switch {
	case privateMode() && safetyError != nil:
		return tr("未能设置安全壁纸，请勿共享屏幕，正在重试。")
	case privateMode():
		return tr("安全模式 · 已暂停轮换并隐藏预览")
	case loadWarning != "":
		return loadWarning
	case keysProblem != nil:
		return tr("快捷键未启用，请打开高级设置。")
	case flow.hot != 0 && (flowIconOnly(childID(flow.hot)) || appearance.CompactRail):
		return editText(flow.hot)
	case status != "" && !strings.HasPrefix(status, tr("当前壁纸   /   ")) && !strings.HasPrefix(status, desktopLabel()) && status != tr("已暂停，当前壁纸会保留。"):
		return status
	case jobs.worker != nil || jobs.waiting > 0:
		return jobsSummary()
	}
	return ""
}

func flowControlRect(h uintptr) rect {
	r := windowBounds(h)
	user.NewProc("MapWindowPoints").Call(0, mainWindow, uintptr(unsafe.Pointer(&r)), 2)
	return r
}
