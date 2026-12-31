package desktop

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const rtStyle = 0x02cf0000
const idRetouch = 28487
const rtClass = "ShijingRetouch"

var rtWindow *rtUI
var rtRegistered bool
var rtNames = []string{"商业人像", rtLooks[0], rtLooks[1], rtLooks[2], "原生质感", "高级肖像", "水润细腻", "婚纱写真", "极致精修", "自然细腻", "原生自然", "高清质感", "柔美通透", "极致细腻", "我的预设"}

func rtStylePreset(base rtSettings, v [6]int, r [3]int, g int, t [8]int) rtSettings {
	base.Values, base.Repair, base.Glow, base.Texture = v, r, g, t
	return base
}

var rtPresets = []rtSettings{
	rtCommercial, rtLook(1), rtLook(2), rtLook(3),
	rtStylePreset(rtNatural, [6]int{32, 96, 20, 18, 42, 18}, [3]int{65, 46, 24}, 16, [8]int{95, 95, 92, 35, 95, 96, 95, 30}),
	rtStylePreset(rtCommercial, [6]int{58, 88, 36, 30, 68, 32}, [3]int{90, 76, 55}, 25, [8]int{87, 78, 90, 65, 90, 95, 85, 65}),
	rtDewy,
	rtStylePreset(rtDewy, [6]int{73, 78, 60, 48, 72, 42}, [3]int{95, 86, 70}, 60, [8]int{80, 68, 62, 56, 65, 70, 67, 40}),
	rtStylePreset(rtDewy, [6]int{90, 64, 68, 58, 83, 50}, [3]int{98, 96, 86}, 55, [8]int{70, 48, 50, 65, 60, 65, 54, 60}),
	rtNatural,
	rtStylePreset(rtNatural, [6]int{20, 95, 20, 15, 20, 10}, [3]int{30, 25, 15}, 12, [8]int{}),
	rtStylePreset(rtNatural, [6]int{60, 80, 45, 35, 60, 30}, [3]int{90, 78, 58}, 45, [8]int{}),
	rtStylePreset(rtNatural, [6]int{75, 60, 60, 40, 65, 38}, [3]int{95, 85, 68}, 65, [8]int{}),
	rtStylePreset(rtNatural, [6]int{90, 40, 75, 55, 80, 50}, [3]int{100, 95, 80}, 75, [8]int{}),
}

type rtResult struct {
	layer        *rtSheet
	photo        *rtPhoto
	pixels, mask []byte
	items        []rtItem
	err          error
	seq          int
}

const (
	rtLocal = 2
	rtMask  = 3
)

type rtUI struct {
	bodyDetail, bodyPanel, bodyRegions                                bool
	refProfile                                                        rtProfile
	refPanel                                                          bool
	analyzing                                                         chan rtRefResult
	references                                                        []rtSettings
	refPath                                                           string
	scope                                                             rtScope
	mark                                                              bool
	anchor                                                            point
	defaults                                                          rtOptions
	fixed                                                             bool
	restore                                                           bool
	strength                                                          int
	lastBrushFrame                                                    time.Time
	layer                                                             *rtSheet
	brushChanged                                                      bool
	brushHit                                                          bool
	width, height                                                     int32
	pointer                                                           point
	number                                                            int
	digits                                                            string
	adding                                                            bool
	h                                                                 uintptr
	thumbs                                                            *galleryThumbs
	items                                                             []rtItem
	index, offset, face, tab, zone, zoom, drag, seq                   int
	deep, only, compare, show, erase, dirty, loading, running, paused bool
	panX, panY                                                        float64
	inspect                                                           int
	beauty                                                            bool
	initial                                                           rtSettings
	hand, special, texture                                            bool
	split, brush, soft, opacity                                       int
	last                                                              point
	photo                                                             *rtPhoto
	pixels, mask                                                      []byte
	results                                                           chan rtResult
	batch                                                             chan error
	q                                                                 rtQueue
	count, failed                                                     int
	hit                                                               map[int]rect
	view                                                              rect
	factor                                                            float64
	notice, dest                                                      string
	custom                                                            rtSettings
	undo, redo                                                        []rtEdit
}

