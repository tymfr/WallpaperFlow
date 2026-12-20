package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type studyStep struct {
	lesson  int
	example photoStat
	score   float64
}

func studySkill(group, name string) int {
	switch group {
	case "焦距", "景别", "机身", "镜头":
		return 1
	case "光圈":
		return 2
	case "快门", "ISO", "光线":
		return 3
	case "色调", "风格":
		return 4
	case "构图":
		if strings.Contains(name, "线") || strings.Contains(name, "分割") {
			return 5
		}
		if strings.Contains(name, "框") {
			return 6
		}
	case "环境", "题材":
		return 6
	}
	return 0
}

// Prefer frequent examples with a positive gap over the library baseline.
// Order practice by covered skills, not by camera brand.
func studyPlan(r photoReport, skills [7]int) []studyStep {
	plan := make([]studyStep, len(studyTasks))
	for i := range plan {
		plan[i].lesson = i
	}
	for _, stat := range r.Stats {
		if stat.Liked == 0 || stat.Group == "机身" || stat.Group == "镜头" || stat.Group == "ISO" || stat.Group == "快门" {
			continue
		}
		i := studySkill(stat.Group, stat.Name)
		share := studyRatio(stat.Liked, stat.LikedTotal)
		score := (share + max(0., share-studyRatio(stat.Count, stat.Total))) * float64(stat.Liked) / float64(stat.Liked+3)
		if score > plan[i].score {
			plan[i].score = score
			plan[i].example = stat
		}
	}
	slices.SortStableFunc(plan, func(a, b studyStep) int {
		if d := skills[a.lesson] - skills[b.lesson]; d != 0 {
			return d
		}
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	return plan
}
func (u *studyUI) practice(paths []string, lesson int) error {
	idx := slices.IndexFunc(paths, studyAllowed)
	if idx < 0 {
		return errLocalOnly
	}
	u.chooseList(paths, paths[idx])
	u.load(paths[idx])
	if u.shot.valid() {
		u.lesson = lesson
		u.bindState()
	} else {
		u.requested = lesson + 1
	}
	u.page(idPhotoNotes)
	return nil
}
func (u *studyUI) beginStep(i int) error {
	plan := studyPlan(u.report, u.book.Skills)
	step := plan[i]
	paths := photoLibraryExamples(step.example.Group, step.example.Name)
	if len(paths) == 0 {
		paths = slices.Clone(u.choices)
	}
	if len(paths) == 0 {
		paths = []string{u.shot.path}
	}
	return u.practice(paths, step.lesson)
}
func (u *studyUI) paintPlan(dc uintptr) {
	box(dc, rect{20, 112, 598, 509}, studyCard, studyLine, 16)
	studyHdr(dc, 41, 128, 582, "七项练习    /    先练较少尝试的题目")
	studyLineText(dc, 41, 163, 580, "优先选取喜欢的作品中常见、相对图库更突出的特征。", studyDim)
	plan := studyPlan(u.report, u.book.Skills)
	completed, total, week := 0, 0, 0
	for i, p := range plan {
		n := u.book.Skills[p.lesson]
		total += n
		if n > 0 {
			completed++
		}
		y := int32(197 + i*42)
		text := "自由选片"
		if p.example.Name != "" {
			text = fmt.Sprintf("%s · %s", p.example.Group, p.example.Name)
		}
		studyLineText(dc, 39, y+5, 216, fmt.Sprintf("%02d   %s", i+1, studyTasks[p.lesson].title), studyText)
		studyLineText(dc, 220, y+5, 400, text, studyDim)
		studyLineText(dc, 410, y+5, 493, fmt.Sprintf("练过 %d 次", n), studyMint)
	}
	now := time.Now()
	for i := range 7 {
		week += u.book.Dates[now.AddDate(0, 0, -i).Format(time.DateOnly)]
	}
	studyHdr(dc, 632, 129, 917, "学习报告")
	studySide(dc, 172, fmt.Sprintf("完成 %d 次  ·  %d 天  ·  覆盖 %d / 7 项", total, len(u.book.Dates), completed), studyMint)
	studySide(dc, 205, fmt.Sprintf("最近七天完成 %d 次", week), studyText)
	studySide(dc, 242, "建议下一课   /   "+studyTasks[plan[0].lesson].title, studyGold)
	studyWrap(dc, 278, 351, studyTasks[plan[0].lesson].try)
	studyWrap(dc, 359, 438, "每日壁纸开启后，每天自动展示一次今日参考图，随后按原间隔轮换。暂停、相册、场景或锁定时不切换。")
}

type studyDailyState struct {
	Enabled bool
	Applied string
	next    time.Time
}

var lessonWall studyDailyState

const lessonWallFile = "photo-daily.json"

func startLessonWall() {
	var s studyDailyState
	if readJSON(lessonWallFile, &s) != nil {
		s = studyDailyState{}
	}
	lessonWall = s
}
func (s studyDailyState) caption() string {
	if s.Enabled {
		return "每日壁纸已开启  ·  点击关闭"
	}
	return "开启每日壁纸"
}
func (s studyDailyState) store() error {
	if err := atomicJSON(dataPath(lessonWallFile), s); err != nil {
		return err
	}
	lessonWall = s
	return nil
}

// Run on the rotation UI thread. No registry, filesystem or catalog work
// during normal ticks unless the user has explicitly enabled this feature.
func tickLessonWall(now time.Time) {
	if !lessonWall.Enabled || now.Before(lessonWall.next) {
		return
	}
	lessonWall.next = now.Add(time.Minute)
	day := now.Format(time.DateOnly)
	if lessonWall.Applied == day || !catalogReady || !rotating() || !vaultGalleryAllowed() || plan.Safe || len(plan.Dirs) > 0 || displays.busy || productBusy() || panoramaActive() || albumSharedMode() || albumDedicated(0) != "" || wall.locks[0] != "" || len(wall.shown) == 0 || aiPlayingMode() != "" {
		return
	}
	book, err := readStudies()
	if err != nil {
		return
	}
	path := book.daily(now, studySelections(), "")
	if !allowed(path) || !pathUnder(path, wall.dirs) || !studyAllowed(path) {
		return
	}
	if wall.shown[0] != path {
		if slices.Contains(wall.shown, path) {
			return
		}
		previous := wall.shown
		if err = wall.single(0, path, applyCurrentGroup); err != nil {
			return
		}
		updateNavigation()
		updateWallpaperStatus()
		afterChange(previous)
		_ = setRotationTimer()
	}
	lessonWall.Applied = day
	_ = lessonWall.store()
}
