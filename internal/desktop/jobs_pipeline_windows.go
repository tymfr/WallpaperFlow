package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type pickAssessment = taste6Scores
type pickPipeline struct {
	Name, Album, Include, Exclude              string
	Personal, Portrait, Technical, Long, Short int
	Head, Eyes, Watermark                      int
	Review, Rotate                             bool
}
type pickRule struct {
	dailyPickPlan
	Enabled bool
}
type pickOutput struct{ source, path, digest string }

func (s jobSpec) validatePipeline() error {
	p := s.Pipeline
	if s.Kind != jobCuration || s.Approval == "" && s.AI != pickPersonal && s.AI != pickPortrait || !s.Quality.Review || !s.Quality.Best {
		return errors.New("请使用智能甄选规则")
	}
	for _, v := range []string{p.Name, p.Album} {
		if strings.TrimSpace(v) == "" || len([]rune(v)) > 64 || strings.ContainsAny(v, "\r\n\x00") {
			return errors.New("规则、相册名称均需 1 至 64 个字符")
		}
	}
	if min(p.Personal, p.Portrait, p.Technical) < 0 || max(p.Personal, p.Portrait, p.Technical) > 100 || p.Short < 0 || p.Long < p.Short || p.Long > 100000 || min(p.Head, p.Eyes, p.Watermark) < 0 || max(p.Head, p.Eyes, p.Watermark) > 2 {
		return errors.New("请核对分数、尺寸与审核策略")
	}
	if s.Virtual && s.Destination != "" || !s.Virtual && (!filepath.IsAbs(s.Destination) || filepath.Clean(s.Destination) != s.Destination || pathUnder(s.Source, []string{s.Destination})) {
		return errors.New("请选独立输出目录，不能与来源相同或包含来源")
	}
	for _, v := range []string{p.Include, p.Exclude} {
		if len([]rune(v)) > 512 {
			return errors.New("标签条件过长")
		}
	}
	return nil
}
func pipelineLocal(s jobSpec) bool {
	if s.validate() != nil || vaultHidden(s.Source) || !privacyLocalPath(s.Source) {
		return false
	}
	if s.Virtual {
		return true
	}
	d := s.Destination
	if vaultHidden(d) || !privacyLocalPath(d) || filepath.Dir(d) == d || strings.EqualFold(filepath.Base(d), recycleDir) {
		return false
	}
	info, e := os.Lstat(d)
	if os.IsNotExist(e) {
		return filepath.Base(d) == "甄选" && safeFolder(filepath.Dir(d)) == nil
	}
	return e == nil && info.IsDir() && safeFolder(d) == nil
}
func pipelineVisible(r jobRecord) bool {
	if vaultHidden(r.Source.Path) || vaultHidden(r.Target.Path) || sensitivePending(r.Digest) || feedbackHeld(r.Digest) || !privacyLocalPath(r.Source.Path) {
		return false
	}
	if ex := aiExcluded.Load(); ex != nil && (*ex)[catKey(r.Source.Path)] {
		return false
	}
	return r.Target.Path == "" || privacyLocalPath(r.Target.Path)
}
func ruleWords(s string) []string {
	return strings.Fields(strings.NewReplacer("，", " ", ",", " ", "、", " ", ";", " ", "；", " ").Replace(s))
}
func (r *jobRecord) evaluatePipeline(s jobSpec) {
	p, a := s.Pipeline, r.AI
	r.Reason, r.Error, r.ReviewHint = resultCandidate, "", ""
	tags := a.Tags
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		if row := c.rows[catKey(r.Source.Path)]; row != nil && row.Digest == r.Digest {
			tags = styleMerge(tags, row.Tags)
			tags = styleMerge(tags, row.AutoTags)
		}
		c.mu.RUnlock()
	}
	v := a.Parts
	marks := aiMarks{Version: aiVersion, Aesthetic: v[0], Technical: v[1], Fit: v[2], Composition: v[3], Color: v[4], Clean: v[5], HasNima: a.HasNima}
	scores := taste6Score(r.Digest, tags, marks, v[6])
	if portraitTag(tags) && a.Reference > 0 {
		if scores.HasPortrait {
			scores.Portrait = (scores.Portrait + a.Reference - 1) / 2
		} else {
			scores.Portrait = a.Reference - 1
		}
		scores.HasPortrait = true
		scores.reweight()
	}
	r.Assessment = &scores
	a.Score = scores.Total
	reject := func(why string) { r.Reason, r.Error = resultReject, why }
	switch {
	case min(r.Width, r.Height) < p.Short || max(r.Width, r.Height) < p.Long:
		reject("尺寸或比例不符")
	case (s.AI == pickPortrait || p.Portrait > 0) && !portraitTag(tags):
		reject("没有明确的人像标签")
	case scores.Technical < p.Technical:
		reject("技术质量低于门槛")
	case scores.Personal < p.Personal:
		reject("个人审美低于门槛")
	case scores.Total < s.Quality.Minimum:
		reject(pickBelow)
	case scores.HasPortrait && scores.Portrait < p.Portrait:
		reject("人像风格低于门槛")
	}
	if r.Reason == resultReject {
		return
	}
	has := func(t string) bool {
		return slices.ContainsFunc(tags, func(v string) bool { return strings.EqualFold(v, t) })
	}
	for _, t := range ruleWords(p.Include) {
		if !has(t) {
			reject("缺少标签 · " + t)
			return
		}
	}
	for _, t := range ruleWords(p.Exclude) {
		if has(t) {
			reject("命中排除标签 · " + t)
			return
		}
	}
	var hints []string
	risk := func(mode int, evidence bool, label string) {
		if !evidence || mode == 0 {
			return
		}
		if mode == 2 {
			reject(label)
			return
		}
		hints = append(hints, label)
	}
	if p.Portrait > 0 && !scores.HasPortrait {
		hints = append(hints, "人像风格样本不足，需人工判断")
	}
	if portraitTag(tags) {
		risk(p.Head, has("头部贴边，请核对原图"), "头部贴边，需核对完整度")
		risk(p.Eyes, orgEyeIssue(r.Digest, tags) == "疑似闭眼", "上下眼睑开合较小，疑似闭眼")
	}
	risk(p.Watermark, has("水印") || strings.Contains(r.Quality.Notes, "水印"), "标签或边缘纹理提示疑似水印")
	r.ReviewHint = strings.Join(hints, " · ")
}
func (m *jobsState) saveRules(rules []pickRule) error {
	prev := m.Rules
	m.Rules = rules
	if e := m.save(); e != nil {
		m.Rules = prev
		return e
	}
	m.nextRule = time.Time{}
	return nil
}
func (m *jobsState) setRule(index int, p pickRule, now time.Time) error {
	if privateMode() || vaultLocked() || index < -1 || index >= len(m.Rules) {
		return errors.New("规则不可用")
	}
	p.First = now.Format(time.DateOnly)
	if now.Format("15:04") > p.At {
		p.First = now.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	p.Last = ""
	if p.Spec.Pipeline == nil || !p.valid() || !dailyLocal(p.Spec) {
		return errors.New("请核对时间、评分和本机目录")
	}
	rules := slices.Clone(m.Rules)
	for i, r := range rules {
		if i != index && r.Spec.Pipeline != nil && strings.EqualFold(p.Spec.Pipeline.Name, r.Spec.Pipeline.Name) {
			return errors.New("规则名称已存在")
		}
	}
	if index < 0 {
		rules = append(rules, p)
	} else {
		p.Last = rules[index].Last
		rules[index] = p
	}
	return m.saveRules(rules)
}
func (m *jobsState) ruleTick(now time.Time) {
	if !m.live || len(m.Rules) == 0 || privateMode() || vaultLocked() || m.maintenance != nil || productBusy() || now.Before(m.nextRule) {
		return
	}
	m.nextRule = now.Truncate(time.Minute).Add(time.Minute)
	for i := range m.Rules {
		p := &m.Rules[i]
		if !p.Enabled || p.Spec.Pipeline == nil || !p.valid() {
			continue
		}
		day := p.due(now)
		if day == "" {
			continue
		}
		if slices.ContainsFunc(m.List, func(j diskJob) bool {
			return j.Finished.IsZero() && j.Spec.Pipeline != nil && strings.EqualFold(j.Spec.Pipeline.Name, p.Spec.Pipeline.Name)
		}) {
			continue
		}
		if !dailyLocal(p.Spec) {
			m.notice = "甄选规则等待本机目录可用"
			continue
		}
		old := p.Last
		p.Last = day
		if _, e := m.enqueue(p.Spec); e != nil {
			p.Last = old
			m.notice = e.Error()
		}
	}
}

func (s jobSpec) approves(r jobRecord) bool {
	return (!s.OnlyKept || r.Verdict == "保留") && (s.Only != "" || r.Verdict != "待定")
}
func publishPrompt(j *diskJob, one, kept bool) string {
	target := "复制到 " + j.Spec.Destination
	if j.Spec.Virtual {
		target = "加入独立的审核相册"
	}
	if j.Spec.Virtual && j.Spec.Pipeline != nil {
		target = "加入虚拟相册 " + j.Spec.Pipeline.Album
	}
	if j.Spec.Pipeline != nil && j.Spec.Pipeline.Rotate {
		target += "，并设为轮换相册"
	}
	what := "全部待复核照片（不含待定）"
	if j.ID == "" && j.Spec.Pipeline != nil && j.Spec.Pipeline.Review {
		return "所有入选照片须先审核。确认发布保留项时，将" + target + "。是否继续？"
	}
	if j.ID == "" {
		what = "符合自动发布条件的照片"
	}
	if one {
		what = "当前照片"
	} else if kept {
		what = "已标记保留的照片"
	}
	return "确认将" + what + target + "？原图不会移动。"
}
func queueApproval(j *diskJob, only string, kept bool) error {
	if j == nil || j.Finished.IsZero() || j.Spec.Approval != "" || privateMode() || vaultLocked() {
		return errors.New("请选择已完成的任务")
	}
	if busyApproval(j.ID) {
		return errors.New("上次发布尚未结束")
	}
	if kept && j.Stats.Review == 0 {
		return errors.New("暂无待发布的保留项")
	}
	spec := j.Spec
	spec.Daily, spec.Auto, spec.Full = false, false, false
	spec.Retry, spec.Only, spec.Approval, spec.OnlyKept = "", only, j.ID, kept
	if spec.Pipeline == nil {
		spec.Pipeline = &pickPipeline{Name: "审核发布", Album: "审核 · " + j.ID}
		spec.Quality.Best = true
		if spec.Virtual {
			spec.Destination = ""
		}
	}
	if _, e := jobs.enqueue(spec); e != nil {
		return e
	}
	jobs.notice = "已加入发布队列"
	jobs.dispatch()
	return nil
}
func busyApproval(id string) bool {
	return slices.ContainsFunc(jobs.List, func(j diskJob) bool { return j.Spec.Approval == id && j.Finished.IsZero() })
}
func approvePick(j *diskJob, only string) error { return queueApproval(j, only, false) }

// Collect only committed outputs, never a pending, rejected or stale source.
// Store no thumbnails or embeddings in the durable queue.
func pipelineOutputs(ctx context.Context, d *catDatabase, id string, s jobSpec) ([]pickOutput, error) {
	var out []pickOutput
	seen := map[string]bool{}
	var corrupt bool
	e := d.query("SELECT record FROM reports WHERE job=? AND reason IN (?,?,?) ORDER BY score DESC,path", func(raw string) {
		if ctx.Err() != nil {
			return
		}
		var r jobRecord
		if json.Unmarshal([]byte(raw), &r) != nil || r.Digest == "" {
			corrupt = true
			return
		}
		if s.Virtual && r.Reason != resultAccepted {
			return
		}
		if seen[r.Digest] || skipRecommendation(r.Digest) || !pipelineVisible(r) {
			return
		}
		f := r.Target
		if s.Virtual {
			f = r.Source
		}
		if f.Path == "" {
			return
		}
		if info, err := jobFileInfo(f.Path); err != nil || info != f {
			return
		}
		seen[r.Digest] = true
		out = append(out, pickOutput{r.Source.Path, f.Path, r.Digest})
	}, id, resultAccepted, resultCopy, resultDuplicate)
	if corrupt {
		return nil, errors.New("报告损坏，未发布")
	}
	return out, errors.Join(ctx.Err(), e)
}
func publishAlbum(s jobSpec, paths []string) error {
	if len(paths) == 0 || privateMode() || vaultLocked() {
		return errors.New("没有可发布的照片")
	}
	p := s.Pipeline
	if !s.Virtual && !p.Rotate {
		return nil
	}
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	index := slices.IndexFunc(b.Albums, func(a album) bool { return strings.EqualFold(a.Name, p.Album) })
	a := album{Name: p.Album}
	if index >= 0 {
		a = b.Albums[index]
		if a.Query != "" {
			return errors.New("该名称属于智能相册，请改用普通相册名称")
		}
	}
	a.Paths = uniquePaths(append(slices.Clone(a.Paths), paths...))
	if index < 0 || !slices.Equal(a.Paths, b.Albums[index].Paths) {
		if e = b.save(index, a); e != nil {
			return e
		}
	}
	if index < 0 {
		index = len(b.Albums) - 1
	}
	if albumsUI.window != 0 {
		albumsUI.data = b
		refreshAlbumChoices(index)
	}
	if b.Playing == a.Name {
		setPlaybackAlbum(a)
		catalogVersion = 0
		return nil
	}
	if p.Rotate {
		if len(plan.Dirs) > 0 || plan.Paused || !slices.ContainsFunc(paths, func(v string) bool { return pathUnder(v, current.Directories) && allowed(v) }) {
			return errors.New("相册已保存，当前场景或绑定目录不支持轮换")
		}
		b.Playing = a.Name
		if e = atomicJSON(dataPath("albums.json"), b); e != nil {
			return e
		}
		if albumsUI.window != 0 {
			albumsUI.data = b
		}
		return albumPlaylistChanged(a, false)
	}
	return nil
}
func (m *jobsState) finishPipeline(j *diskJob, w *jobWork) {
	if privateMode() || vaultLocked() {
		return
	}
	var paths []string
	for _, v := range w.published {
		if !vaultHidden(v.path) && !vaultHidden(v.source) && !sensitivePending(v.digest) && !skipRecommendation(v.digest) && pathIndex(prefs.Excluded, v.source) < 0 {
			paths = append(paths, v.path)
		}
	}
	if len(paths) == 0 {
		return
	}
	err := publishAlbum(j.Spec, paths)
	if err == nil && j.Spec.Approval != "" {
		err = m.markPublished(j.Spec.Approval, w.published, paths)
	}
	if err != nil {
		m.notice = err.Error()
		j.Stats.Message = m.notice
		j.State = jobFailed
		return
	}
	m.notice = fmt.Sprintf("已入选 %d 张，待审核 %d 张", len(paths), j.Stats.Review)
}
func (m *jobsState) markPublished(id string, items []pickOutput, paths []string) error {
	j := m.find(id)
	if j == nil {
		return errors.New("原报告不可用")
	}
	d, e := openJobData(m.base)
	if e != nil {
		return e
	}
	defer d.close()
	if e = d.walk("BEGIN IMMEDIATE", nil); e != nil {
		return e
	}
	defer d.walk("ROLLBACK", nil)
	keep := map[string]bool{}
	for _, p := range paths {
		keep[p] = true
	}
	n := 0
	for _, v := range items {
		if !keep[v.path] {
			continue
		}
		r, e := lookupDecision(d, id, "", v.source)
		if e != nil {
			return e
		}
		if r.Digest != v.digest || r.Reason != resultReview {
			continue
		}
		r.Reason, r.Verdict = resultAccepted, "已发布"
		if e = writeJobRecord(d, id, r, false); e != nil {
			return e
		}
		n++
	}
	if e = d.walk("COMMIT", nil); e != nil {
		return e
	}
	j.Stats.Review = max(0, j.Stats.Review-n)
	j.Stats.Accepted += n
	return nil
}
