package desktop

import "strconv"

// Keep the seven component scores in the original report format. Templates
// serialize the actual weights, so editing a preset never changes saved jobs.
type pickPurpose struct {
	zh, en  string
	mode    int
	weights [7]int
	keep    int
}

var pickPurposes = []pickPurpose{
	{"用途 · 自定义", "Custom", pickStudio, studioWeights, 1},
	{"电脑桌面", "Desktop", pickStudio, [7]int{15, 15, 15, 10, 5, 35, 5}, 1},
	{"个人喜爱", "My taste", pickStudio, [7]int{60, 10, 10, 5, 5, 5, 5}, 1},
	{"摄影作品", "Photography", pickStudio, [7]int{10, 30, 25, 15, 15, 0, 5}, 1},
	{"人像写真", "Portraits", pickPortrait, [7]int{20, 20, 0, 20, 10, 10, 20}, 3},
	{"多屏候选", "Multi-screen", pickStudio, [7]int{10, 15, 10, 10, 20, 30, 5}, 3},
	{"摄影学习", "Study", pickStudio, [7]int{5, 30, 10, 25, 10, 0, 20}, 3},
}

func pickPurposeNames() []string {
	names := make([]string, len(pickPurposes))
	for i, p := range pickPurposes {
		names[i] = iqText(p.zh, p.en)
	}
	return names
}
func applyPurpose(index int) {
	if index <= 0 || index >= len(pickPurposes) {
		return
	}
	p := pickPurposes[index]
	setSelection(jobView.ai, p.mode)
	switchPickMode(true)
	setSelection(jobView.kind, 0)
	setTick(jobView.best, true)
	setTick(jobView.series, true)
	setText(jobView.seriesN, strconv.Itoa(p.keep))
	for i, w := range p.weights {
		setText(jobView.weights[i], strconv.Itoa(w))
	}
	setTick(jobView.review, true)
	setText(jobView.pickHint, iqText("已应用用途权重，可手动微调后保存模板。", "Weights applied. Fine-tune and save as a template."))
}
