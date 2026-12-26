package desktop

import (
	"fmt"
	"math"
	"os"
	"unsafe"
)

const (
	viewFavorite = 9000 + iota
	viewFace
	viewTwo
	viewFour
	viewExplain
	viewWallpaper
	viewFiles
	viewQuick
	viewStudy
	viewMentor
	viewCopy
	viewMove
	viewRecycle
	viewExclude
	viewInspect
	viewInspire
	viewTogglePicks
)

type viewerTool struct {
	action uintptr
	text   string
	box    rect
}

func viewerTools(w, h int32, undo bool) []viewerTool {
	if h < 390 || w < 590 || catViewer.sequence.review != nil {
		return nil
	}
	tools := []viewerTool{
		{action: viewFavorite, text: tr("收藏")}, {action: viewFace, text: tr("脸部细节")},
		{action: viewTwo, text: tr("双图")}, {action: viewFour, text: tr("四图")},
		{action: viewExplain, text: tr("推荐解释")}, {action: viewWallpaper, text: tr("设为壁纸")},
		{action: viewFiles, text: tr("文件 ▾")}, {action: viewQuick, text: tr("快评 ▾")},
		{action: viewStudy, text: tr("摄影  P")}, {action: viewMentor, text: tr("复拍  T")},
		{action: viewExclude, text: iqText("排除", "Exclude")}, {action: viewRecycle, text: iqText("删除", "Delete")},
	}
	if pathIndex(prefs.Favorites, catViewer.rating.path) >= 0 {
		tools[0].text = tr("已收藏")
	}
	width := min(int32(105), (w-46)/int32(len(tools)))
	left, y := (w-width*int32(len(tools)))/2, h-192
	if undo {
		y -= 46
	}
	for i := range tools {
		x := left + int32(i)*width
		tools[i].box = rect{x + 2, y, x + width - 2, y + 38}
	}
	return tools
}

func drawViewerTools(dc uintptr) {
	v := catViewer.canvas
	for _, a := range viewerTools(v.w, v.h, catViewer.sequence.undo != nil || catViewer.sequence.lastPick != nil) {
		color := viewerActionColor(a.action, ink)
		if a.action == viewFavorite && pathIndex(prefs.Favorites, catViewer.rating.path) >= 0 {
			color = studyGold
		}
		if a.action == viewTwo && len(catViewer.sequence.paths) < 2 || a.action == viewFour && len(catViewer.sequence.paths) < 4 {
			color = muted
		}
		box(dc, a.box, white, studioLine, 19)
		label(dc, a.box, a.text, smallFont, color, 1|0x8000)
	}
}

func (v *catViewport) actualSize(p point) {
	scale := math.Max(float64(v.imageW)/float64(v.w), float64(v.imageH)/float64(v.h))
	if math.Abs(v.zoom-scale) < .00001 {
		v.reset(v.w, v.h)
		return
	}
	v.x = float64(p.X) - (float64(p.X)-v.x)*scale/v.zoom
	v.y = float64(p.Y) - (float64(p.Y)-v.y)*scale/v.zoom
	v.zoom = scale
	v.keepVisible()
}

func (v *catViewport) inspectFace(f subjectBox) {
	head := headRegion(f)
	v.reset(v.w, v.h)
	width, height := v.size()
	v.zoom = min(32., max(1., min(.8*float64(v.w)/max(1., width*head.w), .74*float64(v.h)/max(1., height*head.h))))
	v.x = float64(v.w)/2 - (head.x+head.w/2)*width*v.zoom
	v.y = float64(v.h)*.43 - (head.y+head.h/2)*height*v.zoom
	v.keepVisible()
}

func viewerFaces() string {
	if catViewer.image == 0 {
		return tr("正在载入原图…")
	}
	v := &catViewer.canvas
	if catViewer.faces == nil {
		faces, err := detectSubjects(renderBitmap{catViewer.image, renderSize{int(v.imageW), int(v.imageH)}})
		if err != nil {
			return tr("无法分析脸部细节")
		}
		catViewer.faces = append([]subjectBox{}, faces...)
	}
	if len(catViewer.faces) == 0 {
		return tr("未检测到清晰人脸")
	}
	if catViewer.face >= len(catViewer.faces) {
		catViewer.face = 0
		v.reset(v.w, v.h)
		return tr("完整显示")
	}
	v.inspectFace(catViewer.faces[catViewer.face])
	catViewer.face++
	return fmt.Sprintf(tr("脸部细节 %d / %d · 再按 J 切换"), catViewer.face, len(catViewer.faces))
}

