package desktop

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	spotToday = iota
	spotLike
	spotRare
	spotNew
	spotHall
	spotReview
	spotPair
)

var spotNames = []string{"今日必看", "猜你喜欢", "遗珠发现", "新图速递", "我的殿堂", "待我评审", "今日搭配"}
var spotHints = []string{"今日 12 选 · 优先近期未播放的作品", "综合近期选择与长期偏好", "入库已满 30 天，近期未播放的高匹配作品", "近 14 天入库的高分作品", "你亲自评为 95 分及以上的作品", "尚未评分、审美与画质判断差异较大的作品", "按当前屏幕数量挑选色彩和谐的组合"}

type spotPick struct {
	row                   catalogRow
	score, interest, rank int
	rated                 bool
}

func spotCandidate(r catalogRow, mode int, now time.Time, weights map[string]int) (spotPick, bool) {
	if r.Path == "" || r.Digest == "" || r.Broken || r.Snooze > now.Unix() || vaultHidden(r.Path) || sensitivePending(r.Digest) || skipRecommendation(r.Digest) {
		return spotPick{}, false
	}
	rating, rated := personalRating(r.Digest)
	if mode == spotHall && (!rated || rating.Score < 95) || mode == spotReview && (rated || r.AI == nil) {
		return spotPick{}, false
	}
	if mode == spotNew && r.Added < now.AddDate(0, 0, -14).Unix() {
		return spotPick{}, false
	}
	stale := now.AddDate(0, 0, -30).Unix()
	if mode == spotRare && (r.Added == 0 || r.Added > stale || r.LastPlayed > stale) {
		return spotPick{}, false
	}
	p := dnaMatch(r.Digest, r.AutoTags, tasteInterest(tasteFor(r.AutoTags), nil, r.Digest, aiInterest(r.AutoTags, weights)))
	score := r.Quality
	if r.AI != nil && r.AI.Version == aiVersion {
		score = aiMix(*r.AI, p)
	}
	if rated {
		score = rating.Score
	}
	rank := score*3 + p*4
	switch mode {
	case spotToday, spotPair:
		rank = aiRank("daily", r.Path, now.Format(time.DateOnly), score, p, r.Plays) + p*2
		if r.LastPlayed > now.AddDate(0, 0, -7).Unix() {
			rank -= 180
		}
	case spotRare:
		if p < 60 {
			return spotPick{}, false
		}
	case spotNew:
		if score < 75 {
			return spotPick{}, false
		}
		rank = score*3 + p*2 + int((r.Added-now.Unix())/86400)*6
	case spotHall:
		rank = score
	case spotReview:
		rank = 2*max(score-p, p-score) - max(50-p, p-50)
	}
	return spotPick{r, score, p, rank, rated}, true
}
func spotOrder(a, b spotPick) int {
	if a.rank != b.rank {
		return b.rank - a.rank
	}
	return strings.Compare(a.row.Path, b.row.Path)
}
func spotDistinct(a, b spotPick) bool {
	return a.row.Digest != b.row.Digest && (a.row.DHash == 0 || b.row.DHash == 0 || bits.OnesCount64(a.row.DHash^b.row.DHash) > 4)
}
func spotBest(picks []spotPick, mode, screens int) []spotPick {
	limit := 12
	if mode == spotPair {
		limit = max(2, screens)
	}
	var out []spotPick
	for len(out) < limit {
		best := -1
		score := -1 << 30
		for i, p := range picks {
			n := p.rank
			for _, q := range out {
				if p.row.Digest == q.row.Digest || mode != spotHall && !spotDistinct(p, q) {
					n = -1 << 30
					break
				}
				if mode == spotPair {
					n += smartPairScore(pairHarmony, 1, &q.row, &p.row) * 7
				}
			}
			if n > score {
				best = i
				score = n
			}
			if best >= 0 && mode != spotPair {
				break
			}
		}
		if best < 0 {
			break
		}
		out = append(out, picks[best])
	}
	return out
}

// Keep only a bounded pool. Tag scoring and cached local vectors suffice on
// this surface, so opening the page cannot start inference or a download.
func spotList(ctx context.Context, c *localCatalog, mode, screens int, now time.Time) []spotPick {
	if c == nil || aiPrivate.Load() {
		return nil
	}
	weights := aiProfile()
	excluded := aiExcluded.Load()
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	const budget = 160
	pool := make([]spotPick, 0, budget+1)
	for _, key := range keys {
		if ctx.Err() != nil || aiPrivate.Load() {
			return nil
		}
		if excluded != nil && (*excluded)[key] {
			continue
		}
		c.mu.RLock()
		r := c.rows[key]
		if r == nil {
			c.mu.RUnlock()
			continue
		}
		row := *r
		c.mu.RUnlock()
		p, ok := spotCandidate(row, mode, now, weights)
		if !ok || len(pool) == budget && spotOrder(p, pool[budget-1]) >= 0 {
			continue
		}
		i, _ := slices.BinarySearchFunc(pool, p, spotOrder)
		pool = slices.Insert(pool, i, p)
		if len(pool) > budget {
			pool = pool[:budget]
		}
	}
	return spotBest(pool, mode, screens)
}

