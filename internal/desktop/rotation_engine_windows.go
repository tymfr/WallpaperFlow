package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"photo-rotator/internal/preference"
	"photo-rotator/internal/rotation"
)

type rotationRounds map[int]rotation.Seen

type rotationPool struct {
	expires  int64
	taste    *tasteModel
	gate     scoreGate
	revision uint64
	profile  *preference.Axis
	cfg      rotation.Config
	count    int
	entries  map[string]rotation.Item
	decks    map[int]*rotation.Deck
}

func defaultRotation() {
	if prefs.Rotation.Mode == rotation.Off && !prefs.Recommend {
		prefs.Rotation = rotation.Default()
	}
}

func rotationEnabled() bool {
	return services && !prefs.Recommend && prefs.Rotation.Valid() && aiPlayingMode() == ""
}
func rotationRecommending() bool { return rotationEnabled() && prefs.Rotation.Mode >= rotation.Quality }

func rotationFeed(slot int) int {
	if _, ok := rule95(slot); ok {
		return slot + 1
	}
	if name := screenAlbum(slot); name != "" {
		for i := 0; i < slot; i++ {
			if _, ok := rule95(i); ok {
				continue
			}
			if screenAlbum(i) == name {
				return i + 1
			}
		}
		return slot + 1
	}
	dir := albumDedicated(slot)
	if dir == "" {
		return 0
	}
	for i := 0; i < slot; i++ {
		if _, ok := rule95(i); ok {
			continue
		}
		if screenAlbum(i) == "" && albumDedicated(i) == dir {
			return i + 1
		}
	}
	return slot + 1
}

func (p *playlist) syncRotation(latest map[string]bool) {
	files := make([]string, 0, len(latest))
	for path := range latest {
		if albumQueueAllows(CatalogItem{Path: path}) {
			files = append(files, path)
		}
	}
	// Retain the ranking between catalog play-count updates. Re-shuffling
	// every tick would bias the leading lanes of a mixed queue.
	files = availablePaths(files)
	remaining := make(map[string]bool, len(files))
	for _, path := range files {
		remaining[path] = true
	}
	queue := make([]string, 0, len(files))
	for _, path := range p.queue {
		if remaining[path] {
			queue = append(queue, path)
			delete(remaining, path)
		}
	}
	start := len(queue)
	for path := range remaining {
		queue = append(queue, path)
	}
	shuffle(queue[start:], p.last)
	p.queue = queue
	p.deck = nil
	missing := func(set photoSet) bool {
		return slices.ContainsFunc(set, func(path string) bool { return !latest[path] && mustSkip(path) })
	}
	p.trimPending(missing)
	p.history = slices.DeleteFunc(p.history, missing)
	p.forward = slices.DeleteFunc(p.forward, missing)
	if rotationRecommending() || prefs.ScoreGate.active() || hasRules95() {
		pool := p.rotationDeck()
		p.trimPending(func(set photoSet) bool {
			for i, path := range set {
				if p.locks[i] != path && (pool.entries[path].ID == "" || hasRules95() && !eligible95(i, path)) {
					return true
				}
			}
			return false
		})
	}
}

func rotationPathID(key string) string {
	h := sha256.Sum256([]byte(key))
	return "p:" + hex.EncodeToString(h[:])
}

