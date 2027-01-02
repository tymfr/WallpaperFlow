package desktop

import "fmt"

const (
	gDeskExtras = 31310 + iota
	gDeskAdd
	gDeskBasket
	gDeskStar
)

func (v *galleryView) inDesk() bool {
	return v != nil && gallery.view == v && photoUI.pages[gallery.window] != nil
}
func (v *galleryView) gridTop() int32 {
	if v.inDesk() {
		return 61
	}
	return galleryTop
}
func (v *galleryView) layoutWorkBar(right int32) {
	for _, id := range []uintptr{gManageLibrary, gTimeline, gZoomOut, gZoomIn, gRefresh, gHelp, gCompare, gPrev95, gNext95, gNew95, gClose95, gTabs95, gDetach95, gCompare95} {
		deskShow(galleryChild(id), false)
	}
	for i := range visibleTabs95 {
		deskShow(galleryChild(gTab95+uintptr(i)), false)
	}
	v.browser.slots = 1
	v.updateTabs95()
	for i, t := range []string{"更多  ▾", "添加文件夹", "加入临时篮", "收藏"} {
		id := gDeskExtras + uintptr(i)
		if galleryChild(id) == 0 {
			formControl(gallery.window, "BUTTON", tr(t), 0x1000b, 0, 0, 1, 1, id)
		}
	}
	move := func(id uintptr, x, w int32) { settingMove(galleryChild(id), x, 13, w, 34) }
	compact := right < 850
	move(gDeskExtras, right-89, 77)
	move(gMode, right-207, 116)
	move(gDeskAdd, right-325, 116)
	move(gWorkBench, right-410, 82)
	if compact {
		move(gWorkBench, right-174, 82)
	}
	settingMove(gallery.filter, 18, 16, 136, 300)
	settingMove(gallery.sort, 162, 16, 135, 300)
	settingMove(gallery.query, 308, 15, max(64, right-730), 29)
	if compact {
		settingMove(gallery.query, 308, 15, max(64, right-495), 29)
	}
	move(gBatch85, 14, 140)
	move(gDeskBasket, 160, 120)
	move(gDeskStar, 284, 80)
	settingMove(gallery.progress, 18, v.height-33, max(1, right-270), 24)
	v.barWidth = right
	v.barCount = -1
	v.workSelection()
}
func (v *galleryView) workSelection() {
	n := len(v.sel.paths)
	if len(v.compare) > 0 {
		n = 0
	}
	if v.barWidth == 0 || v.barCount == n {
		return
	}
	v.barCount = n
	bulk := n > 0
	wide := v.barWidth >= 850
	deskShow(gallery.filter, !bulk)
	deskShow(gallery.sort, !bulk && v.barWidth >= 560)
	deskShow(gallery.query, !bulk && v.barWidth >= 560)
	deskShow(galleryChild(gMode), wide)
	deskShow(galleryChild(gDeskAdd), wide)
	deskShow(galleryChild(gBatch85), bulk)
	deskShow(galleryChild(gDeskBasket), bulk && v.barWidth >= 480)
	deskShow(galleryChild(gDeskStar), bulk && v.barWidth >= 560)
	if bulk {
		setText(galleryChild(gBatch85), fmt.Sprintf(iqText("已选 %d 张   ▾", "Selected %d   ▾"), n))
	}
}
func (v *galleryView) workExtras() error {
	ids := []uintptr{gImport, gRefresh, gHelp, gTimeline, gMode, gCompare, gCompare95, gBasket, gManageLibrary, gTabs95, gNew95, gClose95, gDetach95}
	names := []string{"添加文件夹", "重新扫描", "筛选说明", "时间轴", editText(galleryChild(gMode)), "多图对比", "跨页对比", "临时篮", "图库管理", "所有标签页和快捷键", "新标签页", "关闭标签页", "独立窗口"}
	n := pickMenu(gallery.window, names)
	if n < 1 || n > len(ids) || gallery.view != v {
		return nil
	}
	return galleryAction(ids[n-1])
}
