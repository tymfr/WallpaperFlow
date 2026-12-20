package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type dailyMix [4]int

func (m dailyMix) normalized() dailyMix {
	sum := 0
	for _, n := range m {
		if n < 0 || n > 10 {
			return dailyMix{6, 2, 1, 1}
		}
		sum += n
	}
	if sum != 10 {
		return dailyMix{6, 2, 1, 1}
	}
	return m
}
func (m dailyMix) caption() string {
	m = m.normalized()
	return fmt.Sprintf(tr("配比   %d · %d · %d · %d"), m[0], m[1], m[2], m[3])
}
func (u *journalUI) adjustMix() error {
	m := u.book.Mix.normalized()
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return nil
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	names := []string{tr("偏好"), tr("未看"), tr("旧藏"), tr("探索")}
	menuItem(menu, 0, fmt.Sprintf("每 10 张   %s %d   %s %d   %s %d   %s %d", names[0], m[0], names[1], m[1], names[2], m[2], names[3], m[3]), 1)
	menuItem(menu, 17, "恢复默认   6 / 2 / 1 / 1", 0)
	for i, from := range names {
		if m[i] == 0 {
			continue
		}
		for j, to := range names {
			if i != j {
				menuItem(menu, uintptr(1+i*4+j), from+" −1    →    "+to+" +1", 0)
			}
		}
	}
	r := windowBounds(u.controls[jMix])
	k, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(r.Left), uintptr(r.Bottom), 0, u.h, 0)
	if k == 0 || k > 17 || privateMode() || journal != u {
		return nil
	}
	if k == 17 {
		m = dailyMix{}.normalized()
	} else {
		m[(k-1)/4]--
		m[(k-1)%4]++
	}
	next := u.book
	next.Mix = m.normalized()
	if e := atomicJSON(dataPath(journalArchiveFile), next); e != nil {
		return e
	}
	u.book = next
	setText(u.controls[jMix], m.caption())
	u.section = jTen
	u.generate(true)
	return nil
}
func dailyVisible(path string) bool {
	if vaultHidden(path) {
		return false
	}
	c := catalogLive.Load()
	if c == nil {
		return true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(path)]
	return r == nil || !skipRecommendation(r.Digest) && !sensitivePending(r.Digest) && !r.Broken
}

type dailyPools [4]journalPool

func (p *dailyPools) offer(r *catalogRow, score, taste, bump int, favorite, stale, recent bool, style string) {
	put := func(index, rank int) {
		if recent {
			rank -= 25000
		}
		p[index].insert(journalEntry{path: r.Path, digest: r.Digest, style: style, rank: rank})
	}
	put(0, score*25+taste*75+bump)
	if r.Plays == 0 {
		put(1, score*65+taste*35+bump)
	}
	if favorite && stale {
		put(2, score*65+taste*35+bump)
	}
	put(3, score*42-taste*12+bump*3)
}
func (p dailyPools) selectMix(m dailyMix) []string {
	m = m.normalized()
	used, styles := map[string]bool{}, map[string]bool{}
	var slots [4][]string
	take := func(bucket, n int, novel bool) {
		for _, e := range p[bucket] {
			if n <= 0 {
				return
			}
			if used[catKey(e.path)] || e.digest != "" && used[e.digest] || novel && styles[e.style] {
				continue
			}
			used[catKey(e.path)] = true
			if e.digest != "" {
				used[e.digest] = true
			}
			styles[e.style] = true
			slots[bucket] = append(slots[bucket], e.path)
			n--
		}
	}
	// Reserve the scarce categories first. Fill undersubscribed slots
	// with the best remaining matches and interleave discoveries.
	for _, i := range []int{2, 1, 0, 3} {
		take(i, m[i], i == 3)
	}
	remaining := journalLimit
	for _, s := range slots {
		remaining -= len(s)
	}
	take(0, remaining, false)
	var out []string
	for len(out) < journalLimit {
		old := len(out)
		for _, i := range []int{0, 1, 0, 2, 0, 3} {
			if len(slots[i]) > 0 {
				out = append(out, slots[i][0])
				slots[i] = slots[i][1:]
			}
		}
		if len(out) == old {
			break
		}
	}
	return out
}
func dailyPrivateOrder(paths []string) []string {
	c := catalogLive.Load()
	if c == nil || privateMode() || vaultLocked() {
		return nil
	}
	var book journalBook
	_ = readJSON(journalArchiveFile, &book)
	fav := map[string]bool{}
	for _, path := range prefs.Favorites {
		fav[catKey(path)] = true
	}
	now := time.Now()
	day := now.Format(time.DateOnly)
	recent := book.recent(day)
	cutoff := now.AddDate(0, -1, 0).Unix()
	var pools dailyPools
	weights := aiProfile()
	c.mu.RLock()
	for _, path := range paths {
		r := c.rows[catKey(path)]
		if r == nil || r.Broken || r.HealthMark || r.Snooze > now.Unix() || vaultHidden(path) || sensitivePending(r.Digest) || skipRecommendation(r.Digest) {
			continue
		}
		personal := dnaMatch(r.Digest, r.AutoTags, tasteInterest(tasteFor(r.AutoTags), nil, r.Digest, aiInterest(r.AutoTags, weights)))
		score := r.Quality
		if r.AI != nil {
			score = personalizedScore(r.Digest, aiMix(*r.AI, personal))
		}
		pools.offer(r, score, personal, journalRandom(path, day), fav[catKey(path)], r.LastPlayed > 0 && r.LastPlayed < cutoff, recent[path], r.Category)
	}
	c.mu.RUnlock()
	top := pools.selectMix(book.Mix)
	for _, path := range paths {
		if len(top) >= max(20, screenCount()*2) {
			break
		}
		if !slices.Contains(top, path) && dailyVisible(path) {
			top = append(top, path)
		}
	}
	return top
}
func (b journalBook) recent(day string) map[string]bool {
	out := map[string]bool{}
	count := 0
	for _, issue := range b.Issues {
		if strings.Compare(issue.Date, day) >= 0 {
			continue
		}
		for _, p := range issue.Pages[jTen] {
			out[p] = true
		}
		count++
		if count >= 3 {
			break
		}
	}
	return out
}
