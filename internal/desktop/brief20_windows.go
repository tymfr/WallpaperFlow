package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unsafe"
)

// Only transient path + digest pairs from the authorized people index.
// Revoking consent clears these together with the index in publishPeople95.
var briefPending20 []personRef95

type briefData20 struct {
	at                                 time.Time
	midnight                           int64
	floor                              int
	scores, predicted, low, duplicates int
	fresh, matches, study              []string
	favorites, excluded                map[string]bool
	newest                             int64
	topTaste                           int
}

func newBrief20(now time.Time, floor int, favorites, excluded []string) briefData20 {
	if floor < 1 || floor > 100 {
		floor = 60
	}
	d := briefData20{at: now, floor: floor, midnight: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixNano(), favorites: map[string]bool{}, excluded: map[string]bool{}}
	for _, p := range favorites {
		d.favorites[catKey(p)] = true
	}
	for _, p := range excluded {
		d.excluded[catKey(p)] = true
	}
	return d
}

// Use the inbox's ingest date, not the EXIF capture time. Maintenance covers
// the whole library; a user's exclusion must still prevent recommendations.
func (d *briefData20) add(r catalogRow, score reviewScore, taste int, recommend bool) {
	if r.Path == "" || r.Broken || r.Digest == "" {
		return
	}
	stamp := r.Ingested95
	if stamp == 0 {
		stamp = r.Added * 1e9
	}
	if stamp >= d.midnight && stamp <= d.at.UnixNano() {
		d.fresh = append(d.fresh, r.Path)
		if stamp > d.newest {
			d.newest = stamp
			d.fresh[0], d.fresh[len(d.fresh)-1] = r.Path, d.fresh[0]
		}
	}
	if score.ai >= 0 {
		d.scores++
		if score.ai < d.floor {
			d.low++
		}
	}
	if taste >= 0 {
		d.predicted++
	}
	if r.DuplicateOf != "" {
		d.duplicates++
	}
	key := catKey(r.Path)
	if d.excluded[key] {
		return
	}
	if score.mine >= 90 || d.favorites[key] {
		d.study = append(d.study, r.Path)
	}
	if recommend && taste >= 80 && r.DuplicateOf == "" && !r.HealthMark && r.Snooze <= d.at.Unix() {
		d.matches = append(d.matches, r.Path)
		if taste > d.topTaste {
			d.topTaste = taste
			d.matches[0], d.matches[len(d.matches)-1] = r.Path, d.matches[0]
		}
	}
}

func briefShoot20(paths []string) error {
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	if len(paths) > 0 {
		for i, p := range paths {
			if studyAllowed(p) {
				return openStudioSequence(p, psShoot110, photoSequence(paths, i))
			}
		}
		return noResults95()
	}
	if path := flowPath(flowSlot()); studyAllowed(path) {
		return openPhotoStudio(path, psShoot110)
	}
	return openShoot110()
}

const briefClass20 = "WallpaperFlowBrief20"
const (
	briefNew20 = 20 + iota
	briefTaste20
	briefLearn20
	briefDupe20
	briefLow20
	briefPeople20
	briefDevices20
)

var briefRegistered20 bool
var brief20 briefWindow20

type briefWindow20 struct {
	h                    uintptr
	cards                [7]uintptr
	names, counts, hints [7]string
	pictures             [3]deskPreview
	progress, note       string
	data                 briefData20
	catalog              *localCatalog
	keys                 []string
	pos                  int
	revision             uint64
	done                 bool
	last                 time.Time
}

