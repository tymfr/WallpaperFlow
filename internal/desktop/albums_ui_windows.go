package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"
)

const (
	alPick = 1350 + iota
	alNew
	alSave
	alRemove
	alToggle
	alView
	alFilter
	dupKind
	dupGroup
	dupList
	dupKeep
	dupMove
	dupOne
	dupRestore
	dupRefresh
	dupPreview
	dupOrig
	alPlay
	alAll
)
const (
	albumsW     = 682
	albumsH     = 508
	duplicatesW = 842
	duplicatesH = 620
)

func albumConfirm(h uintptr, text string) bool {
	answer, _, _ := user.NewProc("MessageBoxW").Call(h, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(tr("拾景 · 确认操作")))), 0x134)
	return answer == 6 && !privateMode()
}
func openAlbumTool(duplicates bool) error {
	if privateMode() {
		return nil
	}
	class, title := "WallpaperFlowAlbums", "拾景 · 我的相册"
	width, height := int32(albumsW), int32(albumsH)
	registered, window := &albumsUI.registered, &albumsUI.window
	proc := albumProc
	if duplicates {
		class, title = "WallpaperFlowDuplicates", "拾景 · 重复管理"
		width, height = duplicatesW, duplicatesH
		registered, window = &duplicatesUI.registered, &duplicatesUI.window
		proc = duplicatesProc
	} else {
		albumsUI.candidate = ""
		if t, ok := selectedTile(); ok && gallery.window != 0 {
			albumsUI.candidate = t.item.Path
		}
	}
	if *window == 0 {
		if !*registered {
			if err := register(class, proc, whiteBrush); err != nil {
				return err
			}
			*registered = true
		}
		h, err := centered(class, title, width, height, 0x02c80000)
		if err != nil {
			return err
		}
		*window = h
		if duplicates {
			duplicatesUI.token, err = initGraphics()
			if err == nil {
				setupDuplicates(h)
			}
		} else {
			albumsUI.data, err = loadAlbums()
			if err == nil {
				setupAlbums(h)
			}
		}
		if err != nil {
			user.NewProc("DestroyWindow").Call(h)
			return err
		}
	}
	if duplicates {
		duplicatesRefresh()
	} else {
		albumsNotice()
	}
	displayForm(*window)
	return nil
}
func albumButton(h, id uintptr, name string, x, y, w int32) uintptr {
	return formControl(h, "BUTTON", name, 0x1000b, x, y, w, 36, id)
}
func albumText(h uintptr, name string, x, y, w int32, bold bool) uintptr {
	ctrl := formControl(h, "STATIC", name, 0x4080, x, y, w, 25, 0)
	if bold {
		send(ctrl, 0x30, boldFont, 1)
	}
	return ctrl
}
func setupAlbums(h uintptr) {
	u := &albumsUI
	u.window = h
	albumText(h, "我的相册", 22, 20, 180, true)
	albumText(h, "选择相册或新建", 254, 20, 410, true)
	u.list = formControl(h, "LISTBOX", "", 0xa10101, 22, 58, 210, 308, alPick)
	u.name = formControl(h, "EDIT", "", 0x810080, 254, 58, 400, 30, 0)
	u.kind = formCombo(h, 254, 105, 400, []string{"自定义相册   ·   手动添加图片", "智能相册   ·   按规则自动更新"}, alFilter)
	albumText(h, "筛选规则   ·   可使用图库搜索条件", 254, 153, 404, true)
	u.rule = formControl(h, "EDIT", "", 0x810080, 254, 187, 400, 30, 0)
	albumText(h, "例  近30天未播放的横屏人像，AI评分80以上", 254, 227, 408, false)
	u.notice = formControl(h, "STATIC", "", 0x80, 254, 272, 400, 78, 0)
	albumButton(h, alNew, "＋ 新建", 22, 389, 100)
	albumButton(h, alRemove, "移除相册", 132, 389, 100)
	albumButton(h, alSave, "保存相册", 254, 389, 110)
	albumButton(h, alToggle, "加入相册", 375, 389, 132)
	albumButton(h, alView, "浏览图片", 518, 389, 136)
	u.playback = albumText(h, albumPlaybackStatus(), 22, 451, 332, true)
	albumButton(h, alAll, "切回目录", 375, 446, 132)
	albumButton(h, alPlay, "只轮换此相册", 518, 446, 136)
	initial := 0
	for i, a := range u.data.Albums {
		if a.Name == u.data.Playing {
			initial = i
			break
		}
	}
	refreshAlbumChoices(initial)
}
func refreshAlbumChoices(idx int) {
	u := &albumsUI
	send(u.list, 0x184, 0, 0)
	for _, a := range u.data.Albums {
		name := tr("手动   ") + a.Name
		if a.Query != "" {
			name = tr("智能   ") + albumNameForList(a)
		}
		user.NewProc("SendMessageW").Call(u.list, 0x180, 0, uintptr(unsafe.Pointer(wide(name))))
	}
	if idx >= len(u.data.Albums) {
		idx = len(u.data.Albums) - 1
	}
	send(u.list, 0x186, uintptr(idx), 0)
	selectAlbum(idx)
}
func selectAlbum(idx int) {
	u := &albumsUI
	u.pick = idx
	a := album{}
	if idx >= 0 && idx < len(u.data.Albums) {
		a = u.data.Albums[idx]
	}
	setText(u.name, a.Name)
	setText(u.rule, a.Query)
	kind := 0
	if a.Query != "" {
		kind = 1
	}
	setSelection(u.kind, kind)
	albumsNotice()
}
func albumsNotice() {
	u := &albumsUI
	if u.window == 0 {
		return
	}
	a := album{}
	if u.pick >= 0 && u.pick < len(u.data.Albums) {
		a = u.data.Albums[u.pick]
	}
	smart := selected(u.kind) == 1
	var flag uintptr
	if smart {
		flag = 1
	}
	user.NewProc("EnableWindow").Call(u.rule, flag)
	button, _, _ := user.NewProc("GetDlgItem").Call(u.window, alToggle)
	user.NewProc("EnableWindow").Call(button, 1-flag)
	text := tr("请在图库选中照片后，点击“我的相册”添加。")
	caption := "加入相册"
	if smart {
		text = tr("输入规则并保存。符合条件的新图将自动加入。\r\n点“浏览图片”查看当前匹配结果。")
	} else if u.candidate != "" {
		text = tr("图库选中   ") + filepath.Base(u.candidate)
		if pathIndex(a.Paths, u.candidate) >= 0 {
			caption = "从相册移除"
		}
	}
	setText(button, caption)
	if !smart {
		text = fmt.Sprintf(tr("已收录 %d 张    ·    仅保存图片引用\r\n%s"), len(a.Paths), text)
	}
	setText(u.notice, text)
}
func showAlbum(a album) error {
	activeAlbum = a
	if err := openGallery(); err != nil {
		return err
	}
	if gallery.window == 0 {
		return nil
	}
	setSelection(gallery.filter, albumFilter)
	setText(gallery.query, "")
	galleryReload(true)
	return nil
}
func albumAction(id uintptr) error {
	u := &albumsUI
	idx := u.pick
	switch id {
	case 2:
		user.NewProc("DestroyWindow").Call(u.window)
	case alPick:
		selectAlbum(int(int32(send(u.list, 0x188, 0, 0))))
	case alFilter:
		albumsNotice()
	case alNew:
		refreshAlbumChoices(-1)
		user.NewProc("SetFocus").Call(u.name)
	case alAll, alPlay:
		if id == alAll {
			idx = -1
		} else if idx < 0 {
			return fmt.Errorf("请先保存或选择相册。")
		}
		if err := u.data.play(idx); err != nil {
			return err
		}
		setText(u.playback, albumPlaybackStatus())
	case alSave:
		a := album{Name: editText(u.name)}
		if idx >= 0 {
			a.Paths = u.data.Albums[idx].Paths
		}
		if selected(u.kind) == 1 {
			a.Query = editText(u.rule)
			if a.Query == "" {
				return fmt.Errorf("请输入智能相册筛选条件。")
			}
		}
		oldName := ""
		if idx >= 0 {
			oldName = u.data.Albums[idx].Name
		}
		if err := u.data.save(idx, a); err != nil {
			return err
		}
		if idx < 0 {
			idx = len(u.data.Albums) - 1
		}
		refreshAlbumChoices(idx)
		if oldName != "" && oldName == activeAlbum.Name {
			activeAlbum = u.data.Albums[idx]
			galleryReload(false)
		}
		if oldName != "" && oldName == playbackAlbum.source.Name {
			if err := albumPlaylistChanged(u.data.playingAlbum(), false); err != nil {
				return err
			}
		}
		setText(u.notice, "相册已保存。")
	case alRemove, alToggle, alView:
		if id == alView && selected(u.kind) == 1 {
			q := editText(u.rule)
			if q == "" {
				return fmt.Errorf("请输入智能相册筛选条件。")
			}
			if _, _, err := galleryQuery(q); err != nil {
				return err
			}
			return showAlbum(album{Name: editText(u.name), Query: q})
		}
		if idx < 0 || idx >= len(u.data.Albums) {
			return fmt.Errorf("请先保存或选择相册。")
		}
		a := u.data.Albums[idx]
		switch id {
		case alView:
			return showAlbum(a)
		case alRemove:
			if !albumConfirm(u.window, fmt.Sprintf(tr("移除“%s”？原图片将保留。"), a.Name)) {
				return nil
			}
			if err := u.data.remove(idx); err != nil {
				return err
			}
			if a.Name == activeAlbum.Name {
				activeAlbum = album{}
				galleryReload(true)
			}
			refreshAlbumChoices(idx)
			if a.Name == playbackAlbum.source.Name {
				return albumPlaylistChanged(u.data.playingAlbum(), false)
			}
		case alToggle:
			if err := u.data.toggle(idx, u.candidate); err != nil {
				return err
			}
			if a.Name == activeAlbum.Name {
				activeAlbum = u.data.Albums[idx]
				galleryReload(false)
			}
			albumsNotice()
			if a.Name == playbackAlbum.source.Name {
				return albumPlaylistChanged(u.data.playingAlbum(), false)
			}
		}
	}
	return nil
}
func albumProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if !privateMode() && w>>16 <= 1 {
			if err := albumAction(w & 0xffff); err != nil {
				popupText(h, galleryError(err))
			}
		}
	case wmDestroy:
		albumsUI.window = 0
		albumsUI.data = albumBook{}
		albumsUI.candidate = ""
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
func galleryExtra(id uintptr, item CatalogItem) error {
	switch id {
	case gInfo:
		camera, captured := item.Camera, item.Captured
		if camera == "" {
			camera = tr("未记录")
		}
		if captured == "" {
			captured = tr("未记录")
		}
		data := fmt.Sprintf(tr(galleryDetailFormat), item.Path, item.Width, item.Height, float64(item.Size)/(1<<20), camera, captured, galleryDisplayDate(item.Added), item.Plays, galleryDisplayDate(item.LastPlayed), item.Dominant, strings.Join(item.Tags, "、"), item.Quality, item.Score*100, galleryRecommendation(item.Recommendation))
		user.NewProc("MessageBoxW").Call(gallery.window, uintptr(unsafe.Pointer(wide(data))), uintptr(unsafe.Pointer(wide(tr("图片详情 · 推荐原因")))), 0x40)
	case gOriginal:
		return openOriginal(item.Path)
	case gCopyFile, gCopyPath:
		return albumClipboard(gallery.window, item.Path, id == gCopyFile)
	case gLater:
		if e := albumFeedback(item.Path, false); e != nil {
			return e
		}
		_ = aiPrefer(item.Path, -8)
		return nil
	case gRelated:
		var paths []string
		c := catalogLive.Load()
		if c == nil {
			return fmt.Errorf("图库未就绪。")
		}
		c.mu.RLock()
		if source := c.rows[catKey(item.Path)]; source != nil {
			for _, key := range c.paths {
				other := c.rows[key]
				if !other.Broken && other.Digest != "" && other.Path != source.Path && catDistance(source, other) < .20 {
					paths = append(paths, other.Path)
				}
			}
		}
		c.mu.RUnlock()
		if len(paths) == 0 {
			return fmt.Errorf("当前图库未找到相似图片。")
		}
		return showAlbum(album{Name: tr("相似图片"), Paths: paths})
	case gRecycle:
		return confirmRecycle(gallery.window, []CatalogItem{item}, nil)
	}
	return nil
}
