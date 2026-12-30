package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type jobFile struct {
	Path                string
	Size, Stamp, Change int64
}
type jobRecord struct {
	ReviewHint                            string          `json:",omitempty"`
	Verdict                               string          `json:",omitempty"`
	Assessment                            *pickAssessment `json:",omitempty"`
	AI                                    *pickDetail     `json:",omitempty"`
	Source, Target                        jobFile
	Rules, Digest, Reason, Error, Similar string
	Quality                               qualityResult
	DHash                                 uint64
	Vector                                catVector
	Width, Height                         int
}

const (
	resultAccepted  = "已入选"
	resultCopy      = "已复制"
	resultDuplicate = "已有副本"
	resultReject    = "未入选"
	resultFailure   = "处理失败"
	resultReview    = "待复核"
	resultWeak      = "相似组次选"
	resultCandidate = "候选"
)

func openJobData(base string) (*catDatabase, error) {
	d, e := openCatDatabase(filepath.Join(base, "curation.sqlite3"))
	if e != nil {
		return nil, e
	}
	for _, sql := range []string{
		"CREATE TABLE IF NOT EXISTS reports(job TEXT, path TEXT, reason TEXT, record TEXT, score INTEGER, PRIMARY KEY(job,path))",
		"CREATE INDEX IF NOT EXISTS report_kind ON reports(job,reason,path)",
		"CREATE TABLE IF NOT EXISTS decisions(rules TEXT,path TEXT,record TEXT,PRIMARY KEY(rules,path))",
	} {
		if e = d.query(sql, nil); e != nil {
			d.close()
			return nil, e
		}
	}
	return d, nil
}
func saveDecision(d *catDatabase, id string, r jobRecord) error {
	return writeJobRecord(d, id, r, true)
}
func writeJobRecord(d *catDatabase, id string, r jobRecord, cache bool) error {
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	path := catKey(r.Source.Path)
	if e = d.query("INSERT OR REPLACE INTO reports(job,path,reason,record,score) VALUES(?,?,?,?,?)", nil, id, path, r.Reason, string(b), fmt.Sprint(r.score())); e != nil {
		return e
	}
	if cache && r.Reason != resultFailure {
		return d.query("INSERT OR REPLACE INTO decisions VALUES(?,?,?)", nil, r.Rules, path, string(b))
	}
	return nil
}
func lookupDecision(d *catDatabase, job, key, path string) (r jobRecord, e error) {
	sql := "SELECT record FROM decisions WHERE rules=? AND path=?"
	param := key
	if job != "" {
		sql = "SELECT record FROM reports WHERE job=? AND path=?"
		param = job
	}
	e = d.query(sql, func(row string) { _ = json.Unmarshal([]byte(row), &r) }, param, catKey(path))
	return
}
func jobFileInfo(path string) (jobFile, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return jobFile{}, e
	}
	if !info.Mode().IsRegular() {
		return jobFile{}, fmt.Errorf("不是普通文件")
	}
	f, e := os.Open(path)
	if e != nil {
		return jobFile{}, e
	}
	defer f.Close()
	var basic [5]int64
	_ = windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic[0])), uint32(unsafe.Sizeof(basic)))
	return jobFile{path, info.Size(), info.ModTime().UnixNano(), basic[3]}, nil
}
func (r jobRecord) current(src jobFile, key string) bool {
	if r.Source != src || src.Change == 0 || r.Rules != key || r.Reason == resultFailure || r.Digest == "" {
		return false
	}
	if r.Target.Path == "" {
		return true
	}
	target, err := jobFileInfo(r.Target.Path)
	return err == nil && target.Change != 0 && target == r.Target
}
func jobRulesKey(s jobSpec, screens []renderSize) string {
	if s.Pipeline != nil && s.Approval == "" {
		s.Pipeline = &pickPipeline{}
		s.Quality.Minimum = 0
		s.Quality.Best = false
	}
	s.Auto = false
	s.Daily = false
	s.SeriesN = 0
	s.Source = ""
	s.Retry = ""
	s.Full = false
	// Re-rank cached candidates when only the count or grouping changes.
	if s.aiEnabled() {
		if s.AI == pickStudio {
			// A change in scoring preferences never invalidates raw visual cues.
			s.Quality.Weights = [7]int{}
			s.Quality.Minimum = 0
			s.Quality.Best = false
		}
		s.MaxPicks, s.Series = 0, false
	} else if s.pickRanked() {
		s.MaxPicks, s.Series = 1, false
	}
	b, _ := json.Marshal(s)
	key := fmt.Sprintf("q2-%s-%v", b, screens)
	if s.aiEnabled() {
		key += fmt.Sprintf("-ai3-%d-%t", aiVersion, aiModelReady("nima"))
		if s.AI == pickPortrait {
			key += "-head1"
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}
func jobImage(path string, s jobSpec, screens []renderSize, r *jobRecord) error {
	img, e := renderOpen(path, true)
	if e != nil {
		return e
	}
	defer img.close()
	r.Width, r.Height = img.size.w, img.size.h
	sample := img.size.fit(192)
	data, e := renderSample(img, img.size.box(), sample)
	if e != nil {
		return e
	}
	flat := flatSample(data)
	for i := 0; i < len(data); i += 4 {
		data[i], data[i+2] = data[i+2], data[i]
	}
	pic := &image.RGBA{Pix: data, Stride: 4 * sample.w, Rect: image.Rect(0, 0, sample.w, sample.h)}
	weights := s.Quality.Weights
	if s.aiEnabled() {
		weights = qualityDefaults
	}
	r.Quality = qualityAnalyze(pic, img.size, screens, weights)
	if s.AI == pickStudio && pickCollage(pic) {
		r.Quality.Notes = strings.Trim(strings.Join([]string{r.Quality.Notes, pickSeam}, "、"), "、")
	}
	var row catalogRow
	catDescribe(&row, pic)
	r.DHash, r.Vector = row.DHash, row.Vector
	r.Reason = resultCandidate
	if s.Kind == jobCuration && s.Approval == "" {
		switch {
		case s.QuickPick != quickShoot && s.Pipeline == nil && s.AI != pickPortrait && !curationRules[s.Rule].matches(img.size, screens):
			r.Reason = resultReject
			r.Error = "分辨率或比例不符"
		case s.SkipFlat && flat:
			r.Reason = resultReject
			r.Error = "接近纯色"
		case !s.aiEnabled() && r.rejectQuality(s):
			return nil
		case !s.aiEnabled() && r.Quality.Score < s.Quality.Minimum:
			r.Reason = resultReject
			r.Error = "评分低于门槛"
		}
	}
	return nil
}

type jobEngine struct {
	samples                 *portraitSamples
	ai                      *aiAnalyzer
	nextProbe, lastAnalysis time.Time
	ctx                     context.Context
	w                       *jobWork
	spec                    jobSpec
	data                    *catDatabase
	rules, dest             string
	excluded                map[string]bool
	screens                 []renderSize
	index                   curationIndex
	stats                   jobStats
	last                    time.Time
}

func (e *jobEngine) pulse() {
	if time.Since(e.last) < 100*time.Millisecond {
		return
	}
	e.last = time.Now()
	select {
	case e.w.update <- e.stats:
	default:
	}
}
func (e *jobEngine) throttle(start time.Time, size int64) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	elapsed := time.Since(start)
	var delay time.Duration
	switch max(e.w.limit.Load(), productLimit()) {
	case 1:
		delay = max(elapsed/2, time.Duration(float64(size)*float64(time.Second)/(24<<20))-elapsed)
	case 2:
		delay = max(elapsed*2, time.Duration(float64(size)*float64(time.Second)/(6<<20))-elapsed)
	}
	if delay <= 0 {
		return nil
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-e.ctx.Done():
		return e.ctx.Err()
	}
}
func (e *jobEngine) inspect(path string, r *jobRecord) error {
	info, err := jobFileInfo(path)
	if err != nil {
		return err
	}
	r.Source = info
	if e.excluded[catKey(path)] {
		r.Reason = resultReject
		r.Error = "已排除"
		return nil
	}
	if e.spec.Approval == "" {
		job := ""
		if e.spec.Full || e.spec.Retry != "" {
			job = e.w.id
		}
		old, err := lookupDecision(e.data, job, e.rules, path)
		if err != nil {
			return err
		}
		if old.current(info, e.rules) && !(old.AI != nil && portraitTag(old.AI.Tags) && !slices.Contains(old.AI.Tags, "合影") && contourMissing(old.Digest) && !sensitivePending(old.Digest)) {
			*r = old
			if e.spec.aiEnabled() && r.AI != nil {
				var read *catDatabase
				if m := tasteFor(r.AI.Tags); m != nil && len(m.votes) > 0 || e.samples != nil {
					if e.ai == nil {
						e.ai, err = newAIAnalyzer(e.ctx)
						if err != nil {
							return err
						}
					}
					read = e.ai.db
				}
				if r.rescorePick(e.spec, read, e.samples) {
					return nil
				}
			} else if r.Reason == resultReject && (r.Error == "已屏蔽推荐" || r.Error == "个人评分低于 60 分") {
				// A veto can be lifted after an earlier incremental scan.
				// Revisit the candidate using its cached visual metrics.
				r.Reason, r.Error, r.Similar = resultCandidate, "", ""
			} else if e.spec.pickRanked() && (r.Reason == resultCopy || r.Reason == resultDuplicate || r.Reason == resultReview || r.Error == pickQuota) {
				r.Reason, r.Error = resultCandidate, ""
			} else if r.Reason == resultWeak {
				r.Reason = resultCandidate
				r.Similar = ""
			}
			e.stats.Skipped++
			return nil
		}
	}
	digest, dup, err := e.index.match(e.ctx, path, info.Size)
	if err != nil {
		return err
	}
	if digest == "" {
		digest, err = curationHash(e.ctx, path)
		if err != nil {
			return err
		}
	}
	r.Digest = hex.EncodeToString([]byte(digest))
	if e.spec.Approval != "" {
		if e.spec.Pipeline != nil && !pipelineVisible(*r) {
			return errors.New("受保护的图片暂不发布")
		}
		approved, err := lookupDecision(e.data, e.spec.Approval, "", path)
		if err != nil {
			return err
		}
		if approved.Reason != resultReview || approved.Digest != r.Digest || !e.spec.approves(approved) {
			return errors.New("预览后文件已变化，请重新分析")
		}
		r.Assessment = approved.Assessment
		r.ReviewHint = approved.ReviewHint
		r.Verdict = approved.Verdict
		if approved.AI != nil {
			r.AI, r.Quality = approved.AI, approved.Quality
			r.Width, r.Height = approved.Width, approved.Height
			r.DHash, r.Vector = approved.DHash, approved.Vector
			r.Reason = resultCandidate
			if !dup {
				return nil
			}
		}
	}
	if dup {
		r.Reason = resultDuplicate
		r.Target, err = jobFileInfo(e.index.seen[digest])
		if err != nil || !e.spec.aiEnabled() && !e.spec.pickRanked() {
			return err
		}
	}
	e.ai.beforeDecode(path)
	if err := jobImage(path, e.spec, e.screens, r); err != nil {
		return err
	}
	if r.Reason == resultCandidate && e.spec.aiEnabled() {
		if err := e.analyzeAI(r); err != nil {
			return err
		}
	}
	if now, err := jobFileInfo(path); err != nil || now != info {
		return errors.New("分析期间文件发生变化")
	}
	return nil
}
func (e *jobEngine) vetoPick(r *jobRecord) bool {
	if !(e.spec.Pipeline != nil || e.spec.aiEnabled() || e.spec.Virtual || e.spec.Auto) || !skipRecommendation(r.Digest) {
		return false
	}
	r.Reason, r.Error = resultReject, "已屏蔽推荐"
	if belowRecommendationFloor(r.Digest) {
		r.Error = "个人评分低于 60 分"
	}
	return true
}
func (e *jobEngine) publish(r *jobRecord) error {
	if e.vetoPick(r) {
		return nil
	}
	if vaultHidden(r.Source.Path) || !privacyLocalPath(r.Source.Path) || e.dest != "" && !privacyLocalPath(e.dest) || sensitivePending(r.Digest) {
		r.Reason = resultReject
		r.Error = "私密或待复核图片"
		return nil
	}
	if e.spec.Kind != jobCuration {
		r.Reason = "已分析"
		return nil
	}
	if e.spec.Pipeline != nil {
		if !pipelineVisible(*r) {
			r.Reason, r.Error = resultReject, "已排除或待复核"
			return nil
		}
		if e.spec.Approval == "" && (e.spec.Pipeline.Review || r.ReviewHint != "") {
			r.Reason = resultReview
			return nil
		}
		if e.spec.Virtual {
			r.Reason = resultAccepted
			return nil
		}
		if r.Target.Path == "" {
			// A previously accepted source can now have an independently renamed copy.
			if len(e.index.pending[r.Source.Size]) != 0 {
				digest, same, err := e.index.match(e.ctx, r.Source.Path, r.Source.Size)
				if err != nil {
					return err
				}
				if hex.EncodeToString([]byte(digest)) != r.Digest {
					return errors.New("甄选后原图有变化")
				}
				if same {
					r.Target, err = jobFileInfo(e.index.seen[digest])
					if err != nil {
						return err
					}
				}
			}
		}
	}
	if r.Target.Path != "" {
		r.Reason = resultDuplicate
		return nil
	}
	if e.spec.Pipeline == nil && e.spec.Quality.Review && e.spec.Approval == "" {
		r.Reason = resultReview
		return nil
	}
	bytes, err := hex.DecodeString(r.Digest)
	if err != nil {
		return err
	}
	digest := string(bytes)
	target := e.index.seen[digest]
	if target == "" {
		ok, err := copyCuratedTo(e.ctx, r.Source.Path, e.dest, digest, r.Source.Size, &target)
		if err != nil {
			return err
		}
		e.index.seen[digest] = target
		if _, known := e.index.pending[r.Source.Size]; !known {
			e.index.pending[r.Source.Size] = nil
		}
		if ok {
			r.Reason = resultCopy
			e.stats.Copied++
		} else {
			r.Reason = resultDuplicate
		}
	} else {
		r.Reason = resultDuplicate
	}
	r.Target, err = jobFileInfo(target)
	return err
}
func (e *jobEngine) record(r jobRecord, err error) error {
	if e.ctx.Err() != nil {
		return e.ctx.Err()
	}
	if err != nil {
		r.Reason = resultFailure
		r.Error = err.Error()
		e.stats.Message = err.Error()
		e.stats.Failed++
	}
	e.stats.Breakdown.add(r)
	switch r.Reason {
	case resultDuplicate:
		e.stats.Duplicate++
	case resultAccepted:
		e.stats.Accepted++
	case resultReview:
		e.stats.Review++
	case resultWeak, resultReject:
		e.stats.Rejected++
	}
	return saveDecision(e.data, e.w.id, r)
}

type jobEntry struct {
	path string
	err  error
}

func (e *jobEngine) collect() ([]jobEntry, error) {
	if !privacyLocalPath(e.spec.Source) || e.spec.Kind == jobCuration && !e.spec.Virtual && !privacyLocalPath(e.spec.Destination) {
		return nil, errors.New("请选择本机非同步文件夹。")
	}
	src, err := filepath.EvalSymlinks(e.spec.Source)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return nil, errors.New("来源目录不可用")
	}
	var destInfo os.FileInfo
	if e.spec.Kind == jobCuration && !e.spec.Virtual {
		parent, err := filepath.EvalSymlinks(filepath.Dir(e.spec.Destination))
		if err != nil {
			return nil, err
		}
		e.dest = filepath.Join(parent, "甄选")
		if e.spec.Pipeline != nil {
			if !pipelineLocal(e.spec) {
				return nil, errLocalOnly
			}
			e.dest = filepath.Clean(e.spec.Destination)
		}
		if pathUnder(src, []string{e.dest}) {
			return nil, errors.New("请从甄选目录以外选图")
		}
		if err = os.Mkdir(e.dest, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		destInfo, err = os.Lstat(e.dest)
		if err != nil || !destInfo.IsDir() || destInfo.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("甄选目录无效或为链接")
		}
		err = filepath.WalkDir(e.dest, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.ctx.Err() != nil {
				return e.ctx.Err()
			}
			if d.IsDir() && !privacyLocalPath(path) {
				return fs.SkipDir
			}
			if d.Type().IsRegular() && photoFile(path) && !vaultHidden(path) && privacyLocalEntry(d) {
				info, err := d.Info()
				if err != nil {
					return err
				}
				e.index.pending[info.Size()] = append(e.index.pending[info.Size()], path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var files []jobEntry
	if e.spec.Retry != "" || e.spec.Approval != "" {
		id := e.spec.Retry
		kind := resultFailure
		if e.spec.Approval != "" {
			id = e.spec.Approval
			kind = resultReview
		}
		err = e.data.query("SELECT record FROM reports WHERE job=? AND reason=? ORDER BY path", func(row string) {
			var r jobRecord
			if json.Unmarshal([]byte(row), &r) != nil {
				return
			}
			path := r.Source.Path
			if vaultHidden(path) || !privacyLocalPath(path) || !pathUnder(path, []string{src}) || pathUnder(path, []string{e.dest}) || !photoFile(path) {
				return
			}
			if e.spec.Approval != "" && !e.spec.approves(r) {
				return
			}
			if e.spec.Only != "" && !strings.EqualFold(path, e.spec.Only) {
				return
			}
			files = append(files, jobEntry{path: path})
		}, id, kind)
		if len(files) == 0 && err == nil {
			err = errors.New("该记录没有可处理的文件")
		}
		return files, err
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		if err != nil {
			if src == path {
				return err
			}
			files = append(files, jobEntry{path, err})
			return nil
		}
		if d.IsDir() {
			if e.spec.Pipeline != nil && !strings.EqualFold(src, path) && pathUnder(path, e.w.outputs) {
				return fs.SkipDir
			}
			if (e.spec.QuickPick != 0 || e.spec.Virtual || e.spec.Pipeline != nil) && strings.EqualFold(d.Name(), "甄选") || !privacyLocalPath(path) || strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") {
				return fs.SkipDir
			}
			if destInfo != nil {
				if strings.EqualFold(path, e.dest) {
					return fs.SkipDir
				}
				if info, err := d.Info(); err == nil && os.SameFile(info, destInfo) {
					return fs.SkipDir
				}
			}
			return nil
		}
		if d.Type().IsRegular() && photoFile(path) && !vaultHidden(path) && privacyLocalEntry(d) {
			files = append(files, jobEntry{path: path})
			e.stats.Total = len(files)
			e.pulse()
		}
		return nil
	})
	return files, err
}
func (e *jobEngine) run() (jobStats, error) {
	if err := e.preparePortrait(); err != nil {
		return e.stats, err
	}
	if err := e.awaitAI(); err != nil {
		return e.stats, err
	}
	defer func() {
		if e.ai != nil {
			e.ai.close()
		}
	}()
	files, err := e.collect()
	if err != nil {
		return e.stats, err
	}
	e.stats.Total = len(files)
	best := e.spec.Kind == jobDuplicates || e.spec.Quality.Best && e.spec.Approval == "" || e.spec.pickRanked()
	if e.spec.pickRanked() {
		// Interrupted ranking may leave staged rows for files removed since the prior pass.
		if err := e.data.query("DELETE FROM reports WHERE job=? AND reason=?", nil, e.w.id, resultCandidate); err != nil {
			return e.stats, err
		}
	}
	// Keep the WAL small and checkpoints recent without syncing two
	// transactions for every image. No transaction is held while throttling.
	commitAt := time.Now()
	batch := 0
	flush := func() error {
		if batch == 0 {
			return nil
		}
		batch = 0
		commitAt = time.Now()
		return e.data.query("COMMIT", nil)
	}
	defer flush()
	for _, item := range files {
		if e.spec.aiEnabled() && batch != 0 && !time.Now().Before(e.nextProbe) {
			if err = flush(); err != nil {
				return e.stats, err
			}
		}
		if err := e.awaitAI(); err != nil {
			return e.stats, err
		}
		start := time.Now()
		r := jobRecord{Rules: e.rules, Source: jobFile{Path: item.path}}
		old := e.stats.Skipped
		err = item.err
		if vaultHidden(item.path) {
			continue
		}
		if err == nil {
			err = e.inspect(item.path, &r)
		}
		if vaultHidden(item.path) || sensitivePending(r.Digest) {
			e.stats.Scanned++
			e.stats.Rejected++
			continue
		}
		if err == nil && (r.Reason == resultCandidate || r.Reason == resultReview) {
			e.vetoPick(&r)
			if e.spec.QuickPick == quickShoot && r.Reason == resultCandidate {
				if reason := shootingIssue(r); reason != "" {
					r.Reason, r.Error = resultReject, reason
				}
			}
		}
		if err == nil && r.Reason == resultCandidate && !best {
			err = e.publish(&r)
		}
		if err == nil && e.stats.Skipped != old && e.spec.Auto && !best && !e.spec.Virtual {
			// Watch events may be caused by our own writes. A no-op pass
			// should not persist a second report for every unchanged image.
			e.stats.Scanned++
			e.pulse()
			continue
		}
		if batch == 0 {
			if sqlErr := e.data.query("BEGIN", nil); sqlErr != nil {
				return e.stats, sqlErr
			}
		}
		batch++
		if err = e.record(r, err); err != nil {
			return e.stats, err
		}
		if batch >= 128 || time.Since(commitAt) >= 300*time.Millisecond || e.w.limit.Load() != 0 || e.spec.aiEnabled() && e.stats.Skipped == old {
			if err = flush(); err != nil {
				return e.stats, err
			}
		}
		e.stats.Scanned++
		e.pulse()
		if e.stats.Skipped == old {
			if err = e.throttle(start, r.Source.Size); err != nil {
				return e.stats, err
			}
		}
	}
	if err = flush(); err != nil {
		return e.stats, err
	}
	if e.ai != nil {
		e.ai.close()
		e.ai = nil
	}
	if e.spec.pickRanked() {
		err = e.selectAI()
	} else if best {
		err = e.selectBest()
	}
	return e.stats, err
}

// A score-ordered pass keeps the highest-rated member of a near-duplicate
// group. Keep compact representatives, not thumbnails, in memory.
func (e *jobEngine) selectBest() error {
	var keys []string
	err := e.data.query("SELECT path FROM reports WHERE job=? AND reason IN (?, ?, ?) ORDER BY score DESC,path", func(p string) { keys = append(keys, p) }, e.w.id, resultCandidate, resultCopy, resultReview)
	if err != nil {
		return err
	}
	e.stats.Total += len(keys)
	type rep struct {
		path string
		row  *catalogRow
	}
	bands := map[uint32][]rep{}
	exact := map[string]string{}
	for _, path := range keys {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		start := time.Now()
		r, err := lookupDecision(e.data, e.w.id, "", path)
		if err != nil {
			return err
		}
		row := &catalogRow{Vector: r.Vector, DHash: r.DHash, CatalogItem: CatalogItem{Width: r.Width, Height: r.Height}}
		same := exact[r.Digest]
		for i := 0; i < 4 && same == ""; i++ {
			key := uint32(i)<<16 | uint32(uint16(r.DHash>>(16*i)))
			for _, a := range bands[key] {
				if bits.OnesCount64(a.row.DHash^r.DHash) <= 7 && catDistance(a.row, row) < .075 {
					same = a.path
					break
				}
			}
		}
		if same == "" {
			exact[r.Digest] = r.Source.Path
			for i := 0; i < 4; i++ {
				key := uint32(i)<<16 | uint32(uint16(r.DHash>>(16*i)))
				if len(bands[key]) < 192 {
					bands[key] = append(bands[key], rep{r.Source.Path, row})
				}
			}
		}
		if r.Reason == resultCandidate {
			if same != "" {
				r.Reason = resultWeak
				r.Similar = same
			} else {
				err = e.publish(&r)
			}
			if err = e.record(r, err); err != nil {
				return err
			}
		}
		e.stats.Scanned++
		e.pulse()
		if err = e.throttle(start, 0); err != nil {
			return err
		}
	}
	return nil
}
func managedJob(ctx context.Context, w *jobWork, base string, s jobSpec, screens []renderSize, excluded []string) (jobStats, error) {
	if err := s.validate(); err != nil {
		return jobStats{}, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return jobStats{}, err
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	d, err := openJobData(base)
	if err != nil {
		return jobStats{}, err
	}
	defer d.close()
	if s.ScreenW > 0 {
		screens = []renderSize{{s.ScreenW, s.ScreenH}}
	}
	e := jobEngine{w: w, data: d, ctx: ctx, spec: s, screens: screens, rules: jobRulesKey(s, screens), excluded: map[string]bool{}, index: curationIndex{pending: map[int64][]string{}, seen: map[string]string{}}}
	for _, v := range excluded {
		e.excluded[catKey(v)] = true
	}
	stats, err := e.run()
	if err == nil && s.Pipeline != nil {
		w.published, err = pipelineOutputs(ctx, d, w.id, s)
	} else if err == nil && s.Virtual && stats.Review > 0 {
		w.virtual, err = virtualPickPaths(ctx, d, w.id)
	}
	return stats, err
}
