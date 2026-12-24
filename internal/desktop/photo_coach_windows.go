package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"photo-rotator/internal/photolab"
)

const (
	coachClass = "WallpaperFlowPhotoCoach"
	coachData  = "photo-coach.json"
	coKit      = 18590 + iota
	coSim
	coQA
	coModels
	coChoose
	coAdd
	coMatch
	coSave
	coRemove
	coRestore
	coReset
	coWhich
	coSuggest
	coCloseup
	coGlow
	coQuestion
	coAnswer
	coAsk
	coModelAsk
	coTool
	coWeights
	coProjector
	coModelClear
	coPortrait13
	coBundle18
	coFields
)

type coachGear struct{ Kits []photolab.Kit }

func (g coachGear) valid() bool {
	if len(g.Kits) > 100 {
		return false
	}
	for _, k := range g.Kits {
		if k.Validate() != nil {
			return false
		}
	}
	return true
}
func loadCoachGear() (coachGear, error) {
	var g coachGear
	if e := readJSON(coachData, &g); e != nil || !g.valid() {
		return coachGear{}, errors.New("器材配置不可读，请检查本机设置")
	}
	return g, nil
}

type coachUI struct {
	portrait13 <-chan string
	reviewWindow
	path, digest                    string
	ex                              photolab.EXIF
	vision                          photolab.Vision
	gear                            coachGear
	index, page                     int
	controls                        map[uintptr]int
	fields                          [10]uintptr
	list, simList, question, result uintptr
	busy                            bool
	points                          [3]point
	drag                            int
	model                           coachModel
	done                            <-chan string
	cancel                          context.CancelFunc
}

var coachView *coachUI
var coachRegistered bool

