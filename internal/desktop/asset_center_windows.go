package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"photo-rotator/internal/assets"
)

const (
	assetClass    = "WallpaperFlow.Assets"
	assetBookFile = "asset-marks.json"
	assetPage     = 17
	assetW        = 950
	assetH        = 612
	assetRows     = 18801 + iota
	assetKind
	assetFilter
	assetPrevious
	assetNext
	assetLoad
	assetView
	assetSave
	assetRead
	assetWrite
	assetFind
	assetRetry
)

type assetEntry struct {
	path, thumb, digest string
	size                int64
	broken, duplicate   bool
}
type assetSnapshot struct {
	entries                    []assetEntry
	bytes, extended, duplicate int64
}
type assetBoard struct {
	reviewWindow
	assetSnapshot
	ratings                                 map[string]assets.Mark
	rows, kind, filter, stars, color, query uintptr
	matches                                 []int
	page                                    int
	result                                  chan assetSnapshot
	cancel                                  context.CancelFunc
}

var assetUI *assetBoard
var assetRegistered bool

func assetCenterWindow() uintptr {
	if assetUI != nil {
		return assetUI.h
	}
	return 0
}
func closeAssetCenter() {
	if h := assetCenterWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openAssetCenter() error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if assetUI != nil {
		displayForm(assetUI.h)
		return nil
	}
	if !assetRegistered {
		if err := register(assetClass, assetProc, whiteBrush); err != nil {
			return err
		}
		assetRegistered = true
	}
	marks := map[string]assets.Mark{}
	if err := readJSON(assetBookFile, &marks); err != nil {
		return err
	}
	if marks == nil {
		marks = map[string]assets.Mark{}
	}
	h, err := centered(assetClass, tr("拾景 · 影像资产"), assetW, assetH, 0x02c80000)
	if err != nil {
		return err
	}
	setupAssets(h, marks)
	displayForm(h)
	return nil
}

func setupAssets(h uintptr, marks map[string]assets.Mark) {
	u := &assetBoard{ratings: marks}
	assetUI = u
	u.start(h)
	themeFrame(h)
	u.kind = formCombo(h, 22, 62, 138, []string{"全部格式", "相机原片", "HEIF / AVIF", "WebP", "JPEG / PNG / BMP", "无法读取", "完全重复"}, assetKind)
	u.filter = formCombo(h, 169, 62, 142, []string{"全部标记", "已评星", "未评星", "五星", "带色标", "已拒绝", "红色", "黄色", "绿色", "蓝色", "紫色"}, assetFilter)
	u.query = formControl(h, "EDIT", "", 0x810080, 322, 62, 180, 30, 0)
	u.button(assetFind, "搜索文件名", 510, 58, 109, 36)
	u.button(assetRetry, "重试解码", 632, 58, 145, 36)
	u.button(assetLoad, "刷新索引", 787, 58, 141, 36)
	u.rows = formControl(h, "LISTBOX", "", 0xa10101, 22, 112, 438, 385, assetRows)
	u.button(assetPrevious, "上一页", 22, 498, 103, 36)
	u.button(assetNext, "下一页", 355, 498, 105, 36)
	u.stars = formCombo(h, 480, 405, 211, []string{"未评星", "★", "★★", "★★★", "★★★★", "★★★★★", "拒绝"}, 0)
	u.color = formCombo(h, 706, 405, 220, []string{"无色标", "红色", "黄色", "绿色", "蓝色", "紫色"}, 0)
	u.button(assetSave, "保存本机标记", 480, 449, 211, 38)
	u.button(assetView, "查看原图", 706, 449, 220, 38)
	u.button(assetRead, "导入 XMP", 480, 496, 211, 38)
	u.button(assetWrite, "导出 XMP", 706, 496, 220, 38)
	u.load()
}

