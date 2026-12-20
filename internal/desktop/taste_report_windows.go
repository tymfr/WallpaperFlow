package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const (
	reportClass    = "WallpaperFlowTasteReport"
	reportOverview = 13810 + iota
	reportHistory
	reportLess
	reportMore
	reportDefault
	reportPick
	reportReview
	reportTrain
	reportForget
)

type tasteSnapshot struct {
	Day         string
	Like, Avoid []string
	Rated, High int
}

func clearRatingsAndTrend() error {
	f := tasteCurrent()
	f.Six = nil
	f.Ratings = nil
	f.Trend = nil
	f.Reasons = nil
	f.Audit = preferenceAudit{}
	profiles := map[string]tasteFile{}
	for name, p := range f.Profiles {
		p.Six = nil
		p.Ratings = nil
		p.Trend = nil
		p.Reasons = nil
		p.Audit = preferenceAudit{}
		profiles[name] = p
	}
	f.Profiles = profiles
	if err := tasteStoreProfile(f, false); err != nil {
		return err
	}
	taste5ClearDisplays()
	return nil
}

func reportTop(weights map[string]int, positive bool, limit int) []string {
	var tags []string
	for tag, weight := range weights {
		if weight != 0 && (weight > 0) == positive && taste4TagFocus(tag) != 0 {
			tags = append(tags, tag)
		}
	}
	slices.SortFunc(tags, func(a, b string) int {
		x, y := weights[a], weights[b]
		if x == y {
			return strings.Compare(a, b)
		}
		if positive {
			return y - x
		}
		return x - y
	})
	return tags[:min(limit, len(tags))]
}
func reportHigh(f tasteFile, axes *taste4Book) (int, map[string]int) {
	counts := map[string]int{}
	n := 0
	for _, r := range f.Ratings {
		if r.Score < 90 || f.Blocked[r.Digest] || f.Removed[r.Digest] || sensitivePending(r.Digest) {
			continue
		}
		n++
		if axes != nil {
			for _, tag := range axes.examples[r.Digest].tags {
				counts[tag]++
			}
		}
	}
	return n, counts
}
func reportDay(f tasteFile, axes *taste4Book, now time.Time) tasteSnapshot {
	weights := map[string]int{}
	if axes != nil {
		for t, w := range axes.weights {
			weights[t] = w
		}
	}
	for t, w := range f.TagBoost {
		weights[t] += w
	}
	n, _ := reportHigh(f, axes)
	return tasteSnapshot{now.Format(time.DateOnly), reportTop(weights, true, 3), reportTop(weights, false, 3), len(f.Ratings), n}
}
func reportRecord(f tasteFile, axes *taste4Book, now time.Time) []tasteSnapshot {
	if axes == nil || len(axes.examples)+len(f.Ratings)+len(f.TagBoost) == 0 {
		return nil
	}
	snap := reportDay(f, axes, now)
	first := now.AddDate(0, 0, -29).Format(time.DateOnly)
	out := []tasteSnapshot{snap}
	for _, d := range f.Trend {
		if d.Day >= first && d.Day < snap.Day && len(out) < 30 {
			out = append(out, d)
		}
	}
	return out
}

type reportUI struct {
	h, selector uintptr
	history     bool
	controls    map[uintptr]uintptr
	tags        []string
	weights     map[string]int
	dimensions  []taste4Dimension
	high        int
	common      map[string]int
	notice      string
}

var report *reportUI
var reportRegistered bool