func photoCoachWindow() uintptr {
	if coachView != nil {
		return coachView.h
	}
	return 0
}
func closePhotoCoach() {
	if h := photoCoachWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func (u *coachUI) permitted() bool {
	return !privateMode() && vaultGalleryAllowed() && (u.path == "" || !vaultHidden(u.path) && !viewerPending(u.path))
}
func openPhotoCoach(path string, ex photolab.EXIF, vision photolab.Vision, page int) error {
	u := &coachUI{path: path, ex: ex, vision: vision}
	if !u.permitted() || path != "" && !studyAllowed(path) {
		return errLocalOnly
	}
	if coachView != nil {
		if coachView.path == path {
			coachView.updateAnalysis(ex, vision)
			coachView.show(page)
			displayForm(coachView.h)
			return nil
		}
		u.model = coachView.model
		closePhotoCoach()
	}
	g, e := loadCoachGear()
	if e != nil {
		return e
	}
	u.gear = g
	if !coachRegistered {
		if e = register(coachClass, coachProc, whiteBrush); e != nil {
			return e
		}
		coachRegistered = true
	}
	h, e := centered(coachClass, "拾景 · 私人摄影教练", 942, 584, 0x02c80000)
	if e != nil {
		return e
	}
	u.setup(h, page)
	displayForm(h)
	return nil
}

func (u *coachUI) setup(h uintptr, page int) {
	coachView = u
	u.start(h)
	themeFrame(h)
	u.busy = true
	u.controls = map[uintptr]int{}
	button := func(p int, id uintptr, name string, x, y, w int32) {
		u.button(id, name, x, y, w, 36)
		u.controls[u.buttons[id]] = p
	}
	for i, name := range []string{"我的器材", "复拍模拟", "摄影问答", "模型设置"} {
		button(-1, coKit+uintptr(i), name, 426+int32(i)*125, 16, 116)
	}
	combo := func(p int, id uintptr, x, y, w int32) uintptr {
		c := formCombo(h, x, y, w, nil, id)
		u.controls[c] = p
		return c
	}
	u.list = combo(0, coChoose, 42, 356, 320)
	button(0, coAdd, "＋ 新增组合", 42, 407, 142)
	button(0, coMatch, "匹配参考图", 192, 407, 170)
	button(0, coRemove, "删除组合", 436, 475, 115)
	button(0, coSave, "保存并模拟", 705, 475, 175)

	for i := range u.fields {
		p, x, y, w, n := 0, int32(570), int32(135+i*46), int32(308), uintptr(80)
		if i >= 7 {
			p, x, y, w, n = 1, 50+int32(i-7)*139, 209, 126, 10
		} else if i >= 2 && i <= 5 {
			n = 10
		} else if i == 6 {
			n = 120
		}
		c := formControl(h, "EDIT", "", 0x810080, x, y, w, 29, coFields+uintptr(i))
		send(c, 0xc5, n, 0)
		u.fields[i] = c
		u.controls[c] = p
	}
	u.simList = combo(1, coWhich, 50, 130, 404)
	button(1, coRestore, "按参考图重算", 296, 483, 158)
	button(1, coReset, "还原布光", 762, 483, 126)
	button(2, coSuggest, "这张照片怎么改？", 42, 333, 265)
	button(2, coCloseup, "怎么拍出背景虚化？", 42, 379, 265)
	button(2, coPortrait13, "人脸受光如何？", 42, 471, 265)
	button(2, coGlow, "光线和调色怎么处理？", 42, 429, 265)
	u.question = formControl(h, "EDIT", "", 0x810080, 364, 399, 526, 32, coQuestion)
	u.controls[u.question] = 2
	send(u.question, 0xc5, 380, 0)
	u.result = formControl(h, "EDIT", "", 0x211044, 364, 133, 526, 244, coAnswer)
	u.controls[u.result] = 2
	button(2, coAsk, "离线解答", 576, 468, 140)
	button(2, coModelAsk, "本机模型问答", 724, 468, 166)
	for i, name := range []string{"选择工具", "选择主模型", "选择投影"} {
		button(3, coTool+uintptr(i), name, 723, int32(161+i*72), 150)
	}
	button(3, coBundle18, "导入模型目录", 217, 473, 170)
	button(3, coModelClear, "清空路径", 67, 473, 132)
	u.resetLight()
	u.reload(photolab.Recommend(u.gear.Kits, u.ex))
	u.answer(photolab.Explain(u.ex, u.vision))
	if photoStudio != nil && photoStudio.shot.path == u.path && photoStudio.shot.valid() {
		u.digest = photoStudio.shot.rec.Digest
	}
	u.preview(u.path)
	u.busy = false
	u.show(page)
	user.NewProc("SetTimer").Call(h, 82, 200, 0)
}
func (u *coachUI) show(page int) {
	u.page = max(0, min(3, page))
	u.notice = ""
	for c, p := range u.controls {
		deskShow(c, p < 0 || p == u.page)
	}
	for id := uintptr(coKit); id <= coModels; id++ {
		user.NewProc("InvalidateRect").Call(u.buttons[id], 0, 0)
	}
	u.redraw()
}
func (u *coachUI) kit() photolab.Kit {
	if u.index >= 0 && u.index < len(u.gear.Kits) {
		return u.gear.Kits[u.index]
	}
	return photolab.Kit{Camera: "示例全画幅", Lens: "24–105 mm", Crop: 1, Min: 24, Max: 105, Wide: 4}
}
func (u *coachUI) reload(index int) {
	labels := []string{"示例组合 · 不计入我的器材"}
	for _, k := range u.gear.Kits {
		labels = append(labels, k.Camera+"  ·  "+k.Lens)
	}
	for _, c := range []uintptr{u.list, u.simList} {
		setRawChoices(c, labels)
	}
	u.choose(index)
}
func (u *coachUI) choose(index int) {
	u.index = max(-1, min(len(u.gear.Kits)-1, index))
	setSelection(u.list, u.index+1)
	setSelection(u.simList, u.index+1)
	k := u.kit()
	for i, s := range []string{k.Camera, k.Lens, fmt.Sprint(k.Crop), fmt.Sprint(k.Min), fmt.Sprint(k.Max), fmt.Sprint(k.Wide), k.Lighting} {
		setText(u.fields[i], s)
	}
	if u.index < 0 {
		setText(u.fields[0], "")
		setText(u.fields[1], "")
	}
	u.suggest()
}
func (u *coachUI) suggest() {
	s := photolab.Suggest(u.kit(), u.ex)
	for i, v := range []float64{s.Focal, s.Aperture, s.Distance} {
		rounded := math.Round(v*1000) / 1000
		if i == 0 {
			rounded = min(u.kit().Max, max(u.kit().Min, rounded))
		}
		if i == 1 {
			rounded = max(u.kit().Wide, rounded)
		}
		setText(u.fields[i+7], strconv.FormatFloat(rounded, 'f', -1, 64))
	}
}
func (u *coachUI) number(i int) float64 {
	v, e := strconv.ParseFloat(editText(u.fields[i]), 64)
	if e != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	return v
}
func (u *coachUI) simulation() (photolab.Setup, photolab.Optics, error) {
	s := photolab.Setup{Focal: u.number(7), Aperture: u.number(8), Distance: u.number(9)}
	o, e := photolab.Simulate(u.kit(), s)
	return s, o, e
}
func (u *coachUI) simContext() string {
	s, _, err := u.simulation()
	if err != nil {
		return "忽略模拟参数"
	}
	return fmt.Sprintf("复拍模拟值（非原片参数） 焦距 %g mm，光圈 F%g，对焦距离 %g 米，画幅系数 %g", s.Focal, s.Aperture, s.Distance, u.kit().Crop)
}
func (u *coachUI) save(remove bool) error {
	next := coachGear{Kits: slices.Clone(u.gear.Kits)}
	index := u.index
	if remove {
		if index < 0 {
			return errors.New("请先选择已保存的组合")
		}
		if !albumConfirm(u.h, "从器材库中移除选中的组合？") || coachView != u || !u.permitted() {
			return nil
		}
		next.Kits = slices.Delete(next.Kits, index, index+1)
		index = min(index, len(next.Kits)-1)
	} else {
		k := photolab.Kit{Camera: editText(u.fields[0]), Lens: editText(u.fields[1]), Crop: u.number(2), Min: u.number(3), Max: u.number(4), Wide: u.number(5), Lighting: editText(u.fields[6])}
		if e := k.Validate(); e != nil {
			return e
		}
		if index < 0 {
			index = len(next.Kits)
			next.Kits = append(next.Kits, k)
		} else {
			next.Kits[index] = k
		}
	}
	if !next.valid() {
		return errors.New("最多支持 100 组器材")
	}
	if !localProtection.Load() || atomicJSON(dataPath(coachData), next) != nil {
		return errors.New("器材库未保存，请检查本机加密与磁盘空间")
	}
	u.gear = next
	if photoStudio != nil && photoStudio.tab == psMentor {
		photoStudio.mentor.gear = next
		photoStudio.mentor.unreadable = false
		photoStudio.refresh()
	}
	u.reload(index)
	if !remove {
		u.show(1)
		u.notice = "已保存组合，试着调整焦距、光圈和距离。"
	} else {
		u.notice = "已删除组合"
	}
	return nil
}
func (u *coachUI) answer(text string) {
	setText(u.result, strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n"))
}
func (u *coachUI) action(id uintptr) error {
	if u.busy || !u.permitted() {
		return nil
	}
	u.notice = ""
	switch id {
	case coKit, coSim, coQA, coModels:
		u.show(int(id - coKit))
	case coChoose:
		u.choose(selected(u.list) - 1)
	case coWhich:
		u.choose(selected(u.simList) - 1)
	case coAdd:
		u.choose(-1)
		user.NewProc("SetFocus").Call(u.fields[0])
		u.notice = "输入相机和镜头名称，核对焦段与最大光圈后保存。"
	case coMatch:
		i := photolab.Recommend(u.gear.Kits, u.ex)
		if i < 0 {
			return errors.New("请先添加器材。可直接在复拍模拟中体验示例组合。")
		}
		u.choose(i)
		u.show(1)
		u.notice = "已按参考焦距和最大光圈选择接近的组合。"
	case coSave, coRemove:
		return u.save(id == coRemove)
	case coRestore:
		u.suggest()
	case coReset:
		u.resetLight()
	case coAsk, coSuggest, coCloseup, coGlow, coPortrait13:
		if u.cancel != nil {
			return errors.New("请先取消本机模型推理")
		}
		if id != coAsk {
			setText(u.question, editText(u.buttons[id]))
		}
		q := editText(u.question)
		if q == "" {
			return errors.New("请输入问题或选用左侧示例")
		}
		u.portrait13 = nil
		if strings.Contains(q, "人脸") || strings.Contains(q, "眼线") || strings.Contains(q, "面部受光") {
			if !u.currentFile() {
				return errors.New("请选择已完成分析的照片。")
			}
			u.portrait13 = studyPortrait(u.path, u.digest)
			u.answer("正在本机检查最大脸部的眼线和受光，不保存人脸信息。")
			return nil
		}
		if u.currentFile() {
			if result := localAdvice15(q, u.vision); result != "" {
				u.answer("本地分析 · 对照当前照片\r\n\r\n" + result)
				return nil
			}
		}
		if strings.Contains(q, "怎么改") || strings.Contains(q, "改进") || strings.Contains(q, "哪里需要") {
			if !u.currentFile() {
				return errors.New("请选择已完成分析的照片。")
			}
			a := review13(u.vision)
			u.answer("本地画面分析 · 请对照原片\r\n\r\n" + strings.Join(a[:], "\r\n\r\n"))
			return nil
		}
		s, _, e := u.simulation()
		if e != nil {
			return e
		}
		u.answer("离线解答 · " + u.kit().Camera + "\n\n" + photolab.Answer(q, u.ex, u.vision, u.kit(), s))
	case coModelAsk:
		u.portrait13 = nil
		return u.askModel(editText(u.question))
	case coBundle18:
		dir, e := chooseFolder(u.h, "选择含推理工具、主模型和投影的本地目录")
		if e != nil || dir == "" || coachView != u || !u.permitted() {
			return e
		}
		m, e := bundle18(dir)
		if e != nil {
			return e
		}
		u.model = m
		u.notice = "已选本机组件，问答时会再次确认。"
	case coModelClear:
		u.model = coachModel{}
		u.notice = "已清空本机模型路径"
	case coTool, coWeights, coProjector:
		file, e := coachFile(u.h, id == coTool)
		if e != nil || file == "" || coachView != u || !u.permitted() {
			return e
		}
		if id == coTool {
			f, sum, e := lockCoachTool(file)
			if e != nil {
				return e
			}
			f.Close()
			u.model.exe, u.model.digest = file, sum
		} else {
			if !validCoachWeights(file) {
				return errCoachModel
			}
			if id == coWeights {
				u.model.weights = file
			} else {
				u.model.projector = file
			}
		}
		u.notice = "已选择本机文件。本次会话有效，关闭教练后清空。"
	}
	return nil
}
func (u *coachUI) updateAnalysis(ex photolab.EXIF, v photolab.Vision) {
	if u.ex == ex && u.vision.Cols == v.Cols && u.vision.Rows == v.Rows {
		return
	}
	u.ex, u.vision = ex, v
	u.suggest()
	u.answer(photolab.Explain(ex, v))
	u.redraw()
}

// The originating room may advance while the coach is open. Bind the
// thumbnail, question and measurements together. Cancel any previous job
// before a different photo can become the subject of a new question.
func (u *coachUI) followShot() bool {
	if photoStudio == nil {
		return true
	}
	shot := &photoStudio.shot
	target, digest := shot.path, shot.rec.Digest
	if !shot.valid() {
		target, digest = "", ""
	}
	if target != u.path || digest != u.digest {
		if u.cancel != nil {
			u.cancel()
			<-u.done
			u.cancel = nil
			u.done = nil
			setText(u.buttons[coModelAsk], "本机模型问答")
		}
		if target != "" && !studyAllowed(target) {
			closePhotoCoach()
			return false
		}
		// Discard cached previews even when an edited file keeps its name.
		close(u.thumbs.stop)
		<-u.thumbs.done
		u.thumbs = newGalleryThumbs()
		u.portrait13 = nil
		u.path, u.digest = target, digest
		u.ex = photolab.EXIF{}
		u.vision = photolab.Vision{}
		u.suggest()
		u.answer("参考图已切换，请等待新图解析。")
		u.notice = ""
		setText(u.question, "")
		u.preview(u.path)
	}
	if shot.valid() {
		u.updateAnalysis(shot.rec.EXIF, shot.rec.Vision)
	}
	return true
}
func (u *coachUI) currentFile() bool {
	if !u.permitted() || !studyAllowed(u.path) {
		return false
	}
	if photoStudio == nil {
		return true
	}
	shot := &photoStudio.shot
	return shot.path == u.path && shot.rec.Digest == u.digest && shot.valid() && !sensitivePending(shot.rec.Digest)
}
func (u *coachUI) tickModel() {
	if !u.permitted() {
		closePhotoCoach()
		return
	}
	if !u.followShot() {
		return
	}
	select {
	case msg := <-u.portrait13:
		u.portrait13 = nil
		if u.currentFile() {
			u.answer("本机人像分析 · 最大脸部\r\n\r\n" + msg + "\r\n\r\n亮度差受肤色和背景影响，不能确定真实灯位。")
		}
	case r := <-u.done:
		u.done = nil
		u.cancel = nil
		u.answer(r)
		setText(u.buttons[coModelAsk], "本机模型问答")
	default:
	}
}
func coachProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := coachView; u != nil && h == u.h {
		switch msg {
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
				<-u.done
			}
			u.quit()
			coachView = nil
			return 0
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmTimer:
			if w == 1 {
				u.tick()
			} else if w == 82 {
				u.tickModel()
			}
			return 0
		case 0x2b:
			return reviewButton(l, w == coKit+uintptr(u.page) || w == coSave || w == coAsk || w == coRestore)
		case wmCommand:
			id, n := w&0xffff, w>>16
			if n == 0 || n == 1 && (id == coChoose || id == coWhich) {
				if e := u.action(id); e != nil {
					u.notice = e.Error()
				}
				if coachView == u {
					u.redraw()
				}
			} else if n == 0x300 && id >= coFields+7 && !u.busy {
				u.redraw()
			}
			return 0
		case 0x201, 0x200, 0x202, 0x215:
			if u.page == 1 && u.lightEvent(msg, point{int32(int16(l)), int32(int16(l >> 16))}) {
				return 0
			}
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
