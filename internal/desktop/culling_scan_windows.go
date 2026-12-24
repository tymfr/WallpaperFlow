package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"photo-rotator/internal/culling"
	"photo-rotator/internal/photolab"
)

const cullBookFile = "culling.json"
const (
	cullUnset = iota
	cullKeep
	cullReject
	cullMaybe
)

type cullBook struct {
	Stars   map[string]int `json:",omitempty"`
	Weights culling.Weights
	Marks   map[string]int
}

func readCullBook() (cullBook, error) {
	b := cullBook{Weights: culling.Default()}
	if err := readJSON(cullBookFile, &b); err != nil {
		return b, err
	}
	if b.Marks == nil {
		b.Marks = map[string]int{}
	}
	if !b.Weights.Valid() {
		return b, errPrivateData
	}
	return b, nil
}
func (b cullBook) save() error {
	if !localProtection.Load() || appBase == "" || !b.Weights.Valid() {
		return errLocalOnly
	}
	return atomicJSON(dataPath(cullBookFile), b)
}

// An identical copy in a different folder must be independently reviewable.
func cullMarkKey(s culling.Shot) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(catKey(s.Path)+"\x00"+s.Digest)))
}
func (b cullBook) mark(s culling.Shot, n int) error {
	if n < cullUnset || n > cullMaybe {
		return errPrivateData
	}
	key := cullMarkKey(s)
	old, ok := b.Marks[key]
	if n == 0 {
		delete(b.Marks, key)
	} else {
		b.Marks[key] = n
	}
	if e := b.save(); e != nil {
		if ok {
			b.Marks[key] = old
		} else {
			delete(b.Marks, key)
		}
		return e
	}
	return nil
}

type cullInfo struct {
	slow18             bool
	ref18              inspirationShot
	external15         int
	raw13, focal13     string
	evidence           cullEvidence
	key, notes, source string
	duplicate          bool
	width, height      int
}
type cullSet struct {
	shots               []culling.Shot
	info                []cullInfo
	groups              []culling.Group
	skipped, duplicates int
	err                 error
}

func cullAllowed(path string) bool {
	if vaultHidden(path) || !privacyLocalPath(path) {
		return false
	}
	excluded := aiExcluded.Load()
	return excluded == nil || !(*excluded)[catKey(path)]
}

