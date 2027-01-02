package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const reviewPageSize = 16

func pickReviewable(j *diskJob) bool {
	return j != nil && !j.Finished.IsZero() && (j.State == jobDone || j.State == jobFailed) && j.Spec.Kind == jobCuration && j.Spec.Quality.Review && j.Spec.Approval == ""
}
func decisionMutable(r jobRecord) bool {
	return r.Digest != "" && r.Width > 0 && (r.Reason == resultReview || r.Reason == resultReject || r.Reason == resultWeak) && pipelineVisible(r)
}

// Apply the entire visible selection or nothing. The review verdict belongs
// only to this report, never to the reusable machine decision.
func reviewDecide(j *diskJob, rows []jobRecord, verdict string, learn bool) error {
	if !pickReviewable(j) || busyApproval(j.ID) || jobs.maintenance != nil || privateMode() || vaultLocked() || len(rows) == 0 || len(rows) > reviewPageSize {
		return errors.New("请选择已完成且未在发布的任务")
	}
	if verdict != "保留" && verdict != "淘汰" && verdict != "待定" {
		return errors.New("请选择审核结论")
	}
	d, e := openJobData(jobs.base)
	if e != nil {
		return e
	}
	defer d.close()
	if e = d.walk("BEGIN IMMEDIATE", nil); e != nil {
		return e
	}
	defer d.walk("ROLLBACK", nil)
	stats := j.Stats
	votes := map[string]tasteVote{}
	for _, old := range rows {
		r, e := lookupDecision(d, j.ID, "", old.Source.Path)
		if e != nil {
			return e
		}
		if !decisionMutable(r) || r.Source != old.Source || r.Digest != old.Digest || r.Reason != old.Reason || r.Verdict != old.Verdict || pathIndex(prefs.Excluded, r.Source.Path) >= 0 {
			return errors.New("记录已变化或受保护，请刷新")
		}
		if st, e := jobFileInfo(r.Source.Path); e != nil || st != r.Source {
			return errors.New("原图已变化，请重新甄选")
		}
		if verdict == "保留" && skipRecommendation(r.Digest) {
			return errors.New("请先解除推荐屏蔽或低评分限制")
		}
		before := r.Reason == resultReview
		r.Verdict = verdict
		r.Reason = resultReview
		if verdict == "淘汰" {
			r.Reason = resultReject
		}
		if !before && r.Reason == resultReview {
			stats.Review++
			stats.Rejected = max(0, stats.Rejected-1)
		}
		if before && r.Reason != resultReview {
			stats.Review = max(0, stats.Review-1)
			stats.Rejected++
		}
		if e = writeJobRecord(d, j.ID, r, false); e != nil {
			return e
		}
		if learn && verdict != "待定" && r.AI != nil && !feedbackInvalidSample(r.Digest) {
			level := 2
			if verdict == "淘汰" {
				level = -2
			}
			votes[r.Digest] = tasteVote{Digest: r.Digest, Level: level, Portrait: portraitTag(r.AI.Tags)}
		}
	}
	before := j.Stats
	j.Stats = stats
	if e = jobs.save(); e != nil {
		j.Stats = before
		return e
	}
	if e = d.walk("COMMIT", nil); e != nil {
		j.Stats = before
		return errors.Join(e, jobs.save())
	}
	if len(votes) > 0 {
		f := tasteCurrent()
		f.Feedback = slices.DeleteFunc(slices.Clone(f.Feedback), func(v tasteVote) bool { _, ok := votes[v.Digest]; return ok && v.Aspect == 0 })
		for _, r := range rows {
			if v, ok := votes[r.Digest]; ok {
				f.Feedback = append(f.Feedback, v)
				delete(votes, r.Digest)
			}
		}
		if len(f.Feedback) > 96 {
			f.Feedback = f.Feedback[len(f.Feedback)-96:]
		}
		if e = tasteStore(f); e != nil {
			return errors.New("审核已保存，学习失败。请检查 AI 索引")
		}
	}
	return nil
}