func viewerActionColor(action, normal uintptr) uintptr {
	switch action {
	case viewRecycle:
		return readable95(0xbc3530, white)
	case viewExclude:
		return studyGold
	}
	return normal
}

func detachViewerOriginal() {
	catViewer.sequence.cancelNeighbors()
	catDispose.Call(catViewer.image)
	gdip.NewProc("GdiplusShutdown").Call(catViewer.token)
	catViewer.token, catViewer.image = 0, 0
}

func viewerStudy(h, page uintptr) error {
	path := catViewer.rating.path
	if h == 0 || h != catViewer.window || path == "" || catViewer.sequence.review != nil || privateMode() || !vaultGalleryAllowed() || !mayExitViewer(h) {
		return nil
	}
	if catViewer.window != h || catViewer.rating.path != path || catViewer.sequence.review != nil {
		return nil
	}
	if err := openStudioSequence(path, page, catViewer.sequence); err != nil {
		return err
	}
	if photoStudioWindow() != 0 && catViewer.window == h && catViewer.rating.path == path {
		closePhotoViewer()
	}
	return nil
}
func viewerAction(h, action uintptr) {
	r := &catViewer.rating
	if h == 0 || catViewer.window != h || privateMode() || vaultLocked() || catViewer.sequence.review != nil || vaultHidden(r.path) || !privacyLocalPath(r.path) {
		return
	}
	path := r.path
	var err error
	note := ""
	switch action {
	case viewTogglePicks:
		togglePicks(h)
		return
	case viewStudy, viewMentor, viewInspect, viewInspire:
		page := uintptr(idPhotoStudio)
		if action == viewInspect {
			page = psInspect
		}
		if action == viewInspire {
			page = psInspire
		}
		if action == viewMentor {
			page = psMentor
		}
		err = viewerStudy(h, page)
	case viewFavorite:
		err = markFavorite(path)
		if err == nil {
			r.edited = true
			note = tr("已取消收藏")
			if pathIndex(prefs.Favorites, path) >= 0 {
				note = tr("已收藏")
			}
		}
	case viewFace:
		note = viewerFaces()
	case viewTwo, viewFour:
		count := 2
		if action == viewFour {
			count = 4
		}
		err = startViewerCompare(h, count)
	case viewExplain:
		err = openTaste5(path)
	case viewWallpaper:
		i := desk.selected
		for index, m := range displays.screens {
			if m.bounds == windowBounds(h) {
				i = index
				break
			}
		}
		if mirrorMode() {
			i = 0
		}
		err = singleScreen(i, path)
		note = tr("已设为壁纸")
	case viewQuick:
		if !r.ready {
			return
		}
		menu, _, _ := user.NewProc("CreatePopupMenu").Call()
		if menu == 0 {
			return
		}
		defer user.NewProc("DestroyMenu").Call(menu)
		scores := []int{100, 90, 80, 60, 40, 20, 0}
		for i, score := range scores {
			menuItem(menu, uintptr(i+1), fmt.Sprint(score), 0)
		}
		pos, _ := cursorPoint()
		id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, h, 0)
		if id == 0 || id > uintptr(len(scores)) || catViewer.window != h || r.path != path || privateMode() || vaultLocked() {
			return
		}
		r.digits = 0
		r.set(h, scores[id-1])
	case viewFiles:
		menu, _, _ := user.NewProc("CreatePopupMenu").Call()
		if menu == 0 {
			return
		}
		defer user.NewProc("DestroyMenu").Call(menu)
		menuItem(menu, viewTogglePicks, iqText("快速选片    K", "Quick picks    K"), 0)
		menuItem(menu, viewInspect, iqText("摄影解析", "Inspect photo"), 0)
		menuItem(menu, viewInspire, iqText("灵感库", "Inspiration"), 0)
		menuItem(menu, 0, "", 0x800)
		menuItem(menu, viewCopy, tr("复制到文件夹…"), 0)
		menuItem(menu, viewMove, tr("移动到文件夹…"), 0)
		menuItem(menu, viewRecycle, tr("移到拾景回收站…"), 0)
		pos, _ := cursorPoint()
		id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, h, 0)
		if id != 0 && catViewer.rating.path == path {
			viewerAction(h, id)
		}
		return
	case viewRecycle, viewExclude:
		if catViewer.sequence.quick {
			if e := quickPick(h, action, albumConfirm); e != nil {
				quickNotice(h, e.Error())
			}
			return
		}
		err = manageWallpaper(h, path, -1, action == viewRecycle, albumConfirm)
	case viewCopy, viewMove:
		if catViewer.loading != nil {
			return
		}
		if action != viewCopy && !mayLeaveViewer(h, true) {
			return
		}
		item := viewerItem(path)
		// GDI+ keeps the original open. Drop the native handle for a
		// rename; keep the current rating and session if the user cancels.
		if action != viewCopy {
			detachViewerOriginal()
		}
		var done int
		done, err = transferPhotos(h, []CatalogItem{item}, action == viewMove)
		if done > 0 {
			note = fmt.Sprintf(tr("已处理 %d 张图片"), done)
		}
		if h != catViewer.window || r.path != path {
			return
		}
		if action != viewCopy {
			if _, e := os.Stat(path); os.IsNotExist(e) {
				aiViewed.path = ""
				closePhotoViewer()
				return
			}
			if e := startViewerLoad(path, item, nil); e != nil {
				return
			}
		}
	}
	if h != catViewer.window || r.path != path {
		return
	}
	if err != nil {
		note = err.Error()
	}
	r.notice = note
	r.reveal(h)
	r.redraw(h)
}

