package desktop

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"photo-rotator/internal/photolab"
)

// A study session is deliberately independent of wallpaper playback and ratings.
// Keep notes by digest; a second export of the same image can reuse the notes.
const photoNotebookFile = "photo-notebook.json"

type studyEntry struct {
	Path, Text, Finished string
	Saved                bool
	Lesson               int
	Completed            [7]string
}
type studyBook struct {
	Projects   []inspirationProject `json:",omitempty"`
	Items      map[string]studyEntry
	Day, Daily string
	Dates      map[string]int
	Skills     [7]int
}

func readStudies() (studyBook, error) {
	var b studyBook
	if err := readJSON(photoNotebookFile, &b); err != nil {
		return b, err
	}
	if b.Items == nil {
		b.Items = map[string]studyEntry{}
	}
	if b.Dates == nil {
		b.Dates = map[string]int{}
	}
	return b, nil
}
func (b *studyBook) save() error {
	if !localProtection.Load() || appBase == "" {
		return errLocalOnly
	}
	return atomicJSON(dataPath(photoNotebookFile), b)
}
func (b *studyBook) update(key string, item studyEntry, now time.Time) error {
	if key == "" || !studyAllowed(item.Path) || len([]rune(item.Text)) > 6000 {
		return errLocalOnly
	}
	prior, ok := b.Items[key]
	date := now.Format(time.DateOnly)
	count := b.Dates[date]
	oldSkills := b.Skills
	if item.Lesson < 0 || item.Lesson >= len(studyTasks) {
		return errStudySave
	}
	if item.Completed[item.Lesson] == date && item.Completed[item.Lesson] != prior.Completed[item.Lesson] {
		b.Dates[date]++
		b.Skills[item.Lesson]++
	}
	if item.Text == "" && !item.Saved && item.Finished == "" {
		delete(b.Items, key)
	} else {
		b.Items[key] = item
	}
	if err := b.save(); err != nil {
		if ok {
			b.Items[key] = prior
		} else {
			delete(b.Items, key)
		}
		b.Skills = oldSkills
		if count > 0 {
			b.Dates[date] = count
		} else {
			delete(b.Dates, date)
		}
		return err
	}
	return nil
}
func (b *studyBook) studies(notes bool) []string {
	var out []string
	for _, e := range b.Items {
		if e.Path != "" && !vaultHidden(e.Path) && !viewerPending(e.Path) && ((!notes && e.Saved) || (notes && (e.Text != "" || e.Finished != ""))) {
			out = append(out, e.Path)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
func studyAllowed(path string) bool {
	if privateMode() || !vaultGalleryAllowed() || path == "" || !photoFile(path) || vaultHidden(path) || !privacyLocalPath(path) {
		return false
	}
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		row := c.rows[catKey(path)]
		blocked := row != nil && (row.Broken || sensitivePending(row.Digest))
		c.mu.RUnlock()
		if blocked {
			return false
		}
	}
	f, err := os.Stat(path)
	return err == nil && f.Mode().IsRegular() && f.Size() > 0
}
func studySelections() []string {
	paths := slices.Clone(prefs.Favorites)
	// Reuse explicit personal scores. Avoid ranking, decoding, or checking every file on the UI thread.
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		for _, k := range c.paths {
			if it := c.rows[k]; it != nil && !it.Broken && !vaultHidden(it.Path) {
				if rating, ok := personalRating(it.Digest); ok && rating.Score >= 90 {
					paths = append(paths, it.Path)
				}
			}
		}
		c.mu.RUnlock()
	}
	excluded := make(map[string]bool, len(prefs.Excluded))
	for _, p := range prefs.Excluded {
		excluded[catKey(p)] = true
	}
	paths = slices.DeleteFunc(paths, func(p string) bool { return p == "" || vaultHidden(p) || viewerPending(p) || excluded[catKey(p)] })
	slices.Sort(paths)
	return slices.Compact(paths)
}
func (b *studyBook) daily(now time.Time, choices []string, fallback string) string {
	today := now.Format(time.DateOnly)
	if b.Day == today && slices.Contains(choices, b.Daily) && studyAllowed(b.Daily) {
		return b.Daily
	}
	start := int(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
	for i := range choices {
		p := choices[(start+i)%len(choices)]
		if studyAllowed(p) {
			return p
		}
	}
	if studyAllowed(fallback) {
		return fallback
	}
	return ""
}

type studyTask struct{ title, look, try string }

var studyTasks = []studyTask{
	{"重心与留白", "开启三分线和重心图，观察最显眼的位置与边界的距离。", "保持机位与焦距不变，把主体分别置于中心和两个三分点。比较画面在哪一侧更有呼吸感。"},
	{"压缩背景的空间感", "找出三个距离不同的物体。留意它们相对大小和重叠的程度。", "换长焦后后退，保持主体大小近似。比较远处物体的相对大小，分辨机位变化与裁剪的区别。"},
	{"控制虚化", "观察清晰轮廓边缘和背景细节。找出最容易分散注意力的亮点。", "固定机位和对焦点，用最大光圈、收小一档、收小两档各拍一张。保持曝光接近，比较背景与主体边缘。"},
	{"从亮部开始观察", "打开明暗层，观察亮区是否和视觉重心重合。亮区方向不一定是光源方向。", "窗边用同一个主体，转动约 45° 比较顺光、侧光和侧逆光。固定白平衡，保留高光纹理。"},
	{"色彩呼应", "看主色板和小面积跳色，找出色彩重复的位置。", "限制为两种主色，加入一处小面积对比色。改变它在画面中的比例，比较视线落点。"},
	{"用线条引导视线", "观察边缘延长方向与主体的关系，留意穿过主体的线条。", "尝试高、平、低三种机位，让一条道路或栏杆从角落指向主体，检查画面边缘的干扰。"},
	{"前景与框景", "找出遮挡和远近层次，核对层次图与真实画面的差异。", "选择树叶、窗框或门廊，分别拍无遮挡、轻微遮挡和框景三种版本，比较层次和主体识别度。"},
}

func studyLesson(v photolab.Vision, ex photolab.EXIF, now time.Time, offset int) int {
	// Start from a cue in the reference. Rotate through distinct skills over a week.
	first := 0
	switch {
	case v.Highlights > .09 || v.Shadows > .24:
		first = 3
	case len(v.Lines) > 2:
		first = 5
	case v.Saturation > .52:
		first = 4
	case ex.Focal >= 85:
		first = 1
	case ex.Aperture > 0 && ex.Aperture <= 2.8:
		first = 2
	case v.Space < .25:
		first = 6
	}
	return (first + int(now.Weekday()) + offset) % len(studyTasks)
}
func studyDelta(a, b photoRecord) []string {
	v, w := a.Vision, b.Vision
	lines := []string{fmt.Sprintf("亮度 %+.0f · 饱和度 %+.0f · 留白 %+.0f 个百分点", (w.Brightness-v.Brightness)*100, (w.Saturation-v.Saturation)*100, (w.Space-v.Space)*100)}
	if v.Confidence > 0 && w.Confidence > 0 {
		lines = append(lines, fmt.Sprintf("重心位移约为画宽的 %.0f%%、画高的 %.0f%%。", math.Abs(v.X-w.X)*100, math.Abs(v.Y-w.Y)*100))
	}
	switch {
	case a.Digest != "" && a.Digest == b.Digest:
		lines = append(lines, "两张为相同文件，换一张练习照再对比。")
	case math.Abs(w.Space-v.Space) > .12:
		lines = append(lines, "先调整拍摄距离或裁剪范围，让主体与环境的比例接近参考图。")
	case math.Abs(w.Brightness-v.Brightness) > .10:
		lines = append(lines, "先比较直方图和主体受光，再微调曝光，保留亮部纹理。")
	case math.Abs(w.Saturation-v.Saturation) > .12:
		lines = append(lines, "先统一白平衡，再按色相调整饱和度，比较主色面积。")
	default:
		lines = append(lines, "试试只改变一个条件，例如机位高度，再对比背景与主体轮廓。")
	}
	return lines
}

func studyGrade(v photolab.Vision) string {
	var tips []string
	if v.Highlights > .05 {
		tips = append(tips, "向左微调高光，检查亮部纹理")
	} else if v.Shadows > .18 {
		tips = append(tips, "试着抬起阴影，保留最深的黑位")
	} else {
		tips = append(tips, "先校正白平衡，再用曲线控制中间调")
	}
	if v.Saturation > .45 {
		tips = append(tips, "局部降低抢眼背景的饱和度")
	} else {
		tips = append(tips, "用小幅自然饱和度调整比较层次")
	}
	return strings.Join(tips, "，") + "。"
}

var errStudySave = errors.New("笔记未能保存，已保留编辑内容。")

func studyCatalogHints(path string) []string {
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(path)]
	if r == nil {
		return nil
	}
	var m photoMember
	m.readLabels(r)
	names := []string{photoTheme(r), m.framing, m.environment, m.style}
	names = slices.DeleteFunc(names, func(s string) bool { return s == "" })
	if len(names) == 0 {
		return nil
	}
	return []string{"参考已有图库标签推测主题与风格：" + strings.Join(names, "、") + "。请结合原图核对。"}
}
