package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type artOptions struct {
	Clock, Date                                    bool `json:",omitempty"`
	Theme, Seconds, Idle                           int
	Zoom, Dissolve, Film, Info, Saver, Mirror, Fit bool
	Music                                          string
}

func (o artOptions) normalized() artOptions {
	if o.Seconds == 0 {
		o.Seconds = 15
		o.Zoom, o.Dissolve, o.Info = true, true, true
	}
	return o
}
func (o artOptions) valid() bool {
	return (o.Seconds == 0 || o.Seconds >= 5 && o.Seconds <= 600) && o.Idle >= 0 && o.Idle <= 240 && o.Theme >= 0 && o.Theme < len(artThemes) && (o.Music == "" || artAudioFile(o.Music))
}
func artAudioFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return (ext == ".wav" || ext == ".mp3") && !strings.ContainsAny(path, "\"\r\n\x00") && privacyLocalPath(path) && !vaultHidden(path)
}

const artRated = 11
const artToday = 12

var artThemes = []string{"摄影主题展 · 自动策展", "本地精选", "我的收藏", "山海之间", "城市几何", "人物与街头", "暮色与星空", "四季流转", "暖光记忆", "冷调诗篇", "黑白与极简", "个人展 · 我的评分 90+", "那年今日 · 往年同日"}

type artShot struct {
	standalone         bool
	path, meta, digest string
	theme, rank        int
}

func artPermitted(s artShot, theme int) bool {
	if skipRecommendation(s.digest) || sensitivePending(s.digest) {
		return false
	}
	if theme == artRated && !s.standalone {
		r, ok := personalRating(s.digest)
		return ok && r.Score >= 90
	}
	return true
}

func artSubject(row *catalogRow) int {
	name := strings.ToLower(filepath.Base(row.Path))
	has := func(keys ...string) bool {
		if sceneHas(row, keys...) {
			return true
		}
		for _, k := range keys {
			if strings.Contains(name, k) {
				return true
			}
		}
		return false
	}
	switch {
	case has("人像", "街头", "人物", "纪实", "portrait", "street"):
		return 5
	case has("夜色", "星空", "夜景", "星河", "暮色", "晚霞", "夕阳", "日落", "夜间桌面", "night", "sunset"):
		return 6
	case has("城市", "建筑", "几何", "都市", "city", "urban"):
		return 4
	case has("春天", "夏天", "秋天", "冬天", "春季", "夏季", "秋季", "冬季", "樱花", "雪景", "枫叶", "autumn", "winter", "summer", "spring"):
		return 7
	case has("山", "海", "花卉", "湖泊", "日出", "风光", "自然", "自然风光", "森林", "海洋", "草原", "风景", "植物", "绿色调", "mountain", "ocean", "forest"):
		return 3
	case has("黑白", "中性色", "极简", "简约", "minimal"):
		return 10
	case has("暖色调", "暖色", "金色", "暖光", "warm"):
		return 8
	case has("冷色调", "蓝色", "冷色", "blue"):
		return 9
	case row.Brightness < .27 && row.Width > 0:
		return 6
	case row.Brightness >= .61:
		return 8
	}
	return 9
}
func samePhotoDay(capture string, at time.Time) bool {
	if len(capture) < 10 {
		return false
	}
	date, e := time.Parse(time.DateOnly, strings.ReplaceAll(capture[:10], ":", "-"))
	return e == nil && date.Year() > 0 && date.Year() < at.Year() && date.Month() == at.Month() && date.Day() == at.Day()
}
func artDescribe(row *catalogRow) string {
	parts := []string{}
	if s := strings.TrimSpace(row.Camera); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(row.Captured); s != "" {
		if at, err := time.Parse("2006:01:02 15:04:05", s); err == nil {
			s = at.Format("2006-01-02  15:04")
		}
		parts = append(parts, s)
	}
	if row.Width > 0 && row.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d × %d", row.Width, row.Height))
	}
	return strings.Join(parts, "    /    ")
}

type artProgram struct {
	shots []artShot
	count [artToday + 1]int
	today []artShot
	rated []artShot
}

