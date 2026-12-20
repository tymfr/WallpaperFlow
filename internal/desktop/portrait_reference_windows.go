package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
)

// Only image-level features and aggregate framing labels are used. No
// identity template, face coordinates, OCR text or cropped face is retained.
type portraitCluster struct {
	unit  [512]float64
	count int
}
type portraitSamples struct {
	root                              string
	scanned, reused, accepted, failed int
	clusters                          []portraitCluster
}

var portraitReference atomic.Pointer[portraitSamples]
var portraitGeneration atomic.Uint64

func portraitInvalidate() { portraitGeneration.Add(1); portraitReference.Store(nil) }

func portraitRoot() string {
	portraitPrefs.Lock()
	dir := portraitPrefs.Folder
	portraitPrefs.Unlock()
	if dir == "" && len(current.Directories) > 0 {
		return current.Directories[0]
	}
	return dir
}
func portraitFolder(dir string) error {
	if dir != "" && (!privacyLocalPath(dir) || portraitExcluded(dir)) {
		return errors.New("请选择本地样本目录，不能使用甄选目录。")
	}
	portraitPrefs.Lock()
	portraitPrefs.Folder = dir
	portraitPrefs.dirty = true
	portraitPrefs.Unlock()
	portraitInvalidate()
	dnaReferences(nil)
	return portraitSave()
}
func portraitExcluded(path string) bool {
	for _, part := range strings.Split(filepath.Clean(path), string(filepath.Separator)) {
		if strings.EqualFold(part, "甄选") || strings.EqualFold(part, recycleDir) {
			return true
		}
	}
	return vaultHidden(path)
}
func portraitRisk(path string, tags []string) bool {
	if slices.ContainsFunc(tags, func(t string) bool {
		return slices.Contains([]string{"证件", "文档", "水印", "文字", "截图", "聊天记录", "二维码", "银行卡"}, t)
	}) {
		return true
	}
	if strings.Contains(filepath.Base(path), "水印") || strings.Contains(strings.ToLower(filepath.Base(path)), "watermark") {
		return true
	}
	return sensitiveText(filepath.Base(path)) & ^riskPersonal != 0
}
func portraitUnit(v [512]int8) (out [512]float64) {
	sum := 0.
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum > 0 {
		n := math.Sqrt(sum)
		for i, x := range v {
			out[i] = float64(x) / n
		}
	}
	return
}
func (p *portraitSamples) nearest(v *[512]float64) (idx int, score float64) {
	idx = -1
	for i := range p.clusters {
		s := 0.
		for j, x := range v {
			s += x * p.clusters[i].unit[j]
		}
		if s > score {
			idx = i
			score = s
		}
	}
	return
}
func (p *portraitSamples) add(v [512]int8) {
	x := portraitUnit(v)
	n, s := p.nearest(&x)
	if (n < 0 || s < .79) && len(p.clusters) < 12 {
		p.clusters = append(p.clusters, portraitCluster{unit: x, count: 1})
	} else if n >= 0 {
		c := &p.clusters[n]
		sum := 0.
		for i, val := range x {
			z := float64(c.count)*c.unit[i] + val
			c.unit[i] = z
			sum += z * z
		}
		if sum > 0 {
			den := math.Sqrt(sum)
			for i := range c.unit {
				c.unit[i] /= den
			}
		}
		c.count++
	}
	p.accepted++
}
func (p *portraitSamples) similarity(v [512]int8) int {
	if p == nil || p.accepted == 0 {
		return -1
	}
	x := portraitUnit(v)
	_, s := p.nearest(&x)
	return aiBound((s - .42) * 200)
}
func portraitBlend(digest string, tags []string, base, reference int) int {
	if r, ok := personalRating(digest); ok {
		return r.Score
	}
	if reference < 0 {
		return base
	}
	if m := tasteFor(tags); m != nil && len(m.votes) > 0 {
		if m.votes[digest] != 0 {
			return base
		}
		return (base*65 + reference*35 + 50) / 100
	}
	return (base*2 + reference*8 + 5) / 10
}

