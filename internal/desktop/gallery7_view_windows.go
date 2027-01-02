package desktop

import (
	"fmt"
	"unsafe"
)

const (
	gZoomOut = 780 + iota
	gZoomIn
	gMode
	gScroll
	gImport
	gBack
	gThumbTimer
	gCompare
	gQuickRating
	gWorkBench
	gBasket
	gAddBasket
	gManageLibrary
)
const (
	galleryTop  = 153
	galleryLeft = 18
)

func init() {
	for zh, en := range map[string]string{
		"切换到网格": "Use grid", "切换到瀑布流": "Waterfall",
		"已选 %d 张": "%d selected", "收藏所选": "Save selected", "%d 项": "%d items",
		"图片操作": "Photo actions", "标签用逗号分隔": "Comma-separated tags",
		"Ctrl 多选   ·   Shift 连选   ·   右键更多": "Ctrl to select  ·  Shift for range",
		"暂无匹配图片": "No matching photos", "添加目录或调整上方筛选条件": "Add a folder or adjust your filters",
		"Ctrl + 滚轮缩放    ·    方向键浏览    ·    Enter 全屏":           "Ctrl + wheel to zoom   ·   Arrows to browse   ·   Enter for fullscreen",
		"F 收藏    ·    W 设为壁纸    ·    I 详情    ·    Ctrl + A 全选": "F favorite   ·   W apply   ·   I details   ·   Ctrl + A select all",
	} {
		english[zh] = en
	}
}

type galleryView struct {
	locations                  map[uintptr]workLocation
	browser                    browser95
	browserTips                buttonTips
	folded                     bool
	barWidth                   int32
	barCount                   int
	lastWorkPath               string
	batchCount                 int
	scope                      galleryScope
	drag                       galleryDrag
	grid                       galleryGrid
	sel                        gallerySelection
	thumbs                     *galleryThumbs
	favorites                  map[string]bool
	width, height              int32
	scroll, importButton, back uintptr
	actions                    []uintptr
	hover                      int
	hot                        uintptr
	wheel                      int32
	polling                    bool
	compare                    []int
}

