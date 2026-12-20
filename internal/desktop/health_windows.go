package desktop

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	healthExact = 1 << iota
	healthNear
	healthLow
	healthBlur
	healthMark
	healthBroken
	healthCrop
)

var healthLabels = []string{"完全重复", "相似图片", "分辨率低", "疑似模糊", "疑似水印", "无法读取", "裁剪过多"}
var healthModes = []string{"保守", "标准", "深度", "自定义"}

type healthPlan struct {
	Mode, Resolution, Retention, Detail, Distance int
}

var healthPresets = []healthPlan{
	{0, 50, 45, 22, 4}, {1, 80, 70, 40, 7}, {2, 100, 85, 55, 10},
}

func (p healthPlan) valid() bool {
	return p.Mode >= 0 && p.Mode <= 3 && p.Resolution > 0 && p.Resolution <= 100 && p.Retention > 0 && p.Retention <= 100 && p.Detail >= 0 && p.Detail <= 100 && p.Distance >= 0 && p.Distance <= 16
}

type healthEntry struct {
	path, digest, thumb, keep     string
	size, stamp                   int64
	width, height, issues, detail int
	protected                     bool
}

func (e healthEntry) reasons() string {
	var labels []string
	for i, s := range healthLabels {
		if e.issues&(1<<i) != 0 {
			labels = append(labels, tr(s))
		}
	}
	return strings.Join(labels, " · ")
}

type healthReport struct {
	entries          []healthEntry
	counts           [7]int
	checked, pending int
	possible, exact  int64
	err              error
}
type healthInput struct {
	healthEntry
	quality int
	hash    uint64
	vector  catVector
}

