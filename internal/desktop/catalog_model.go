package desktop

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"math/bits"
	"slices"
	"strings"
	"time"
)

// CatalogItem contains no decoded pixels. Thumbs are shared on disk by digest.
// Added, Modified and LastPlayed are Unix seconds. Score and Brightness are in [0,1].
type CatalogItem struct {
	FacetEdits                        map[string]bool `json:",omitempty"`
	Quality                           int
	Camera, Captured                  string `json:",omitempty"`
	Recommendation                    string `json:",omitempty"`
	Path, Thumb, Category             string
	Tags                              []string `json:",omitempty"`
	AutoTags                          []string `json:",omitempty"`
	Width, Height, Plays              int      `json:",omitempty"`
	Size, Added, Modified, LastPlayed int64    `json:",omitempty"`
	Brightness                        float64
	DuplicateOf                       string  `json:",omitempty"`
	Score                             float64 `json:",omitempty"`
	Broken                            bool    `json:",omitempty"`
	Dominant, Predicted, SimilarTo    string  `json:",omitempty"`
}

// The compact descriptor is a 4x4 grid of mean RGB values. The dHash
// records horizontal lightness gradients independently of resolution.
type catVector [48]uint8

// Only compact metadata belongs in this always-resident row.
type catalogRow struct {
	Ingested95 int64 `json:",omitempty"`
	editDigest string
	// Zero means a pre-health-index row. Detail is stored as score+1.
	HealthDetail uint8     `json:",omitempty"`
	HealthMark   bool      `json:",omitempty"`
	Balance      int       `json:",omitempty"`
	AI           *aiMarks  `json:",omitempty"`
	SharedAI20   *pMarks20 `json:",omitempty"`
	CatalogItem
	Digest   string
	Stamp    int64
	DHash    uint64
	Vector   catVector
	Base     string
	Version  int
	Feedback [4]int
	Snooze   int64 `json:",omitempty"`
}

func catDescribe(r *catalogRow, thumb *image.RGBA) {
	w, h := thumb.Rect.Dx(), thumb.Rect.Dy()
	var sums [16][4]uint64
	var rgb [3]float64
	var light2 float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px := thumb.RGBAAt(x, y)
			t := &sums[(4*y/h)*4+4*x/w]
			t[0] += uint64(px.R)
			t[1] += uint64(px.G)
			t[2] += uint64(px.B)
			t[3]++
			rgb[0] += float64(px.R)
			rgb[1] += float64(px.G)
			rgb[2] += float64(px.B)
			l := (.2126*float64(px.R) + .7152*float64(px.G) + .0722*float64(px.B)) / 255
			light2 += l * l
		}
	}
	n := float64(w * h)
	for i := range rgb {
		rgb[i] /= n
	}
	for i, t := range sums {
		for j := range rgb {
			v := uint8(rgb[j])
			if t[3] > 0 {
				v = uint8(t[j] / t[3])
			}
			r.Vector[3*i+j] = v
		}
	}
	var dh uint64
	for y := 0; y < 8; y++ {
		last := 0
		for x := 0; x < 9; x++ {
			p := thumb.RGBAAt((2*x+1)*w/18, (2*y+1)*h/16)
			v := 3*int(p.R) + 6*int(p.G) + int(p.B)
			if x > 0 && v > last {
				dh |= 1 << (8*y + x - 1)
			}
			last = v
		}
	}
	r.DHash = dh
	a, b, c := rgb[0], rgb[1], rgb[2]
	r.Brightness = (.2126*a + .7152*b + .0722*c) / 255
	r.Dominant = fmt.Sprintf("#%02X%02X%02X", int(a), int(b), int(c))
	switch {
	case r.Brightness < .26:
		r.Base = "暗调"
	case r.Brightness > .78:
		r.Base = "明亮"
	case light2/n-r.Brightness*r.Brightness < .004:
		r.Base = "简约"
	case max(a, b, c)-min(a, b, c) < 12:
		r.Base = "中性色"
	case b > max(a, c):
		r.Base = "绿色调"
	case a > c:
		r.Base = "暖色调"
	default:
		r.Base = "冷色调"
	}
	r.Category = r.Base
}

func catDistance(a, b *catalogRow) float64 {
	total := 0
	for i, v := range a.Vector {
		d := int(v) - int(b.Vector[i])
		total += d * d
	}
	delta := math.Sqrt(float64(total) / (48 * 255 * 255))
	direction := 0.0
	if (a.Width > a.Height) != (b.Width > b.Height) {
		direction = .05
	}
	return .8*delta + .2*float64(bits.OnesCount64(a.DHash^b.DHash))/64 + direction
}

type catModel struct{ labels, likes []*catalogRow }

func catSamples(set []*catalogRow) []*catalogRow {
	const limit = 128
	if len(set) <= limit {
		return set
	}
	// Bound inference time even if most of a large album is tagged.
	out := make([]*catalogRow, limit)
	for i := range out {
		out[i] = set[i*len(set)/limit]
	}
	return out
}

