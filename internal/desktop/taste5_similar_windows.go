package desktop

import (
	"context"
	"math"
	"slices"
	"time"
)

type taste5Pick struct {
	img   labImage
	value int
}

// Shortlist from small catalog descriptors. Read at most 48 cached
// embeddings for re-ranking; no model inference and no source-file reads.
func taste5Similar(ctx context.Context, source labImage) []taste5Pick {
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	weights := aiProfile()
	now := time.Now().Unix()
	out := make([]taste5Pick, 0, 49)
	c.mu.RLock()
	src := c.rows[catKey(source.path)]
	if !labEligible(src) || src.Digest != source.digest {
		c.mu.RUnlock()
		return nil
	}
	for _, key := range c.paths {
		if ctx.Err() != nil {
			break
		}
		r := c.rows[key]
		if r == nil || r.Digest == source.digest || skipRecommendation(r.Digest) || feedbackInvalidSample(r.Digest) || r.Snooze > now || !labEligible(r) {
			continue
		}
		same := 0
		for _, tag := range source.tags {
			if taste4TagFocus(tag) != 0 && slices.Contains(r.AutoTags, tag) {
				same++
			}
		}
		similarity := same * 15
		if src.Vector != (catVector{}) && r.Vector != (catVector{}) {
			similarity += int(math.Round(40 * (1 - catDistance(src, r))))
		}
		if len(out) == 48 && similarity <= out[47].value || slices.ContainsFunc(out, func(p taste5Pick) bool { return p.img.digest == r.Digest }) {
			continue
		}
		img := labImage{tastePhoto: tastePhoto{r.Path, r.Thumb, r.Digest}, tags: slices.Clone(r.AutoTags)}
		at, _ := slices.BinarySearchFunc(out, similarity, func(a taste5Pick, b int) int { return b - a.value })
		out = slices.Insert(out, at, taste5Pick{img, similarity})
		if len(out) > 48 {
			out = out[:48]
		}
	}
	c.mu.RUnlock()
	if ctx.Err() != nil {
		return nil
	}
	var reference [512]int8
	db, err := aiDB()
	if err == nil {
		defer db.close()
		if f, e := aiRead(db, source.digest); e == nil {
			aiUnpack(f.Vision, reference[:])
		}
	}
	for i, p := range out {
		if ctx.Err() != nil {
			return nil
		}
		if db != nil && reference != ([512]int8{}) {
			if f, e := aiRead(db, p.img.digest); e == nil {
				var v [512]int8
				if aiUnpack(f.Vision, v[:]) {
					out[i].value += int(math.Round(aiSimilarity(v, reference) * 100))
				}
			}
		}
		if out[i].value <= 0 {
			out[i].value = 0
			continue
		}
		n := dnaMatch(p.img.digest, p.img.tags, aiInterest(p.img.tags, weights))
		out[i].value += n / 4
	}
	out = slices.DeleteFunc(out, func(p taste5Pick) bool {
		return p.value <= 0 || skipRecommendation(p.img.digest) || feedbackInvalidSample(p.img.digest)
	})
	slices.SortStableFunc(out, func(a, b taste5Pick) int { return b.value - a.value })
	return out[:min(4, len(out))]
}
