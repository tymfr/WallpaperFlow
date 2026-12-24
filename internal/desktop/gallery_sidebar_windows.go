package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"
)

const gallerySide = 286

func toggleGallerySidebar(item CatalogItem) error {
	h := gallery.window
	r := windowBounds(h)
	w := r.Right - r.Left
	x := r.Left
	caption := "图片详情"
	if gallery.sidebar {
		w -= gallerySide
	} else {
		w += gallerySide
		work, ok := monitorWork(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2})
		if !ok || w > work.Right-work.Left {
			if latest, found := catalogLookup(item.Path); found {
				item = latest
			}
			return galleryExtra(gInfo, item)
		}
		x = max(work.Left, min(x, work.Right-w))
		caption = "收起详情"
	}
	if ok, _, err := user.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(r.Top), uintptr(w), uintptr(r.Bottom-r.Top), 0x14); ok == 0 {
		return err
	}
	gallery.sidebar = !gallery.sidebar
	btn, _, _ := user.NewProc("GetDlgItem").Call(h, gInfo)
	setText(btn, caption)
	user.NewProc("InvalidateRect").Call(h, 0, 0)
	return nil
}
func paintGallerySidebar(dc uintptr) {
	const x = galleryWidth + 18
	const right = galleryWidth + gallerySide - 16
	box(dc, rect{galleryWidth, 0, galleryWidth + gallerySide, galleryHeight}, bg, bg, 0)
	line := func(y int32, s string, face, fg uintptr) {
		label(dc, rect{x, y, right, y + 28}, s, face, fg, 0x8000)
	}
	line(20, "图片详情", boldFont, ink)
	tile, ok := selectedTile()
	if !ok {
		return
	}
	item := tile.item
	if latest, ok := catalogLookup(item.Path); ok {
		item = latest
	}
	line(60, filepath.Base(item.Path), font, ink)
	line(90, filepath.Dir(item.Path), smallFont, muted)
	line(130, fmt.Sprintf("%d × %d    ·    %.2f MB", item.Width, item.Height, float64(item.Size)/(1<<20)), font, teal)
	value := func(name, val string) string {
		if val == "" {
			val = tr("未记录")
		}
		return tr(name) + "    " + val
	}
	line(167, value("拍摄", item.Captured), smallFont, ink)
	line(197, value("相机", item.Camera), smallFont, ink)
	line(227, value("添加", galleryDisplayDate(item.Added)), smallFont, ink)
	line(257, fmt.Sprintf(tr("播放    %d 次    ·    %s"), item.Plays, galleryDisplayDate(item.LastPlayed)), smallFont, ink)
	line(287, value("主色", item.Dominant), smallFont, ink)
	line(322, value("标签", strings.Join(item.Tags, "、")), smallFont, muted)
	line(352, value("AI", strings.Join(item.AutoTags, "、")), smallFont, muted)
	line(384, photoReview(item.Path).label(), boldFont, ink)
	line(415, fmt.Sprintf(tr("画质    %s    ·    %d / 100"), qualityGrade(item.Quality), item.Quality), boldFont, teal)
	line(445, fmt.Sprintf(tr("推荐    %.0f / 100"), 100*item.Score), boldFont, ink)
	r := rect{x, 486, right, 608}
	gdi.NewProc("SetTextColor").Call(dc, rgb(muted))
	gdi.NewProc("SelectObject").Call(dc, font)
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(galleryRecommendation(item.Recommendation)))), 0xffffffff, uintptr(unsafe.Pointer(&r)), 0x810)
	line(612, "右键图片可复制路径、查看相似图", smallFont, muted)
}