func (m catModel) learn(r *catalogRow) {
	if r.Broken || r.Digest == "" {
		return
	}
	r.Predicted = ""
	r.Category = r.Base
	r.Score = 0
	// Weighted k-nearest neighbours learned from the first user label of
	// each training photo. Reject distant examples instead of guessing.
	if len(r.Tags) > 0 {
		r.Category = r.Tags[0]
	} else if len(m.labels) > 0 {
		type neighbor struct {
			distance float64
			tag      string
		}
		var top [5]neighbor
		for i := range top {
			top[i].distance = .25
		}
		for _, sample := range m.labels {
			d := catDistance(r, sample)
			for j := range top {
				if d < top[j].distance {
					copy(top[j+1:], top[j:])
					top[j] = neighbor{d, sample.Tags[0]}
					break
				}
			}
		}
		best, total := 0.0, 0.0
		votes := map[string]float64{}
		var tag string
		for _, n := range top {
			if n.tag == "" {
				break
			}
			weight := 1 / math.Pow(.025+n.distance, 2)
			total += weight
			votes[n.tag] += weight
			if votes[n.tag] > best {
				best = votes[n.tag]
				tag = n.tag
			}
		}
		if best > 0 && best >= .6*total {
			r.Predicted = tag
			r.Category = tag
		}
	}
	for _, sample := range m.likes {
		score := math.Exp(-4 * catDistance(r, sample))
		for _, tag := range sample.Tags {
			if strings.EqualFold(r.Category, tag) || slices.Contains(r.Tags, tag) {
				score = .78*score + .22
				break
			}
		}
		r.Score = max(r.Score, score)
	}
}

// Four 16-bit bands limit the number of comparisons. Near matches must
// agree both in dHash and in tile colours, even for flat monochrome photos.
type catBand struct {
	index uint8
	value uint16
}

func catDuplicates(rows []*catalogRow) {
	seen := make(map[string]*catalogRow)
	groups := make(map[catBand][]*catalogRow)
	for _, r := range rows {
		r.DuplicateOf, r.SimilarTo = "", ""
		if r.Digest == "" || r.Broken {
			continue
		}
		if first := seen[r.Digest]; first != nil {
			r.DuplicateOf = first.Path
			r.SimilarTo = first.SimilarTo
			continue
		}
		seen[r.Digest] = r
		for i := 0; i < 4; i++ {
			key := catBand{uint8(i), uint16(r.DHash >> (16 * i))}
			for _, other := range groups[key] {
				if bits.OnesCount64(r.DHash^other.DHash) <= 4 && catDistance(r, other) < .07 {
					r.SimilarTo = other.Path
					break
				}
			}
			if r.SimilarTo != "" {
				break
			}
		}
		if r.SimilarTo == "" {
			for i := 0; i < 4; i++ {
				key := catBand{uint8(i), uint16(r.DHash >> (16 * i))}
				if len(groups[key]) < 64 {
					groups[key] = append(groups[key], r)
				}
			}
		}
	}
}

func catRank(paths []string, rows map[string]*catalogRow, recommended bool, now int64) []string {
	type rank struct {
		path  string
		stamp int64
		score float64
		tier  int
	}
	const day = 24 * 60 * 60
	stamp := time.Unix(now, 0)
	latest := make(map[string]int64)
	for _, r := range rows {
		if r.Digest != "" && r.LastPlayed > now-day {
			latest[r.Digest] = max(latest[r.Digest], r.LastPlayed)
		}
	}
	ranked := make([]rank, 0, len(paths))
	seen, near := map[string]bool{}, map[string]bool{}
	for _, path := range paths {
		key := catKey(path)
		it := rank{path: path}
		if r := rows[key]; r != nil {
			if r.Broken {
				continue
			}
			if r.Digest != "" {
				if seen[r.Digest] {
					continue
				}
				seen[r.Digest] = true
				it.stamp = latest[r.Digest]
			}
			cluster := r.Path
			if r.DuplicateOf != "" {
				cluster = r.DuplicateOf
			}
			if r.SimilarTo != "" {
				cluster = r.SimilarTo
			}
			if near[cluster] {
				it.tier++
			}
			near[cluster] = true
			if max(it.stamp, r.LastPlayed) > now-day {
				it.tier += 2
			}
			if recommended {
				it.score = albumRank(r, stamp)
				if r.Snooze > now {
					it.tier += 8
				}
			}
		}
		ranked = append(ranked, it)
	}
	slices.SortStableFunc(ranked, func(a, b rank) int {
		if a.tier != b.tier {
			return a.tier - b.tier
		}
		if a.stamp != b.stamp {
			return cmp.Compare(a.stamp, b.stamp)
		}
		return cmp.Compare(b.score, a.score)
	})
	out := make([]string, len(ranked))
	for i, item := range ranked {
		out[i] = item.path
	}
	return out
}
