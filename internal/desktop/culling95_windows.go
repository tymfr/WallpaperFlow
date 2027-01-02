package desktop

import (
	"fmt"
	"image"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"photo-rotator/internal/culling"
	"photo-rotator/internal/photolab"
)

const (
	purposeCustom = iota
	purposeDesktop
	purposeLearning
	purposePortrait
	purposePhone
	purposePortfolio
	purposeInspiration
	purposePrint
)

// Presets are session overrides. Applying edited weights explicitly switches
// back to the saved custom formula.
var cullPurposes = []string{"自定权重", "桌面壁纸", "摄影学习", "人物收藏", "手机壁纸", "作品集", "灵感参考", "打印收藏"}
var cullPresets = [...]culling.Weights{
	purposeDesktop:     {16, 14, 12, 10, 30, 8, 10},
	purposeLearning:    {11, 26, 24, 12, 11, 8, 8},
	purposePortrait:    {23, 11, 12, 6, 24, 6, 18},
	purposePhone:       {12, 12, 12, 12, 36, 8, 8},
	purposePortfolio:   {16, 20, 14, 10, 12, 20, 8},
	purposeInspiration: {5, 14, 15, 18, 8, 15, 25},
	purposePrint:       {26, 11, 15, 10, 25, 7, 6},
}

type cullEvidence struct {
	composition, light                                        string
	dark, bright, confidence, landscape, portrait, background int
}

// Area retained of the estimated subject box in a centered fill crop.
// Unknown salience must stay unknown rather than implying a perfect crop.
func cropRetention(v photolab.Vision, aspect, target float64) int {
	if v.Confidence < .25 || aspect <= 0 || target <= 0 || v.Right <= v.Left || v.Bottom <= v.Top {
		return -1
	}
	x, y := (1-min(1, target/aspect))/2, (1-min(1, aspect/target))/2
	w := max(0, min(v.Right, 1-x)-max(v.Left, x))
	h := max(0, min(v.Bottom, 1-y)-max(v.Top, y))
	return aiBound(100 * w * h / ((v.Right - v.Left) * (v.Bottom - v.Top)))
}