func openRetouch() error {
	if privateMode() || !localProtection.Load() {
		return errPrivateData
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if rtWindow != nil {
		displayForm(rtWindow.h)
		return nil
	}
	if !rtRegistered {
		if err := register(rtClass, rtProc, whiteBrush); err != nil {
			return err
		}
		rtRegistered = true
	}
	u := &rtUI{initial: rtCommercial, deep: true, only: true, compare: true, split: rtSplitScale / 2, strength: 55, brush: 32, soft: 70, opacity: 35, custom: rtNatural, results: make(chan rtResult, 1), batch: make(chan error, 1)}
	if err := readJSON(rtJournal, &u.q); err != nil {
		return err
	}
	if err := readJSON("portrait-preset.json", &u.custom); err != nil {
		return err
	}
	if err := readJSON("portrait-styles.json", &u.references); err != nil {
		return err
	}
	h, err := centered(rtClass, "拾景   /   常用工具   /   人像精修", 1100, 660, rtStyle)
	if err != nil {
		return err
	}
	u.h = h
	u.width, u.height = 1100, 660
	u.thumbs = newGalleryThumbs()
	rtWindow = u
	if len(u.q.Items) > 0 {
		u.items = slices.Clone(u.q.Items)
		for i := range u.items {
			u.items[i].Edit = rtClone(u.items[i].Edit)
		}
		u.dest = u.q.Dest
		u.count = u.q.Cursor
		for _, it := range u.items {
			if it.Error != "" {
				u.failed++
			}
		}
		u.paused = u.count < len(u.items)
		if u.paused {
			u.notice = "发现未完成任务，点击继续导出"
		} else {
			u.notice = "上次导出记录"
		}
		u.selectItem(min(u.count, len(u.items)-1))
	}
	user.NewProc("SetTimer").Call(h, 1, 60, 0)
	displayForm(h)
	return nil
}
func (u *rtUI) redraw() { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *rtUI) selected() int {
	n := 0
	for _, it := range u.items {
		if it.Selected {
			n++
		}
	}
	return n
}
func (u *rtUI) strip() {
	u.offset = max(0, min(u.offset, len(u.items)-8))
	var paths []string
	for _, it := range u.items[u.offset:min(len(u.items), u.offset+8)] {
		paths = append(paths, it.Path)
	}
	u.thumbs.update(paths)
}
func (u *rtUI) selectItem(i int) {
	if i < 0 || i >= len(u.items) {
		return
	}
	u.mark = false
	u.index = i
	u.offset = i / 8 * 8
	u.strip()
	u.face = 0
	u.hand = false
	u.inspect = 0
	u.zoom = 0
	u.panX = 0
	u.panY = 0
	u.undo = nil
	u.redo = nil
	u.layer = nil
	u.photo = nil
	u.pixels = nil
	u.mask = nil
	u.seq++
	u.dirty = true
	u.redraw()
}
func rtClone(e rtEdit) rtEdit {
	e.Faces = maps.Clone(e.Faces)
	e.Manual = slices.Clone(e.Manual)
	e.Strokes = slices.Clone(e.Strokes)
	e.Regions = slices.Clone(e.Regions)
	e.Local = slices.Clone(e.Local) // completed passes own immutable dab slices
	return e
}
func (u *rtUI) remember() {
	if len(u.items) == 0 {
		return
	}
	u.undo = append(u.undo, rtClone(u.items[u.index].Edit))
	if len(u.undo) > 24 {
		u.undo = u.undo[1:]
	}
	u.redo = nil
}
func (u *rtUI) changed() { u.seq++; u.dirty = len(u.items) > 0; u.redraw() }
func (u *rtUI) settings() rtSettings {
	if len(u.items) == 0 {
		return u.initial
	}
	return u.items[u.index].Edit.settings(u.face)
}
func (u *rtUI) set(s rtSettings) {
	if len(u.items) == 0 {
		u.initial = s
		u.redraw()
		return
	}
	e := &u.items[u.index].Edit
	if u.only {
		if e.Faces == nil {
			e.Faces = map[int]rtSettings{}
		}
		e.Faces[u.face] = s
	} else {
		e.Base = s
		e.Faces = nil
	}
	u.changed()
}
func (u *rtUI) tick() {
	refresh := u.thumbs.changed()
	select {
	case res := <-u.analyzing:
		u.analyzing = nil
		refresh = true
		if res.err != nil {
			u.notice = res.err.Error()
		} else {
			u.refPath = res.path
			u.refProfile = res.profile
			u.applyReference(res.profile)
			u.notice = "已分析参考图 · 仅使用皮肤统计值"
		}
	default:
	}
	select {
	case r := <-u.results:
		u.loading = false
		refresh = true
		if r.err != nil && r.seq == u.seq {
			u.notice = r.err.Error()
		}
		if r.items != nil {
			u.adding = false
			seen := map[string]bool{}
			for _, it := range u.items {
				seen[strings.ToLower(it.Path)] = true
			}
			first := len(u.items)
			for _, it := range r.items {
				k := strings.ToLower(it.Path)
				if !seen[k] {
					it.Edit.Options = u.defaults
					u.items = append(u.items, it)
					seen[k] = true
				}
			}
			if first < len(u.items) {
				u.selectItem(first)
			} else if r.err == nil {
				u.notice = "没有可添加的新照片"
			}
		} else if r.seq == u.seq && r.photo != nil {
			if u.photo == nil {
				if len(r.photo.faces) == 0 {
					u.notice = "未定位人脸 · 可直接手绘或框选人脸"
				} else if r.photo.missed > 0 {
					u.notice = "部分人脸待复核 · 可框选或手绘后导出"
				} else if !u.paused {
					u.notice = fmt.Sprintf("识别到 %d 张人脸", len(r.photo.faces))
				}
			}
			if u.photo == nil {
				if r.photo.warning != "" {
					u.notice += " · AI 降级：" + r.photo.warning
				} else if r.photo.seg != nil {
					if r.photo.gpu {
						u.notice += " · GPU 皮肤分割"
					} else {
						u.notice += " · CPU 皮肤分割"
					}
				}
			}
			u.photo = r.photo
			u.pixels = r.pixels
			u.mask = r.mask
			u.layer = r.layer
		}
	default:
	}
	if u.dirty && u.drag != 82 && !u.loading && len(u.items) > 0 {
		u.dirty = false
		u.loading = true
		brush := u.tab >= rtLocal

		p, seq, show, id, it := u.photo, u.seq, u.show || u.tab == rtMask, u.face, u.items[u.index]
		it.Edit = rtClone(it.Edit)
		zone := -1
		if u.bodyPanel && show {
			zone = -2
		} else if u.tab == 1 {
			zone = u.zone
		}
		go func() {
			var err error
			if p == nil {
				if err = it.valid(); err == nil {
					p, err = rtLoad(it.Path, it.Edit)
				}
			}
			r := rtResult{seq: seq, err: err, photo: p}
			if err == nil {
				var cache **rtSheet
				if brush {
					cache = &r.layer
				}
				r.pixels, r.mask = p.renderLayers(it.Edit, show, id, cache, zone)

			}
			u.results <- r
		}()
	}
	select {
	case err := <-u.batch:
		refresh = true
		u.count = u.q.Cursor
		if u.count > 0 {
			it := u.q.Items[u.count-1]
			if it.Error != "" {
				u.failed++
				u.notice = filepath.Base(it.Path) + " · " + it.Error
			}
		}
		if err != nil {
			u.notice = err.Error()
			u.running = false
			u.paused = true
		} else if u.count == len(u.q.Items) {
			u.running = false
			u.paused = false
			u.notice = fmt.Sprintf("已导出 %d 张 · 失败 %d 张", u.count-u.failed, u.failed)
		} else if u.paused {
			u.running = false
			u.notice = "已暂停 · 进度已保存"
		} else {
			u.next()
		}
	default:
	}
	if refresh {
		u.redraw()
	}
}
func (u *rtUI) next() {
	u.running = true
	u.paused = false
	u.notice = "正在导出 " + filepath.Base(u.q.Items[u.q.Cursor].Path)
	go func() { u.batch <- u.q.step() }()
}
func (u *rtUI) start(retry bool) error {
	if u.running {
		u.paused = true
		u.notice = "完成当前照片后暂停"
		return nil
	}
	if u.paused {
		if u.q.Cursor >= len(u.q.Items) {
			if err := u.q.save(); err != nil {
				return err
			}
			u.paused = false
			return nil
		}
		u.next()
		return nil
	}
	q := rtQueue{Dest: u.dest}
	source := u.items
	if retry {
		source = u.q.Items
	}
	for _, it := range source {
		if (retry && it.Error != "") || (!retry && it.Selected) {
			it.Done = false
			it.Output = ""
			it.Error = ""
			it.Edit = rtClone(it.Edit)
			q.Items = append(q.Items, it)
		}
	}
	if len(q.Items) == 0 {
		return fmt.Errorf("请先勾选需要导出的照片")
	}
	if err := q.save(); err != nil {
		return err
	}
	u.q = q
	u.count = 0
	u.failed = 0
	u.next()
	return nil
}
func (u *rtUI) menu(names []string) int {
	m, _, _ := user.NewProc("CreatePopupMenu").Call()
	defer user.NewProc("DestroyMenu").Call(m)
	for i, n := range names {
		menuItem(m, uintptr(i+1), n, 0)
	}
	p, _ := cursorPoint()
	v, _, _ := user.NewProc("TrackPopupMenu").Call(m, 0x102, uintptr(p.X), uintptr(p.Y), 0, u.h, 0)
	return int(v) - 1
}
func (u *rtUI) action(id int) error {
	defer u.redraw()
	if u.analyzing != nil {
		return fmt.Errorf("正在分析参考图，请稍候")
	}
	if u.adding {
		return fmt.Errorf("请等待照片列表读取完成")
	}
	if id == 9 {
		return u.start(false)
	}
	if u.running {
		return nil
	}
	if id == 10 {
		if !albumConfirm(u.h, "清空当前列表和导出进度？已导出的照片会保留。") {
			return nil
		}
		if err := (&rtQueue{}).save(); err != nil {
			return err
		}
		u.q = rtQueue{}
		u.count = 0
		u.failed = 0
		u.paused = false
		u.items = nil
		u.undo = nil
		u.redo = nil
		u.layer = nil
		u.photo = nil
		u.pixels = nil
		u.mask = nil
		u.seq++
		u.dirty = false
		u.notice = ""
		u.offset = 0
		u.strip()
		return nil
	}
	if u.paused {
		u.notice = "任务已暂停，可继续或清空任务"
		return nil
	}
	switch {
	case id >= 123 && id <= 126 || id >= 130 && id <= 141:
		if id == 124 || id == 125 || id == 137 {
			u.bodyDetail = id == 137
			u.bodyRegions = id == 125
			return nil
		}
		s := u.settings()
		a := s.bodySettings()
		u.remember()
		switch {
		case id == 123:
			a.Off = !a.Off
		case id == 138:
			a.Separate = !a.Separate
		case id >= 139 && id <= 141:
			a.Mode = id - 138
			a.Controls = rtBodyModes[a.Mode-1]
			a.Separate = false
			a.Off = false
		case id == 126:
			a = rtBodyDefaults
		default:
			i := id - 130
			if a.Regions[i] == 0 {
				a.Regions[i] = rtBodyDefaults.Regions[i]
			} else {
				a.Regions[i] = 0
			}
		}
		s.Body = a
		u.set(s)
		if a.Off {
			u.show = false
		}
		return nil
	case id == 113:
		u.refPanel = !u.refPanel
		return nil
	case id == 114 || id == 115:
		if u.loading && u.photo == nil && len(u.items) > 0 {
			return fmt.Errorf("请等待预览完成")
		}
		path := u.refPath
		if id == 114 || path == "" || u.settings().Match.Target != u.refProfile {
			paths, err := rtPickPhotos(u.h, true)
			if err != nil || len(paths) != 1 {
				return err
			}
			path = paths[0]
		}
		u.beginReference(path)
		return nil
	case id >= 116 && id <= 120:
		s := u.settings()
		if s.Match.Target.Count == 0 {
			return fmt.Errorf("请先选择参考图")
		}
		u.remember()
		if id == 120 {
			s.Match = rtMatch{}
			u.refPath = ""
		} else {
			s.Match.Channels[id-116] = !s.Match.Channels[id-116]
		}
		u.set(s)
		return nil
	case id == 26 || id == 121:
		return u.saveStyle()
	case id >= 110 && id <= 112 || id == 25:
		builtin := id != 25
		next := u.custom
		if id == 25 {
			names := slices.Clone(rtNames)
			for i, v := range u.references {
				names = append(names, fmt.Sprintf("参考 %02d · %s · %d%%", i+1, rtStyleName(v), v.Match.Strength))
			}
			i := u.menu(names)
			if i < 0 {
				return nil
			}
			if i < len(rtPresets) {
				builtin = true
				next = rtPresets[i]
			} else if i >= len(rtNames) {
				next = u.references[i-len(rtNames)]
			}
			u.refPath = ""
		} else {
			next = rtLook(id - 109)
			next.Match = u.settings().Match
		}
		if builtin {
			next.Body = u.settings().Body
		}
		if len(u.items) == 0 {
			u.initial = next
		} else {
			u.remember()
			u.set(next)
		}
		if next.Beauty.Kind > 0 {
			u.action(109)
			u.refPanel = next.Match.Target.Count > 0 && id == 25
		} else if u.beauty {
			u.action(27)
		}
		return nil
	case id >= 106 && id <= 108:
		if u.photo == nil {
			return fmt.Errorf("请先选择照片")
		}
		u.compare = false
		u.show = false
		u.mark = false
		if u.inspect == id-105 {
			u.inspect = 0
		} else {
			u.inspect = id - 105
		}
		return nil
	case id >= 101 && id <= 104:
		if u.photo == nil || u.face >= len(u.photo.faces) {
			return fmt.Errorf("请先选择已识别的人脸")
		}
		u.mark = false
		if id == 104 {
			u.zoom = 0
			u.center()
			return nil
		}
		m := u.photo.faces[u.face]
		q := m[[]int{145, 374, 151}[id-101]]
		u.zoom = 2
		span := math.Hypot(m[263].x-m[33].x, m[263].y-m[33].y)
		if span < 180 {
			u.zoom = 4
		} else if span > 650 {
			u.zoom = 1
		}
		u.panX = q.x - float64(u.photo.size.w/2)
		u.panY = q.y - float64(u.photo.size.h/2)
		return nil
	case id >= 27 && id <= 29 || id == 41 || id == 100 || id == 105 || id == 109 || id == 122:
		u.bodyPanel = id == 122
		u.beauty = id == 109
		u.refPanel = false
		u.inspect = 0
		u.texture = id == 105
		u.special = id == 100
		if u.special || u.texture || u.beauty || u.bodyPanel {
			id = 27
		}
		u.hand = false
		u.tab = id - 27
		if id == 41 {
			u.tab = rtMask
		}
		u.show = u.tab == 1 || u.tab == rtMask
		u.compare = false
		if u.tab == rtLocal {
			u.notice = "修复笔作用于皮肤，松开后可再次涂抹"
		} else if u.tab == rtMask {
			u.notice = "仅修改自动精修范围，局部精修单独保留"
		} else {
			u.notice = ""
		}
		u.changed()
		return nil

	case id == 49:
		u.hand = !u.hand
		u.mark = false
	case id == 38 || id == 39:
		u.hand = false
		if u.tab == rtMask {
			u.erase = id == 39
		} else {
			u.tab = rtLocal
			u.restore = id == 39
		}
		u.show = u.tab == rtMask
		u.compare = false
		if u.layer == nil && !u.loading {
			u.changed()
		}
		return nil
	case id == 43:
		u.scope.FaceOnly = !u.scope.FaceOnly
		return nil
	case id == 44:
		u.scope.SkinOnly = !u.scope.SkinOnly
		return nil
	case id == 45:
		u.scope.Guard = !u.scope.Guard
		return nil
	case id == 46:
		return u.options()
	case id == 47:
		if len(u.items) > 0 {
			u.reload()
		}
		return nil
	case id == 48:
		u.inspect = 0
		u.hand = false
		if u.photo == nil {
			return fmt.Errorf("请先选择照片")
		}
		u.mark = !u.mark
		u.compare = false
		u.show = false
		u.notice = "在照片上拖出包含完整脸部的矩形，松开重新识别"
		return nil

	case id == 42:
		u.fixed = !u.fixed
		return nil
	}
	switch id {
	case 1, 2:
		if u.loading {
			return fmt.Errorf("正在处理照片，请稍候")
		}
		var paths []string
		var err error
		if id == 1 {
			var path string
			path, err = chooseFolder(u.h, "添加照片目录")
			if path != "" {
				paths = []string{path}
			}
		} else {
			paths, err = rtPick(u.h)
		}
		if err != nil || len(paths) == 0 {
			return err
		}
		u.notice = "正在读取照片列表"
		u.loading = true
		u.adding = true
		deep, dest, seq, initial := u.deep, u.dest, u.seq, u.initial
		go func() {
			items, e := rtCollect(paths, deep, dest, initial)
			if items == nil {
				items = []rtItem{}
			}
			u.results <- rtResult{items: items, seq: seq, err: e}
		}()
		return nil
	case 3:
		u.deep = !u.deep
		return nil
	case 4:
		if dir, err := chooseFolder(u.h, "选择 PNG 输出目录"); err != nil {
			return err
		} else if dir != "" {
			u.dest = dir
		}
		return nil
	case 5:
		u.dest = ""
		return nil
	case 6:
		return u.start(true)
	case 7:
		var names []string
		for _, it := range u.q.Items {
			if it.Error != "" {
				names = append(names, filepath.Base(it.Path)+" · "+it.Error)
			}
		}
		if len(names) > 0 {
			u.menu(names)
		}
		return nil
	}
	if len(u.items) == 0 {
		return nil
	}
	e := &u.items[u.index].Edit
	s := u.settings()
	switch {
	case id == 11 || id == 12:
		a, b := &u.undo, &u.redo
		if id == 12 {
			a, b = b, a
		}
		if len(*a) > 0 {
			*b = append(*b, *e)
			*e = (*a)[len(*a)-1]
			*a = (*a)[:len(*a)-1]
			u.changed()
		}
	case id == 13:
		u.remember()
		*e = rtEdit{Base: rtCommercial, Options: e.Options, Regions: e.Regions}
		u.changed()
	case id >= 14 && id <= 17:
		if id == 14 {
			u.hand = false
		}
		u.zoom = []int{0, 1, 2, 4}[id-14]
		u.center()
	case id == 18:
		u.inspect = 0
		if !u.compare {
			u.split = rtSplitScale / 2
		}
		if u.tab == rtMask {
			u.tab = rtLocal
			u.compare = true
			u.changed()
		} else {
			u.compare = !u.compare
		}
		u.show = false
	case id == 19 || id == 127:
		u.inspect = 0
		if u.tab == rtLocal {
			u.tab = rtMask
			u.show = true
		} else if u.tab == rtMask {
			u.tab = rtLocal
			u.show = false
		} else {
			u.show = !u.show
		}
		u.compare = false
		u.changed()
	case id == 20:
		on := u.selected() != len(u.items)
		for i := range u.items {
			u.items[i].Selected = on
		}
	case id == 21:
		u.offset -= 8
		u.strip()
	case id == 22:
		u.offset += 8
		u.strip()
	case id == 23:
		if u.photo != nil && len(u.photo.faces) > 0 {
			var n []string
			for i := range u.photo.faces {
				n = append(n, fmt.Sprintf("人物 %d", i+1))
			}
			if i := u.menu(n); i >= 0 {
				u.face = i
				u.center()
				u.changed()
			}
		}
	case id == 24:
		u.only = !u.only

	case id == 30:
		u.remember()
		s.Protect = !s.Protect
		u.set(s)
	case id == 31:
		if u.selected() == 0 {
			return fmt.Errorf("请先勾选照片")
		}
		if !albumConfirm(u.h, fmt.Sprintf("将当前参数应用到勾选的 %d 张照片中的全部人脸？会重置逐人参数，保留各自的手绘蒙版。", u.selected())) {
			return nil
		}
		u.applySelected(s, e.Options)
		u.notice = "已批量应用参数"
	case id >= 32 && id < 38:
		u.zone = id - 32
		u.changed()
	case id == 40:
		u.remember()
		if u.tab == rtMask {
			e.Manual = nil
			e.Strokes = slices.DeleteFunc(e.Strokes, func(d rtStroke) bool { return d.Face == u.face })
			u.notice = "已清除手绘蒙版，局部修复已保留"
		} else {
			e.Local = slices.DeleteFunc(e.Local, func(pass rtPass) bool { return pass.Free || pass.Face == u.face })
			u.notice = "已清除手绘精修，蒙版已保留"
		}
		u.changed()
	case id >= 60 && id < 68:
		i := u.offset + id - 60
		if i < len(u.items) {
			u.selectItem(i)
		}
	case id >= 70 && id < 78:
		i := u.offset + id - 70
		if i < len(u.items) {
			u.items[i].Selected = !u.items[i].Selected
		}
	}
	return nil
}
func (u *rtUI) center() {
	u.panX = 0
	u.panY = 0
	if u.photo != nil && u.face < len(u.photo.faces) {
		p := u.photo.faces[u.face][1]
		u.panX = p.x - float64(u.photo.size.w/2)
		u.panY = p.y - float64(u.photo.size.h/2)
	}
}
func (u *rtUI) commitNumber() {
	id := u.number
	u.number = 0
	if u.digits == "" || len(u.items) == 0 && !u.beauty && !u.bodyPanel {
		return
	}
	v := 0
	for _, r := range u.digits {
		v = v*10 + int(r-'0')
	}
	i := id - 90
	u.remember()
	if u.tab >= rtLocal && i == 0 {
		u.brush = min(200, max(1, v))
		return
	}
	u.parameter(i, min(100, v))
}
func (u *rtUI) move(p point) {
	defer u.redraw()
	switch {
	case u.drag >= 50 && u.drag < 60:
		if len(u.items) == 0 && !u.beauty && !u.bodyPanel {
			return
		}
		r := u.hit[u.drag]
		value := min(100, max(0, int((p.X-r.Left)*100/max(1, r.Right-r.Left))))
		u.parameter(u.drag-50, value)
	case u.drag == 80:
		u.dragSplit(p.X)
	default:
		u.canvasMove(p)
	}
	u.last = p
}
func (u *rtUI) parameter(i, value int) {
	s := u.settings()
	switch u.tab {
	case 0:
		if u.bodyPanel {
			a := s.bodySettings()
			if u.bodyRegions && i < len(a.Regions) {
				a.Regions[i] = value
			} else if !u.bodyRegions && i < len(a.Controls) {
				if u.bodyDetail {
					i += 5
				}
				if i < len(a.Controls) {
					a.Controls[i] = value
					a.Mode = 4
				}
			}
			s.Body = a
		} else if u.beauty {
			if u.refPanel {
				if i == 0 && s.Match.Target.Count > 0 {
					s.Match.Strength = value
					u.set(s)
				}
				return
			}
			if i >= len(s.Beauty.Knobs) || s.Beauty.Kind == 0 {
				return
			}
			s.Beauty.Knobs[i] = value
		} else if u.texture {
			if i >= len(s.Texture) {
				return
			}
			s.Texture[i] = value
		} else if u.special {
			if i == 8 {
				s.Values[1] = value
			} else if i < len(s.Detail) {
				s.Detail[i] = value
			}
		} else if i == 9 {
			s.Glow = value
		} else if i < 6 {
			s.Values[i] = value
		} else {
			s.Repair[i-6] = value
			if i < 8 {
				s.Protect = false
			}
		}
	case 1:
		switch i {
		case 0:
			s.Zone[u.zone] = value
		case 1:
			s.Feather = value
		case 2:
			u.opacity = value
			return
		}
	case rtLocal, rtMask:
		switch i {
		case 0:
			u.brush = max(1, value*2)
		case 1:
			u.soft = value
		case 2:
			if u.tab == rtLocal {
				u.strength = max(1, value)
			} else {
				u.opacity = max(5, value)
			}
		}
		return
	}
	u.set(s)
}
func (u *rtUI) canvasMove(p point) {
	switch {

	case u.drag == 81 && u.zoom > 0 && u.factor > 0:
		dx, dy := int(p.X-u.last.X), int(p.Y-u.last.Y)
		u.panX -= float64(dx) / u.factor
		u.panY -= float64(dy) / u.factor
	case u.drag == 82 && u.photo != nil && u.layer != nil && u.view.contains(p) && u.canvas().contains(p):
		e := &u.items[u.index].Edit
		if !u.view.contains(u.last) || !u.canvas().contains(u.last) {
			u.last = p
		}
		dx, dy := float64(p.X-u.last.X), float64(p.Y-u.last.Y)
		radius := float64(u.brush) / (2 * min(1, u.factor))
		steps := max(1, int(math.Hypot(dx, dy)/max(1, radius*u.factor*.3)))
		for j := 1; j <= steps; j++ {
			a := float64(j) / float64(steps)
			d := rtStroke{(float64(u.last.X-u.view.Left) + dx*a) / u.factor, (float64(u.last.Y-u.view.Top) + dy*a) / u.factor, radius, float64(u.soft) / 100, u.erase, u.face}
			pass := rtPass{Free: true, Scope: u.scope, Face: u.face, Restore: u.restore, Fixed: u.fixed, Strength: u.strength}
			list := &e.Local
			if u.tab == rtMask {
				pass.Mask = true
				pass.Restore = u.erase
				pass.Fixed = false
				pass.Strength = 100
				list = &e.Manual
			}
			hit, changed := u.layer.dab(u.photo, pass, d, u.pixels, u.mask, pass.Mask)
			if hit {
				if !u.brushHit {
					u.remember()
					*list = append(*list, pass)
				}
				active := &(*list)[len(*list)-1]
				active.Dabs = append(active.Dabs, d)
			}
			u.brushHit = u.brushHit || hit
			u.brushChanged = u.brushChanged || changed
		}
		// Keep a pending parameter/undo render, but never let stale pixels replace a live stroke.
		if u.loading {
			u.seq++
			u.dirty = true
		}
		// Windows defers WM_PAINT under sustained mouse input. Flush a frame
		// periodically so pixels are visible before button-up.
		if time.Since(u.lastBrushFrame) >= time.Second/60 {
			u.redraw()
			user.NewProc("UpdateWindow").Call(u.h)
			u.lastBrushFrame = time.Now()
		}
	}
	u.last = p
}
func (u *rtUI) leftTool(p point) int {
	if u.mark {
		return 83
	}
	if u.compare && math.Abs(float64(p.X-u.splitX())) <= 12 {
		return 80
	}
	if u.zoom > 0 && (u.compare || u.tab < rtLocal || u.hand) {
		return 81
	}
	if u.tab >= rtLocal {
		return 82
	}
	if u.compare {
		return 80
	}
	return 81
}

func (u *rtUI) toolCursor(tool int) bool {
	var id uintptr
	switch {
	case tool == 80:
		id = 32644 // IDC_SIZEWE
	case tool == 81 && u.zoom > 0:
		id = 32649 // IDC_HAND
	default:
		return false
	}
	cur, _, _ := user.NewProc("LoadCursorW").Call(0, id)
	user.NewProc("SetCursor").Call(cur)
	return true
}

func rtProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := rtWindow; u != nil && u.h == h {
		p := point{int32(int16(l)), int32(int16(l >> 16))}
		switch msg {
		case 0x20: // WM_SETCURSOR
			if uint16(l) == 1 && u.photo != nil && !u.running && !u.paused {
				if pos, ok := cursorPoint(); ok {
					user.NewProc("ScreenToClient").Call(h, uintptr(unsafe.Pointer(&pos)))
					if u.canvas().contains(pos) && u.view.contains(pos) && u.toolCursor(u.leftTool(pos)) {
						return 1
					}
				}
			}
		case 0x24:
			if l != 0 {
				r := rect{Right: 1100, Bottom: 660}
				user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), rtStyle, 0)
				m := *(**[5]point)(unsafe.Pointer(&l))
				m[3] = point{min(r.Right-r.Left, m[1].X), min(r.Bottom-r.Top, m[1].Y)}
				return 0
			}
		case wmSize:
			if w != 1 {
				u.width, u.height = int32(l&65535), int32((l>>16)&65535)
				u.redraw()
			}
			return 0
		case wmPaint:
			galleryFrame95(h, u.width, u.height, u.paint)
			return 0
		case 0x14:
			return 1
		case wmTimer:
			if privateMode() || !localProtection.Load() || !vaultGalleryAllowed() {
				user.NewProc("DestroyWindow").Call(h)
				return 0
			}
			u.tick()
			return 0
		case 0x201, 0x204:
			id := 0
			for k, r := range u.hit {
				if r.contains(p) {
					id = k
					break
				}
			}
			if u.number != 0 {
				u.commitNumber()
			}
			if id >= 90 && id <= 99 && !u.running && !u.paused && (len(u.items) > 0 || u.beauty || u.bodyPanel) {
				u.number = id
				u.digits = ""
				user.NewProc("SetFocus").Call(h)
				u.redraw()
				return 0
			}
			if id >= 50 && id < 60 || id == 0 && u.canvas().contains(p) && u.photo != nil && u.view.contains(p) {
				if u.analyzing != nil || u.running || u.paused || (len(u.items) == 0 && !u.beauty && !u.bodyPanel) {
					if u.running || u.paused {
						u.notice = "当前批次参数已锁定，完成或清空任务后可编辑"
						u.redraw()
					}
					return 0
				}
				if id == 0 {
					id = 81
					if msg == 0x201 {
						id = u.leftTool(p)
						if id == 82 {
							u.compare = false
						}
					}
				}
				if u.mark && id >= 80 && msg == 0x201 {
					id = 83
					u.anchor = p
					u.pointer = p
				}
				if id == 82 {
					if u.factor <= 0 {
						return 0
					}
					if u.scope.FaceOnly && u.face >= len(u.photo.faces) {
						u.notice = "未检测到人脸，请关闭仅限人脸"
						u.redraw()
						return 0
					}
					if u.scope.SkinOnly && u.photo.seg == nil {
						u.notice = "皮肤分割不可用，请关闭仅限皮肤"
						u.redraw()
						return 0
					}
					if u.layer == nil {
						u.layer = &rtSheet{}
					}
					u.layer.begin()
					u.brushHit = false
					u.notice = "左键涂抹 · 右键平移"
					u.brushChanged = false
					u.lastBrushFrame = time.Time{}
					if u.tab == rtMask && len(u.mask) == 0 {
						u.mask = make([]byte, u.photo.size.w*u.photo.size.h)
					}
					u.pointer = p
				}
				if id < 60 {
					u.remember()
				}
				u.drag = id
				u.toolCursor(id)
				u.last = p
				user.NewProc("SetCapture").Call(h)
				u.move(p)
			} else if id != 0 {
				if err := u.action(id); err != nil {
					u.notice = err.Error()
				}
			}
			return 0
		case 0x200:
			u.pointer = p
			if u.tab >= rtLocal && !u.compare && u.drag == 0 {
				u.redraw()
			}
			if u.drag != 0 {
				u.move(p)
			}
			return 0
		case 0x202, 0x205, 0x215:
			if (u.drag == 81 || u.drag == 80) && msg != 0x215 && p != u.last {
				u.move(p)
			}
			if u.drag == 83 && msg == 0x202 {
				u.finishMark(p)
			}
			if u.drag == 82 {
				if msg == 0x202 && p != u.last {
					u.move(p)
				}

				if u.tab == rtMask && u.brushHit {
					u.changed()
				}
				if !u.brushHit {
					u.notice = "画笔范围受到限制，请检查仅限人脸、仅限皮肤及五官保护"
				} else if u.tab == rtMask {
					u.notice = "已修改自动精修范围，切到局部精修查看实际效果"
				} else if !u.brushChanged {
					if u.restore {
						u.notice = "此处已经是原图"
					} else {
						u.notice = "此处已达到修复上限"
					}
				} else if u.restore {
					u.notice = "已恢复局部原图"
				} else if u.fixed {
					u.notice = "已按固定强度修复"
				} else {
					u.notice = "已局部修复 · 松开后再涂可继续增强"
				}
				u.redraw()
			}
			u.drag = 0
			if msg != 0x215 {
				user.NewProc("ReleaseCapture").Call()
			}
			return 0
		case 0x100:
			if u.drag != 0 {
				return 0
			}
			if u.number != 0 {
				if w >= 96 && w <= 105 {
					w -= 48
				}
				switch {
				case w >= 48 && w <= 57 && len(u.digits) < 3:
					u.digits += string(rune(w))
				case w == 8 && len(u.digits) > 0:
					u.digits = u.digits[:len(u.digits)-1]
				case w == 13:
					u.commitNumber()
				case w == 27:
					u.number = 0
				}
				u.redraw()
				return 0
			}
			if !u.running && !u.paused && !u.adding && u.analyzing == nil {
				if w == 37 {
					u.selectItem(u.index - 1)
				} else if w == 39 {
					u.selectItem(u.index + 1)
				} else if w == 32 {
					u.action(18)
				}
			}
			return 0
		case 0x10:
			if u.running {
				u.paused = true
				u.notice = "正在保存进度，暂停后可以关闭"
				u.redraw()
				return 0
			}
		case wmDestroy:
			if u.running {
				<-u.batch
			}
			close(u.thumbs.stop)
			rtWindow = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func (u *rtUI) reload() {
	u.photo = nil
	u.pixels = nil
	u.mask = nil
	u.layer = nil
	u.face = 0
	u.mark = false
	u.undo = nil
	u.redo = nil
	u.notice = "正在重新识别…"
	u.changed()
}
func (u *rtUI) finishMark(p point) {
	u.mark = false
	if u.factor <= 0 || u.photo == nil {
		return
	}
	toImage := func(q point) (int, int) {
		return max(0, min(u.photo.size.w, int(float64(q.X-u.view.Left)/u.factor))), max(0, min(u.photo.size.h, int(float64(q.Y-u.view.Top)/u.factor)))
	}
	x, y := toImage(u.anchor)
	xx, yy := toImage(p)
	r := rtROI{min(x, xx), min(y, yy), max(x, xx) - min(x, xx), max(y, yy) - min(y, yy)}
	if r.W < 48 || r.H < 48 {
		u.notice = "请框选至少 48 × 48 像素的完整人脸"
		u.redraw()
		return
	}
	e := &u.items[u.index].Edit
	e.Regions = append(e.Regions, r)
	u.reload()
}
func (o rtOptions) label() string {
	if o.Quality == 1 {
		return "快速"
	}
	if o.Quality == 2 {
		return "极致"
	}
	return "高清"
}
func (u *rtUI) options() error {
	o := u.defaults
	if len(u.items) > 0 {
		o = u.items[u.index].Edit.Options
	}
	names := []string{"高清 · 自动分块", "快速 · 单次检测", "极致 · 分块检测与逐脸分割", "精细皮肤分割", "保护发丝", "全身协调 · 区域设置", "显示身体蒙版", "无脸时单独处理身体皮肤", "清除手动框选", "应用识别设置到勾选照片"}
	for i, v := range []bool{o.Quality == 0, o.Quality == 1, o.Quality == 2, !o.NoSkin, !o.NoHair, false, false, o.Body} {
		names[i] = rtCheck(v) + names[i]
	}
	switch i := u.menu(names); i {
	case 0, 1, 2:
		o.Quality = i
	case 3:
		o.NoSkin = !o.NoSkin
	case 4:
		o.NoHair = !o.NoHair
	case 5, 6:
		if err := u.action(122); err != nil {
			return err
		}
		u.bodyDetail = false
		u.bodyRegions = i == 5
		u.show = i == 6
		u.changed()
		return nil
	case 7:
		o.Body = !o.Body
		o.NoSkin = false
	case 8:
		if len(u.items) > 0 {
			u.items[u.index].Edit.Regions = nil
		}
	case 9:
		for j := range u.items {
			if u.items[j].Selected {
				u.items[j].Edit.Options = o
			}
		}
		u.notice = "已应用到勾选照片"
		return nil
	default:
		return nil
	}
	u.defaults = o
	if len(u.items) > 0 {
		u.items[u.index].Edit.Options = o
		u.reload()
	}
	return nil
}