func cullAnalyze(ctx context.Context, path string) (s culling.Shot, info cullInfo, err error) {
	if (!photoFile(path) && !rawFile13(path)) || !cullAllowed(path) {
		return s, info, errLocalOnly
	}
	before, e := os.Stat(path)
	if e != nil || !before.Mode().IsRegular() {
		return s, info, errLocalOnly
	}
	raw, e := curationHash(ctx, path)
	if e != nil {
		return s, info, e
	}
	s.Path, s.Digest, s.Folder = path, hex.EncodeToString([]byte(raw)), filepath.Dir(path)
	if sensitivePending(s.Digest) {
		return s, info, errLocalOnly
	}
	var row catalogRow
	thumb, w, h, e := thumb15(ctx, path, &row)
	if e != nil {
		return s, info, e
	}
	after, e := os.Stat(path)
	if e != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || !os.SameFile(before, after) {
		return s, info, errLocalOnly
	}
	if f, err := os.Open(path); err == nil {
		ex, _ := photolab.ReadEXIF(f)
		info.slow18 = slowShutter18(ex.Shutter, ex.Equivalent, ex.Focal)
		info.ref18 = inspirationShot{Own: true, Path: path, Digest: s.Digest, Focal: ex.Focal, Aperture: ex.Aperture, Captured: ex.Captured, Lens18: ex.Lens}
		f.Close()
		if ex.Focal > 0 {
			info.focal13 = fmt.Sprintf("%.0f mm", ex.Focal)
		}
	}
	info.width, info.height = w, h
	info.key = cullMarkKey(s)
	row.Digest = s.Digest
	row.Width, row.Height = w, h
	catDescribe(&row, thumb)
	s.Signature, s.Grid, s.Camera = row.DHash, row.Vector, row.Camera
	if dt, e := time.Parse("2006:01:02 15:04:05", row.Captured); e == nil {
		s.Taken = dt.Unix()
	}
	q := qualityAnalyze(thumb, renderSize{w, h}, nil, qualityDefaults)
	v := photolab.Analyze(thumb)
	info.ref18.Light = v.Light
	info.ref18.Tone = v.Tone
	info.ref18.Composition = v.Composition
	info.evidence = inspectCull(thumb, v, w, h)
	info.notes = strings.ReplaceAll(q.Notes, "左侧纹理密集", "")
	info.notes = strings.Trim(strings.ReplaceAll(info.notes, "、、", "、"), "、")
	if info.notes == "" {
		info.notes = v.Composition + " · " + v.Light
	}
	s.Parts = [7]int{q.Parts[1], q.Parts[3], q.Parts[5], q.Parts[4], aiBound(v.Confidence * 100), -1, -1}
	info.source = "主体显著度"
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		r := c.rows[catKey(path)]
		if r != nil && r.Digest == s.Digest && r.AI != nil && taste6Available(*r.AI) {
			marks, tags := *r.AI, r.AutoTags
			c.mu.RUnlock()
			s.Parts[5] = marks.Aesthetic
			info.source += " · AI 美感"
			if m := taste6Options(tasteCurrent()).Current; m != nil {
				s.Parts[6], _, _ = m.predict(marks, tags)
				info.source += " · 偏好模型"
			}
		} else {
			c.mu.RUnlock()
		}
	}
	if r, ok := personalRating(s.Digest); ok {
		s.Parts[6] = r.Score
		info.source += " · 本人评分"
	} else if s.Parts[6] < 0 {
		if m := activeTaste.Load(); m != nil && len(m.palettes) > 0 {
			s.Parts[6] = aiBound(personalizedAlbumRank(&row, .5) * 100)
			info.source += " · 色彩偏好"
		}
	}
	if info.slow18 {
		info.notes = "慢快门 · 放大检查拖影"
	}
	s.Veto = skipRecommendation(s.Digest)
	return s, info, nil
}

func cullScan(ctx context.Context, root string, w culling.Weights, count *atomic.Int64, early ...chan cullSet) (out cullSet) {
	if !privacyLocalPath(root) || vaultHidden(root) {
		out.err = errLocalOnly
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, e := initGraphics()
	if e != nil {
		out.err = e
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	seen := map[string]bool{}
	pairs := make(map[string]string)
	jpegs := map[string]int{}
	var raws []string
	usableJPEG := map[string]bool{}
	publishFirst := func() {
		if len(early) > 0 && len(out.shots) == 4 {
			first := cullSet{shots: slices.Clone(out.shots), info: slices.Clone(out.info)}
			first.groups = culling.GroupByScene(first.shots)
			culling.Rank(first.shots, first.groups, w)
			select {
			case early[0] <- first:
			default:
			}
		}
	}
	out.err = filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			if path == root {
				return e
			}
			out.skipped++
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") || !privacyLocalPath(path) || vaultHidden(path) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && rawFile13(path) && cullAllowed(path) {
			raws = append(raws, path)
			recordRaw13(pairs, path)
			return nil
		}
		if !d.Type().IsRegular() || !photoFile(path) {
			return nil
		}
		if jpeg13(path) {
			jpegs[stem13(path)]++
		}
		count.Add(1)
		s, info, e := cullAnalyze(ctx, path)
		if e != nil {
			out.skipped++
			return ctx.Err()
		}
		if jpeg13(path) {
			usableJPEG[stem13(path)] = true
		}
		info.duplicate = seen[s.Digest]
		if info.duplicate {
			out.duplicates++
		}
		seen[s.Digest] = true
		out.shots = append(out.shots, s)
		out.info = append(out.info, info)
		publishFirst()
		return nil
	})
	if out.err == nil {
		for _, path := range raws {
			if ctx.Err() != nil {
				out.err = ctx.Err()
				return
			}
			if usableJPEG[stem13(path)] {
				continue
			}
			count.Add(1)
			s, v, e := cullAnalyze(ctx, path)
			if e != nil {
				out.skipped++
				continue
			}
			if pairs[stem13(path)] == path {
				v.raw13 = path
			}
			v.duplicate = seen[s.Digest]
			if v.duplicate {
				out.duplicates++
			}
			seen[s.Digest] = true
			out.shots = append(out.shots, s)
			out.info = append(out.info, v)
			publishFirst()
		}
		for i, s := range out.shots {
			if jpeg13(s.Path) && jpegs[stem13(s.Path)] == 1 {
				out.info[i].raw13 = pairs[stem13(s.Path)]
			}
			if ctx.Err() != nil {
				out.err = ctx.Err()
				return
			}
			out.info[i].external15 = readStars15(out.info[i].raw13)
		}
		out.groups = culling.GroupByScene(out.shots)
		culling.Rank(out.shots, out.groups, w)
	}
	return
}

