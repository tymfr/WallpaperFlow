package desktop

import (
	"cmp"
	"math"
	"math/bits"
	"slices"
)

// The portable descriptor intentionally excludes file names, metadata and pixels.
type print111 struct {
	Hash          uint64
	Vector        catVector
	Width, Height int
}

func makePrint111(r *catalogRow) print111 {
	if r == nil || r.Broken {
		return print111{}
	}
	return print111{r.DHash, r.Vector, r.Width, r.Height}
}

func (p print111) valid() bool {
	return p.Width > 0 && p.Height > 0 && p.Width <= 32768 && p.Height <= 32768 && int64(p.Width)*int64(p.Height) <= 120000000
}

// Nearly flat images and tiny icons do not give enough evidence for a suggestion.
func (p print111) useful() bool {
	if !p.valid() || min(p.Width, p.Height) < 24 {
		return false
	}
	for i := 0; i < 3; i++ {
		lo, hi := byte(255), byte(0)
		for j := i; j < len(p.Vector); j += 3 {
			lo = min(lo, p.Vector[j])
			hi = max(hi, p.Vector[j])
		}
		if hi-lo >= 18 {
			return true
		}
	}
	return false
}

type similar111 struct {
	Digest string
	Score  int
}

type entry111 struct {
	key  string
	desc print111
	tone int
}

type visual111 struct {
	entries []entry111
	bands   map[catBand][]int
}

func (p print111) tone() int {
	sum := 0
	for _, v := range p.Vector {
		sum += int(v)
	}
	return sum
}

const bucketLimit111 = 96

func newVisual111(photos map[string]print111) *visual111 {
	v := &visual111{bands: make(map[catBand][]int)}
	for key, p := range photos {
		if key != "" && p.useful() {
			v.entries = append(v.entries, entry111{key, p, p.tone()})
		}
	}
	// Bound hot buckets (e.g. a sky gradient) by looking near the query's
	// mean brightness. Digest order breaks ties independently of map order.
	slices.SortFunc(v.entries, func(a, b entry111) int {
		if a.tone != b.tone {
			return cmp.Compare(a.tone, b.tone)
		}
		return cmp.Compare(a.key, b.key)
	})
	for i, r := range v.entries {
		for b := range 4 {
			band := catBand{uint8(b), uint16(r.desc.Hash >> (16 * b))}
			v.bands[band] = append(v.bands[band], i)
		}
	}
	return v
}

// This is a relative ranking for human review. A score of 100 still cannot
// establish content identity, which requires the complete file digest.
func visualScore111(p, q print111) int {
	differing := bits.OnesCount64(p.Hash ^ q.Hash)
	if differing > 7 {
		return 0
	}
	a, b := float64(p.Width)*float64(q.Height), float64(q.Width)*float64(p.Height)
	ratio := math.Abs(a-b) / max(a, b)
	if ratio > .06 {
		return 0
	}
	sum := 0
	for i, c := range p.Vector {
		d := int(c) - int(q.Vector[i])
		if d < -64 || d > 64 {
			return 0
		}
		sum += d * d
	}
	rms := math.Sqrt(float64(sum) / 48)
	if rms > 18 {
		return 0
	}
	return 100 - int(math.Round(1.5*float64(differing)+.75*rms+60*ratio))
}

func (v *visual111) candidates(key string, p print111, limit int) []similar111 {
	if v == nil || limit <= 0 || !p.useful() {
		return nil
	}
	var out []similar111
	seen := make(map[int]bool)
	tone := p.tone()
	// At most seven flipped bits imply at least one of four 16-bit bands
	// differs by at most one bit. Each lookup probes 4*(1+16) buckets.
	for b := range 4 {
		part := uint16(p.Hash >> (16 * b))
		for bit := range 17 {
			band := catBand{uint8(b), part ^ (uint16(1) << bit)} // bit 16 probes the unchanged band
			ids := v.bands[band]
			if len(ids) > bucketLimit111 {
				idx, _ := slices.BinarySearchFunc(ids, tone, func(i, want int) int {
					return cmp.Compare(v.entries[i].tone, want)
				})
				start := max(0, min(idx-bucketLimit111/2, len(ids)-bucketLimit111))
				ids = ids[start : start+bucketLimit111]
			}
			for _, i := range ids {
				if seen[i] {
					continue
				}
				seen[i] = true
				r := &v.entries[i]
				if r.key == key {
					continue
				}
				if score := visualScore111(p, r.desc); score > 0 {
					out = append(out, similar111{r.key, score})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b similar111) int {
		if a.Score != b.Score {
			return cmp.Compare(b.Score, a.Score)
		}
		return cmp.Compare(a.Digest, b.Digest)
	})
	return out[:min(limit, len(out))]
}
