package desktop

import (
	"context"
	"slices"
	"strings"
)

// Similarities are cosine scores, not calibrated probabilities. A second
// independent view can corroborate a pose, but never defeats a close rival.
type personEvidence struct {
	best, support, rival float64
	reference, runner    int
}

func (e personEvidence) reliable(query, anchor personMember) bool {
	if !e.certain() {
		return false
	}
	if query.caution|anchor.caution == 0 {
		return true
	}
	// A tiny face or a tilted view alone needs stronger evidence. An
	// independent second pose can supply corroboration.
	return e.best >= .80 || e.best >= .64 && e.support >= .55
}
func (e personEvidence) certain() bool {
	return e.best-e.rival >= .12 && (e.best >= .66 || e.best >= .56 && e.support >= .51)
}

type faceAnchor struct {
	id  int
	row int
}
type personScore struct {
	personEvidence
	stamp int
}

// Each face may hit the same reference through several LSH bands. Count
// each distinct reference once, including when querying a large index.
func matchPeople(ctx context.Context, entries []personMember) error {
	mode, _ := ctx.Value(peopleTierKey{}).(int)
	candidate := .32
	if mode == 1 {
		candidate = .42
	} else if mode == 2 {
		candidate = .25
	}
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	// Normalize catalog scan order without disturbing the display order.
	slices.SortFunc(order, func(i, j int) int {
		a, b := entries[i], entries[j]
		if d := strings.Compare(a.Path, b.Path); d != 0 {
			return d
		}
		return strings.Compare(a.Key, b.Key)
	})
	var anchors []faceAnchor
	var scores []personScore
	var seen []int
	samples := map[string][]int{}
	ids := map[string]int{}
	buckets := map[int][]int{}
	hash := func(v []byte, band int) int {
		h := band << 8
		for j := range 8 {
			h |= int(v[band*8+j]>>7) << j
		}
		return h
	}
	add := func(row int) {
		p := entries[row]
		if p.preference < 0 || len(p.feature) != 128 || len(samples[p.Name]) >= 8 {
			return
		}
		for _, other := range samples[p.Name] {
			q := entries[other]
			// Crops of the same file and nearly identical burst copies must not
			// turn a single weak resemblance into a consensus.
			if p.Path == q.Path || p.Digest != "" && p.Digest == q.Digest || personCosine(q.feature, p.feature) > .98 {
				return
			}
		}
		id, ok := ids[p.Name]
		if !ok {
			id = len(scores)
			ids[p.Name] = id
			scores = append(scores, personScore{})
		}
		entries[row].anchor = true
		samples[p.Name] = append(samples[p.Name], row)
		for b := range 16 {
			k := hash(p.feature, b)
			buckets[k] = append(buckets[k], len(anchors))
		}
		anchors = append(anchors, faceAnchor{id, row})
		seen = append(seen, 0)
	}
	type inFrame struct{ path, name string }
	used := map[inFrame]bool{}
	var manual []int
	for _, i := range order {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := entries[i]
		if p.Name != "" {
			if p.Source == "手动" && !strings.HasPrefix(p.Name, "单独 · ") {
				manual = append(manual, i)
			}
			used[inFrame{p.Path, p.Name}] = true
		}
	}
	// Explicit choices precede automatic references. When the eight-sample
	// budget fills, prefer usable views over file-name order.
	slices.SortStableFunc(manual, func(i, j int) int {
		a, b := entries[i], entries[j]
		if a.preference != b.preference {
			return int(b.preference) - int(a.preference)
		}
		return int(a.caution) - int(b.caution)
	})
	for _, i := range manual {
		if err := ctx.Err(); err != nil {
			return err
		}
		add(i)
	}
	if err := auditFaces105(ctx, entries, manual, samples); err != nil {
		return err
	}
	var hits []int
	for pos, i := range order {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := &entries[i]
		if p.Name != "" {
			continue
		}
		p.Name = unnamedPerson(*p)
		if len(p.feature) != 128 {
			continue
		}
		stamp := i + 1
		hits = hits[:0]
		consider := func(index int) {
			if seen[index] == stamp {
				return
			}
			seen[index] = stamp
			a := anchors[index]
			value := personCosine(entries[a.row].feature, p.feature)
			if value <= 0 {
				return
			}
			s := &scores[a.id]
			if s.stamp != stamp {
				*s = personScore{stamp: stamp}
				hits = append(hits, a.id)
			}
			if value > s.best {
				s.support, s.best, s.reference = s.best, value, a.row
			} else if value > s.support {
				s.support = value
			}
		}
		if len(anchors) < 768 {
			for j := range anchors {
				consider(j)
			}
		} else {
			for b := range 16 {
				k := hash(p.feature, b)
				for _, mask := range []int{0, 1, 2, 4, 8, 16, 32, 64, 128} {
					candidates := buckets[k^mask]
					// Always probe the entire exact band. Capping every bucket
					// at its first few entries made later faces unreachable.
					if mask == 0 || len(candidates) <= 24 {
						for _, j := range candidates {
							consider(j)
						}
					} else {
						// Evenly sample near bands so later additions participate too.
						for t := range 24 {
							consider(candidates[t*(len(candidates)-1)/23])
						}
					}
				}
			}
		}
		var e personEvidence
		for _, id := range hits {
			s := scores[id]
			if s.best > e.best {
				old, runner := e.best, e.reference
				e = s.personEvidence
				e.rival, e.runner = old, runner
			} else if s.best > e.rival {
				e.rival, e.runner = s.best, s.reference
			}
		}
		if e.best < candidate {
			add(i)
		} else if name := entries[e.reference].Name; used[inFrame{p.Path, name}] {
			// Do not promote the runner-up when the best match is already in
			// this group photo. Keep a separate, unconfirmed identity.
			add(i)
		} else {
			p.evidence = e
			// If another face in this photo also fits the reference, keep
			// ambiguous assignments for review and prefer the stronger face.
			contested := false
			if e.certain() {
				for _, step := range []int{-1, 1} {
					for j := pos + step; j >= 0 && j < len(order); j += step {
						q := entries[order[j]]
						if p.Path != q.Path {
							break
						}
						if q.Source == "手动" {
							continue
						}
						if personCosine(entries[e.reference].feature, q.feature) >= e.best-.10 {
							contested = true
							break
						}
					}
				}
			}
			// A caption cannot identify someone. If it contradicts a confirmed
			// name, ask the user rather than silently overwriting that evidence.
			if entries[e.reference].Source == "手动" && p.Hint != "" && !strings.EqualFold(name, p.Hint) && !strings.HasPrefix(name, "未命名 · ") {
				p.Suggest, p.Source = name, "姓名冲突"
			} else if e.reliable(*p, entries[e.reference]) && entries[e.reference].flags105&refConflict105 == 0 && !contested && (mode != 1 || e.best-e.rival >= .19 && (e.best >= .78 || e.best >= .65 && e.support >= .60)) {
				p.Name, p.Source = name, "AI 匹配"
			} else {
				p.Suggest, p.Source = name, "待确认"
			}
			// Inferred matches never become anchors (no transitive drift).
		}
		used[inFrame{p.Path, p.Name}] = true
	}
	return nil
}
