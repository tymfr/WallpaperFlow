package desktop

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

type result105 struct {
	label, info string
	refs        []galleryRef95
}
type report105 struct {
	title, summary, hint, person string
	input                        bool
	groups                       []result105
	actions                      []string
	handle                       func(int, result105, string) error
}

const reportClass105 = "WFStudioReport105"

var reportRegistered105 bool
var reportUI105 struct {
	h, group, detail, entry, status uintptr
	report105
}

func showReport105(r report105) error {
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	if len(r.groups) == 0 {
		return noResults95()
	}
	if !reportRegistered105 {
		if err := register(reportClass105, reportProc105, whiteBrush); err != nil {
			return err
		}
		reportRegistered105 = true
	}
	u := &reportUI105
	if u.h != 0 {
		user.NewProc("DestroyWindow").Call(u.h)
	}
	h, e := centered(reportClass105, "拾景   ·   "+r.title, 786, 508, 0x02ca0000)
	if e != nil {
		return e
	}
	u.h = h
	u.report105 = r
	setWindowIcons(h)
	themeFrame(h)
	albumText(h, r.title, 20, 17, 740, true)
	albumText(h, r.summary, 20, 54, 745, false)
	names := make([]string, len(r.groups))
	for i, g := range r.groups {
		names[i] = g.label
	}
	u.group = formCombo(h, 20, 90, 742, names, 10)
	setSelection(u.group, 0)
	u.detail = formControl(h, "EDIT", "", 0x10200844, 22, 137, 738, 159, 0)
	albumText(h, r.hint, 22, 305, 735, false)
	u.entry = formControl(h, "EDIT", "", 0x10800080, 20, 338, 393, 32, 0)
	if !r.input {
		user.NewProc("ShowWindow").Call(u.entry, 0)
	}
	send(u.entry, 0xc5, 90, 0)
	albumButton(h, 11, iqText("浏览本组", "Browse"), 426, 336, 160)
	albumButton(h, 2, tr("关闭"), 600, 336, 162)
	for i, t := range r.actions {
		albumButton(h, uintptr(20+i), t, 20+int32(i)*149, 390, 140)
	}
	u.status = albumText(h, "", 20, 451, 744, false)
	updateReport105()
	displayForm(h)
	return nil
}
func closeReport105() {
	if h := reportUI105.h; h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func updateReport105() {
	u := &reportUI105
	i := selected(u.group)
	if i >= 0 && i < len(u.groups) {
		setText(u.detail, strings.ReplaceAll(u.groups[i].info, "\n", "\r\n"))
		setText(u.status, fmt.Sprintf("%d / %d", i+1, len(u.groups)))
	}
}
func paths105(g result105) ([]string, error) {
	u := &reportUI105
	if privateMode() || !vaultGalleryAllowed() {
		return nil, errPrivateData
	}
	var names map[string]bool
	if u.person != "" {
		names = map[string]bool{}
		for _, p := range confirmedPaths95(u.person) {
			names[p] = true
		}
	}
	var paths []string
	for _, ref := range g.refs {
		r, ok := scoreRow(ref.path)
		if !ok || r.Broken || r.Digest != ref.digest || vaultHidden(ref.path) || sensitivePending(ref.digest) || names != nil && !names[ref.path] {
			return nil, errLocalOnly
		}
		paths = append(paths, r.Path)
	}
	return paths, nil
}
func reportAction105(id uintptr) error {
	u := &reportUI105
	if id == 2 || privateMode() || !vaultGalleryAllowed() || u.person != "" && !peopleAccess95() {
		closeReport105()
		return nil
	}
	i := selected(u.group)
	if i < 0 || i >= len(u.groups) {
		return nil
	}
	g := u.groups[i]
	switch {
	case id == 10:
		updateReport105()
	case id == 11:
		paths, e := paths105(g)
		if e != nil {
			return e
		}
		return openGalleryPaths95(g.label, paths)
	case id >= 20 && id < 20+uintptr(len(u.actions)):
		return u.handle(int(id-20), g, strings.TrimSpace(editText(u.entry)))
	}
	return nil
}
func reportProc105(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x2b:
		return drawControl(l)
	case 0x135, 0x138:
		return formBackground(w)
	case wmCommand:
		if w>>16 <= 1 && w&0xffff != 0 {
			if e := reportAction105(w & 0xffff); e != nil && h == reportUI105.h {
				setText(reportUI105.status, e.Error())
			}
		}
	case wmClose:
		user.NewProc("DestroyWindow").Call(h)
	case wmDestroy:
		reportUI105.h = 0
		reportUI105.report105 = report105{}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}

type shoot105 struct {
	title  string
	sample catalogRow
	refs   []galleryRef95
}

func seriesGroups105(rows []catalogRow, person string) []result105 {
	groups := map[string][]*shoot105{}
	var order []*shoot105
	slices.SortFunc(rows, func(a, b catalogRow) int { return cmp.Compare(a.Path, b.Path) })
	ranks := map[string]int{}
	for _, r := range rows {
		if r.Digest == "" || r.Broken {
			continue
		}
		day := ""
		if len(r.Captured) >= 10 {
			day = r.Captured[:10]
		}
		dir := filepath.Dir(r.Path)
		key := catKey(dir) + "|" + day + "|" + r.Camera
		name := filepath.Base(dir) + "  " + day
		if person == "" {
			for _, m := range facesByPath105[catKey(r.Path)] {
				if peopleAccess95() && m.Digest == r.Digest {
					key += "|" + m.Name
					break
				}
			}
		}
		candidates := groups[key]
		var cluster *shoot105
		best := .23
		for _, s := range candidates[max(0, len(candidates)-32):] {
			distance := catDistance(&s.sample, &r)
			if r.SimilarTo != "" && r.SimilarTo == s.sample.SimilarTo {
				distance = 0
			}
			if r.Category == s.sample.Category && r.Category != "" {
				distance *= .87
			}
			for _, t := range r.AutoTags {
				if slices.Contains(s.sample.AutoTags, t) {
					distance *= .9
					break
				}
			}
			if distance <= best {
				best = distance
				cluster = s
			}
		}
		if cluster == nil {
			cluster = &shoot105{title: name, sample: r}
			groups[key] = append(candidates, cluster)
			order = append(order, cluster)
		}
		cluster.refs = append(cluster.refs, galleryRef95{r.Path, r.Digest})
		n := rowScore(&r).effective()
		if n < 0 {
			n = r.Quality
		}
		ranks[r.Path] = n
	}
	var out []result105
	for _, s := range order {
		if len(s.refs) < 2 {
			continue
		}
		slices.SortStableFunc(s.refs, func(a, b galleryRef95) int { return cmp.Compare(ranks[b.path], ranks[a.path]) })
		g := result105{label: fmt.Sprintf("%s   ·   %d   /   %s", s.title, len(s.refs), filepath.Base(s.refs[0].path)), refs: s.refs}
		for j, ref := range s.refs[:min(10, len(s.refs))] {
			g.info += fmt.Sprintf("%02d      %3d       %s\n", j+1, ranks[ref.path], filepath.Base(ref.path))
		}
		out = append(out, g)
	}
	slices.SortStableFunc(out, func(a, b result105) int { return len(b.refs) - len(a.refs) })
	return out
}
func visibleRows105() []catalogRow {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []catalogRow
	for _, key := range c.paths {
		if r := c.rows[key]; r != nil && !r.Broken && r.Digest != "" && !vaultHidden(r.Path) && !sensitivePending(r.Digest) {
			out = append(out, *r)
		}
	}
	return out
}
func openSeries105(name string) error {
	rows := visibleRows105()
	if name != "" {
		ok := map[string]bool{}
		for _, p := range confirmedPaths95(name) {
			ok[p] = true
		}
		rows = slices.DeleteFunc(rows, func(v catalogRow) bool { return !ok[v.Path] })
	}
	groups := seriesGroups105(rows, name)
	return showReport105(report105{input: true, title: iqText("摄影系列", "Photo series"), person: name, groups: groups, summary: iqText("按目录、日期、机身与视觉相似度分组。首张为推荐封面，按我评、AI 或画质排序。", "Grouped by folder, day, camera and visual similarity. Highest score first."), hint: iqText("可填相册名称。跨组调整请使用图库多选后新建或编辑相册。", "Optional album name. Use gallery selection to combine or split groups."), actions: []string{iqText("前三", "Top 3"), iqText("前五", "Top 5"), iqText("前十", "Top 10"), iqText("保存选集", "Save album"), iqText("整组轮换", "Rotate group")}, handle: seriesAction105})
}
func seriesAction105(action int, g result105, name string) error {
	paths, e := paths105(g)
	if e != nil {
		return e
	}
	if action < 3 {
		seen := map[string]bool{}
		var top []string
		for _, r := range g.refs {
			if !seen[r.digest] {
				seen[r.digest] = true
				top = append(top, r.path)
			}
		}
		return openGalleryPaths95(g.label, top[:min(len(top), []int{3, 5, 10}[action])])
	}
	if name == "" {
		return fmt.Errorf("%s", iqText("请先填写相册名称", "Enter an album name"))
	}
	h := reportUI105.h
	if !albumConfirm(h, fmt.Sprintf(iqText("保存 %d 张固定路径到「%s」？整组轮换会同时切换桌面来源。", "Save %d paths to %s? Rotate group also changes the source."), len(paths), name)) || h != reportUI105.h {
		return nil
	}
	paths, e = paths105(g)
	if e != nil {
		return e
	}
	if e = aiSaveAlbum(name, paths, action == 4); e == nil {
		setText(reportUI105.status, iqText("已保存", "Saved"))
	}
	return e
}