func init() {
	for zh, en := range map[string]string{
		"审美报告":        "Taste report",
		"审美训练营":       "Training",
		"拾景 · 我的审美报告": "WallpaperFlow · Taste report",
		"偏好雷达":        "Profile",
		"近 30 天":      "30 days",
		"训练营":         "Train",
		"样本与评测":       "Evaluation",
		"减少 −2":       "Less −2",
		"取消手调":        "Reset",
		"增加 +2":       "More +2",
		"清空趋势":        "Clear trends",
		"清空本机审美趋势？保留评分、训练和评测。": "Clear local trends? Ratings, training and evaluations stay.",
		"偏好已更新，个人评分始终优先。":      "Personal preferences updated. Your scores take priority.",
		"偏好较强":   "Positive",
		"偏好较弱":   "Negative",
		"暂无有效样本": "No samples yet",
		"我的审美报告": "Taste report",
		"评分 %d 张   ·   90 分以上 %d 张":      "%d ratings   ·   %d at 90+",
		"各维度学习样本数 · 相对刻度":                "Training examples by dimension · relative scale",
		"正负数为累计权重，未授权或无样本的维度不计入。":        "Net weights from available, authorized samples.",
		"手调 %+d  ·  合计 %+d":              "Manual %+d  ·  Net %+d",
		"高分共性":                           "Top traits",
		"手调范围 −10 至 +10，取消手调只移除手动加减的权重。": "Range −10 to +10. Reset removes only the manual adjustment.",
		"盲测一致":     "Blind agreement",
		"前 100 喜欢": "Liked in top 100",
		"近似重复":     "Near duplicates",
		"负反馈复现":    "Negative repeats",
		"日期":       "Date",
		"总评分数":     "Rated",
		"高分数":      "90+",
		"从本版首次学习开始记录，尚无趋势。":                 "Trends begin after your first feedback in this version.",
		"近 30 天选取最多 7 个有记录的日期。评测仅使用本机实际作答。": "Up to 7 days shown from the last 30. Evaluation uses local answers only.",
	} {
		english[zh] = en
	}
}

func reportWindow() uintptr {
	if report == nil {
		return 0
	}
	return report.h
}
func closeReport() {
	if report != nil {
		user.NewProc("DestroyWindow").Call(report.h)
	}
}
func openReport() error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if report == nil {
		if !reportRegistered {
			if err := register(reportClass, reportProc, whiteBrush); err != nil {
				return err
			}
			reportRegistered = true
		}
		h, err := centered(reportClass, tr("拾景 · 我的审美报告"), 908, 590, 0x02c80000)
		if err != nil {
			return err
		}
		setupReport(h)
	}
	report.sync()
	displayForm(report.h)
	return nil
}
func setupReport(h uintptr) {
	u := &reportUI{h: h, controls: map[uintptr]uintptr{}}
	report = u
	setWindowIcons(h)
	button := func(id uintptr, title string, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(title), 0x1000b, x, y, w, 35, id)
	}
	button(reportOverview, "偏好雷达", 406, 18, 106)
	button(reportHistory, "近 30 天", 522, 18, 106)
	button(reportTrain, "训练营", 638, 18, 102)
	button(reportReview, "样本与评测", 750, 18, 134)
	button(reportLess, "减少 −2", 474, 488, 122)
	button(reportDefault, "取消手调", 606, 488, 122)
	button(reportMore, "增加 +2", 738, 488, 139)
	button(reportForget, "清空趋势", 738, 488, 139)
	for tag := range taste4Terms() {
		u.tags = append(u.tags, tag)
	}
	slices.Sort(u.tags)
	u.selector = formCombo(h, 29, 489, 219, nil, reportPick)
	var names []string
	for _, tag := range u.tags {
		names = append(names, studioTag(tag))
	}
	setRawChoices(u.selector, names)
	setSelection(u.selector, 0)
	u.sync()
}
func (u *reportUI) sync() {
	u.weights = taste4Tags()
	u.dimensions = taste4Summary()
	m := activeTaste.Load()
	var axes *taste4Book
	if m != nil {
		axes = m.axes
	}
	u.high, u.common = reportHigh(tasteCurrent(), axes)
	for _, id := range []uintptr{reportLess, reportDefault, reportMore} {
		deskShow(u.controls[id], !u.history)
	}
	deskShow(u.selector, !u.history)
	deskShow(u.controls[reportForget], u.history)
	user.NewProc("InvalidateRect").Call(u.h, 0, 0)
}
func (u *reportUI) tag() string {
	i := selected(u.selector)
	if i < 0 || i >= len(u.tags) {
		return ""
	}
	return u.tags[i]
}
func (u *reportUI) action(id uintptr) error {
	u.notice = ""
	switch id {
	case 2:
		closeReport()
		return nil
	case reportOverview, reportHistory:
		u.history = id == reportHistory
	case reportTrain:
		return openTaste()
	case reportReview:
		return openTasteLab()
	case reportForget:
		if !albumConfirm(u.h, tr("清空本机审美趋势？保留评分、训练和评测。")) || report != u {
			return nil
		}
		f := tasteCurrent()
		f.Trend = nil
		if err := tasteStoreProfile(f, false); err != nil {
			return err
		}
	case reportPick:
	case reportLess, reportDefault, reportMore:
		tag := u.tag()
		n := tasteCurrent().TagBoost[tag]
		switch id {
		case reportLess:
			n -= 2
		case reportMore:
			n += 2
		default:
			n = 0
		}
		if err := taste4SetTag(tag, min(10, max(-10, n))); err != nil {
			return err
		}
		if c := catalogLive.Load(); c != nil {
			c.revision.Add(1)
		}
		if studio != nil && studio.mode != "" && !studio.editing {
			studio.refreshRatings()
		}
		u.notice = tr("偏好已更新，个人评分始终优先。")
	}
	u.sync()
	return nil
}