// Only previously authorized, already-indexed records may supply identity
// groups. No new embeddings are computed. Prefer the largest named face.
func cullPeople(ctx context.Context, base string, mode int, shots []culling.Shot) ([]culling.Group, error) {
	if mode < 1 || mode > 2 || !localProtection.Load() {
		return nil, errLocalOnly
	}
	db, e := peopleDB(base)
	if e != nil {
		return nil, e
	}
	defer db.close()
	var entries []personMember
	for i := range shots {
		s := &shots[i]
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !cullAllowed(s.Path) || sensitivePending(s.Digest) {
			continue
		}
		p, e := peopleRead(db, s.Path)
		if e != nil {
			return nil, e
		}
		if p.Path == s.Path && p.Digest == s.Digest {
			entries = append(entries, p.entries(mode == 2)...)
		}
	}
	if e := groupPeople(ctx, entries); e != nil {
		return nil, e
	}
	names := map[string]personMember{}
	for _, p := range entries {
		prior := names[p.Path]
		if p.Name != "" && (prior.Name == "" || prior.Area[2]*prior.Area[3] < p.Area[2]*p.Area[3]) {
			names[p.Path] = p
		}
	}
	if len(names) == 0 {
		return nil, errors.New("没有已归类的人物，请先完成人物相册索引。")
	}
	var groups []culling.Group
	byName := map[string]int{}
	for i, s := range shots {
		name := names[s.Path].Name
		j, ok := byName[name]
		if !ok || name == "" {
			j = len(groups)
			byName[name] = j
			groups = append(groups, culling.Group{})
		}
		groups[j].Indices = append(groups[j].Indices, i)
	}
	return groups, nil
}

type cullExportResult struct{ copied, skipped, failed int }

func cullExport(ctx context.Context, dest string, kept []culling.Shot) (out cullExportResult) {
	seen := map[string]bool{}
	for _, s := range kept {
		if ctx.Err() != nil {
			return
		}
		if seen[s.Digest] {
			out.skipped++
			continue
		}
		raw, e := hex.DecodeString(s.Digest)
		if e != nil || len(raw) != sha256.Size || !cullAllowed(s.Path) || sensitivePending(s.Digest) || !privacyLocalPath(dest) || vaultHidden(dest) {
			out.failed++
			continue
		}
		st, e := os.Stat(s.Path)
		if e != nil || !st.Mode().IsRegular() {
			out.failed++
			continue
		}
		copied, e := copyCurated(ctx, s.Path, dest, string(raw), st.Size())
		if e != nil {
			out.failed++
			continue
		}
		seen[s.Digest] = true
		if copied {
			out.copied++
		} else {
			out.skipped++
		}
	}
	return
}
func slowShutter18(seconds, equiv, focal float64) bool {
	if equiv <= 0 {
		equiv = focal
	}
	return seconds > 0 && equiv > 0 && seconds*equiv > 1
}