func (p artProgram) selectTheme(theme int) []artShot {
	shots := p.shots
	if theme == artToday {
		shots = p.today
	}
	if theme == artRated {
		shots = p.rated
	}
	out := make([]artShot, 0, len(shots))
	for _, s := range shots {
		if !artPermitted(s, theme) || theme >= 3 && theme != artRated && theme != artToday && theme != s.theme || theme == 2 && pathIndex(prefs.Favorites, s.path) < 0 {
			continue
		}
		if allowed(s.path) {
			out = append(out, s)
		}
	}
	if theme == 1 || theme == 2 {
		slices.SortStableFunc(out, func(a, b artShot) int { return b.rank - a.rank })
	}
	return out
}

// Keep a bounded shortlist for each chapter. No pixels, EXIF GPS fields,
// catalogue vectors or database cursors are held by the exhibition player.
type artBuilder struct {
	now                 time.Time
	dirs                []string
	selected, denied    map[string]bool
	favOnly             bool
	pools               [11][]artShot
	stars, rated, today []artShot
	savedRatings        map[string]photoRating
	blocked             map[string]bool
}

func newArtBuilder(dirs []string) *artBuilder {
	b := &artBuilder{now: time.Now(), dirs: slices.Clone(dirs), selected: map[string]bool{}, denied: map[string]bool{}, favOnly: favorOnly()}
	for _, p := range prefs.Favorites {
		b.selected[catKey(p)] = true
	}
	for _, p := range prefs.Excluded {
		b.denied[catKey(p)] = true
	}
	return b
}
func artInsert(list []artShot, shot artShot) []artShot {
	const limit = 48
	if len(list) >= limit && shot.rank <= list[len(list)-1].rank {
		return list
	}
	at, _ := slices.BinarySearchFunc(list, shot, func(a, b artShot) int { return b.rank - a.rank })
	list = slices.Insert(list, at, shot)
	return list[:min(limit, len(list))]
}
func (b *artBuilder) add(row *catalogRow) {
	if skipRecommendation(row.Digest) || b.blocked[row.Digest] {
		return
	}
	rating, rated := personalRating(row.Digest)
	if !rated && b.savedRatings != nil {
		rating, rated = b.savedRatings[row.Digest]
	}
	if rated && rating.Score < recommendMinRating {
		return
	}
	k := catKey(row.Path)
	star := b.selected[k]
	if row.Path == "" || row.Broken || sensitivePending(row.Digest) || row.Snooze > b.now.Unix() || b.denied[k] || b.favOnly && !star || vaultHidden(row.Path) || !pathUnder(row.Path, b.dirs) {
		return
	}
	if row.DuplicateOf != "" && !star {
		return
	}
	quality := row.Quality
	if row.AI != nil && row.AI.Version == aiVersion {
		quality = aiMix(*row.AI, 50)
	}
	if rated {
		quality = rating.Score
	}
	rank := quality*10 + journalRandom(k, b.now.Format(time.DateOnly))/5
	if star {
		rank += 150
	}
	n := artSubject(row)
	shot := artShot{path: row.Path, meta: artDescribe(row), digest: row.Digest, theme: n, rank: rank}
	if rated && rating.Score >= 90 {
		personal := shot
		personal.standalone = b.savedRatings != nil
		personal.rank = rating.Score*100 + journalRandom(k, b.now.Format(time.DateOnly))%100
		personal.theme = artRated
		b.rated = artInsert(b.rated, personal)
	}
	if samePhotoDay(row.Captured, b.now) {
		memory := shot
		memory.theme = artToday
		b.today = artInsert(b.today, memory)
	}
	b.pools[n] = artInsert(b.pools[n], shot)
	if star {
		b.stars = artInsert(b.stars, shot)
	}
}
func (b *artBuilder) finish() (p artProgram) {
	for n := 3; n < len(b.pools); n++ {
		for _, s := range b.stars {
			if s.theme == n && !slices.ContainsFunc(b.pools[n], func(t artShot) bool { return t.path == s.path }) {
				b.pools[n] = append(b.pools[n], s)
			}
		}
		for _, s := range b.pools[n] {
			if !privacyLocalPath(s.path) || vaultHidden(s.path) {
				continue
			}
			p.shots = append(p.shots, s)
			p.count[n]++
			if b.selected[catKey(s.path)] {
				p.count[2]++
			}
		}
	}
	for _, s := range b.rated {
		if privacyLocalPath(s.path) && !vaultHidden(s.path) {
			p.rated = append(p.rated, s)
		}
	}
	for _, s := range b.today {
		if privacyLocalPath(s.path) && !vaultHidden(s.path) {
			p.today = append(p.today, s)
		}
	}
	p.count[artToday] = len(p.today)
	p.count[artRated] = len(p.rated)
	p.count[0], p.count[1] = len(p.shots), len(p.shots)
	return p
}
func (b *artBuilder) collect(ctx context.Context, c *localCatalog) artProgram {
	if c == nil {
		return artProgram{}
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	for _, key := range keys {
		if ctx.Err() != nil {
			return artProgram{}
		}
		c.mu.RLock()
		row := c.rows[key]
		if row == nil {
			c.mu.RUnlock()
			continue
		}
		copyRow := *row
		c.mu.RUnlock()
		b.add(&copyRow)
	}
	if ctx.Err() != nil {
		return artProgram{}
	}
	return b.finish()
}

// The standalone saver has no catalogue service. Read the metadata of the
// allowed files with SQLITE_OPEN_READONLY and fall back to filename themes.
func (b *artBuilder) saverProgram(base string, paths []string) artProgram {
	if activeTaste.Load() == nil {
		raw, err := privacyReadFile(filepath.Join(base, "taste.json"))
		if err == nil {
			var saved tasteFile
			if json.Unmarshal(raw, &saved) != nil {
				return artProgram{}
			}
			b.savedRatings = map[string]photoRating{}
			b.blocked = saved.Blocked
			for _, r := range saved.Ratings {
				b.savedRatings[r.Digest] = r
			}
		} else if !os.IsNotExist(err) {
			return artProgram{}
		}
	}
	db := &catDatabase{}
	defer db.close()
	file := filepath.Join(base, "catalog.sqlite3")
	open := catSQL.NewProc("sqlite3_open_v2")
	if privacyLocalPath(file) && open.Find() == nil {
		if name, e := windows.BytePtrFromString(file); e == nil {
			rc, _, _ := open.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db.handle)), 1, 0)
			if rc != 0 {
				db.close()
			} else if key, err := loadIndexCipher(base, false); err == nil {
				db.crypt = key
			}
		}
	}
	for i, path := range paths {
		if i >= 1500 {
			break
		}
		k := catKey(path)
		row := catalogRow{CatalogItem: CatalogItem{Path: path}}
		if db.handle != 0 {
			_ = db.query("SELECT item FROM photos WHERE path=?", func(payload string) {
				var value catalogRow
				if json.Unmarshal([]byte(payload), &value) == nil && catKey(value.Path) == k {
					row = value
				}
			}, k)
		}
		if row.Digest == "" && (len(b.savedRatings) > 0 || len(b.blocked) > 0) {
			continue
		}
		b.add(&row)
	}
	return b.finish()
}

func artMusicStart(path string) error {
	if path == "" {
		return nil
	}
	if !artAudioFile(path) {
		return errLocalOnly
	}
	if st, e := os.Stat(path); e != nil || !st.Mode().IsRegular() {
		return errors.New(tr("本地音乐文件不可用。"))
	}
	typ := "mpegvideo"
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		typ = "waveaudio"
	}
	if !artMCI("open \"" + path + "\" type " + typ + " alias wfart") {
		return errors.New(tr("本地音乐文件不可用。"))
	}
	if !artMCI("play wfart repeat") && !artMCI("play wfart") {
		artMCI("close wfart")
		return errors.New(tr("本地音乐文件不可用。"))
	}
	return nil
}

var artMCICall = windows.NewLazySystemDLL("winmm.dll").NewProc("mciSendStringW")

var artMCI = func(s string) bool {
	if artMCICall.Find() != nil {
		return false
	}
	rc, _, _ := artMCICall.Call(uintptr(unsafe.Pointer(wide(s))), 0, 0, 0)
	return rc == 0
}