func setupGallery(h uintptr) {
	v := &galleryView{thumbs: newGalleryThumbs(), hover: -1}
	gallery.view = v
	gallery.filter = formCombo(h, 18, 19, 145, append(galleryFilters, "当前相册", iqText("临时篮", "Basket"), iqText("尚无标签", "Untagged")), gFilter)
	gallery.sort = formCombo(h, 173, 19, 145, gallerySort, gOrder)
	gallery.query = formControl(h, "EDIT", "", 0x810080, 328, 19, 200, 28, gSearch)
	cue := func(ctrl uintptr, text string) {
		user.NewProc("SendMessageW").Call(ctrl, 0x1501, 0, uintptr(unsafe.Pointer(wide(tr(text)))))
	}
	cue(gallery.query, "搜索名称、标签或 size>2MB")
	btn := func(id uintptr, text string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", text, 0x1000b, x, y, w, 34, id)
	}
	btn(gManageLibrary, iqText("图库管理 ▾", "Manage ▾"), 18, 65, 108)
	btn(gWorkBench, iqText("筛选 ▾", "Filters ▾"), 134, 65, 82)
	v.setupBrowser95(btn)
	btn(gTimeline, "时间轴", 0, 65, 94)
	btn(gTileSize, "中图", 0, 0, 96)
	btn(gCompare, "多图对比", 0, 65, 112)
	btn(gHelp, "筛选说明", 0, 15, 96)
	btn(gRefresh, "重新扫描", 0, 15, 100)
	btn(gMode, "切换到瀑布流", 0, 65, 122)
	btn(gZoomOut, "−", 0, 65, 40)
	btn(gZoomIn, "＋", 0, 65, 40)
	btn(gSide85, iqText("收起侧栏", "Hide panel"), 0, 0, 114)
	deskShow(btn(gBatch85, "", 0, 0, 138), false)
	gallery.progress = formControl(h, "STATIC", "", 0x4080, 0, 0, 300, 24, 0)
	send(gallery.progress, 0x30, smallFont, 0)
	// Keep the old page summary available to automation clients.
	gallery.pageLabel = formControl(h, "STATIC", "", 1, 0, 0, 1, 1, 0)
	deskShow(gallery.pageLabel, false)
	v.scroll = formControl(h, "SCROLLBAR", "", 1, 0, 0, 14, 300, gScroll)
	v.importButton = btn(gImport, "＋ 添加文件夹", 0, 0, 156)
	v.back = btn(gBack, "返回", 0, 14, 88)
	deskShow(v.back, false)

	gallery.title = formControl(h, "STATIC", "", 0x4080, 0, 66, 250, 25, 0)
	send(gallery.title, 0x30, boldFont, 0)
	gallery.desc = formControl(h, "STATIC", "", 0x4080, 0, 94, 250, 22, 0)
	send(gallery.desc, 0x30, smallFont, 0)
	gallery.target = formCombo(h, 0, 138, 250, []string{"屏幕 1"}, gTarget)
	gallery.tags = formControl(h, "EDIT", "", 0x810080, 0, 360, 250, 28, 0)
	cue(gallery.tags, "标签用逗号分隔")
	v.actions = []uintptr{gallery.title, gallery.desc, gallery.target, gallery.tags, btn(gBasket, iqText("临时篮 ▾", "Basket ▾"), 0, 14, 124)}
	for _, spec := range []struct {
		id   uintptr
		name string
	}{
		{gView, "全屏查看"}, {gInfo, "图片详情"},
		{gApply, "设为壁纸"}, {gFavorite, "收藏"},
		{gChange, "只换此屏"}, {gLock, "锁定此屏"},
		{gTag, "保存标签"}, {gExclude, "不再显示"},
		{gSafe, "设为安全壁纸"}, {gLocate, "打开图片位置"},
		{gAI, "本地 AI"}, {gAlbums, "加入相册…"},
		{gQuickPicks, iqText("快速选片  K", "Quick picks  K")}, {gPhotoStudy, "摄影解析  P"},
	} {
		b := btn(spec.id, spec.name, 0, 0, 121)
		send(b, 0x30, smallFont, 0)
		v.actions = append(v.actions, b)
	}
	gallery.window = h
	v.browserTips = newButtonTips()
	for id := uintptr(gPrev95); id <= gDetach95; id++ {
		v.browserTips.update(galleryChild(id))
	}
	v.resize()
	galleryReload(true)
}

func galleryChild(id uintptr) uintptr {
	h, _, _ := user.NewProc("GetDlgItem").Call(gallery.window, id)
	return h
}
func (v *galleryView) resize() {
	var client rect
	user.NewProc("GetClientRect").Call(gallery.window, uintptr(unsafe.Pointer(&client)))
	v.width, v.height = client.Right, client.Bottom
	right := v.width - v.sideWidth()
	move := func(h uintptr, x, y, w, height int32) {
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), uintptr(max(1, w)), uintptr(max(1, height)), 0x14)
	}
	move(gallery.query, 354, 18, right-576, 28)
	move(galleryChild(gHelp), right-212, 15, 94, 34)
	move(galleryChild(gRefresh), right-110, 15, 94, 34)
	move(galleryChild(gTimeline), right-453, 65, 90, 34)
	move(galleryChild(gTileSize), right-110, v.height-39, 94, 34)
	move(galleryChild(gCompare), right-355, 65, 112, 34)
	move(galleryChild(gMode), right-233, 65, 121, 34)
	move(galleryChild(gZoomOut), right-102, 65, 38, 34)
	move(galleryChild(gZoomIn), right-54, 65, 38, 34)
	if !v.inDesk() {
		v.resizeBrowser95(right, move)
	}
	move(galleryChild(gSide85), right-232, v.height-39, 114, 34)
	move(galleryChild(gBatch85), right-378, v.height-39, 138, 34)
	move(gallery.progress, 18, v.height-32, right-403, 22)
	move(v.importButton, (right-156)/2, v.height/2+50, 156, 34)
	move(v.scroll, right-16, v.gridTop(), 16, v.height-v.gridTop()-43)
	move(v.back, v.width-104, 14, 88, 34)
	move(galleryChild(gBasket), v.width-142, 14, 124, 34)
	x := right + 18
	move(gallery.title, x, 62, 250, 26)
	move(gallery.desc, x, 90, 250, 22)
	move(gallery.target, x, 133, 250, 300)
	move(gallery.tags, x, 347, 250, 28)
	pair := func(a, b uintptr, y int32) {
		move(galleryChild(a), x, y, 121, 36)
		move(galleryChild(b), x+129, y, 121, 36)
	}
	pair(gApply, gFavorite, 170)
	pair(gChange, gLock, 216)
	pair(gView, gInfo, 262)
	pair(gTag, gExclude, 384)
	pair(gSafe, gLocate, 430)
	pair(gAI, gAlbums, 503)
	pair(gQuickPicks, gPhotoStudy, 549)
	if v.inDesk() {
		v.layoutWorkBar(right)
	}
	anchor, delta := v.grid.anchor()
	v.layout(anchor, delta)
}
func (v *galleryView) layout(anchor int, delta int32) {
	v.grid.layout(gallery.tiles, v.width-v.sideWidth()-48, v.height-v.gridTop()-43, anchor, delta)
	v.scrollTo(v.grid.offset)
	deskShow(v.importButton, len(gallery.tiles) == 0)
}

