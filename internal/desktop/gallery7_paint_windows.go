package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"
)

var galleryQuickActions = []struct {
	id   uintptr
	icon string
}{
	{gFavorite, "\ue734"}, {gApply, "\ue7f4"}, {gInfo, "\ue946"}, {gPhotoStudy, "\ue722"},
}

func galleryQuickRect(b rect, index int) rect {
	if index == 3 {
		if b.Right-b.Left < 154 {
			return rect{}
		}
		return rect{b.Right - 146, b.Top + 9, b.Right - 116, b.Top + 39}
	}
	x, y := b.Right-111+int32(index)*35, b.Top+9
	return rect{x, y, x + 30, y + 30}
}
func (v *galleryView) bounds(i int) rect {
	b := v.grid.boxes[i]
	dy := v.gridTop() - v.grid.offset
	return rect{b.Left + galleryLeft, b.Top + dy, b.Right + galleryLeft, b.Bottom + dy}
}
func (v *galleryView) hit(p point) (int, uintptr) {
	i := v.grid.hit(point{p.X - galleryLeft, p.Y - v.gridTop()})
	if i >= 0 && v.inDesk() && !v.grid.list && p.Y >= v.bounds(i).Bottom-30 {
		return i, gInfo
	}
	if i >= 0 && (i == v.hover || i == gallery.pick) {
		b := v.bounds(i)
		if matchBadge(b).contains(p) && len(gallery.tiles[i].group) == 0 {
			return i, gQuickRating
		}
		for j, a := range galleryQuickActions {
			if galleryQuickRect(b, j).contains(p) {
				return i, a.id
			}
		}
	}
	return i, 0
}

func (v *galleryView) drawTile(dc uintptr, i int, paths *[]string) {
	b := v.bounds(i)
	if b.Bottom <= v.gridTop() || b.Top >= v.gridTop()+v.grid.height {
		return
	}
	t := gallery.tiles[i]
	selected := i == gallery.pick || v.sel.paths[t.item.Path]
	color, edge := uintptr(white), uintptr(0xdce6ea)
	if selected {
		color, edge = flowMix(themeColor(white), themeColor(galleryAccent()), 26), galleryAccent()
	} else if i == v.hover {
		edge = galleryAccent()
	}
	box(dc, b, color, edge, 13)
	pic := rect{b.Left + 3, b.Top + 3, b.Right - 3, b.Bottom - 31}
	if v.grid.list {
		pic.Right = pic.Left + int32(128+v.grid.zoom*20)
		pic.Bottom = b.Bottom - 3
	}
	clip, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(uintptr(pic.Left), uintptr(pic.Top), uintptr(pic.Right+1), uintptr(pic.Bottom+1), 20, 20)
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	gdi.NewProc("ExtSelectClipRgn").Call(dc, clip, 1)
	gdi.NewProc("DeleteObject").Call(clip)
	box(dc, pic, bg, studioLine, 0)
	draw := func(item CatalogItem, r rect) {
		path := item.Thumb
		if path == "" && !item.Broken {
			path = item.Path
		}
		*paths = append(*paths, path)
		if img := v.thumbs.get(path); img != nil {
			if v.grid.waterfall && len(t.group) == 0 {
				drawViewerFit(dc, r, renderSize{img.Rect.Dx(), img.Rect.Dy()}, img.Pix)
			} else {
				drawGalleryImage(dc, img, r)
			}
		} else {
			icon := "\ueb9f"
			if item.Broken {
				icon = "\ue7ba"
			}
			label(dc, r, icon, desk.symbol, muted, 1)
		}
	}
	if len(t.group) == 0 {
		if i == v.hover && flowMotion() && !v.grid.waterfall && !v.grid.list {
			pic = flowInset(pic, -5)
		}
		draw(t.item, pic)
	} else {
		w := (pic.Right - pic.Left) / int32(len(t.group))
		for j, path := range t.group {
			item, ok := catalogLookup(path)
			if !ok {
				item.Path = path
			}
			x := pic.Left + int32(j)*w
			draw(item, rect{x, pic.Top, x + w - 1, pic.Bottom})
		}
	}
	gdi.NewProc("RestoreDC").Call(dc, saved)
	name := filepath.Base(t.item.Path)
	if t.screen >= 0 {
		name = fmt.Sprintf(tr("屏幕 %d  ·  %s"), t.screen+1, name)
	}
	if len(t.group) > 0 {
		name = fmt.Sprintf(tr("历史组 %d   ·   %d 张   ·   整组恢复"), i+1, len(t.group))
	}
	if t.item.Broken {
		name = tr("无法读取 · ") + name
	}
	fav := v.favorites[strings.ToLower(t.item.Path)]
	if fav {
		name = "★ " + name
	}
	if v.sel.paths[t.item.Path] {
		name = "✓ " + name
	}
	fg := uintptr(ink)
	if selected {
		fg = galleryAccent()
		if !darkUI {
			fg = flowMix(themeColor(ink), themeColor(fg), 94)
		}
	}
	if v.grid.list {
		v.listRow(dc, b, t, name, fg)
	} else {
		label(dc, rect{b.Left + 11, b.Bottom - 31, b.Right - 9, b.Bottom - 1}, name, smallFont, fg, 0x8000)
	}
	if i == v.hover || i == gallery.pick {
		if len(t.group) == 0 {
			badge := matchBadge(b)
			box(dc, badge, studioNavy, studioNavy, 14)
			label(dc, badge, galleryMatchText(t.item), smallFont, studioTeal, 1)
		}
		for j, a := range galleryQuickActions {
			r := galleryQuickRect(b, j)
			if r.Right <= r.Left {
				continue
			}
			icon, fill, fg := a.icon, uintptr(0x162532), uintptr(0xf6fcff)
			if a.id == gFavorite && fav {
				icon, fg = "\ue735", 0xffd58a
			}
			if i == v.hover && v.hot == a.id {
				fill, fg = 0x96f9db, 0x0b2530
			}
			box(dc, r, fill, fill, 15)
			label(dc, r, icon, desk.symbol, fg, 1)
		}
	}
}

