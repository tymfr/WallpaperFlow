package desktop

import (
	"math"
	"photo-rotator/internal/art"
	"time"
)

func flowIconOnly(id uintptr) bool {
	switch id {
	case idPrev, idNext, idStart, idPeek, idHomeRate, idHomeExif, idPickStar, idFlowFocus, idFlowLock, idFlowExclude, idFlowDelete, idHomeFullscreen, idFlowTheme, idAppearance, idMini, idHide:
		return true
	}
	return false
}

func deckColor() uintptr { return flowMix(visualPreset().Deck, flowAccent(), 16) }

// Sample the same low-resolution, already blurred wallpaper as the rail.
// Parent and child HWNDs use a common origin, including across screen seams.
func deckSurface(p []byte, r rect) {
	base := deckColor()
	frost := !productLowEffects() && !privateMode() && !appearance.Minimal
	areas := flowPanels()
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			i := 4 * ((y-r.Top)*(r.Right-r.Left) + x - r.Left)
			color := base
			if frost {
				// Nine samples of the same softly blurred image underneath
				// each control. Keep parent and button coordinates aligned.
				for j, area := range areas {
					mist := desk.previews[j].mist
					if len(mist) != glassBytes || x < area.Left || x >= area.Right {
						continue
					}
					u := (x - area.Left) * glassWidth / (area.Right - area.Left)
					v := (y - area.Top) * glassHeight / (area.Bottom - area.Top)
					var b, g, red uintptr
					for _, dy := range []int32{-2, 0, 2} {
						for _, dx := range []int32{-2, 0, 2} {
							k := 4 * (min(int32(glassHeight-1), max(0, v+dy))*glassWidth + min(int32(glassWidth-1), max(0, u+dx)))
							b += uintptr(mist[k])
							g += uintptr(mist[k+1])
							red += uintptr(mist[k+2])
						}
					}
					color = flowMix(base, (red/9)<<16|(g/9)<<8|b/9, 72)
					break
				}
			}
			p[i], p[i+1], p[i+2] = byte(color), byte(color>>8), byte(color>>16)
		}
	}
}