func radarPoints(dims []taste4Dimension, radius float64, actual bool) []point {
	maxN := 1
	for _, d := range dims {
		maxN = max(maxN, d.Evidence)
	}
	pts := make([]point, len(dims))
	for i, d := range dims {
		theta := 2*math.Pi*float64(i)/float64(len(dims)) - math.Pi/2
		r := radius
		if actual {
			r *= float64(d.Evidence) / float64(maxN)
		}
		pts[i] = point{226 + int32(math.Round(math.Cos(theta)*r)), 283 + int32(math.Round(math.Sin(theta)*r))}
	}
	return pts
}
func reportShape(dc uintptr, p []point, color uintptr, fill bool) {
	if len(p) < 2 {
		return
	}
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, 1, rgb(color))
	brush, _, _ := gdi.NewProc("GetStockObject").Call(5)
	if fill {
		brush, _, _ = gdi.NewProc("CreateSolidBrush").Call(rgb(pale))
	}
	oldPen, _, _ := gdi.NewProc("SelectObject").Call(dc, pen)
	oldBrush, _, _ := gdi.NewProc("SelectObject").Call(dc, brush)
	gdi.NewProc("Polygon").Call(dc, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)))
	gdi.NewProc("SelectObject").Call(dc, oldPen)
	gdi.NewProc("SelectObject").Call(dc, oldBrush)
	gdi.NewProc("DeleteObject").Call(pen)
	if fill {
		gdi.NewProc("DeleteObject").Call(brush)
	}
}
func (u *reportUI) radar(dc uintptr) {
	for _, r := range []float64{28, 56, 84, 112} {
		reportShape(dc, radarPoints(u.dimensions, r, false), studioLine, false)
	}
	pts := radarPoints(u.dimensions, 112, true)
	reportShape(dc, pts, teal, true)
	for i, p := range radarPoints(u.dimensions, 159, false) {
		a := u.dimensions[i]
		color := uintptr(muted)
		if a.Evidence > 0 {
			color = ink
			q := pts[i]
			box(dc, rect{q.X - 3, q.Y - 3, q.X + 4, q.Y + 4}, teal, teal, 3)
		}
		label(dc, rect{p.X - 46, p.Y - 11, p.X + 46, p.Y + 11}, fmt.Sprintf("%s %d", tr(a.Name), a.Evidence), smallFont, color, 1|0x8000)
	}
}
func (u *reportUI) top(dc uintptr, x int32, positive bool) {
	title, color := tr("偏好较强"), uintptr(teal)
	if !positive {
		title, color = tr("偏好较弱"), uintptr(0xbe714c)
	}
	label(dc, rect{x, 94, x + 194, 123}, title, boldFont, ink, 0)
	tags := reportTop(u.weights, positive, 10)
	if len(tags) == 0 {
		label(dc, rect{x, 155, x + 192, 185}, tr("暂无有效样本"), smallFont, muted, 0)
	}
	for i, tag := range tags {
		y := int32(131 + i*29)
		label(dc, rect{x, y, x + 132, y + 24}, fmt.Sprintf("%02d   %s", i+1, studioTag(tag)), smallFont, ink, 0x8000)
		label(dc, rect{x + 130, y, x + 181, y + 24}, fmt.Sprintf("%+d", u.weights[tag]), boldFont, color, 2)
	}
}
func (u *reportUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 908, 590}, bg, bg, 0)
	f := tasteCurrent()
	label(dc, rect{25, 10, 399, 42}, tr("我的审美报告"), headingFont, ink, 0)
	label(dc, rect{27, 44, 396, 70}, fmt.Sprintf(tr("评分 %d 张   ·   90 分以上 %d 张"), len(f.Ratings), u.high), smallFont, muted, 0)
	if u.history {
		u.trend(dc, f)
		return
	}
	box(dc, rect{18, 80, 438, 471}, white, studioLine, 16)
	box(dc, rect{448, 80, 888, 471}, white, studioLine, 16)
	label(dc, rect{30, 85, 429, 110}, tr("各维度学习样本数 · 相对刻度"), smallFont, muted, 1)
	u.radar(dc)
	u.top(dc, 470, true)
	u.top(dc, 688, false)
	label(dc, rect{468, 432, 871, 463}, tr("正负数为累计权重，未授权或无样本的维度不计入。"), smallFont, muted, 0|0x8000)
	tag := u.tag()
	label(dc, rect{259, 487, 472, 523}, fmt.Sprintf(tr("手调 %+d  ·  合计 %+d"), f.TagBoost[tag], u.weights[tag]), smallFont, ink, 0)
	text := tr("高分共性") + "    "
	tags := reportTop(u.common, true, 4)
	if len(tags) == 0 {
		text += tr("暂无有效样本")
	}
	for _, k := range tags {
		text += fmt.Sprintf("%s %d/%d    ", studioTag(k), u.common[k], u.high)
	}
	label(dc, rect{28, 532, 886, 558}, text, smallFont, ink, 0x8000)
	note := u.notice
	if note == "" {
		note = tr("手调范围 −10 至 +10，取消手调只移除手动加减的权重。")
	}
	label(dc, rect{28, 558, 886, 583}, note, smallFont, teal, 0x8000)
}
func (u *reportUI) trend(dc uintptr, f tasteFile) {
	now := time.Now()
	d := auditSummary(f, now)
	for i, p := range [][2]string{{"盲测一致", auditRate(d.Correct, d.Decisive)}, {"前 100 喜欢", auditRate(d.Liked, d.Reviewed)}, {"近似重复", auditRate(d.Repeated, d.Recommendations)}, {"负反馈复现", auditRate(d.Reappeared, d.Recommendations)}} {
		x := int32(22 + 218*i)
		box(dc, rect{x, 82, x + 209, 167}, white, studioLine, 12)
		label(dc, rect{x + 15, 90, x + 194, 116}, tr(p[0]), smallFont, muted, 0)
		label(dc, rect{x + 15, 116, x + 194, 158}, p[1], headingFont, teal, 0)
	}
	box(dc, rect{22, 185, 885, 471}, white, studioLine, 14)
	for i, title := range []string{"日期", "总评分数", "高分数", "偏好较强", "偏好较弱"} {
		x := []int32{41, 176, 270, 366, 620}[i]
		label(dc, rect{x, 195, x + 177, 226}, tr(title), boldFont, ink, 0)
	}
	first := now.AddDate(0, 0, -29).Format(time.DateOnly)
	var rows []tasteSnapshot
	for _, day := range f.Trend {
		if day.Day >= first && day.Day <= now.Format(time.DateOnly) {
			rows = append(rows, day)
		}
	}
	if len(rows) == 0 {
		label(dc, rect{46, 287, 860, 345}, tr("从本版首次学习开始记录，尚无趋势。"), font, muted, 1)
	}
	for i := 0; i < min(7, len(rows)); i++ {
		at := i
		if len(rows) > 7 {
			at = i * (len(rows) - 1) / 6
		}
		r := rows[at]
		y := int32(228 + 33*i)
		for j, s := range []string{r.Day, fmt.Sprint(r.Rated), fmt.Sprint(r.High), studioTags(r.Like), studioTags(r.Avoid)} {
			x := []int32{41, 176, 270, 366, 620, 875}
			label(dc, rect{x[j], y, x[j+1] - 6, y + 31}, s, smallFont, ink, 0x8000)
		}
	}
	label(dc, rect{29, 480, 725, 519}, tr("近 30 天选取最多 7 个有记录的日期。评测仅使用本机实际作答。"), smallFont, muted, 0x8000)
	label(dc, rect{29, 537, 874, 575}, u.notice, smallFont, teal, 0)
}
func reportProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := report; u != nil && u.h == h {
		switch msg {
		case wmDestroy:
			report = nil
			return 0
		case 6:
			if w&0xffff != 0 {
				u.sync()
			}
		case 0x2b:
			return reviewButton(l, w == reportOverview && !u.history || w == reportHistory && u.history)
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 {
				if e := u.action(w & 0xffff); e != nil {
					u.notice = e.Error()
					user.NewProc("InvalidateRect").Call(h, 0, 0)
				}
			}
			return 0
		}
	}
	n, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return n
}
