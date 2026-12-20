package desktop

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"
)

const journalArchiveFile = "journal.json"
const journalKeep = 30
const journalLimit = 10
const (
	jCover = iota
	jTen
	jLikes
	jRediscover
	jDiscover
	jStyles
	jPair
	jPageCount
)

var journalSections = [jPageCount]string{"封面", "私人精选", "猜你喜欢", "遗忘的风景", "新发现", "风格探索", "双屏推荐"}

// Store references to the original files only. The archive is a snapshot,
// not a fresh search against the current day's changed preferences.
type journalIssue struct {
	Date    string
	Edition int
	Pages   [jPageCount][]string
}
type journalBook struct {
	Issues []journalIssue
	Mix    dailyMix
	Scenes []pairSceneRecord
}

func (b *journalBook) add(issue journalIssue) {
	b.Issues = slices.DeleteFunc(b.Issues, func(v journalIssue) bool { return v.Date == issue.Date })
	b.Issues = append([]journalIssue{issue}, b.Issues[:min(journalKeep-1, len(b.Issues))]...)
}
func journalRandom(path, seed string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	_, _ = h.Write([]byte(path))
	return int(h.Sum32() % 1000)
}

type journalEntry struct {
	path, digest, style string
	rank                int
}
type journalPool []journalEntry

func (p *journalPool) insert(v journalEntry) {
	// Each category retains a bounded reservoir. No vector or pixel data is
	// copied into the daily collection, regardless of library size.
	const capacity = 30
	if len(*p) >= capacity && (*p)[capacity-1].rank >= v.rank {
		return
	}
	i := len(*p)
	for k, s := range *p {
		if s.path == v.path || s.digest != "" && s.digest == v.digest {
			return
		}
		if i == len(*p) && s.rank < v.rank {
			i = k
		}
	}
	*p = slices.Insert(*p, i, v)
	if len(*p) > capacity {
		*p = (*p)[:capacity]
	}
}
func (p journalPool) selectPaths(diverse bool) []string {
	var paths []string
	seen := map[string]bool{}
	for _, e := range p {
		if diverse && seen[e.style] {
			continue
		}
		seen[e.style] = true
		paths = append(paths, e.path)
		if len(paths) == journalLimit {
			return paths
		}
	}
	if diverse {
		for _, e := range p {
			if !slices.Contains(paths, e.path) {
				paths = append(paths, e.path)
			}
			if len(paths) == journalLimit {
				break
			}
		}
	}
	return paths
}

func journalPairPaths(rows []catalogRow) []string {
	var paths []string
	picked := map[string]bool{}
	for i := range rows {
		if picked[rows[i].Path] {
			continue
		}
		best, index := -1, -1
		for j := i + 1; j < len(rows); j++ {
			if picked[rows[j].Path] {
				continue
			}
			a, b := &rows[i], &rows[j]
			score := linkScore(3, monitor{}, a.CatalogItem, b.CatalogItem) + aiPairScore(2, 1, 2, a, b) + aiPairScore(3, 1, 2, a, b)
			if score > best {
				best, index = score, j
			}
		}
		if index < 0 {
			break
		}
		picked[rows[i].Path], picked[rows[index].Path] = true, true
		paths = append(paths, rows[i].Path, rows[index].Path)
		if len(paths) == journalLimit {
			break
		}
	}
	return paths
}

type journalRequest struct {
	at                        time.Time
	edition                   int
	previous                  journalIssue
	dirs, excluded, favorites []string
	onlyFavorites             bool
	mix                       dailyMix
	recent                    map[string]bool
}

