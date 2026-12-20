package desktop

import (
	"context"
	"image"
	"math/bits"
	"slices"
	"time"
)

// A bounded thumbnail fingerprint, held only during deep inspection. Color
// and local luminance must agree. An embedding or a shared filename alone
// cannot establish that two works are duplicates.
type orgPrint struct {
	luma   [400]uint8
	color  [3]uint8
	usable bool
}

func orgFingerprint(img *image.RGBA) (p orgPrint, clipped bool) {
	if img == nil || img.Rect.Dx() < 20 || img.Rect.Dy() < 20 {
		return
	}
	var bins [400]struct{ sum, n int }
	var rgb [3]int
	w, h := img.Rect.Dx(), img.Rect.Dy()
	highlights, central := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(x+img.Rect.Min.X, y+img.Rect.Min.Y)
			rgb[0] += int(c.R)
			rgb[1] += int(c.G)
			rgb[2] += int(c.B)
			b := &bins[(20*y/h)*20+20*x/w]
			b.sum += (54*int(c.R) + 183*int(c.G) + 19*int(c.B)) >> 8
			b.n++
			if min(c.R, c.G, c.B) >= 248 {
				highlights++
				if x >= w/4 && x < 3*w/4 && y >= h/4 && y < 3*h/4 {
					central++
				}
			}
		}
	}
	for i := range rgb {
		p.color[i] = uint8(rgb[i] / (w * h))
	}
	var sum, squares int
	for i, b := range bins {
		n := b.sum / b.n
		p.luma[i] = uint8(n)
		sum += n
		squares += n * n
	}
	p.usable = squares*400-sum*sum > 400*400*14*14
	return p, highlights*100 >= w*h*22 && central*100 >= w*h*3
}

type orgRect struct{ x, y, w, h int }

var orgRegions = []orgRect{
	{0, 0, 20, 20}, {1, 1, 18, 18}, {2, 2, 16, 16}, {3, 3, 14, 14}, {4, 4, 12, 12},
	{2, 0, 16, 20}, {0, 2, 20, 16}, {0, 0, 16, 20}, {4, 0, 16, 20}, {0, 0, 20, 16}, {0, 4, 20, 16},
	{0, 0, 16, 16}, {4, 0, 16, 16}, {0, 4, 16, 16}, {4, 4, 16, 16},
}

// Normalize a candidate subregion onto the same grid. Integer bilinear
// interpolation retains edges across modest crop and resize differences.
func (p *orgPrint) crop(r orgRect) (out orgPrint) {
	if r.w == 20 && r.h == 20 {
		return *p
	}
	out.usable, out.color = p.usable, p.color
	for y := 0; y < 20; y++ {
		v := max(0, r.y*40+(2*y+1)*r.h-20)
		yy, fy := v/40, v%40
		for x := 0; x < 20; x++ {
			u := max(0, r.x*40+(2*x+1)*r.w-20)
			xx, fx := u/40, u%40
			a, b := yy*20, min(19, yy+1)*20
			l := int(p.luma[a+xx])*(40-fx) + int(p.luma[a+min(19, xx+1)])*fx
			m := int(p.luma[b+xx])*(40-fx) + int(p.luma[b+min(19, xx+1)])*fx
			out.luma[y*20+x] = uint8((l*(40-fy) + m*fy) / 1600)
		}
	}
	return
}

func (p *orgPrint) hash() uint64 {
	var h uint64
	for y := 0; y < 8; y++ {
		off := (1 + y*17/7) * 20
		for x := 0; x < 8; x++ {
			j := off + 1 + x*2
			if int(p.luma[j])+int(p.luma[j+20]) > int(p.luma[j+2])+int(p.luma[j+22]) {
				h |= 1 << uint(y*8+x)
			}
		}
	}
	return h
}
func orgDiff(a, b uint8) int { return int(max(a, b) - min(a, b)) }
func (p *orgPrint) similar(q *orgPrint, cropped bool) bool {
	var sum, changed int
	for i := range p.color {
		tolerance := 16
		if cropped {
			tolerance = 35
		}
		if orgDiff(p.color[i], q.color[i]) > tolerance {
			return false
		}
	}
	if cropped {
		// Downsampling precedes cropping on one side but follows it on the other.
		// Compare local cell means to avoid rejecting matching sharp transitions.
		for y := 0; y < 20; y += 2 {
			for x := 0; x < 20; x += 2 {
				i := y*20 + x
				average := func(f *orgPrint) uint8 {
					return uint8((int(f.luma[i]) + int(f.luma[i+1]) + int(f.luma[i+20]) + int(f.luma[i+21])) / 4)
				}
				d := orgDiff(average(p), average(q))
				sum += min(36, d)
				if d > 27 {
					changed++
				}
			}
		}
		return changed <= 10 && sum <= 900
	}
	for i, a := range p.luma {
		d := orgDiff(a, q.luma[i])
		sum += min(d, 36)
		if d > 27 {
			changed++
		}
		if changed > 40 || sum > 3600 {
			return false
		}
	}
	return changed <= 40 && sum <= 3600
}