func rotationItems(paths []string, cfg rotation.Config, now int64, signals map[string]int) map[string]rotation.Item {
	entries := make(map[string]rotation.Item, len(paths))
	learned := prefs.Learning105.bias105()
	recommend := cfg.Mode >= rotation.Quality || prefs.Recommend
	var weights map[string]int
	if recommend {
		weights = aiProfile()
	}
	c := catalogLive.Load()
	if c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
	}
	for _, path := range paths {
		var r *catalogRow
		key := catKey(path)
		if c != nil {
			r = c.rows[key]
		}
		it := rotation.Item{Path: path}
		if r != nil {
			if r.Broken || recommend && (skipRecommendation(r.Digest) || sensitivePending(r.Digest) || r.Snooze > now) {
				continue
			}
			it.ID, it.Last, it.Added, it.Series, it.Quality = r.Digest, r.LastPlayed, r.Added, r.SimilarTo, r.Quality
			if it.Series == "" {
				it.Series = path
			}
			if recommend {
				it.Affinity = personalizedScore(r.Digest, aiInterest(r.AutoTags, weights))
				if r.AI != nil {
					it.AI = true
					s := taste6Score(r.Digest, r.AutoTags, *r.AI, it.Affinity)
					it.Quality, it.Affinity = s.Total, s.Personal
				}
				if b := learned[r.Digest]; b != 0 {
					if _, rated := personalRating(r.Digest); !rated {
						it.Affinity = min(100, max(0, it.Affinity+b))
					}
				}
				if cfg.Mode == rotation.Aesthetic {
					bias := signals[r.Digest]
					it.Affinity = min(100, max(0, it.Affinity+bias))
					it.Discovery = it.Quality - 2*bias
				}
			}
		}
		if it.ID == "" {
			it.ID = rotationPathID(key)
		}
		entries[path] = it
	}
	return entries
}

func (p *playlist) rotationDeck() *rotationPool {
	cfg := prefs.Rotation
	// Re-rank only unreserved choices after the worker publishes new evidence.
	var profile *preference.Axis
	var signals map[string]int
	if cfg.Mode == rotation.Aesthetic {
		photoLibraryResume()
		report := photoLibraryReport()
		if report.Signals != nil && len(report.Axes) > 0 {
			profile = &report.Axes[0]
			signals = report.Signals
		}
	}
	revision := uint64(0)
	if prefs.ScoreGate.active() || hasRules95() {
		revision = catalogRevision()
	}
	if d := p.deck; d != nil && (d.expires == 0 || d.expires > time.Now().Unix()) && d.gate == prefs.ScoreGate && (!prefs.ScoreGate.active() && !hasRules95() || d.taste == activeTaste.Load()) && d.revision == revision && cfg == d.cfg && d.count == len(p.queue) && d.profile == profile {
		return d
	}
	now := time.Now().Unix()
	paths := availablePaths(p.queue)
	if prefs.ScoreGate.active() && !hasRules95() {
		paths = slices.DeleteFunc(paths, func(path string) bool { return !scoreAllowed(path) })
	}
	entries := rotationItems(paths, cfg, now, signals)
	d := &rotationPool{taste: activeTaste.Load(), gate: prefs.ScoreGate, revision: revision, profile: profile, cfg: cfg, count: len(p.queue), entries: entries, decks: map[int]*rotation.Deck{}}
	if p.rounds == nil {
		p.rounds = rotationRounds{}
	}
	for i := 0; i < screenCount(); i++ {
		feed := rotationFeed(i)
		if d.decks[feed] != nil {
			continue
		}
		rule, _ := rule95(i)
		dirs := slotDirectory(i)
		items := make([]rotation.Item, 0, len(paths))
		for _, path := range paths {
			if !albumSlotAllows(i, path) || len(dirs) > 0 && !pathUnder(path, dirs) {
				continue
			}
			if it, ok := entries[path]; ok {
				if hasRules95() {
					if rule.Unseen && it.Last > now-month95 {
						if until := it.Last + month95; d.expires == 0 || until < d.expires {
							d.expires = until
						}
						continue
					}
					if (rule.Unseen || rule.Gate.active()) && !rule.accept95(path, now) {
						continue
					}
				}
				items = append(items, it)
			}
		}
		// A locked image remains on screen throughout the cycle. Reserve
		// its content across all feeds unless no alternatives exist.
		if len(p.locks) > 0 {
			pinned := rotation.Seen{}
			for _, path := range p.locks {
				pinned[entries[path].ID] = true
			}
			if slices.ContainsFunc(items, func(it rotation.Item) bool { return !pinned[it.ID] }) {
				items = slices.DeleteFunc(items, func(it rotation.Item) bool { return pinned[it.ID] })
			}
		}
		deck := rotation.Build(items, cfg, now)
		d.decks[feed] = deck
		if p.rounds[feed] == nil {
			p.rounds[feed] = rotation.Seen{}
		}
		seen := p.rounds[feed]
		// A warm index replaces provisional path keys by content digests.
		for k := range seen {
			if len(k) > 2 && k[:2] == "p:" {
				for _, it := range items {
					if len(it.ID) > 2 && it.ID[:2] != "p:" && seen[rotationPathID(catKey(it.Path))] {
						seen[it.ID] = true
					}
				}
				break
			}
		}
		if len(p.queue) > 0 {
			deck.Prune(seen)
		}
	}
	p.deck = d
	return d
}