// The native buttons share the pixels beneath them. This keeps the playback
// controls keyboard accessible without a rectangular background over the photo.
func flowTransport(d drawItem) {
	id := uintptr(d.ID)
	r := flowControlRect(d.Window)
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if w <= 0 || h <= 0 || w*h > 10000 {
		return
	}
	accent := flowAccent()
	var p []byte
	overlay := flow.focus || id == idFlowFocus || id == idPickStar || id == idHomeRate || id == idHomeExif
	if !overlay {
		p = make([]byte, w*h*4)
		deckSurface(p, r)
	} else {
		p = homeOverlay(r)
	}
	hot := flowHot(d)
	fill, fg := uintptr(0x0b1c30), uintptr(0xf4f7ff)
	radius := float64(min(w, h))/2 - 1
	opacity := 0
	if overlay {
		opacity = 185
	}
	if hot {
		opacity = 225
		fg = accent
		if flow.hot == d.Window && time.Since(flow.hover) < 120*time.Millisecond && flowMotion() {
			opacity = opacity * int(time.Since(flow.hover)/time.Millisecond) / 120
			flowWakeButton(d.Window)
		}
	}
	if id == idStart {
		opacity = 255
		fg = 0x081825
		fill = accent
		if hot {
			fill = flowMix(fill, 0xfaffff, 65)
		}
	}
	if d.State&4 != 0 {
		fg = 0x82909f
	}
	if d.State&1 != 0 {
		radius -= 2
	}
	if flow.focus && !hot {
		fade := flowFocusFade()
		if fade < 255 {
			opacity = opacity * fade / 255
			if fade > 0 {
				flowWakeButton(d.Window)
			}
		}
		if fade == 0 {
			flowBlit(d.DC, 0, 0, int32(w), int32(h), p)
			return
		}
	}
	if id == idFlowExclude && hot && d.State&4 == 0 {
		fg = 0xffcb82
	}
	icon := 0
	switch id {
	case idPrev:
		icon = art.Previous
	case idStart:
		icon = art.Play
		if rotating() {
			icon = art.Pause
		}
	case idNext:
		icon = art.Next
	case idPeek:
		icon = art.Preview
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := 4 * (y*w + x)
			dx, dy := float64(x)-float64(w-1)/2, float64(y)-float64(h-1)/2
			dist := math.Hypot(max(0, math.Abs(dx)-float64(max(0, w-h))/2), dy)
			a := uintptr(min(255, max(0, float64(opacity)*min(1, radius+.5-dist))))
			base := uintptr(p[i]) | uintptr(p[i+1])<<8 | uintptr(p[i+2])<<16
			color := flowMix(base, fill, a)
			// Draw the exclusion mark independently of the installed symbol font.
			if id == idFlowExclude {
				ring := 1.3 - math.Abs(dist-7.5)
				slash := math.Min(7.5-dist, 1.25-math.Abs(dx-dy)/math.Sqrt2)
				coverage := min(1., max(0., max(ring, slash)))
				color = flowMix(color, fg, uintptr(255*coverage))
			}
			if icon != 0 && math.Abs(dx) < 14 && math.Abs(dy) < 12 {
				var coverage uintptr
				for sx := range 3 {
					for sy := range 3 {
						if art.PlayerGlyph(icon, dx+float64(sx-1)/3, dy+float64(sy-1)/3) {
							coverage++
						}
					}
				}
				color = flowMix(color, fg, coverage*255/9)
			}
			p[i], p[i+1], p[i+2] = byte(color), byte(color>>8), byte(color>>16)
		}
	}
	flowBlit(d.DC, 0, 0, int32(w), int32(h), p)
	if icon != 0 || id == idFlowExclude {
		return
	}
	glyph := "\ue72e"
	face := desk.symbol
	switch id {
	case idHomeRate:
		glyph, face = iqText("评分", "Rate"), smallFont
	case idHomeExif:
		glyph, face = iqText("参数", "EXIF"), smallFont
	case idPickStar:
		glyph = "\ueb51"
		if path := flowPath(desk.selected); path != "" && pathIndex(prefs.Favorites, path) >= 0 {
			glyph = "\ueb52"
			fg = 0xff8cae
		}
		if time.Since(flow.pulse) < 240*time.Millisecond && flowMotion() {
			if time.Since(flow.pulse) < 150*time.Millisecond {
				glyph = "♥"
				face = desk.title
			}
			flowWakeButton(d.Window)
		}
	case idFlowFocus:
		glyph = "\ue7b3"
		if flow.focus {
			glyph = "\ue73f"
		}
	case idFlowDelete:
		glyph = "\ue74d"
		if d.State&4 == 0 {
			fg = 0xffaaa6
		}
	case idFlowLock:
		if !flowLocked() {
			glyph = "\ue785"
		} else {
			fg = accent
		}
	}
	label(d.DC, d.Bounds, glyph, face, fg, 1)
}
func drawFlowButton(d drawItem) bool {
	id, dc, r := uintptr(d.ID), d.DC, d.Bounds
	hot := flowHot(d)
	if d.State&0x210 == 0x10 && (id >= idRotationHub && id <= idCullHub || flowIconOnly(id) || id >= idFlowAdd && id < idFlowTile+flowQueueSize || id >= idDeskScreen && id < idDeskScreen+3) {
		defer flowFocusRing(dc, r)
	}
	switch {
	case id == idHomeMode:
		glassButtonBase(d, bg)
		if hot || d.State&0x210 == 0x10 {
			box(dc, r, flowWash(), glassLine(), 15)
		}
		homeHeader(dc)
	case id >= idBrief20 && id <= idBriefTaste20:
		drawBriefLink20(d)
	case id == idAskLibrary:
		glassButtonBase(d, bg)
		edge := glassLine()
		if hot {
			edge = flowInk()
		}
		fill := glassSurface(d, white, 155)
		if hot && appearance.Preset >= polarPro95 {
			fill = hoverSurface95(d, fill, glassSurface(d, flowWash(), 182))
		}
		box(dc, r, fill, edge, 19)
		if r.Right < 104 {
			label(dc, r, "\ue721", desk.symbol, flowInk(), 1)
			if d.State&0x210 == 0x10 {
				flowFocusRing(dc, r)
			}
			break
		}
		label(dc, rect{7, 0, 41, r.Bottom}, "\ue721", desk.symbol, flowInk(), 1)
		hint := "搜索照片或描述画面"
		if r.Right < 212 {
			hint = "搜索照片"
		}
		end := r.Right - 10
		if r.Right >= 165 {
			end = r.Right - 46
			label(dc, rect{r.Right - 44, 0, r.Right - 7, r.Bottom}, "\ue72a", desk.symbol, flowInk(), 1)
		}
		label(dc, rect{40, 0, end, r.Bottom}, tr(hint), smallFont, readable95(glassText(), fill), 0x8000)
		if d.State&0x210 == 0x10 {
			flowFocusRing(dc, r)
		}
	case id == idRotationSource || id == idSourceAction:
		drawSourceButton(d)
	case id == idJournalCover:
		glassButtonBase(d, bg)
		fill := flowWash()
		if hot {
			fill = flowMix(fill, flowAccent(), 85)
		}
		box(dc, r, fill, fill, 12)
		label(dc, r, editText(d.Window)+"  ›", smallFont, flowInk(), 1)
	case id >= idFlowTile && id < idFlowTile+flowQueueSize:
		idx := int(id - idFlowTile)
		path := flow.labels[idx]
		if privateMode() {
			path = ""
		}
		c := &flow.queue[idx]
		flowLoad(c, path, r.Right, r.Bottom, true)
		glassButtonBase(d, bg)
		if !hot || !immersiveHover(dc, r, c, flow.hover, d.Window) {
			flowPhoto(dc, r, c, 11, true)
		}
		if hot && path != "" && !c.failed && len(c.pixels) > 0 {
			label(dc, rect{9, r.Bottom - 29, r.Right - 9, r.Bottom - 3}, flowCaption(path), smallFont, white, 0x8000)
		}
		if hot && path != "" {
			box(dc, rect{7, 7, 33, 33}, flowAccent(), flowAccent(), 13)
			if r.Right >= 119 {
				drawScoreBadge(dc, path, rect{r.Right - 84, 6, r.Right - 5, 33})
			}
			label(dc, rect{7, 7, 33, 33}, "\ue768", desk.symbol, 0x0a1c2c, 1)
		}
	case id == idFlowPair || id >= idDeskScreen && id < idDeskScreen+3 || id == idPrevScreen || id == idMoreScreen:
		selected := id == idFlowPair && flow.pair || !flow.pair && id == idDeskScreen+uintptr(desk.selected-desk.offset)
		rPhoto := flowControlRect(d.Window)
		flowBlit(dc, 0, 0, r.Right, r.Bottom, homeOverlay(rPhoto))
		fill, fg, edge := uintptr(0x142535), uintptr(0xf5fbff), uintptr(0x395367)
		if selected || hot {
			fill = flowAccent()
			fg = 0x0c192b
			edge = fill
		}
		box(dc, r, fill, edge, 19)
		if id >= idDeskScreen && id < idDeskScreen+3 {
			label(dc, rect{4, 0, 32, r.Bottom}, "\ue7f4", desk.symbol, fg, 1)
			r.Left += 26
		}
		label(dc, r, editText(d.Window), smallFont, fg, 1)
	case id == idAppearance:
		glassButtonBase(d, bg)
		if hot {
			box(dc, r, flowWash(), flowWash(), 9)
		}
		for i, c := range []uintptr{flowAccent(), 0xf9b97a, 0x8d8fea, 0x6ed7b8} {
			x, y := int32(10+i%2*11), int32(9+i/2*11)
			box(dc, rect{x, y, x + 9, y + 9}, c, flowMix(c, glassText(), 35), 5)
		}
	case id == idHomeFullscreen:
		glassButtonBase(d, bg)
		fg := flowInk()
		if hot {
			box(dc, r, flowWash(), fg, 15)
		}
		icon := r
		icon.Right = 40
		label(dc, icon, "\ue740", desk.symbol, fg, 1)
		if r.Right > 40 {
			r.Left = 38
			label(dc, r, tr("全屏 F11"), smallFont, fg, 1)
		}
	case id == idMini || id == idHide || id == idFlowTheme:
		glyph := "\ue706"
		if !darkUI {
			glyph = "\ue708"
		}
		if id == idMini {
			glyph = "\uee49"
		}
		if id == idHide {
			glyph = "\ue74b"
		}
		glassButtonBase(d, bg)
		if hot {
			box(dc, r, flowWash(), flowWash(), 9)
		}
		label(dc, r, glyph, desk.symbol, ink, 1)
	case flowIconOnly(id):
		flowTransport(d)
	case id >= idRotationHub && id <= idCullHub:
		glassButtonBase(d, bg)
		tint := flowInk()
		fill := glassSurface(d, flowWash(), 108)
		edge := glassLine()
		if hot {
			edge = tint
			fill = hoverSurface95(d, fill, glassSurface(d, flowWash(), 218))
		}
		tint = readable95(tint, fill)
		box(dc, r, fill, edge, 18)
		ico := r
		ico.Left += 6
		ico.Right = ico.Left + 25
		label(dc, ico, homeShortcuts[id-idRotationHub].icon, desk.symbol, tint, 1)
		r.Left += 29
		r.Right -= 5
		label(dc, r, editText(d.Window), smallFont, tint, 1|0x8000)
	case id == idPairSettings || id == idPairNext || id == idFlowAdd || id == idFlowLibrary || id == idPrevScreen || id == idMoreScreen || id == idDisplaySettings || id == idOptions || id == idMedia || id == idSpaces || id == idAdvanced || id == idSafe:
		glassButtonBase(d, bg)
		fill, edge, fg := uintptr(bg), glassLine(), glassText()
		s := editText(d.Window)
		if id == idPairSettings {
			s += "  ⌄"
		}
		if id == idFlowAdd {
			s = "＋ " + s
			fg = flowInk()
			fill = flowWash()
			edge = glassLine()
		}
		if id == idFlowLibrary {
			s += "  ›"
			edge = bg
		}
		if id == idSafe {
			fg = flowInk()
			fill = flowWash()
			edge = fill
		}
		if hot {
			fill = flowWash()
			edge = flowInk()
			fg = edge
		}
		if hot || id == idSafe || id == idFlowAdd {
			weight := uintptr(160)
			if hot || id == idSafe {
				weight = 204
			}
			shade := glassSurface(d, fill, weight)
			if hot && appearance.Preset >= polarPro95 {
				shade = hoverSurface95(d, glassSurface(d, white, 122), shade)
			}
			box(dc, r, shade, edge, 18)
			fg = readable95(fg, shade)
		}
		label(dc, r, s, smallFont, fg, 1)
	default:
		return false
	}
	return true
}