// Index each whole thumbnail just once. Query all crop layouts in both
// directions, capping each bucket so a collection of similar skies stays linear.
func orgMatch(ctx context.Context, rows []orgPhoto, prints []orgPrint) error {
	bins := map[uint32][]int{}
	hashes := make([]uint64, len(rows))
	for i, p := range prints {
		if !p.usable || rows[i].duplicate != "" {
			continue
		}
		hash := p.hash()
		hashes[i] = hash
		for band := 0; band < 5; band++ {
			k := uint32(band)<<16 | uint32((hash>>(band*12))&4095)
			if len(bins[k]) < 32 {
				bins[k] = append(bins[k], i)
			}
		}
	}
	for i := range prints {
		if e := ctx.Err(); e != nil {
			return e
		}
		if !prints[i].usable || rows[i].duplicate != "" {
			continue
		}
		for n, r := range orgRegions {
			if rows[i].duplicate != "" {
				break
			}
			p := prints[i].crop(r)
			h := p.hash()
			for band := 0; band < 5; band++ {
				k := uint32(band)<<16 | uint32((h>>(band*12))&4095)
				for _, j := range bins[k] {
					if i == j || rows[i].duplicate != "" || rows[j].duplicate != "" || bits.OnesCount64(hashes[j]^h) > 13 || !p.similar(&prints[j], n > 0) {
						continue
					}
					winner, other := min(i, j), max(i, j)
					kind := "疑似压缩或缩放"
					if n > 0 {
						kind = "疑似裁剪版本"
					} else if rows[winner].mark != rows[other].mark {
						kind = "疑似水印版本"
					}
					rows[other].duplicate, rows[other].keep = kind, winner
				}
			}
		}
	}
	return nil
}

func orgGroups(ctx context.Context, rows []orgPhoto, prints []orgPrint) error {
	exact := map[string]int{}
	runs := map[string][]int{}
	for i := range rows {
		x := &rows[i]
		x.keep = -1
		if v, ok := exact[x.digest]; ok && x.digest != "" {
			x.duplicate, x.keep = "完全重复", v
			continue
		}
		exact[x.digest] = i
		group := seriesKey(x.item.Path)
		if x.item.Camera != "" && x.item.Captured != "" {
			if ts, e := time.Parse("2006:01:02 15:04:05", x.item.Captured); e == nil {
				group = x.item.Camera + ts.Format("200601021504")
			}
		}
		if group == "" || x.vector == (catVector{}) {
			continue
		}
		for _, j := range runs[group] {
			y := &rows[j]
			a := catalogRow{CatalogItem: x.item, Vector: x.vector, DHash: x.hash}
			b := catalogRow{CatalogItem: y.item, Vector: y.vector, DHash: y.hash}
			if catDistance(&a, &b) > .105 {
				continue
			}
			x.series = true
			y.best = true
			x.keep = j
			break
		}
		if !x.series && len(runs[group]) < 48 {
			runs[group] = append(runs[group], i)
		}
	}
	if e := orgMatch(ctx, rows, prints); e != nil {
		return e
	}
	for i := range rows {
		x := &rows[i]
		if x.duplicate != "" {
			x.best = false
		}
		if x.keep >= 0 && rows[x.keep].duplicate != "" && x.duplicate != "完全重复" {
			x.keep = rows[x.keep].keep
		}
		if x.series && x.duplicate == "" && x.keep >= 0 {
			rows[x.keep].best = true
		}
	}
	return nil
}

// No landmark inference is performed here. The expression channel stores
// average eyelid spacing in 2% increments of eye width. Lack of a usable
// iris is not by itself evidence of an occlusion.
func orgEyesAvailable(digest string) bool {
	dna.RLock()
	defer dna.RUnlock()
	return localProtection.Load() && dna.cfg.Enabled && dna.cache.Advanced && !dna.cache.Pending[digest] && dna.cache.Details[digest][3] != ([4]uint8{})
}
func orgEyeIssue(digest string, tags []string) string {
	dna.RLock()
	defer dna.RUnlock()
	if !localProtection.Load() || !dna.cfg.Enabled || !dna.cache.Advanced || dna.cache.Pending[digest] {
		return ""
	}
	s := dna.cache.Details[digest]
	if s[3] != ([4]uint8{}) && s[3][0] <= 5 {
		return "疑似闭眼"
	}
	if slices.ContainsFunc(tags, func(t string) bool {
		return t == "遮挡" || t == "面部遮挡" || t == "眼部遮挡" || t == "口罩" || t == "墨镜" || t == "遮脸"
	}) {
		return "疑似遮挡"
	}
	return ""
}