func inspectCull(thumb *image.RGBA, v photolab.Vision, width, height int) cullEvidence {
	a := float64(width) / float64(max(height, 1))
	e := cullEvidence{composition: v.Composition, light: v.Light, dark: aiBound(v.Shadows * 100), bright: aiBound(v.Highlights * 100), confidence: aiBound(v.Confidence * 100), landscape: cropRetention(v, a, 16./9), portrait: cropRetention(v, a, 9./16), background: -1}
	if v.Confidence < .25 || thumb == nil || v.Cols <= 0 || v.Rows <= 0 || len(v.Mask) != v.Cols*v.Rows {
		return e
	}
	// Fraction of high contrast edges outside the approximate subject mask.
	edges, n := 0, 0
	b := thumb.Bounds()
	for y := 1; y < b.Dy(); y++ {
		for x := 1; x < b.Dx(); x++ {
			if v.Mask[y*v.Rows/b.Dy()*v.Cols+x*v.Cols/b.Dx()] != 0 {
				continue
			}
			n++
			p := y*thumb.Stride + 4*x + 1
			g := int(thumb.Pix[p])
			if math.Abs(float64(g-int(thumb.Pix[p-4])))+math.Abs(float64(g-int(thumb.Pix[p-thumb.Stride]))) > 60 {
				edges++
			}
		}
	}
	if n >= 64 {
		e.background = aiBound(100 * float64(edges) / float64(n))
	}
	return e
}
func (u *cullStudio) weights95() culling.Weights {
	if u.purpose == purposeCustom {
		return u.book.Weights
	}
	return cullPresets[u.purpose]
}
func (u *cullStudio) parts95(idx int) [7]int {
	p := u.set.shots[idx].Parts
	info := u.set.info[idx]
	switch u.purpose {
	case purposeDesktop, purposePhone:
		w, h := float64(info.width), float64(info.height)
		a, b, retained := 1920., 1080., info.evidence.landscape
		if u.purpose == purposePhone {
			a, b, retained = b, a, info.evidence.portrait
		}
		p[4] = -1
		if w > 0 && h > 0 {
			ratio := w * b / (a * h)
			fit := aiBound(50 * (min(ratio, 1/ratio) + min(1, w/a, h/b)))
			p[4] = fit
			if retained >= 0 {
				p[4] = (fit + retained) / 2
			}
		}
	case purposePrint:
		p[4] = -1
		if info.width > 0 && info.height > 0 {
			p[4] = aiBound(100 * min(float64(min(info.width, info.height))/2400, float64(max(info.width, info.height))/3600))
		}
	default:
		if p[4] == 0 {
			p[4] = -1
		}
	}
	return p
}
func (u *cullStudio) rank95() {
	// Keep raw measurements intact when switching between uses.
	shots := make([]culling.Shot, len(u.set.shots))
	for i, s := range u.set.shots {
		shots[i] = culling.Shot{Path: s.Path, Veto: s.Veto, Parts: u.parts95(i)}
	}
	culling.Rank(shots, u.set.groups, u.weights95())
}
func (u *cullStudio) choosePurpose() {
	u.purpose = selected(u.controls[cuPurpose])
	for i, n := range u.weights95() {
		setText(u.controls[cuWeight+uintptr(i)], strconv.Itoa(n))
	}
	u.rank95()
	u.pos, u.first = 0, 0
	u.filtered()
	u.notice = cullPurposes[u.purpose] + " · 已按用途重排。每组推荐一张，点击「本组保留」选择前三或人工挑选。应用权重将切回自定计算。"
}
func (u *cullStudio) eligible95(idx int) bool {
	s, i := u.set.shots[idx], u.set.info[idx]
	mark := u.book.Marks[i.key]
	return mark != cullReject && mark != cullMaybe && !s.Veto && !skipRecommendation(s.Digest) && u.weights95().Score(u.parts95(idx)) >= 0
}
func (u *cullStudio) groupPicks(g culling.Group, limit int) []int {
	var out []int
	seen := map[string]bool{}
	for _, idx := range g.Indices {
		s, i := u.set.shots[idx], u.set.info[idx]
		if u.book.Marks[i.key] != cullUnset || !cullAllowed(s.Path) || sensitivePending(s.Digest) {
			continue
		}
		if limit > 0 && (!u.eligible95(idx) || seen[s.Digest]) {
			continue
		}
		seen[s.Digest] = true
		out = append(out, idx)
		if len(out) == limit {
			break
		}
	}
	return out
}
func (u *cullStudio) savePicks(picks []int) error {
	b := u.book
	b.Marks = maps.Clone(b.Marks)
	for _, i := range picks {
		k := u.set.info[i].key
		if b.Marks[k] != cullUnset {
			return errPrivateData
		}
		b.Marks[k] = cullKeep
	}
	if err := b.save(); err != nil {
		return err
	}
	u.book = b
	return nil
}
func (u *cullStudio) keepGroup95() {
	choice := selected(u.controls[cuBatch])
	setSelection(u.controls[cuBatch], 0)
	if choice == 0 {
		return
	}
	if len(u.order) == 0 {
		u.notice = "请先选择一张组内照片。"
		return
	}
	g := u.groupIDs[u.pos]
	if choice == 4 {
		setSelection(u.controls[cuFilter], 0)
		u.pos = 0
		for _, group := range u.set.groups[:g] {
			u.pos += len(group.Indices)
		}
		u.first = u.pos
		u.filtered()
		u.notice = "人工选择 · ← → 选图，P 保留、X 淘汰、U 待定，PgUp / PgDn 切组。"
		return
	}
	limit := []int{0, 1, 3, 0}[choice]
	picks := u.groupPicks(u.set.groups[g], limit)
	if len(picks) == 0 {
		u.notice = "本组没有可新增的保留项。已有标记不会被覆盖。"
		return
	}
	if !albumConfirm(u.h, fmt.Sprintf("第 %d 组共 %d 张，按「%s」新增 %d 个保留标记？\r\n包含筛选外的本组未标记照片，保留已有标记。不会移动或删除原图。", g+1, len(u.set.groups[g].Indices), cullBatchChoices[choice], len(picks))) || cullUI != u || !vaultGalleryAllowed() {
		return
	}
	if u.pos >= len(u.groupIDs) || u.groupIDs[u.pos] != g || !slices.Equal(picks, u.groupPicks(u.set.groups[g], limit)) {
		u.notice = "候选已更新，请重新选择。"
		return
	}
	if u.savePicks(picks) != nil {
		u.notice = "保存失败，保留原有标记。"
		return
	}
	u.filtered()
	u.notice = fmt.Sprintf("第 %d 组已新增 %d 张保留项，可在「保留」筛选中逐张撤销标记。", g+1, len(picks))
}