func journalMakeRequest(at time.Time, previous journalIssue) journalRequest {
	day := at.Format(time.DateOnly)
	n := 1
	if previous.Date == day {
		n = previous.Edition + 1
	}
	return journalRequest{at: at, edition: n, previous: previous, dirs: slices.Clone(activeDirs()), excluded: slices.Clone(prefs.Excluded), favorites: slices.Clone(prefs.Favorites), onlyFavorites: favorOnly()}
}
func journalCollect(ctx context.Context, req journalRequest) (journalIssue, error) {
	out := journalIssue{Date: req.at.Format(time.DateOnly), Edition: req.edition}
	c := catalogLive.Load()
	if c == nil {
		return out, errors.New("请先添加图片文件夹。")
	}
	preferences := aiProfile()
	model := activeTaste.Load()
	styles := aiGroups()["艺术风格"]
	denied, stars := map[string]bool{}, map[string]bool{}
	for _, p := range req.excluded {
		denied[catKey(p)] = true
	}
	for _, p := range req.favorites {
		stars[catKey(p)] = true
	}
	seed := fmt.Sprintf("%s-%d", out.Date, out.Edition)
	var pools [jPageCount]journalPool
	var personalized dailyPools
	daily := map[string]int{}
	if req.edition == 1 {
		cards, err := aiQuery(ctx, "daily", "")
		if err != nil {
			return out, err
		}
		for i, card := range cards {
			daily[card.Item.Path] = 5000 - i
		}
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	cutoff := req.at.AddDate(0, -1, 0).Unix()
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if denied[k] || req.onlyFavorites && !stars[k] {
			continue
		}
		c.mu.RLock()
		row := c.rows[k]
		if row == nil || row.Broken || row.Thumb == "" || row.Snooze > req.at.Unix() {
			c.mu.RUnlock()
			continue
		}
		r := *row
		c.mu.RUnlock()
		if vaultHidden(r.Path) || sensitivePending(r.Digest) || skipRecommendation(r.Digest) || !pathUnder(r.Path, req.dirs) {
			continue
		}
		taste := tasteInterest(model, nil, r.Digest, aiInterest(r.AutoTags, preferences))
		taste = dnaMatch(r.Digest, r.AutoTags, taste)
		score := r.Quality
		if r.AI != nil && r.AI.Version == aiVersion {
			score = personalizedScore(r.Digest, aiMix(*r.AI, taste))
		}
		style := r.Category
		for _, tag := range r.AutoTags {
			if slices.Contains(styles, tag) {
				style = tag
				break
			}
		}
		bump := journalRandom(k, seed)
		rank := score * 100
		personalized.offer(&r, score, taste, bump, stars[k], r.LastPlayed > 0 && r.LastPlayed < cutoff, req.recent[r.Path] || slices.Contains(req.previous.Pages[jTen], r.Path), style)
		if stars[k] {
			taste += 20
		}
		add := func(page, value int) {
			if req.edition > 1 {
				// Preserve quality as a signal, but favour unseen photos on refresh.
				value += bump * 3
				if !slices.Contains(req.previous.Pages[page], r.Path) {
					value += 40000
				}
				if front := req.previous.Pages[page]; len(front) > 0 && front[0] == r.Path {
					value -= 15000
				}
			}
			pools[page].insert(journalEntry{path: r.Path, digest: r.Digest, style: style, rank: value})
		}
		add(jCover, rank+bump+daily[r.Path])
		add(jTen, rank+bump%90)
		add(jLikes, score*30+taste*70+bump%160)
		if r.LastPlayed != 0 && r.LastPlayed < cutoff {
			add(jRediscover, rank+min(4000, int((req.at.Unix()-r.LastPlayed)/86400)))
		}
		if r.Plays == 0 {
			add(jDiscover, rank+bump+max(0, 2500-int((req.at.Unix()-r.Added)/86400)*45))
		}
		add(jStyles, score*45+bump*2-taste*10)
		if r.Width >= r.Height {
			add(jPair, rank+bump)
		}
	}
	for i, p := range pools {
		out.Pages[i] = p.selectPaths(i == jStyles)
	}
	out.Pages[jTen] = personalized.selectMix(req.mix)
	if len(out.Pages[jCover]) == 0 {
		return out, errors.New("暂无可用图片，请先完成图库索引。")
	}
	var pairRows []catalogRow
	c.mu.RLock()
	for _, e := range pools[jPair] {
		if r := c.rows[catKey(e.path)]; r != nil {
			pairRows = append(pairRows, *r)
		}
	}
	c.mu.RUnlock()
	out.Pages[jPair] = journalPairPaths(pairRows)
	return out, ctx.Err()
}

func journalPage(issue journalIssue, section int) []string {
	if privateMode() || section < 0 || section >= jPageCount {
		return nil
	}
	dirs := activeDirs()
	var paths []string
	allowedNow := func(path string) bool {
		if !dailyVisible(path) || !allowed(path) || !pathUnder(path, dirs) {
			return false
		}
		item, ok := catalogLookup(path)
		return ok && !item.Broken && item.Thumb != ""
	}
	src := issue.Pages[section]
	for i := 0; i < len(src) && len(paths) < journalLimit; i++ {
		path := src[i]
		if section == jPair {
			i++
			if i < len(src) && allowedNow(path) && allowedNow(src[i]) && !strings.EqualFold(path, src[i]) {
				paths = append(paths, path, src[i])
			}
		} else if allowedNow(path) {
			paths = append(paths, path)
		}
	}
	return paths
}
func journalAlbumName(issue journalIssue, section int) string {
	return fmt.Sprintf("%s · %s · %02d", issue.Date, tr(journalSections[section]), issue.Edition)
}
func journalSave(issue journalIssue, section int, paths []string, play bool) error {
	if privateMode() {
		return nil
	}
	if len(paths) == 0 {
		return errors.New(tr("本栏暂无可用图片。"))
	}
	if !slices.Equal(paths, journalPage(issue, section)) {
		return errors.New(tr("图片已变化，请刷新后重试。"))
	}
	name := journalAlbumName(issue, section)
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	for i, a := range b.Albums {
		if !strings.EqualFold(a.Name, name) {
			continue
		}
		if !slices.Equal(a.Paths, paths) {
			return errors.New(tr("已存在同名相册。"))
		}
		if !play {
			return nil
		}
		if plan.Paused || len(plan.Dirs) > 0 {
			return errors.New(tr("当前场景限制播放。"))
		}
		if err := b.play(i); err != nil {
			return err
		}
		if services && !rotating() && wall != nil {
			if err := navigate(false); err != nil {
				return err
			}
			paused, configOnly = false, false
			if err := setRotationTimer(); err != nil {
				paused = true
				return err
			}
			syncControls()
			checkpoint()
		}
		return nil
	}
	return aiSaveAlbum(name, paths, play)
}
