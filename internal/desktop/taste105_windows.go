package desktop

import (
	"fmt"

	"strings"
	"time"
)

var reasons105 = []string{"收藏", "取消收藏", "手动上屏", "锁定", "主动回看", "更喜欢", "减少推荐"}
var weights105 = []int{4, -4, 2, 2, 1, 6, -6}

func (l learning105) bias105() map[string]int {
	if !l.Enabled {
		return nil
	}
	m := map[string]int{}
	for _, e := range l.Recent {
		if e.Kind >= 0 && e.Kind < len(weights105) {
			m[e.Digest] += weights105[e.Kind]
		}
	}
	for d, v := range m {
		m[d] = max(-10, min(10, v))
	}
	return m
}
func (l learning105) change105(action int) learning105 {
	switch action {
	case 2:
		l.Enabled = !l.Enabled
	case 3:
		if len(l.Recent) > 0 {
			l.Recent, l.Backup = nil, l.Recent
		}
	case 4:
		if len(l.Backup) > 0 {
			l.Recent, l.Backup = l.Backup, l.Recent
		}
	}
	return l
}
func storeLearning105(l learning105) error {
	if privateMode() || !vaultGalleryAllowed() || !localProtection.Load() || appBase == "" {
		return errPrivateData
	}
	next := prefs
	next.Learning105 = l
	if err := next.save(); err != nil {
		return err
	}
	prefs = next
	if wall != nil {
		wall.deck = nil
	}
	return nil
}
func record105(path string, kind int) error {
	l := prefs.Learning105
	if !l.Enabled || kind < 0 || kind >= len(reasons105) || privateMode() || !vaultGalleryAllowed() || vaultHidden(path) {
		return errPrivateData
	}
	r, ok := scoreRow(path)
	if !ok || r.Broken || r.Digest == "" || sensitivePending(r.Digest) {
		return errLocalOnly
	}
	l.Recent = append([]event105{{r.Digest, time.Now().Unix(), kind}}, l.Recent[:min(159, len(l.Recent))]...)
	return storeLearning105(l)
}
func explain105(r catalogRow, l learning105) string {
	var lines []string
	s := rowScore(&r)
	lines = append(lines, fmt.Sprintf("本人 %s   ·   AI %s   ·   亮度估计 %.0f%%", cullPoints(s.mine), cullPoints(s.ai), 100*r.Brightness))
	if a := r.AI; a != nil && a.Version == aiVersion {
		lines = append(lines, fmt.Sprintf("画质 %d   ·   构图 %d   ·   色彩 %d   ·   简洁 %d   ·   桌面适配 %d", a.Technical, a.Composition, a.Color, a.Clean, a.Fit))
	} else {
		lines = append(lines, "暂无 AI 维度，索引完成后可查看。")
	}
	if s.mine >= 0 {
		lines = append(lines, "已由本人打分，行为记录不再调整此图。")
	} else {
		lines = append(lines, fmt.Sprintf("推荐偏好修正 %+d（上限 ±10），仅参与推荐排序。", l.bias105()[r.Digest]))
	}
	for _, e := range l.Recent {
		if e.Digest == r.Digest && e.Kind >= 0 && e.Kind < len(reasons105) {
			lines = append(lines, fmt.Sprintf("%s   %s   %+d", time.Unix(e.When, 0).Format("01-02 15:04"), reasons105[e.Kind], weights105[e.Kind]))
		}
	}
	return strings.Join(lines, "\n")
}
func openLearning105() error {
	l := prefs.Learning105
	groups := []result105{}
	seen := map[string]bool{}
	add := func(r catalogRow, name string) {
		if r.Broken || r.Digest == "" || seen[r.Digest] || vaultHidden(r.Path) || sensitivePending(r.Digest) {
			return
		}
		seen[r.Digest] = true
		groups = append(groups, result105{label: name + " · " + r.Path, info: explain105(r, l), refs: []galleryRef95{{r.Path, r.Digest}}})
	}
	if r, ok := scoreRow(flowPath(flowSlot())); ok {
		add(r, "当前")
	}
	if len(l.Recent) > 0 {
		lookup := map[string]catalogRow{}
		for _, r := range visibleRows105() {
			if _, ok := lookup[r.Digest]; !ok {
				lookup[r.Digest] = r
			}
		}
		for _, e := range l.Recent {
			if r, ok := lookup[e.Digest]; ok {
				add(r, "记录")
			}
		}
	}
	if len(groups) == 0 {
		groups = append(groups, result105{label: "行为记录", info: "选择有索引的壁纸后可查看推荐依据。"})
	}
	toggle, state := "启用学习", "关"
	if l.Enabled {
		toggle, state = "暂停学习", "开"
	}
	return showReport105(report105{title: "偏好与推荐依据", summary: fmt.Sprintf("行为学习 %s   ·   %d / 160 条   ·   收藏、手动上屏、锁定、回看参与。排除仅影响桌面。", state, len(l.Recent)), hint: "暂停后不再新增或应用行为修正。重置前保留一份记录可恢复。", groups: groups, actions: []string{"更喜欢", "减少推荐", toggle, "重置记录", "恢复记录"}, handle: func(i int, g result105, _ string) error {
		if i < 2 {
			if !prefs.Learning105.Enabled {
				return fmt.Errorf("请先启用学习。")
			}
			paths, e := paths105(g)
			if e != nil {
				return e
			}
			if len(paths) == 0 {
				return errLocalOnly
			}
			if e = record105(paths[0], i+5); e != nil {
				return e
			}
		} else {
			h := reportUI105.h
			if i >= 3 && (!albumConfirm(h, "确认更改本机行为学习记录？不会影响本人评分。") || reportUI105.h != h) {
				return nil
			}
			if e := storeLearning105(prefs.Learning105.change105(i)); e != nil {
				return e
			}
		}
		return openLearning105()
	}})
}