var cullBatchChoices = []string{"本组保留…", "保留最佳", "保留前三", "全部保留", "人工选择"}

func cullPercent(n int) string {
	if n < 0 {
		return "未知"
	}
	return fmt.Sprintf("%d%%", n)
}
func (u *cullStudio) purposeField() string {
	switch u.purpose {
	case purposeDesktop, purposePhone:
		return "屏幕适配"
	case purposePrint:
		return "打印像素"
	}
	return "主体表现"
}
func (u *cullStudio) diagnostic95(idx int, eye string) string {
	info, parts, w := u.set.info[idx], u.parts95(idx), u.weights95()
	e := info.evidence
	best := -1
	for i, a := range parts {
		if w[i] > 0 && a >= 0 && (best < 0 || w[i]*a > w[best]*parts[best]) {
			best = i
		}
	}
	reason := "缺少可用依据"
	if best >= 0 {
		name := cullFields[best]
		if best == 4 {
			name = u.purposeField()
		}
		reason = fmt.Sprintf("加权贡献最高为%s（%d 分 × 权重 %d）", name, parts[best], w[best])
	}
	if eye == "" {
		eye = "切换「眼部细节」对照同组照片"
	}
	status := "组内对比"
	if u.suggested[idx] {
		status = "本组推荐"
	}
	var lines = []string{
		fmt.Sprintf("%s  ·  %s  ·  %s 分", cullPurposes[u.purpose], status, cullPoints(w.Score(parts))),
		reason, "",
		fmt.Sprintf("对焦参考    清晰度 %d 分，缩略图纹理不能确认焦平面。", parts[0]),
		fmt.Sprintf("人像细节    %s。闭眼、表情和五官清晰度待人工复核。", eye),
		fmt.Sprintf("曝光估计    %s，暗部 %d%%，高光 %d%%。", e.light, e.dark, e.bright),
		fmt.Sprintf("构图估计    %s，主体显著度 %d%%，背景强边缘 %s。", e.composition, e.confidence, cullPercent(e.background)),
		fmt.Sprintf("居中裁剪    估计主体框保留面积，横屏 16:9 %s，竖屏 9:16 %s。", cullPercent(e.landscape), cullPercent(e.portrait)),
		fmt.Sprintf("美感参考    AI %s 分，偏好 %s 分。缺项不计分。", cullPoints(parts[5]), cullPoints(parts[6])),
		"参考规格    横屏 1920 × 1080，竖屏 1080 × 1920，打印 2400 × 3600 像素。",
		"", info.notes,
	}
	return strings.Join(lines, "\r\n")
}
func (u *cullStudio) inspect95(id uintptr) {
	if len(u.order) == 0 {
		u.notice = "请先选中一张照片。"
		return
	}
	idx := u.order[u.pos]
	s := u.set.shots[idx]
	if !cullAllowed(s.Path) || sensitivePending(s.Digest) {
		u.notice = "此照片暂不可用。"
		return
	}
	if id == cuResearch || id == cuRate {
		lo, hi := studySequenceBounds(len(u.order), u.pos)
		var paths []string
		selectedIndex := -1
		for i, n := range u.order[lo:hi] {
			shot := u.set.shots[n]
			if !cullAllowed(shot.Path) || sensitivePending(shot.Digest) || !studyAllowed(shot.Path) {
				continue
			}
			if lo+i == u.pos {
				selectedIndex = len(paths)
			}
			paths = append(paths, shot.Path)
		}
		if selectedIndex < 0 {
			u.notice = "当前照片无法预览，请选择可读取的本地照片。"
			return
		}
		source := photoSequence(paths, selectedIndex)
		if id == cuRate {
			if err := source.open(catFullScreen(), nil); err != nil {
				u.notice = "无法打开全屏评分。"
			}
			return
		}
		if err := openStudioSequence(s.Path, psResearch95, source); err != nil {
			u.notice = "无法打开摄影作品研究室。"
		}
		return
	}
	eye := ""
	if u.zoom == 2 && u.pos >= u.first && u.pos < u.first+u.cols {
		eye = u.view.frames[u.pos-u.first].note
	}
	if u.desk.w > 0 {
		photoUI.showInfo(u.diagnostic95(idx, eye) + u.exposure105())
		return
	}
	user.NewProc("MessageBoxW").Call(u.h, uintptr(unsafe.Pointer(wide(u.diagnostic95(idx, eye)+u.exposure105()))), uintptr(unsafe.Pointer(wide("拾景 · 选片诊断"))), 0x40)
}