func (p *playlist) commitRotation(previous photoSet) {
	if len(p.queue) == 0 {
		return
	}
	pool := p.rotationDeck()
	for i, path := range p.shown {
		if i < len(previous) && previous[i] == path {
			continue
		}
		feed := rotationFeed(i)
		d := pool.decks[feed]
		id := pool.entries[path].ID
		if d == nil || id == "" {
			continue
		}
		d.Commit(p.rounds[feed], id)
		if j, ok := d.Index[id]; ok {
			d.Items[j].Last = time.Now().Unix()
		}
		if len(p.rounds[feed]) == len(d.Items) {
			p.deck = nil
			shuffle(p.queue, p.last)
		}
	}
}

func (p *playlist) chooseRotation(chosen photoSet, previews []flowStep) (photoSet, error) {
	pool := p.rotationDeck()
	staged := map[int]*rotation.Preview{}
	for feed, d := range pool.decks {
		staged[feed] = d.Preview(p.rounds[feed])
	}
	occupied, previous, series := rotation.Seen{}, rotation.Seen{}, rotation.Seen{}
	for _, path := range chosen {
		if it, ok := pool.entries[path]; ok {
			occupied[it.ID] = true
		}
	}
	for _, path := range p.shown {
		if it, ok := pool.entries[path]; ok {
			previous[it.ID] = true
			series[it.Series] = true
		}
	}
	for _, step := range previews {
		for i, path := range step.paths {
			if v := staged[rotationFeed(i)]; v != nil && p.locks[i] == "" {
				v.Add(pool.entries[path].ID)
			}
		}
	}
	for slot := range chosen {
		if chosen[slot] != "" {
			continue
		}
		v := staged[rotationFeed(slot)]
		if v == nil {
			return nil, fmt.Errorf("显示器 %d 的轮换来源已更改。", slot+1)
		}
		rule, _ := rule95(slot)
		limit := 1
		if prefs.Director105.Unseen || prefs.Director105.style(time.Now().Hour()) != 0 || rule.Rank != 0 || prefs.Adaptive || aiPairMode() != 0 || displayPolicy.Mode != 0 || sceneRuntime.mode != 0 || spaceMood != 0 {
			limit = 96
		}
		picks := v.Candidates(pool.cfg, time.Now().Unix(), occupied, previous, series, limit)
		if len(picks) == 0 {
			return nil, fmt.Errorf("显示器 %d 暂无可轮换图片，请检查来源、评分与筛选。", slot+1)
		}
		paths := make([]string, len(picks))
		for i, it := range picks {
			paths[i] = it.Path
		}
		if prefs.Adaptive && slot < len(displays.screens) {
			paths = renderOrder(paths, p.shown, displays.screens[slot:slot+1])
		}
		paths = sceneOrder(paths)
		rule.order95(paths)
		prefs.Director105.order(paths, time.Now())
		index := max(0, linkedChoice(slot, chosen, p.shown, paths))
		path := paths[index]
		it := pool.entries[path]
		v.Add(it.ID)
		occupied[it.ID], series[it.Series], chosen[slot] = true, true, path
	}
	return chosen, nil
}