func paintGallery(hwnd uintptr) {
	v := gallery.view
	if v == nil {
		reviewPaint(hwnd, func(uintptr) {})
		return
	}
	galleryFrame95(hwnd, v.width, v.height, v.paint95)
}
func galleryFrame95(hwnd uintptr, width, height int32, draw func(uintptr)) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 || width <= 0 || height <= 0 {
		return
	}
	bufferedRect(dc, rect{0, 0, width, height}, draw)
}

// Keep client coordinates even for a small update away from the origin.
// The destination DC retains the exact update region and child exclusions.
func bufferedRect(dc uintptr, r rect, draw func(uintptr)) {
	if dc == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	x, y := uintptr(r.Left), uintptr(r.Top)
	w, h := uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		draw(dc)
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, w, h)
	if bmp == 0 {
		draw(dc)
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	if old == 0 {
		draw(dc)
		return
	}
	defer gdi.NewProc("SelectObject").Call(mem, old)
	if x != 0 || y != 0 {
		if ok, _, _ := gdi.NewProc("SetWindowOrgEx").Call(mem, x, y, 0); ok == 0 {
			draw(dc)
			return
		}
	}
	draw(mem)
	if ok, _, _ := gdi.NewProc("BitBlt").Call(dc, x, y, w, h, mem, x, y, 0x00cc0020); ok == 0 {
		draw(dc)
	}
}
func (v *galleryView) paint95(mem uintptr) {
	box(mem, rect{0, 0, v.width, v.height}, white, white, 0)
	right := v.width - v.sideWidth()
	if !v.inDesk() {
		label(mem, rect{324, 14, 353, 49}, "\ue721", desk.symbol, muted, 1)
		tint := flowMix(themeColor(bg), themeColor(galleryAccent()), 12)
		box(mem, rect{0, 58, right, v.height - 43}, tint, tint, 0)

		if right >= 760 {
			label(mem, rect{226, 61, right - 455, 103}, fmt.Sprintf(tr("%d 项"), len(gallery.tiles)), font, readable95(muted, tint), 0x8000)
		}
	}
	if len(gallery.tiles) == 0 {
		y := v.height / 2
		label(mem, rect{0, y - 42, right, y}, "暂无匹配图片", desk.title, ink, 1)
		label(mem, rect{0, y, right, y + 32}, "添加目录或调整上方筛选条件", font, muted, 1)
	}
	var paths []string
	if !privateMode() {
		state, _, _ := gdi.NewProc("SaveDC").Call(mem)
		gdi.NewProc("IntersectClipRect").Call(mem, 0, uintptr(v.gridTop()), uintptr(right), uintptr(v.gridTop()+v.grid.height))
		if len(v.compare) > 0 {
			v.paintCompare(mem, &paths)
		} else {
			start, end := v.grid.visible()
			for i := start; i < min(end, len(gallery.tiles)); i++ {
				v.drawTile(mem, i, &paths)
			}
			v.dragOutline(mem)
		}
		gdi.NewProc("RestoreDC").Call(mem, state)
	}
	if v.thumbs.update(paths) && !v.polling {
		v.polling = true
		user.NewProc("SetTimer").Call(gallery.window, gThumbTimer, 42, 0)
	}
	if gallery.sidebar {
		state, _, _ := gdi.NewProc("SaveDC").Call(mem)
		gdi.NewProc("SetViewportOrgEx").Call(mem, uintptr(right-galleryWidth), 0, 0)
		paintGallerySidebar(mem)
		gdi.NewProc("RestoreDC").Call(mem, state)
	} else if !v.folded {
		box(mem, rect{right, 0, right + 1, v.height}, 0xdce6ea, 0xdce6ea, 0)
		x := right + 18
		label(mem, rect{x, 10, v.width - 148, 51}, v.selectionTitle(), desk.title, ink, 0x8000)
		for _, y := range []int32{121, 316, 483} {
			box(mem, rect{x, y, v.width - 18, y + 1}, 0xdce6ea, 0xdce6ea, 0)
		}
		label(mem, rect{x, 318, v.width - 14, 344}, "标签用逗号分隔", smallFont, muted, 0)
		label(mem, rect{x, v.height - 45, v.width - 14, v.height - 6}, "拖动框选 · Ctrl 多选 · 右键批量操作", smallFont, muted, 0x8000)
	}
}