const spotClass = "WallpaperFlowPrivatePicks"
const (
	spotTab     = 15110 + iota
	spotExplain = 15130 + iota
	spotRefresh
	spotUse
)

type spotUI struct {
	h          uintptr
	mode, pick int
	buttons    map[uintptr]uintptr
	thumbs     *galleryThumbs
	picks      []spotPick
	press      overviewPress
	pending    chan []spotPick
	cancel     context.CancelFunc
	model      *tasteModel
	day        string
}

var spot *spotUI
var spotRegistered bool

func spotWindow() uintptr {
	if spot != nil {
		return spot.h
	}
	return 0
}
func closeSpot() {
	if spot != nil {
		user.NewProc("DestroyWindow").Call(spot.h)
	}
}
func openSpot() error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if spot == nil {
		if !spotRegistered {
			if e := register(spotClass, spotProc, whiteBrush); e != nil {
				return e
			}
			spotRegistered = true
		}
		h, e := centered(spotClass, tr("拾景 · 私人精选"), 952, 618, 0x02c80000)
		if e != nil {
			return e
		}
		setupSpot(h)
	}
	displayForm(spot.h)
	return nil
}
func setupSpot(h uintptr) {
	u := &spotUI{h: h, buttons: map[uintptr]uintptr{}, thumbs: newGalleryThumbs()}
	spot = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, s string, x, y, w int32) {
		u.buttons[id] = formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, 35, id)
	}
	for i, s := range spotNames {
		btn(spotTab+uintptr(i), s, 20+131*int32(i), 69, 124)
	}
	btn(spotRefresh, "刷新", 816, 18, 115)
	btn(spotExplain, "审美分析", 668, 18, 137)
	btn(spotUse, "应用整组", 775, 563, 156)
	user.NewProc("SetTimer").Call(h, 1, 180, 0)
	u.load(spotToday)
}
func (u *spotUI) load(mode int) {
	if u.cancel != nil {
		u.cancel()
	}
	u.model = activeTaste.Load()
	now := time.Now()
	u.day = now.Format(time.DateOnly)
	u.mode, u.pick, u.picks, u.press = mode, 0, nil, overviewPress{}
	u.thumbs.update(nil)
	deskShow(u.buttons[spotUse], mode == spotPair)
	for id, h := range u.buttons {
		if id == spotUse || id == spotExplain {
			user.NewProc("EnableWindow").Call(h, 0)
		}
		user.NewProc("InvalidateRect").Call(h, 0, 0)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan []spotPick, 1)
	u.cancel, u.pending = cancel, ch
	c, screens := catalogLive.Load(), len(displays.screens)
	go func() { ch <- spotList(ctx, c, mode, screens, now) }()
	u.redraw()
}
func (u *spotUI) redraw() { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *spotUI) tick() {
	if privateMode() || vaultLocked() {
		closeSpot()
		return
	}
	if activeTaste.Load() != u.model || u.day != time.Now().Format(time.DateOnly) {
		u.load(u.mode)
		return
	}
	select {
	case picks := <-u.pending:
		u.pending = nil
		var paths []string
		for _, p := range picks {
			if !dailyVisible(p.row.Path) {
				continue
			}
			u.picks = append(u.picks, p)
			paths = append(paths, studioThumb(aiCard{Item: p.row.CatalogItem}))
		}
		if len(u.picks) > 0 {
			user.NewProc("EnableWindow").Call(u.buttons[spotExplain], 1)
		}
		if len(u.picks) == len(displays.screens) && len(u.picks) > 1 {
			user.NewProc("EnableWindow").Call(u.buttons[spotUse], 1)
		}
		u.thumbs.update(paths)
		u.redraw()
	default:
		if u.thumbs.changed() {
			u.redraw()
		}
	}
}
func (u *spotUI) paths() []string {
	var paths []string
	for _, p := range u.picks {
		if !dailyVisible(p.row.Path) || skipRecommendation(p.row.Digest) {
			return nil
		}
		paths = append(paths, p.row.Path)
	}
	return paths
}
func (u *spotUI) use() error {
	paths := u.paths()
	if u.mode != spotPair || len(paths) < 2 || len(paths) != len(displays.screens) || wall == nil || displays.busy || len(wall.locks) > 0 || plan.Paused || len(plan.Dirs) > 0 || mirrorMode() || panoramaActive() {
		return errors.New(tr("请先连接多屏、解锁并使用独立壁纸。"))
	}
	rec := pairSceneRecord{Paths: paths}
	for _, m := range displays.screens {
		rec.Devices = append(rec.Devices, m.id)
	}
	set, e := rec.arrange(displays.screens)
	if e != nil {
		return e
	}
	return restoreSet(set)
}
func spotTile(i int) rect {
	x, y := int32(20+230*(i%4)), int32(121+146*(i/4))
	return rect{x, y, x + 221, y + 137}
}
func (u *spotUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 952, 618}, bg, bg, 0)
	if privateMode() || vaultLocked() {
		return
	}
	label(dc, rect{20, 9, 192, 57}, tr("私人精选"), desk.title, ink, 0)
	label(dc, rect{206, 12, 658, 56}, u.day+"     /     "+taste5Name(), font, teal, 0x8000)
	if len(u.picks) == 0 {
		s := "暂无匹配作品，请切换栏目或添加图片"
		if u.pending != nil {
			s = "正在本机挑选…"
		}
		label(dc, rect{20, 223, 932, 329}, tr(s), boldFont, muted, 1)
	}
	for i, p := range u.picks {
		b := spotTile(i)
		edge := uintptr(studioLine)
		if u.pick == i {
			edge = teal
		}
		box(dc, b, white, edge, 12)
		img := rect{b.Left + 3, b.Top + 3, b.Right - 3, b.Bottom - 30}
		(&studioUI{thumbs: u.thumbs}).picture(dc, aiCard{Item: p.row.CatalogItem}, img)
		name := filepath.Base(p.row.Path)
		if u.mode == spotPair {
			name = fmt.Sprintf(tr("显示器 %d"), i+1)
		}
		label(dc, rect{b.Left + 10, b.Bottom - 30, b.Right - 74, b.Bottom - 2}, name, smallFont, ink, 0x8000)
		source := "AI"
		if p.rated {
			source = tr("我")
		} else if p.row.AI == nil {
			source = tr("画质")
		}
		label(dc, rect{b.Right - 78, b.Bottom - 30, b.Right - 9, b.Bottom - 2}, fmt.Sprintf("%s %d", source, p.score), boldFont, teal, 2)
	}
	label(dc, rect{22, 559, 762, 603}, tr(spotHints[u.mode]), smallFont, muted, 0x8000)
	if u.mode != spotPair {
		label(dc, rect{755, 559, 932, 603}, tr("双击全屏查看"), smallFont, teal, 2)
	}
}
func (u *spotUI) action(id uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	switch {
	case id == 2:
		closeSpot()
	case id == spotUse:
		return u.use()
	case id == spotRefresh:
		u.load(u.mode)
	case id == spotExplain && u.pick < len(u.picks):
		if paths := u.paths(); u.pick < len(paths) {
			return openTaste5(paths[u.pick])
		}
	case id >= spotTab && id < spotTab+uintptr(len(spotNames)):
		u.load(int(id - spotTab))
	}
	return nil
}
func spotProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := spot; u != nil && u.h == h {
		switch msg {
		case wmDestroy:
			spot = nil
			if u.cancel != nil {
				u.cancel()
			}
			close(u.thumbs.stop)
			return 0
		case wmTimer:
			u.tick()
			return 0
		case 0x2b:
			return reviewButton(l, w == spotTab+uintptr(u.mode) || w == spotUse)
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmCommand:
			if w>>16 == 0 {
				describeError(u.action(w & 0xffff))
			}
			return 0
		case 0x201, 0x203:
			p := point{int32(int16(l)), int32(int16(l >> 16))}
			if privateMode() || vaultLocked() {
				return 0
			}
			for i, pick := range u.picks {
				if !spotTile(i).contains(p) {
					continue
				}
				tick, _, _ := user.NewProc("GetMessageTime").Call()
				press := overviewPress{p, uint32(tick), i, pick.row.Path}
				open := u.press.matches(press, msg == 0x203)
				u.pick, u.press = i, press
				u.redraw()
				if open {
					u.press = overviewPress{}
					if paths := u.paths(); i < len(paths) {
						describeError(photoSequence(paths, i).open(clickScreen(h, p), u.thumbs))
					}
				}
				return 0
			}
			u.press = overviewPress{}
		}
	}
	n, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return n
}
func init() {
	for i, name := range []string{"Today", "For you", "Rediscover", "New", "Hall of fame", "Review", "Pairings"} {
		english[spotNames[i]] = name
	}
	for i, hint := range []string{"12 daily picks, favoring photos not played recently", "Recent and long-term preferences", "Older matches that have not played for 30 days", "High scores added in the past 14 days", "Photos you rated 95 or higher", "Unrated photos with uncertain matches", "A harmonious set for your screens"} {
		english[spotHints[i]] = hint
	}
	for zh, en := range map[string]string{"私人精选": "My picks", "拾景 · 私人精选": "WallpaperFlow · My picks", "审美分析": "Explain", "应用整组": "Apply set", "双击全屏查看": "Double-click to open", "暂无匹配作品，请切换栏目或添加图片": "No matches. Try another category or add photos.", "正在本机挑选…": "Choosing locally…", "请先连接多屏、解锁并使用独立壁纸。": "Connect and unlock your screens and use individual wallpapers.", "审美档案": "Profiles", "智能整理": "Organize"} {
		english[zh] = en
	}
}