func viewerToolEvent(h uintptr, msg uint32, w, l uintptr, p point) bool {
	if c := catViewer.comparison; c != nil {
		switch msg {
		case wmTimer:
			if w == viewerCompareTimer {
				c.poll(h)
				return true
			}
		case 0x100:
			switch w {
			case 27, 'C', 'Q':
				endViewerCompare(h)
			case vkFullscreen:
				if l&(1<<30) == 0 {
					requestViewerExit(h)
				}
			}
			return true
		case 0x201:
			endViewerCompare(h)
			for i, b := range c.bounds {
				if b.contains(p) && i > 0 {
					moveViewer(h, i)
					break
				}
			}
			return true
		case 0x20a:
			user.NewProc("ScreenToClient").Call(h, uintptr(unsafe.Pointer(&p)))
			c.wheel(p, int16(w>>16))
			catViewer.rating.redraw(h)
			return true
		case 0x203, 0x200, 0x202:
			return true
		}
	}
	if catViewer.sequence.review != nil {
		return false
	}
	// A hidden toolbar cannot intercept a double-click intended for the photo.
	if (catViewer.rating.hidden || catViewer.sequence.focus) && (msg == 0x201 || msg == 0x203) {
		return false
	}
	if msg == 0x201 || msg == 0x203 {
		v := catViewer.canvas
		for _, a := range viewerTools(v.w, v.h, catViewer.sequence.undo != nil || catViewer.sequence.lastPick != nil) {
			if a.box.contains(p) {
				if msg == 0x201 {
					viewerAction(h, a.action)
				}
				return true
			}
		}
	}
	if msg != 0x100 {
		return false
	}
	if quickKey(h, w, l) {
		return true
	}
	var action uintptr
	switch w {
	case 32:
		action = viewFavorite
	case 'T':
		action = viewMentor
	case 'P':
		action = viewStudy
	case 'V':
		action = viewQuick
	case 'J':
		action = viewFace
	case 'E':
		action = viewExplain
	case 'W':
		action = viewWallpaper
	case 'C':
		action = viewTwo
	case 'Q':
		action = viewFour
	case 0x2e:
		action = viewRecycle
	default:
		return false
	}
	if l&(1<<30) == 0 {
		viewerAction(h, action)
	}
	return true
}
func init() {
	for zh, en := range map[string]string{
		"已收藏": "Saved", "已取消收藏": "Unsaved", "脸部细节": "Face", "双图": "Pair", "四图": "Quad", "推荐解释": "Why this?", "文件 ▾": "File ▾", "快评 ▾": "Rate ▾", "未检测到清晰人脸": "No face detected", "无法分析脸部细节": "Face detection unavailable",
		"脸部细节 %d / %d · 再按 J 切换": "Face %d / %d · J to cycle",
		"复制到文件夹…":                "Copy to folder…", "移动到文件夹…": "Move to folder…",
		"已处理 %d 张图片": "Processed %d photos", "已设为壁纸": "Wallpaper applied",
		"评分已保存 · 按 E 可补充原因": "Saved · Press E to explain",
	} {
		english[zh] = en
	}
}
