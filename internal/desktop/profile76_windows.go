package desktop

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"photo-rotator/internal/intent"
)

type photoAxes struct {
	quality, taste, fit, study int
	manual                     bool
}

func describeAxes(it CatalogItem, a *aiCard, rating *photoRating) photoAxes {
	p := photoAxes{-1, -1, -1, -1, false}
	if it.Quality > 0 {
		p.quality = it.Quality
	}
	if a != nil {
		p.quality, p.taste, p.fit = a.Technical, a.Preference, a.Fit
		// This is a study suggestion. Never feed it back into ratings or training.
		p.study = (5*a.Composition + 3*a.Color + 2*a.Technical + 5) / 10
		if a.Rated {
			p.taste, p.manual = a.Score, true
		}
	}
	if rating != nil {
		p.taste, p.manual = rating.Score, true
	}
	return p
}
func (p photoAxes) lines() string {
	display := func(v int) string {
		if v < 0 {
			return "—"
		}
		return fmt.Sprint(v)
	}
	taste := iqText("个人喜爱 · 预测", "Preference · estimated")
	if p.manual {
		taste = iqText("个人喜爱 · 我评", "Preference · rated")
	}
	return fmt.Sprintf("%s   %s\n%s   %s\n%s   %s\n%s   %s", iqText("技术质量", "Technical"), display(p.quality), taste, display(p.taste), iqText("桌面适配", "Desktop fit"), display(p.fit), iqText("摄影学习 · 建议", "Study potential"), display(p.study))
}

func photoProfile(it CatalogItem, card *aiCard) string {
	var rating *photoRating
	if src, ok := ratingSource(it.Path); ok {
		if v, rated := personalRating(src.Digest); rated {
			rating = &v
		}
	}
	lines := []string{filepath.Base(it.Path), fmt.Sprintf("%d × %d   %s    %s", it.Width, it.Height, it.Camera, it.Captured), "", describeAxes(it, card, rating).lines()}
	if card != nil {
		lines = append(lines, fmt.Sprintf(iqText("构图 %d   色彩 %d   整洁 %d", "Composition %d   Color %d   Clarity %d"), card.Composition, card.Color, card.Clean))
		lines = append(lines, iqText("学习建议按构图、色彩、技术质量 5∶3∶2 计算。", "Study uses composition, color and technical quality at 5/3/2."))
	}
	if pathIndex(prefs.Excluded, it.Path) >= 0 {
		lines = append(lines, iqText("已从壁纸轮换排除", "Excluded from wallpaper rotation"))
	}
	lines = append(lines, "", iqText("本机分类 · ✓ 人工确认  × 人工移出", "Local categories · ✓ confirmed  × removed"))
	im := intentImage(it)
	for group, set := range intent.Sets[:7] {
		var labels []string
		for _, f := range set {
			title := iqText(f.ZH, f.EN)
			if v, ok := it.FacetEdits[f.ID]; ok {
				if v {
					title = "✓ " + title
				} else {
					title = "× " + title
				}
			} else if !im.Has(f) {
				continue
			}
			labels = append(labels, title)
		}
		if len(labels) > 0 {
			lines = append(lines, iqText(intent.Groups[group], intent.English[group])+"    "+strings.Join(labels, " · "))
		}
	}
	if len(it.Tags) > 0 {
		lines = append(lines, iqText("标签    ", "Tags    ")+strings.Join(it.Tags, " · "))
	}
	lines = append(lines, "", iqText("自动分类与分数为估计，缺失项显示 —。排除壁纸不会扣减个人评分。", "Estimates only. Missing data is shown as —. Exclusion never lowers your rating."))
	return strings.Join(lines, "\n")
}