func (u *pickForm) setupReview() {
	u.list = formCombo(u.h, 216, 20, 393, nil, pfList)
	u.filter = formCombo(u.h, 620, 20, 168, []string{"待复核", "未入选", "同系列次选", "已发布", "全部"}, pfFilter)
	u.button(pfReload, "刷新", 801, 14, 115, 38)
	u.rows = formControl(u.h, "LISTBOX", "", 0xa10101, 611, 75, 304, 177, pfRows)
	u.button(pfPrev, "‹", 611, 258, 50, 30)
	u.button(pfNext, "›", 866, 258, 49, 30)
	u.button(pfPreview, "原图 · J 看脸", 22, 463, 159, 38)
	u.button(pfCompare, "同系列并排", 193, 463, 154, 38)
	u.batch = u.check("应用到本页", 371, 469, 127, 0)
	u.learn = u.check("学习我的选择", 603, 469, 205, 0)
	u.button(pfKeep, "保留", 22, 554, 124, 38)
	u.button(pfReject, "淘汰", 157, 554, 124, 38)
	u.button(pfHold, "待定", 292, 554, 124, 38)
	u.button(pfApply, "发布保留", 440, 554, 156, 38)
	u.button(pfExport, "导出完整报告", 606, 554, 184, 38)
	u.notice = "保留与淘汰只更新报告。发布时再次确认目标，待定项不会自动发布。"
	u.loadReviewJobs()
}
func (u *pickForm) job() *diskJob {
	i := selected(u.list)
	if i >= len(u.ids) {
		return nil
	}
	return jobs.find(u.ids[i])
}
func (u *pickForm) loadReviewJobs() {
	prior := jobView.key
	if j := u.job(); j != nil {
		prior = j.ID
	}
	var choices []string
	u.ids = nil
	for i := len(jobs.List) - 1; i >= 0; i-- {
		j := &jobs.List[i]
		if !pickReviewable(j) {
			continue
		}
		u.ids = append(u.ids, j.ID)
		choices = append(choices, fmt.Sprintf("%s   %s · %d 待审", j.Created.Format("01-02 15:04"), j.Spec.title(), j.Stats.Review))
	}
	setRawChoices(u.list, choices)
	setSelection(u.list, max(0, slices.Index(u.ids, prior)))
	u.page = 0
	if e := u.loadReview(0); e != nil {
		u.notice = e.Error()
	}
}
func (u *pickForm) loadReview(pos int) error {
	u.data = nil
	u.total = 0
	defer func() {
		var names []string
		for _, r := range u.data {
			label := r.Verdict
			if label == "" {
				label = r.Reason
			}
			names = append(names, fmt.Sprintf(" %d  ·  %s   %s", r.score(), label, filepath.Base(r.Source.Path)))
		}
		jobListSet(u.rows, names, max(0, min(pos, len(names)-1)))
		setTick(u.batch, false)
		u.syncReview("")
	}()
	j := u.job()
	if !pickReviewable(j) {
		u.notice = "请先运行一条待审甄选规则，完成后点击刷新。"
		return nil
	}
	d, e := openJobData(jobs.base)
	if e != nil {
		return e
	}
	defer d.close()
	where := " WHERE job=?"
	args := []string{j.ID}
	n := selected(u.filter)
	if n < 4 {
		where += " AND reason=?"
		args = append(args, []string{resultReview, resultReject, resultWeak, resultAccepted}[n])
	}
	if e = d.query("SELECT COUNT(*) FROM reports"+where, func(s string) { u.total, _ = strconv.Atoi(s) }, args...); e != nil {
		return e
	}
	u.page = max(0, min(u.page, (u.total-1)/reviewPageSize))
	return d.query("SELECT record FROM reports"+where+" ORDER BY score DESC,path LIMIT ? OFFSET ?", func(raw string) {
		var r jobRecord
		if json.Unmarshal([]byte(raw), &r) == nil && pipelineVisible(r) {
			u.data = append(u.data, r)
		}
	}, append(args, strconv.Itoa(reviewPageSize), strconv.Itoa(u.page*reviewPageSize))...)
}
func (u *pickForm) entry() *jobRecord {
	i := jobSelection(u.rows)
	if i < 0 || i >= len(u.data) || !pipelineVisible(u.data[i]) {
		return nil
	}
	return &u.data[i]
}
func (u *pickForm) syncReview(peer string) {
	u.compare = peer
	var photos []string
	r := u.entry()
	if r != nil {
		photos = append(photos, r.Source.Path)
	}
	if peer != "" {
		photos = append(photos, peer)
	}
	mutable := r != nil && decisionMutable(*r)
	for id, on := range map[uintptr]bool{pfPreview: r != nil, pfCompare: r != nil, pfPrev: u.page > 0, pfNext: (u.page+1)*reviewPageSize < u.total, pfKeep: mutable, pfReject: mutable, pfHold: mutable, pfApply: u.job() != nil, pfExport: u.job() != nil} {
		flag := uintptr(0)
		if on {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], flag)
	}
	u.preview(photos...)
}
func (u *pickForm) compareReview(r *jobRecord) error {
	if u.compare != "" {
		u.syncReview("")
		return nil
	}
	d, e := openJobData(jobs.base)
	if e != nil {
		return e
	}
	defer d.close()
	j := u.job()
	if j == nil {
		return errors.New("请刷新报告")
	}
	if r.Similar != "" {
		other, e := lookupDecision(d, j.ID, "", r.Similar)
		if e == nil && pipelineVisible(other) && other.Source.Path != "" {
			u.syncReview(other.Source.Path)
			return nil
		}
	}
	for i := range u.data {
		v := &u.data[i]
		if v != r && pipelineVisible(*v) && (v.Similar == r.Source.Path || seriesKey(r.Source.Path) != "" && seriesKey(r.Source.Path) == seriesKey(v.Source.Path)) {
			u.syncReview(v.Source.Path)
			return nil
		}
	}
	return errors.New("本页未找到同系列照片，可切换至同系列次选对比优选图。")
}
func (u *pickForm) reviewAction(id uintptr) error {
	j, r := u.job(), u.entry()
	switch id {
	case pfReload:
		u.loadReviewJobs()
	case pfFilter, pfList:
		u.page = 0
		return u.loadReview(0)
	case pfPrev:
		u.page--
		return u.loadReview(0)
	case pfNext:
		u.page++
		return u.loadReview(0)
	case pfRows:
		u.syncReview("")
	case pfPreview:
		if r != nil {
			return pageSequence(len(u.data), jobSelection(u.rows), func(i int) string {
				if pipelineVisible(u.data[i]) {
					return u.data[i].Source.Path
				}
				return ""
			}).open(catFullScreen(), nil)
		}
	case pfCompare:
		if r != nil {
			return u.compareReview(r)
		}
	case pfKeep, pfHold, pfReject:
		if r == nil {
			return nil
		}
		action := map[uintptr]string{pfKeep: "保留", pfHold: "待定", pfReject: "淘汰"}[id]
		rows := []jobRecord{*r}
		pos := jobSelection(u.rows)
		if action != "淘汰" && selected(u.filter) == 0 {
			pos++
		}
		if ticked(u.batch) {
			rows = u.data
			if !albumConfirm(u.h, fmt.Sprintf("将本页 %d 张全部标记为%s？", len(rows), action)) || reviewForm != u {
				return nil
			}
			j = u.job()
			pos = 0
		}
		e := reviewDecide(j, rows, action, ticked(u.learn))
		u.notice = fmt.Sprintf("已标记 %d 张为%s。原图未改动。", len(rows), action)
		return errors.Join(e, u.loadReview(pos))
	case pfApply:
		if j == nil {
			return nil
		}
		key := j.ID
		if !albumConfirm(u.h, publishPrompt(j, false, true)) || reviewForm != u {
			return nil
		}
		if e := queueApproval(jobs.find(key), "", true); e != nil {
			return e
		}
		u.notice = "发布任务已加入队列，完成后可刷新查看。"
	case pfExport:
		if j != nil && albumConfirm(u.h, "完整报告含本机图片路径、分数与结论。确认导出未加密的本机 JSON 文件？") && reviewForm == u {
			return exportJobFrom(u.h, j)
		}
	}
	return nil
}
func (u *pickForm) paintReview(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{22, 74, 593, 449}), white, studioLine, 16)
	label(dc, grid.area(rect{663, 258, 862, 288}), fmt.Sprintf("%d / %d   ·   共 %d 张", u.page+1, max(1, (u.total+reviewPageSize-1)/reviewPageSize), u.total), smallFont, muted, 1)
	r := u.entry()
	if r == nil {
		label(dc, grid.area(rect{37, 230, 579, 274}), "当前筛选没有图片", boldFont, muted, 1)
		return
	}
	left := grid.area(rect{31, 83, 584, 410})
	if u.compare != "" && !vaultHidden(u.compare) && privacyLocalPath(u.compare) {
		left.Right = grid.x(304)
		u.picture(dc, u.compare, grid.area(rect{311, 83, 584, 410}))
	}
	u.picture(dc, r.Source.Path, left)
	label(dc, grid.area(rect{35, 412, 578, 445}), fmt.Sprintf("%s   ·   %d × %d", filepath.Base(r.Source.Path), r.Width, r.Height), font, ink, 0x8000)
	label(dc, grid.area(rect{612, 299, 920, 333}), fmt.Sprintf("%s  ·  %d 分    %s", r.Reason, r.score(), r.Verdict), boldFont, teal, 0x8000)
	var reasons []string
	if r.ReviewHint != "" {
		reasons = append(reasons, r.ReviewHint)
	}
	if r.Error != "" {
		reasons = append(reasons, r.Error)
	}
	if a := r.Assessment; a != nil {
		reasons = append(reasons, fmt.Sprintf("喜好 %d · 技术 %d · 适配 %d", a.Personal, a.Technical, a.Fit))
		if a.HasPortrait {
			reasons = append(reasons, fmt.Sprintf("人像风格 %d", a.Portrait))
		}
		reasons = append(reasons, a.Reason)
	}
	if r.AI != nil {
		reasons = append(reasons, strings.Join(r.AI.Tags, " · "))
	}
	if r.Quality.Notes != "" {
		reasons = append(reasons, r.Quality.Notes)
	}
	studioWrap(dc, grid.area(rect{611, 335, 914, 458}), strings.Join(reasons, "\r\n"), muted)
}