func assetCollect(ctx context.Context, c *localCatalog) assetSnapshot {
	var s assetSnapshot
	if c == nil {
		return s
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	s.entries = make([]assetEntry, 0, len(keys))
	for len(keys) > 0 {
		if ctx.Err() != nil {
			return assetSnapshot{}
		}
		n := min(512, len(keys))
		c.mu.RLock()
		for _, key := range keys[:n] {
			r := c.rows[key]
			if r == nil || vaultHidden(r.Path) {
				continue
			}
			s.entries = append(s.entries, assetEntry{r.Path, r.Thumb, r.Digest, r.Size, r.Broken, r.DuplicateOf != ""})
			s.bytes += r.Size
			if assetFormat(r.Path) {
				s.extended += r.Size
			}
			if r.DuplicateOf != "" {
				s.duplicate += r.Size
			}
		}
		c.mu.RUnlock()
		keys = keys[n:]
	}
	return s
}
func (u *assetBoard) load() {
	if u.cancel != nil {
		u.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan assetSnapshot, 1)
	u.cancel, u.result = cancel, out
	c := catalogLive.Load()
	u.notice = tr("正在读取图库索引…")
	user.NewProc("SetTimer").Call(u.h, 2, 65, 0)
	go func() { out <- assetCollect(ctx, c) }()
}
func (u *assetBoard) poll() {
	select {
	case v := <-u.result:
		user.NewProc("KillTimer").Call(u.h, 2)
		u.cancel()
		u.result, u.cancel = nil, nil
		u.assetSnapshot = v
		u.notice = tr("星级与色标按图片内容共享。只有导出才写入同目录 XMP，保留第三方侧车。")
		u.search()
	default:
	}
}
func assetSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	s := float64(n) / 1024
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if s < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", s, unit)
		}
		s /= 1024
	}
	return ""
}

func (u *assetBoard) search() {
	u.matches = nil
	kind, mode := selected(u.kind), selected(u.filter)
	query := strings.ToLower(strings.TrimSpace(editText(u.query)))
	for i, x := range u.entries {
		if query != "" && !strings.Contains(strings.ToLower(filepath.Base(x.path)), query) {
			continue
		}
		ext := strings.ToLower(filepath.Ext(x.path))
		if kind == 1 && !slices.Contains([]string{".cr3", ".nef", ".arw", ".dng"}, ext) || kind == 2 && !slices.Contains([]string{".heif", ".heic", ".avif"}, ext) || kind == 3 && ext != ".webp" || kind == 4 && assetFormat(x.path) || kind == 5 && !x.broken || kind == 6 && !x.duplicate {
			continue
		}
		m := u.ratings[x.digest]
		if mode == 1 && m.Stars < 1 || mode == 2 && m.Stars != 0 || mode == 3 && m.Stars != 5 || mode == 4 && m.Color == 0 || mode == 5 && m.Stars != -1 || mode >= 6 && m.Color != mode-5 {
			continue
		}
		u.matches = append(u.matches, i)
	}
	u.show(0, 0)
}

var assetColors = []string{"", "红色", "黄色", "绿色", "蓝色", "紫色"}

func (u *assetBoard) show(page, index int) {
	u.page = max(0, min(page, (len(u.matches)-1)/assetPage))
	start := u.page * assetPage
	var lines []string
	for _, idx := range u.matches[start:min(start+assetPage, len(u.matches))] {
		x := u.entries[idx]
		m := u.ratings[x.digest]
		if !m.Valid() {
			m = assets.Mark{}
		}
		desc := "—"
		if m.Stars > 0 {
			desc = fmt.Sprintf("%d★", m.Stars)
		} else if m.Stars < 0 {
			desc = "×"
		}
		if x.broken {
			desc = "!"
		}
		lines = append(lines, fmt.Sprintf("%s  %s   %s    %s", desc, tr(assetColors[m.Color]), assetSize(x.size), filepath.Base(x.path)))
	}
	jobListSet(u.rows, lines, index)
	u.sync()
}
func (u *assetBoard) current() (assetEntry, bool) {
	idx := jobSelection(u.rows)
	if idx < 0 || u.page*assetPage+idx >= len(u.matches) {
		return assetEntry{}, false
	}
	x := u.entries[u.matches[u.page*assetPage+idx]]
	if vaultHidden(x.path) {
		return assetEntry{}, false
	}
	return x, true
}
func (u *assetBoard) sync() {
	x, ok := u.current()
	mark := u.ratings[x.digest]
	if !mark.Valid() {
		mark = assets.Mark{}
	}
	if mark.Stars < 0 {
		mark.Stars = 6
	}
	setSelection(u.stars, mark.Stars)
	setSelection(u.color, mark.Color)
	for _, id := range []uintptr{assetRead, assetWrite, assetSave, assetView} {
		var on uintptr
		if ok && (id == assetView || len(x.digest) == 64) {
			on = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], on)
	}
	u.preview(x.thumb)
}
func (u *assetBoard) action(id uintptr) error {
	switch id {
	case assetRows:
		u.sync()
		return nil
	case assetPrevious:
		u.show(u.page-1, 0)
		return nil
	case assetNext:
		u.show(u.page+1, 0)
		return nil
	case assetLoad:
		u.load()
		return nil
	case assetKind, assetFilter, assetFind:
		u.search()
		return nil
	case assetRetry:
		c := catalogLive.Load()
		if c != nil {
			c.mu.Lock()
			for _, k := range c.paths {
				if r := c.rows[k]; r != nil && r.Broken && assetFormat(r.Path) {
					r.Version = 0
				}
			}
			c.mu.Unlock()
			rescan()
			u.notice = tr("正在重新索引，扫描结束后请刷新。")
		}
		return nil
	}
	x, ok := u.current()
	if !ok {
		return nil
	}
	if id == assetView {
		return viewPhoto(x.path)
	}
	if id != assetSave && id != assetRead && id != assetWrite {
		return nil
	}
	if len(x.digest) != 64 || !localProtection.Load() {
		return errLocalOnly
	}
	mark := assets.Mark{Stars: selected(u.stars), Color: selected(u.color)}
	if mark.Stars == 6 {
		mark.Stars = -1
	}
	if !mark.Valid() {
		return assets.ErrUnsupported
	}
	if id == assetRead || id == assetWrite {
		var err error
		var name string
		mark, name, err = assetSidecar(x, mark, id == assetWrite)
		if err != nil {
			return err
		}
		if id == assetWrite {
			u.notice = tr("已导出") + "  ·  " + name
			return nil
		}
	}
	old, exists := u.ratings[x.digest]
	u.ratings[x.digest] = mark
	if err := atomicJSON(dataPath(assetBookFile), u.ratings); err != nil {
		if exists {
			u.ratings[x.digest] = old
		} else {
			delete(u.ratings, x.digest)
		}
		return err
	}
	u.notice = tr("已保存本机标记，原文件不变。")
	page, pos := u.page, jobSelection(u.rows)
	if selected(u.filter) != 0 {
		u.search()
	} else {
		u.show(page, pos)
	}
	return nil
}