func changeFacet(it CatalogItem, facet string, action uintptr) error {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() || vaultHidden(it.Path) || viewerPending(it.Path) {
		return errLocalOnly
	}
	mutable := false
	for _, group := range intent.Sets[:7] {
		for _, v := range group {
			if v.ID == facet {
				mutable = true
			}
		}
	}
	if !mutable {
		return errors.New(iqText("仅可修正题材、风格、色彩、光影和构图分类。", "Only descriptive facets can be corrected."))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.rows[catKey(it.Path)]
	if c.db == nil || row == nil || row.Digest == "" || row.Modified != it.Modified || row.Size != it.Size || row.Broken || !maps.Equal(row.FacetEdits, it.FacetEdits) {
		return errPrivateData
	}
	next := *row
	next.FacetEdits = maps.Clone(row.FacetEdits)
	if next.FacetEdits == nil {
		next.FacetEdits = map[string]bool{}
	}
	switch action {
	case iqConfirmFacet, iqDenyFacet:
		next.FacetEdits[facet] = action == iqConfirmFacet
	case iqClearFacet:
		delete(next.FacetEdits, facet)
	default:
		return errPrivateData
	}
	if err := c.db.save(&next); err != nil {
		return err
	}
	*row = next
	c.revision.Add(1)
	return nil
}
func (u *intelligenceUI) profileAction(id uintptr) error {
	if u.pos < 0 || u.pos >= len(u.items) || u.search.cancel != nil {
		return errors.New(iqText("先选择一张照片。", "Pick a photo first."))
	}
	it := u.items[u.pos]
	if privateMode() || !vaultGalleryAllowed() || vaultHidden(it.Path) || viewerPending(it.Path) {
		return errLocalOnly
	}
	if id == iqEvidence {
		msg := photoProfile(it, u.score)
		user.NewProc("MessageBoxW").Call(u.h, uintptr(unsafe.Pointer(wide(msg))), uintptr(unsafe.Pointer(wide(iqText("影像档案", "Photo profile")))), 0x40)
		return nil
	}
	g, i := selected(u.controls[iqGroup]), selected(u.controls[iqFacet])
	if u.tab != 0 || g < 0 || g >= len(intent.Sets) || i < 0 || i >= len(intent.Sets[g]) {
		return errPrivateData
	}
	f := intent.Sets[g][i]
	if err := changeFacet(it, f.ID, id); err != nil {
		return err
	}
	if item, ok := catalogLookup(it.Path); ok {
		u.items[u.pos] = item
	}
	u.detail()
	u.status = fmt.Sprintf(iqText("已更新「%s」 · %s · 重新查看分类后刷新列表。", "Updated %s · %s · Select again to refresh."), iqText(f.ZH, f.EN), filepath.Base(it.Path))
	return nil
}

type virtualTheme struct{ zh, en, query string }

var virtualThemes = []virtualTheme{
	{"古风人像", "Traditional portraits", "@i:portrait @i:costume"},
	{"森系写真", "Woodland portraits", "@i:portrait @i:forest"},
	{"电影色调", "Cinematic", "@i:film"},
	{"逆光人像", "Backlit portraits", "@i:backlit @i:portrait"},
	{"黑白摄影", "Monochrome", "@i:mono"},
	{"极简留白", "Minimalism", "@i:simple @i:space"},
	{"高清横屏", "HD wallpapers", "@i:desktop quality>=80"},
	{"双屏宽幅", "Panoramas", "@i:dual quality>=70"},
	{"构图参考", "Study composition", "@i:thirds quality>=70"},
	{"未展示的收藏", "Unseen favorites", "@fav @i:never"},
}

func themeChoices() []string {
	names := []string{iqText("虚拟分类 · 组合筛选", "Virtual collections")}
	for _, x := range virtualThemes {
		names = append(names, iqText(x.zh, x.en))
	}
	return names
}
func (u *intelligenceUI) chooseVirtual(index int) error {
	if index < 1 || index > len(virtualThemes) {
		return nil
	}
	t := virtualThemes[index-1]
	if err := u.preview(t.query); err != nil {
		return err
	}
	if editText(u.controls[iqName]) == "" || slices.Contains(themeChoices()[1:], editText(u.controls[iqName])) {
		setText(u.controls[iqName], iqText(t.zh, t.en))
	}
	setSelection(u.controls[iqVirtual], 0)
	return nil
}