const portraitBudget = 64

func portraitBuild(ctx context.Context, dir string, excluded map[string]bool, notify func(string)) (*portraitSamples, error) {
	return portraitBuildBatch(ctx, dir, excluded, notify, portraitBudget, nil)
}
func portraitBuildBatch(ctx context.Context, dir string, excluded map[string]bool, notify func(string), budget int, export map[string]portraitSeedEntry) (*portraitSamples, error) {
	seeds := readPortraitSeed()
	if budget < 1 || budget > 4096 {
		return nil, errors.New("样本批次超出范围")
	}
	generation := portraitGeneration.Load()
	p := &portraitSamples{root: dir}
	if dir == "" {
		return p, nil
	}
	if !privacyLocalPath(dir) || portraitExcluded(dir) {
		return nil, errors.New("请选择本地样本目录，不能使用甄选目录。")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, e := initGraphics()
	if e != nil {
		return nil, e
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	a, e := newAIAnalyzer(ctx)
	if e != nil {
		return nil, e
	}
	defer a.close()
	a.people = true
	a.needNima = false
	if e = a.db.query("CREATE TABLE IF NOT EXISTS portrait_paths(k TEXT PRIMARY KEY,digest TEXT NOT NULL) WITHOUT ROWID", nil); e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	type candidate struct{ path, key, digest string }
	var pending []candidate
	pool := 0
	cat := catalogLive.Load()
	references := map[string]bool{}
	add := func(path, digest string, tags []string, v [512]int8) {
		if feedbackInvalidSample(digest) || !portraitTag(tags) || v == ([512]int8{}) || portraitRisk(path, tags) || sensitivePending(digest) {
			return
		}
		references[digest] = true
		p.add(v)
	}
	wait := func() error {
		return a.wait(false, func(s string) {
			if notify != nil {
				notify(s)
			}
		})
	}
	e = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if generation != portraitGeneration.Load() {
			return context.Canceled
		}
		if err != nil {
			if path == dir {
				return err
			}
			p.failed++
			return nil
		}
		if entry.IsDir() {
			if portraitExcluded(path) || !privacyLocalPath(path) {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !photoFile(path) || excluded[catKey(path)] || vaultHidden(path) || portraitRisk(path, nil) {
			return nil
		}
		p.scanned++
		if p.scanned%64 == 1 {
			if notify != nil {
				notify(fmt.Sprintf("人像样本 · 检查 %d 张 · 入选 %d 张", p.scanned, p.accepted))
			}
			if err = wait(); err != nil {
				return err
			}
		}
		if !privacyLocalPath(path) {
			return nil
		}
		info, e := entry.Info()
		if e != nil {
			p.failed++
			return nil
		}
		k := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", catKey(path), info.Size(), info.ModTime().UnixNano()))))
		digest := ""
		var corrected []string
		if cat != nil {
			cat.mu.RLock()
			if row := cat.rows[catKey(path)]; row != nil && row.Size == info.Size() && row.Stamp == info.ModTime().UnixNano() {
				if row.Broken || row.HealthMark || portraitRisk(path, row.Tags) || portraitRisk(path, row.AutoTags) {
					cat.mu.RUnlock()
					return nil
				}
				digest = row.Digest
				if row.AI != nil {
					corrected = slices.Clone(row.AutoTags)
				}
			}
			cat.mu.RUnlock()
		}
		if saved, ok := seeds[k]; ok && (digest == "" || digest == saved.Digest) {
			if seen[saved.Digest] || sensitivePending(saved.Digest) {
				return nil
			}
			var v [512]int8
			// A bounded rescan must not discard references awaiting a 2.0 upgrade.
			if saved.Portrait {
				references[saved.Digest] = true
			}
			if aiUnpack(saved.Vision, v[:]) && !(saved.Portrait && contourMissing(saved.Digest)) {
				seen[saved.Digest] = true
				p.reused++
				if saved.Portrait {
					add(path, saved.Digest, []string{"人像"}, v)
				}
				return nil
			}
		}
		if digest == "" {
			if err = a.db.query("SELECT digest FROM portrait_paths WHERE k=?", func(d string) { digest = d }, k); err != nil {
				return err
			}
		}
		if digest != "" {
			if seen[digest] || sensitivePending(digest) {
				return nil
			}
			seen[digest] = true
			f, err := aiRead(a.db, digest)
			if err != nil {
				return err
			}
			if portraitTag(corrected) {
				f.Labels = portraitExtend(f.Labels, corrected)
			}
			var v [512]int8
			if portraitTag(f.Labels) && !portraitRisk(path, f.Labels) {
				references[digest] = true
			}
			if (f.People != 0 || portraitTag(f.Labels)) && aiUnpack(f.Vision, v[:]) && !((f.People == 2 || f.People == 0) && contourMissing(digest)) {
				p.reused++
				add(path, digest, f.Labels, v)
				return nil
			}
		}
		pool++
		sample := candidate{path, k, digest}
		if len(pending) < budget {
			pending = append(pending, sample)
		} else if j := rand.IntN(pool); j < budget {
			pending[j] = sample
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	for i, item := range pending {
		if generation != portraitGeneration.Load() {
			return nil, context.Canceled
		}
		if err := wait(); err != nil {
			return nil, err
		}
		if notify != nil {
			notify(fmt.Sprintf("人像样本 · 提取 %d / %d · 入选 %d 张", i+1, len(pending), p.accepted))
		}
		if vaultHidden(item.path) || !privacyLocalPath(item.path) {
			continue
		}
		digest := item.digest
		if digest == "" {
			raw, err := curationHash(ctx, item.path)
			if err != nil {
				p.failed++
				continue
			}
			digest = fmt.Sprintf("%x", raw)
			if err = a.db.query("INSERT OR REPLACE INTO portrait_paths(k,digest) VALUES(?,?)", nil, item.key, digest); err != nil {
				return nil, err
			}
			if seen[digest] || sensitivePending(digest) {
				continue
			}
			seen[digest] = true
		}
		result, err := a.analyze(item.path, digest, qualityResult{})
		if err != nil {
			p.failed++
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if !a.verified && !aiModelReady("clip") {
				return nil, err
			}
			continue
		}
		if export != nil {
			f, e := aiRead(a.db, digest)
			if e != nil {
				return nil, e
			}
			export[item.key] = portraitSeedEntry{Digest: digest, Vision: f.Vision, Portrait: portraitTag(result.Tags) && !portraitRisk(item.path, result.Tags)}
		}
		add(item.path, digest, result.Tags, result.Vector)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if generation != portraitGeneration.Load() {
		return nil, context.Canceled
	}
	dnaReferences(references)
	portraitReference.Store(p)
	if generation != portraitGeneration.Load() {
		portraitReference.CompareAndSwap(p, nil)
		return nil, context.Canceled
	}
	if notify != nil {
		notify(p.summary())
	}
	return p, nil
}
func (p *portraitSamples) summary() string {
	if p == nil {
		if n := portraitPrepared.Load(); n > 0 {
			return fmt.Sprintf(tr("本机已准备 %d 份特征 · 甄选时核对样本"), n)
		}
		return tr("首次人像甄选时自动提取样本")
	}
	return fmt.Sprintf(tr("人像样本 %d 张 · %d 组风格 · 复用 %d 张"), p.accepted, len(p.clusters), p.reused)
}
func (e *jobEngine) preparePortrait() error {
	if !e.spec.aiEnabled() || e.spec.AI != pickPortrait {
		return nil
	}
	p, err := portraitBuild(e.ctx, e.w.sample, e.excluded, func(msg string) { e.stats.Message = msg; e.pulse() })
	if err != nil {
		return err
	}
	e.samples = p
	if p.accepted == 0 {
		e.stats.Message = "未找到合格人像样本，按个人反馈和画质评分。"
	}
	return nil
}