func openBrief20() error {
	if privateMode() {
		return errPrivateData
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if brief20.h == 0 {
		if !briefRegistered20 {
			if err := register(briefClass20, briefProc20, whiteBrush); err != nil {
				return err
			}
			briefRegistered20 = true
		}
		h, err := centered(briefClass20, iqText("拾景 · 摄影日报", "WallpaperFlow · Daily brief"), 824, 500, 0x02ca0000)
		if err != nil {
			return err
		}
		setWindowIcons(h)
		themeFrame(h)
		setupBrief20(h)
	}
	brief20.start(time.Now())
	displayForm(brief20.h)
	return nil
}

func setupBrief20(h uintptr) {
	brief20 = briefWindow20{h: h}
	u := &brief20
	u.names = [7]string{
		iqText("今日新入库", "Added today"), iqText("为你推荐", "For you"), iqText("复刻练习", "Recreate"),
		iqText("重复副本", "Duplicates"), iqText("低分复核", "Low scores"), iqText("人物待确认", "People review"), iqText("设备同步", "Sync"),
	}
	btn := func(text string, x, y, w, ht int32, id uintptr) uintptr {
		return formControl(h, "BUTTON", text, 0x1000b, x, y, w, ht, id)
	}
	for i, n := range u.names {
		if i < 3 {
			u.cards[i] = btn(n, 22+int32(i)*264, 78, 252, 192, briefNew20+uintptr(i))
		} else {
			u.cards[i] = btn(n, 22+int32(i-3)*198, 287, 186, 107, briefNew20+uintptr(i))
		}
	}
	btn(tr("刷新数据"), 680, 22, 122, 36, 10)
	btn(tr("今日精选"), 22, 439, 125, 38, 11)
	btn(iqText("新片收件箱", "Inbox"), 158, 439, 129, 38, 12)
	btn(iqText("我想拍出这样的照片", "Recreate wallpaper"), 298, 439, 218, 38, 13)
	btn(tr("关闭"), 681, 439, 121, 38, 2)
}

func (u *briefWindow20) start(now time.Time) {
	u.data = newBrief20(now, prefs.ScoreGate.Minimum, prefs.Favorites, prefs.Excluded)
	u.catalog = catalogLive.Load()
	u.revision = catalogRevision()
	u.keys = nil
	if c := u.catalog; c != nil {
		c.mu.RLock()
		u.keys = slices.Clone(c.paths)
		c.mu.RUnlock()
	}
	u.pos = 0
	u.done = false
	u.pictures = [3]deskPreview{}
	u.last = now
	u.note = ""
	user.NewProc("SetTimer").Call(u.h, 1, 35, 0)
	u.progress = iqText("正在读取本机图库…", "Reading local library…")
	u.refresh()
}

func (u *briefWindow20) invalidate(r rect) {
	user.NewProc("InvalidateRect").Call(u.h, uintptr(unsafe.Pointer(&r)), 0)
}

// A short UI slice keeps the form responsive during a 100k-photo scan.
// Release the catalog lock before consulting score, privacy and taste data.
func (u *briefWindow20) step(now time.Time) {
	if privateMode() || !vaultGalleryAllowed() {
		user.NewProc("DestroyWindow").Call(u.h)
		return
	}
	if u.catalog != catalogLive.Load() || now.Year() != u.data.at.Year() || now.YearDay() != u.data.at.YearDay() {
		u.start(now)
	}
	if !u.done {
		until := time.Now().Add(5 * time.Millisecond)
		for u.pos < len(u.keys) {
			k := u.keys[u.pos]
			u.pos++
			if r, ok := scoreRow(k); ok && !r.Broken && r.Digest != "" && !vaultHidden(r.Path) && !sensitivePending(r.Digest) {
				if r.DuplicateOf != "" {
					if other, ok := scoreRow(r.DuplicateOf); !ok || other.Broken || vaultHidden(other.Path) || sensitivePending(other.Digest) {
						r.DuplicateOf = ""
					}
				}
				_, pref := photoScore85(&r)
				eligible := pref >= 80 && !skipRecommendation(r.Digest) && (!prefs.ScoreGate.active() || prefs.ScoreGate.acceptsRow(&r))
				u.data.add(r, rowScore(&r), pref, eligible)
			}
			if u.pos%32 == 0 && time.Now().After(until) {
				break
			}
		}
		if u.pos == len(u.keys) {
			u.keys = nil
			u.done = true
			u.last = now
			u.progress = iqText("今日新增按本机入库时间统计，其余为全库快照。各项可能重叠。", "Arrivals use local ingest time. Other counts span the library and may overlap.")
			u.refresh()
			user.NewProc("SetTimer").Call(u.h, 1, 260, 0)
		} else if now.Sub(u.last) > 300*time.Millisecond {
			u.progress = fmt.Sprintf(iqText("本机统计中   %d / %d", "Reviewing   %d / %d"), u.pos, len(u.keys))
			u.last = now
			u.invalidate(rect{21, 397, 804, 434})
		}
		return
	}
	if now.Sub(u.last) > 3*time.Second {
		u.last = now
		if catalogRevision() != u.revision {
			u.progress = iqText("图库有更新，点击「刷新数据」重新统计。", "Library changed. Refresh the report to update counts.")
			u.invalidate(rect{21, 397, 804, 434})
		}
		u.status()
	}
	for i, p := range u.pictures {
		if p.waiting {
			flowLoad(&u.pictures[i], p.file, 236, 106, true)
			if !u.pictures[i].waiting {
				user.NewProc("InvalidateRect").Call(u.cards[i], 0, 0)
			}
		}
	}
}

func (u *briefWindow20) status() {
	s := iqText("未启用", "Off")
	if peopleAccess95() {
		s = iqText("等待索引", "Indexing")
		if confirmed95 != nil {
			n := 0
			for _, r := range briefPending20 {
				if personVisible(personMember{Path: r.path, Digest: r.digest}) {
					n++
				}
			}
			s = fmt.Sprint(n)
		}
	}
	u.update(5, s, iqText("去复核建议", "Check suggestions"))
	state := briefCloudLabel20()
	if _, short, ok := strings.Cut(state, "·"); ok {
		state = strings.TrimSpace(short)
	}
	u.update(6, state, iqText("查看设备与差异", "Compare devices"))
}

func (u *briefWindow20) update(i int, count, hint string) {
	if u.counts[i] == count && u.hints[i] == hint {
		return
	}
	u.counts[i], u.hints[i] = count, hint
	setText(u.cards[i], u.names[i]+"  "+count+"  "+hint)
	user.NewProc("InvalidateRect").Call(u.cards[i], 0, 0)
}

func (u *briefWindow20) refresh() {
	d := u.data
	u.invalidate(rect{0, 0, 824, 500})
	u.status()
	if !u.done {
		for i := 0; i < 5; i++ {
			u.update(i, "…", "")
		}
		return
	}
	u.update(0, fmt.Sprint(len(d.fresh)), iqText("从本地零点起", "Since midnight"))
	u.update(1, fmt.Sprint(len(d.matches)), iqText("喜爱预测 ≥ 80", "Preference ≥ 80"))
	if d.predicted == 0 {
		u.update(1, "—", iqText("暂无预测 · 去训练", "Train preferences"))
	}
	u.update(2, fmt.Sprint(len(d.study)), iqText("收藏或我评 ≥ 90", "Favorites or my score ≥ 90"))
	u.update(3, fmt.Sprint(d.duplicates), iqText("内容相同 · 去比较", "Compare identical files"))
	u.update(4, fmt.Sprint(d.low), fmt.Sprintf(iqText("AI 低于 %d · 去复核", "Review AI below %d"), d.floor))
	if d.scores == 0 {
		u.update(4, "—", iqText("暂无 AI 分 · 去分析", "No AI scores · Analyze"))
	}
	// When categories overlap, prefer different covers where possible.
	groups := [3][]string{d.fresh, d.matches, d.study}
	order := []int{0, 1, 2}
	slices.SortStableFunc(order, func(a, b int) int { return len(groups[a]) - len(groups[b]) })
	used := map[string]bool{}
	for _, i := range order {
		paths := groups[i]
		if len(paths) == 0 {
			continue
		}
		cover := paths[0]
		for _, p := range paths {
			if !used[p] {
				cover = p
				break
			}
		}
		used[cover] = true
		if !vaultHidden(cover) && !viewerPending(cover) {
			flowLoad(&u.pictures[i], cover, 236, 106, true)
		}
	}
}

func (u *briefWindow20) action(id uintptr) error {
	if id == 2 {
		user.NewProc("DestroyWindow").Call(u.h)
		return nil
	}
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	if !u.done && id >= briefNew20 && id <= briefLow20 {
		return fmt.Errorf("%s", u.progress)
	}
	switch id {
	case 10:
		u.start(time.Now())
	case 11:
		return openJournal()
	case 12:
		return openInbox95()
	case 13:
		return briefShoot20(nil)
	case briefNew20:
		if len(u.data.fresh) == 0 {
			return openInbox95()
		}
		return openGalleryPaths95(u.names[0], u.data.fresh)
	case briefTaste20:
		if len(u.data.matches) == 0 {
			return openTastePairs85()
		}
		return openGalleryPaths95(u.names[1], u.data.matches)
	case briefLearn20:
		return briefShoot20(u.data.study)
	case briefDupe20:
		return openDuplicates()
	case briefLow20:
		if u.data.scores == 0 {
			return openAIDesk()
		}
		return openScoreBrowser(u.data.floor)
	case briefPeople20:
		if err := openPeople(false); err != nil {
			return err
		}
		if v := peopleView; v != nil && peopleAccess95() {
			if send(v.edit, 0xb8, 0, 0) != 0 {
				return nil
			}
			setText(v.search, "")
			v.searchAlbums(pendingPeople)
		}
	case briefDevices20:
		openCloud20()
	}
	return nil
}

func (u *briefWindow20) paintCard(d drawItem) {
	i := int(d.ID) - briefNew20
	if i < 0 || i >= len(u.cards) {
		drawReviewButton(d, d.ID == 13)
		return
	}
	dc, r := d.DC, d.Bounds
	box(dc, r, bg, bg, 0)
	edge, fill := uintptr(studioLine), uintptr(white)
	if d.State&0x210 == 0x10 || d.State&1 != 0 {
		edge = teal
		fill = pale
	}
	box(dc, r, fill, edge, 16)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	if i < 3 {
		c := &u.pictures[i]
		frame := rect{8, 8, 244, 114}
		if len(c.pixels) > 0 && !vaultHidden(c.file) && !viewerPending(c.file) {
			flowRound(dc, frame, 12, func() { flowBlit(dc, 8, 8, 236, 106, c.pixels) })
		} else {
			box(dc, frame, pale, pale, 12)
			label(dc, frame, []string{"\ue896", "\ue735", "\ue722"}[i], desk.symbol, teal, 1)
		}
		label(dc, rect{17, 118, 147, 158}, u.names[i], boldFont, ink, 0x8000)
		label(dc, rect{137, 118, 234, 158}, u.counts[i], desk.number, teal, 2|0x8000)
		label(dc, rect{17, 153, 236, 183}, u.hints[i], smallFont, muted, 0x8000)
	} else {
		label(dc, rect{16, 7, 170, 36}, u.names[i], font, muted, 0x8000)
		f := desk.number
		if i == 6 || len([]rune(u.counts[i])) > 6 {
			f = boldFont
		}
		label(dc, rect{16, 33, 174, 73}, u.counts[i], f, teal, 0x8000)
		label(dc, rect{16, 70, 174, 100}, u.hints[i], smallFont, muted, 0x8000)
	}
}

func briefProc20(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := &brief20
	if h == u.h && h != 0 {
		switch msg {
		case wmDestroy:
			brief20 = briefWindow20{}
			return 0
		case wmTimer:
			u.step(time.Now())
			return 0
		case wmCommand:
			if w>>16 == 0 {
				u.note = ""
				if err := u.action(w & 0xffff); err != nil {
					u.note = err.Error()
				}
				if h == u.h {
					u.invalidate(rect{21, 397, 804, 434})
				}
			}
			return 0
		case 0x14:
			return 1
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			bufferedRect(d.DC, d.Bounds, func(dc uintptr) { item := *d; item.DC = dc; u.paintCard(item) })
			return 1
		case wmPaint:
			var ps paintStruct
			dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			bufferedRect(dc, ps.Paint, func(dc uintptr) {
				box(dc, rect{0, 0, 824, 500}, bg, bg, 0)
				if privateMode() || !vaultGalleryAllowed() {
					return
				}
				label(dc, rect{22, 12, 204, 63}, tr("摄影日报"), desk.title, ink, 0x8000)
				label(dc, rect{209, 15, 664, 63}, homeGreeting(u.data.at)+"    /    "+u.data.at.Format("2006.01.02    15:04"), font, muted, 0x8000)
				s := u.progress
				if u.note != "" {
					s = u.note
				}
				label(dc, rect{23, 398, 801, 431}, s, smallFont, muted, 0x8000)
			})
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