func (u *assetBoard) paint(dc uintptr) {
	box(dc, rect{0, 0, assetW, assetH}, bg, bg, 0)
	label(dc, rect{22, 6, 246, 50}, tr("影像资产"), desk.title, ink, 0)
	label(dc, rect{215, 8, 928, 48}, fmt.Sprintf(tr("%d 张  ·  总计 %s  ·  扩展格式 %s  ·  重复副本 %s"), len(u.entries), assetSize(u.bytes), assetSize(u.extended), assetSize(u.duplicate)), smallFont, teal, 2|0x8000)
	label(dc, rect{130, 498, 351, 534}, fmt.Sprintf("%d / %d   ·   %d", u.page+1, max(1, (len(u.matches)+assetPage-1)/assetPage), len(u.matches)), font, muted, 1)
	b := rect{480, 112, 926, 320}
	x, ok := u.current()
	if ok {
		u.picture(dc, x.thumb, b)
		label(dc, rect{480, 324, 925, 352}, filepath.Base(x.path), boldFont, ink, 0x8000)
		label(dc, rect{480, 353, 925, 382}, filepath.Base(filepath.Dir(x.path))+"    ·    "+assetSize(x.size)+"    ·    "+strings.ToUpper(strings.TrimPrefix(filepath.Ext(x.path), ".")), smallFont, muted, 0x8000)
		if x.broken {
			label(dc, b, tr("无法读取，请检查文件及 Windows RAW、HEIF、WebP 或 AV1 解码扩展"), smallFont, white, 1|0x8000)
		}
	} else {
		label(dc, b, tr("暂无匹配图片"), font, muted, 1)
	}
	box(dc, rect{22, 548, 926, 549}, studioLine, studioLine, 0)
	label(dc, rect{22, 550, 928, 581}, u.notice, smallFont, ink, 0x8000)
	label(dc, rect{22, 580, 928, 606}, tr("空间按文件长度统计，不等于可释放容量。RAW、HEIF、AVIF 与 WebP 需相应的 Windows 解码扩展。"), smallFont, muted, 0x8000)
}
func assetProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := assetUI; u != nil && u.h == h {
		if (msg == wmTimer || msg == wmPaint || msg == wmCommand) && (privateMode() || vaultLocked()) {
			closeAssetCenter()
			return 0
		}
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == assetSave)
		case 0x135, 0x138:
			return formBackground(w)
		case wmTimer:
			if w == 2 {
				u.poll()
			} else {
				u.tick()
			}
			return 0
		case wmCommand:
			id, event := w&0xffff, w>>16
			if id == assetRows && event == 2 {
				id = assetView
				event = 0
			}
			if id != 0 && event <= 1 {
				if e := u.action(id); e != nil {
					u.notice = e.Error()
					if errors.Is(e, assets.ErrUnsupported) {
						u.notice = tr("XMP 标记无效或不兼容，原文件保持不变。")
					}
				}
				u.redraw()
			}
			return 0
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			u.quit()
			assetUI = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