func healthFlags(x healthInput, screens []renderSize, p healthPlan) int {
	if x.issues&healthBroken != 0 {
		return healthBroken
	}
	f := x.issues
	size := renderSize{x.width, x.height}
	if !(curationRule{resolution: p.Resolution}).matches(size, screens) {
		f |= healthLow
	}
	if !(curationRule{retain: p.Retention}).matches(size, screens) {
		f |= healthCrop
	}
	if x.detail >= 0 && x.detail < p.Detail {
		f |= healthBlur
	}
	return f
}
func healthInspect(ctx context.Context, c *localCatalog, plan healthPlan, screens []renderSize, protected map[string]bool, progress *atomic.Int64) (report healthReport) {
	if c == nil {
		report.err = errors.New("图库未启动")
		return
	}
	if !plan.valid() {
		report.err = errors.New("请检查健康扫描参数。")
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		report.err = err
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	input := make([]healthInput, 0, len(keys))
	for i, key := range keys {
		if err := ctx.Err(); err != nil {
			report.err = err
			return
		}
		if i%256 == 0 {
			progress.Store(int64(i))
			if i > 0 {
				time.Sleep(2 * time.Millisecond)
			}
		}
		c.mu.RLock()
		row := c.rows[key]
		if row == nil || !row.Broken && (row.Digest == "" || row.Thumb == "") {
			c.mu.RUnlock()
			report.pending++
			continue
		}
		r := *row
		c.mu.RUnlock()
		x := healthInput{healthEntry: healthEntry{path: r.Path, digest: r.Digest, thumb: r.Thumb, size: r.Size, stamp: r.Stamp, width: r.Width, height: r.Height, protected: protected[key], detail: -1}, quality: r.Quality, hash: r.DHash, vector: r.Vector}
		if r.Broken {
			x.issues |= healthBroken
		} else {
			x.detail = int(r.HealthDetail) - 1
			if r.AI != nil {
				x.detail = r.AI.Technical
				x.quality = aiMix(*r.AI, 50)
			}
			if r.HealthMark || slices.Contains(r.AutoTags, "水印") || slices.Contains(r.Tags, "水印") {
				x.issues |= healthMark
			}
			// Legacy rows lack the two hints. Backfill them lazily from existing
			// thumbnails without invalidating or rewriting the disk catalog.
			if r.HealthDetail == 0 {
				if im, _, _, e := catThumbnail(r.Thumb); e == nil {
					q := qualityAnalyze(im, renderSize{r.Width, r.Height}, screens, qualityDefaults)
					if x.detail < 0 {
						x.detail = q.Parts[1]
					}
					mark := strings.Contains(q.Notes, "水印")
					c.mu.Lock()
					if current := c.rows[key]; current != nil && current.Digest == r.Digest {
						current.HealthDetail = uint8(q.Parts[1] + 1)
						current.HealthMark = mark
					}
					c.mu.Unlock()
					if mark {
						x.issues |= healthMark
					}
				}
			}
		}
		x.issues = healthFlags(x, screens, plan)
		input = append(input, x)
	}
	progress.Store(int64(len(keys)))
	report.entries, report.counts, report.possible, report.exact, report.err = healthGroup(ctx, input, plan.Distance)
	report.checked = len(input)
	return
}
func healthGroup(ctx context.Context, input []healthInput, limit int) (out []healthEntry, counts [7]int, possible, exact int64, err error) {
	slices.SortStableFunc(input, func(a, b healthInput) int {
		if a.protected != b.protected {
			if a.protected {
				return -1
			}
			return 1
		}
		if a.quality != b.quality {
			return b.quality - a.quality
		}
		if a.width*a.height != b.width*b.height {
			return b.width*b.height - a.width*a.height
		}
		return strings.Compare(a.path, b.path)
	})
	seen := map[string]int{}
	bins := map[uint32][]int{}
	for i := range input {
		if err = ctx.Err(); err != nil {
			return
		}
		x := &input[i]
		if x.issues&healthBroken == 0 && x.digest != "" {
			if k, ok := seen[x.digest]; ok {
				x.issues |= healthExact
				x.keep = input[k].path
			} else {
				seen[x.digest] = i
				a := catalogRow{Vector: x.vector, DHash: x.hash, CatalogItem: CatalogItem{Width: x.width, Height: x.height}}
				for band := uint32(0); band < 4 && x.keep == ""; band++ {
					key := band<<16 | uint32(uint16(x.hash>>(band*16)))
					for _, n := range bins[key] {
						other := input[n]
						if bits.OnesCount64(x.hash^other.hash) > limit {
							continue
						}
						b := catalogRow{Vector: other.vector, DHash: other.hash, CatalogItem: CatalogItem{Width: other.width, Height: other.height}}
						if catDistance(&a, &b) < .043+.005*float64(limit) {
							x.issues |= healthNear
							x.keep = other.path
							break
						}
					}
				}
				if x.keep == "" {
					for band := uint32(0); band < 4; band++ {
						key := band<<16 | uint32(uint16(x.hash>>(band*16)))
						if len(bins[key]) < 32 {
							bins[key] = append(bins[key], i)
						}
					}
				}
			}
		}
		if x.issues == 0 {
			continue
		}
		for k := range counts {
			if x.issues&(1<<k) != 0 {
				counts[k]++
			}
		}
		if !x.protected {
			possible += x.size
			if x.issues&healthExact != 0 {
				exact += x.size
			}
		}
		out = append(out, x.healthEntry)
	}
	return
}

func healthProtected() map[string]bool {
	keys := map[string]bool{}
	for _, p := range prefs.Favorites {
		keys[catKey(p)] = true
	}
	if prefs.SafeImage != "" {
		keys[catKey(prefs.SafeImage)] = true
	}
	for _, pl := range allLists() {
		for _, p := range pl.shown {
			keys[catKey(p)] = true
		}
		for _, p := range pl.locks {
			keys[catKey(p)] = true
		}
	}
	return keys
}

// Use the same write-ahead recycle ledger as duplicate management and keep
// a ticket for every successful move, even if a later candidate fails.
func healthMove(h uintptr, items []healthEntry, confirm func(uintptr, string) bool) (tickets []string, err error) {
	if privateMode() || len(items) == 0 {
		return nil, errors.New("请先勾选要回收的图片。")
	}
	if len(items) > 50 {
		return nil, errors.New("单次最多回收 50 张，请分批选择。")
	}
	msg := tr("确认将下列图片移到拾景回收站？不会释放磁盘空间，可从回收记录恢复。")
	selected := map[string]bool{}
	for _, x := range items {
		key := catKey(x.path)
		if selected[key] || x.protected || albumProtected(x.path) {
			return nil, errors.New("重复选择或图片受保护。")
		}
		selected[key] = true
		msg += "\n" + x.path
	}
	for _, x := range items {
		if x.keep != "" && selected[catKey(x.keep)] {
			return nil, errors.New("请保留每组的参考图片。")
		}
	}
	if !confirm(h, msg) || privateMode() {
		return nil, nil
	}
	b, e := readRecycle()
	if e != nil {
		return nil, e
	}
	dirs := activeDirs()
	for _, x := range items {
		if privateMode() || albumProtected(x.path) {
			return tickets, errors.New("图片受保护，已停止。")
		}
		if x.keep != "" {
			c := catalogLive.Load()
			if c == nil {
				return tickets, errors.New("图库未启动")
			}
			c.mu.RLock()
			row := c.rows[catKey(x.keep)]
			var keep recycleRecord
			if row != nil {
				keep = recycleRecord{Path: row.Path, Size: row.Size, Digest: row.Digest}
			}
			c.mu.RUnlock()
			if validateAlbumPath(keep.Path, dirs) != nil || checkAlbumFile(keep.Path, keep.Digest, keep.Size) != nil {
				return tickets, errors.New("参考图片已变化，请重新扫描。")
			}
		}
		if err = b.move(x.path, x.digest, x.size, dirs); err != nil {
			return tickets, err
		}
		tickets = append(tickets, b.Records[len(b.Records)-1].Stored)
	}
	return tickets, nil
}
func healthRestore(tickets []string) (int, error) {
	if privateMode() {
		return 0, errors.New("请先退出安全模式。")
	}
	b, err := readRecycle()
	if err != nil {
		return 0, err
	}
	n := 0
	for i := len(b.Records) - 1; i >= 0; i-- {
		r := b.Records[i]
		if r.Restored != 0 || !slices.Contains(tickets, r.Stored) {
			continue
		}
		if err = b.restore(i, activeDirs()); err != nil {
			return n, fmt.Errorf("%s · %w", r.Path, err)
		}
		n++
	}
	return n, nil
}