type galleryScrollInfo struct {
	size, mask      uint32
	low, high       int32
	page            uint32
	position, track int32
}

func (v *galleryView) scrollTo(y int32) {
	v.grid.scroll(y)
	v.hover, v.hot = -1, 0
	s := galleryScrollInfo{mask: 7, high: v.grid.limit + v.grid.height - 1, page: uint32(v.grid.height), position: v.grid.offset}
	s.size = uint32(unsafe.Sizeof(s))
	deskShow(v.scroll, v.grid.limit > 0)
	user.NewProc("SetScrollInfo").Call(v.scroll, 2, uintptr(unsafe.Pointer(&s)), 1)
	v.redraw()
}
func (v *galleryView) redraw() {
	if gallery.window != 0 {
		v.batchLabel()
	}
	user.NewProc("InvalidateRect").Call(gallery.window, 0, 0)
}
func (v *galleryView) scrollBar(code uintptr) {
	y := v.grid.offset
	switch code {
	case 0:
		y -= 50
	case 1:
		y += 50
	case 2:
		y -= v.grid.height
	case 3:
		y += v.grid.height
	case 4, 5:
		s := galleryScrollInfo{mask: 16}
		s.size = uint32(unsafe.Sizeof(s))
		if ok, _, _ := user.NewProc("GetScrollInfo").Call(v.scroll, 2, uintptr(unsafe.Pointer(&s))); ok == 0 {
			return
		}
		y = s.track
	case 6:
		y = 0
	case 7:
		y = v.grid.limit
	default:
		return
	}
	v.scrollTo(y)
}
func (v *galleryView) details(show bool) {
	if show && v.folded {
		v.fold(false)
	}
	gallery.sidebar = show
	for _, b := range v.actions {
		deskShow(b, !show && !v.folded)
	}
	deskShow(v.back, show)
	user.NewProc("SetFocus").Call(gallery.window)
	v.redraw()
}
func (v *galleryView) zoom(step int) {
	anchor, delta := v.grid.anchor()
	g := &v.grid
	if i := gallery.pick; i >= 0 && i < len(g.boxes) {
		b := g.boxes[i]
		if b.Top >= g.offset && b.Top < g.offset+g.height {
			anchor, delta = i, b.Top-g.offset
		}
	}
	if step == 0 {
		g.waterfall, g.list = !g.waterfall && !g.list, g.waterfall
		v.modeLabel()
	} else {
		g.zoom = min(1, max(-1, g.zoom+step))
		setText(galleryChild(gTileSize), tr([]string{"小图", "中图", "大图"}[g.zoom+1]))
	}
	v.layout(anchor, delta)
	user.NewProc("SetFocus").Call(gallery.window)
}
func (v *galleryView) selectionTitle() string {
	if n := len(v.sel.paths); n > 1 {
		return fmt.Sprintf(tr("已选 %d 张"), n)
	}
	return tr("图片操作")
}
