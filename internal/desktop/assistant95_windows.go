package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	assistClass95 = "WallpaperFlow.LocalPhotoAssistant"
	assistInput95 = 19445 + iota
	assistRun95
	assistPreview95
	assistAlbum95
	assistPlay95
	assistClean95
	assistCancel95
	assistTimer95
	assistExample95
)

var assistantExamples95 = []string{"最近30天新增的横屏风景，AI评分至少80", "我的评分90以上的古风人像", "与当前壁纸相似的图片", "适合手机壁纸的夜景"}

type assistantUI95 struct {
	history                          []string
	h, input, name, criteria, status uintptr
	query                            assistQuery95
	cancel                           context.CancelFunc
	pending                          <-chan []galleryRef95
	refs                             []galleryRef95
	viewed                           bool
	ref                              galleryRef95
}

var assistantForm95 *assistantUI95
var assistantRegistered95 bool

func assistantWindow95() uintptr {
	if assistantForm95 != nil {
		return assistantForm95.h
	}
	return 0
}
func closeAssistant95() {
	if h := assistantWindow95(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openAssistant95() error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if assistantForm95 == nil {
		if !assistantRegistered95 {
			if e := register(assistClass95, assistantProc95, whiteBrush); e != nil {
				return e
			}
			assistantRegistered95 = true
		}
		h, e := centered(assistClass95, tr("拾景 · 本地影像助理"), 730, 474, 0x02ca0000)
		if e != nil {
			return e
		}
		setupAssistant95(h)
	}
	displayAnalysisTool(assistantForm95.h, adAssistant)
	user.NewProc("SetFocus").Call(assistantForm95.input)
	return nil
}
func setupAssistant95(h uintptr) *assistantUI95 {
	u := &assistantUI95{h: h}
	assistantForm95 = u
	setWindowIcons(h)
	themeFrame(h)
	albumText(h, "本地影像助理    /    选片、建相册与轮换", 22, 16, 487, true)
	albumButton(h, assistMore105, "历史与规则 ▾", 520, 10, 188)
	albumText(h, "用中文描述想找的照片。人名请写成「人物“姓名”」，仅匹配已确认的人物。", 22, 51, 690, false)
	u.input = formControl(h, "EDIT", "", 0x810080, 22, 83, 532, 32, assistInput95)
	send(u.input, 0xc5, 180, 0)
	albumButton(h, assistRun95, "查找", 563, 81, 85)
	albumButton(h, assistCancel95, "停止", 654, 81, 55)
	for i, label := range []string{"高分风景", "喜欢的人像", "相似壁纸", "手机夜景"} {
		albumButton(h, assistExample95+uintptr(i), label, int32(22+174*i), 130, 163)
	}
	albumText(h, "已识别条件    ·    所有条件同时满足", 22, 184, 680, true)
	u.criteria = formControl(h, "STATIC", "先输入条件，或选择上方示例再点击「查找」。", 0x80, 22, 218, 683, 53, 0)
	u.status = albumText(h, "步骤 1    查找并预览结果，随后可保存为相册。", 22, 272, 685, false)
	albumButton(h, assistPreview95, "在图库预览结果", 22, 311, 207)
	albumText(h, "相册名称", 247, 317, 83, false)
	u.name = formControl(h, "EDIT", "", 0x810080, 334, 312, 375, 33, 0)
	send(u.name, 0xc5, 64, 0)
	setText(u.name, "影像精选 "+time.Now().Format("20060102 150405"))
	albumButton(h, assistAlbum95, "保存为相册", 22, 367, 207)
	albumButton(h, assistPlay95, "保存并开始轮换", 238, 367, 230)
	albumButton(h, assistClean95, "打开全库清理复核", 478, 367, 230)
	albumText(h, "在本机解析，不上传原图。保存前须预览和确认。清理另开全库复核，助理不会删除文件。", 22, 425, 686, false)
	return u
}
func (u *assistantUI95) stop() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	user.NewProc("KillTimer").Call(u.h, assistTimer95)
	u.pending = nil
}
func (u *assistantUI95) reset() {
	u.stop()
	u.query = assistQuery95{}
	u.refs = nil
	u.viewed = false
	u.ref = galleryRef95{}
	setText(u.criteria, "点击「查找」解析当前条件。")
	setText(u.status, "尚未预览。")
}
func (u *assistantUI95) snapshot() (assistantScan95, error) {
	q := u.query
	a := assistantScan95{query: q, now: time.Now()}
	if privateMode() || !vaultGalleryAllowed() || catalogLive.Load() == nil {
		return a, errLocalOnly
	}
	if q.person != "" {
		a.names = map[string]bool{}
		for _, p := range personPaths95(q.person) {
			a.names[catKey(p)] = true
		}
		if len(a.names) == 0 {
			return a, errors.New("没有匹配的已确认人物，请检查授权、姓名或别名。")
		}
	}
	a.favorites = map[string]bool{}
	for _, p := range prefs.Favorites {
		a.favorites[catKey(p)] = true
	}
	if q.similar {
		r, ok := scoreRow(u.ref.path)
		if !ok || r.Digest == "" || r.Digest != u.ref.digest || r.Broken || vaultHidden(r.Path) || sensitivePending(r.Digest) || r.Width <= 0 || r.Height <= 0 {
			return a, errors.New("请先选中有图库索引的桌面壁纸。")
		}
		a.reference = &r
	}
	return a, nil
}
func (u *assistantUI95) start() error {
	u.reset()
	q, e := parseAssistant95(editText(u.input), time.Now())
	if e != nil {
		return e
	}
	u.query = q
	if q.similar {
		if r, ok := scoreRow(flowPath(flowSlot())); ok {
			u.ref = galleryRef95{r.Path, r.Digest}
		}
	}
	a, e := u.snapshot()
	if e != nil {
		return e
	}
	summary := strings.Join(q.labels, "  ·  ")
	if q.action != "" {
		summary += "    /    预览后可选择「" + q.action + "」"
	}
	setText(u.criteria, summary)
	setText(u.status, "正在筛选图库索引…")
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan []galleryRef95, 1)
	u.cancel, u.pending = cancel, ch
	c := catalogLive.Load()
	if c == nil {
		u.stop()
		return errLocalOnly
	}
	go func() { ch <- a.search(ctx, c) }()
	user.NewProc("SetTimer").Call(u.h, assistTimer95, 100, 0)
	return nil
}
func (u *assistantUI95) tick() {
	if privateMode() || !vaultGalleryAllowed() {
		closeAssistant95()
		return
	}
	select {
	case refs := <-u.pending:
		u.stop()
		if _, err := u.snapshot(); err != nil {
			u.reset()
			setText(u.status, err.Error())
			return
		}
		u.refs = refs
		u.remember105()
		text := fmt.Sprintf("匹配 %d 张，请在图库预览结果。", len(refs))
		if len(refs) == 0 {
			text = "没有匹配的照片。可放宽条件，或检查图库和 AI 评分索引。"
		}
		setText(u.status, text)
	default:
	}
}
func (u *assistantUI95) validated() ([]string, error) {
	if len(u.refs) == 0 {
		return nil, errors.New("请先查找符合条件的照片。")
	}
	a, e := u.snapshot()
	if e != nil {
		return nil, e
	}
	paths := make([]string, 0, len(u.refs))
	for _, ref := range u.refs {
		r, ok := scoreRow(ref.path)
		if !ok || r.Digest != ref.digest || !a.matches(&r) || r.Path != ref.path {
			return nil, errors.New("照片或授权已变化，请重新查找并预览。")
		}
		paths = append(paths, ref.path)
	}
	return paths, nil
}
func (u *assistantUI95) save(name string, play bool) error {
	if !u.viewed {
		return errors.New("请先在图库预览结果。")
	}
	paths, e := u.validated()
	if e != nil {
		return e
	}
	if e = aiSaveAlbum(name, paths, play); e != nil {
		return e
	}
	u.viewed = false
	setText(u.status, fmt.Sprintf("已保存「%s」，共 %d 张。", name, len(paths)))
	return nil
}
func (u *assistantUI95) action(id uintptr) error {
	if privateMode() || !vaultGalleryAllowed() {
		closeAssistant95()
		return nil
	}
	switch id {
	case assistMore105:
		return u.more105()
	case assistRun95:
		return u.start()
	case assistCancel95:
		u.reset()
	case assistPreview95:
		paths, e := u.validated()
		if e != nil {
			return e
		}
		if e = openGalleryPaths95("助理选片", paths); e != nil {
			return e
		}
		if assistantForm95 == u && !privateMode() && vaultGalleryAllowed() {
			u.viewed = true
			setText(u.status, fmt.Sprintf("已打开 %d 张预览。保存范围为本次全部结果，不随图库勾选变化。", len(paths)))
		}
	case assistAlbum95, assistPlay95:
		if !u.viewed {
			return errors.New("请先在图库预览结果。")
		}
		name := strings.TrimSpace(editText(u.name))
		if name == "" {
			return errors.New("请填写相册名称。")
		}
		verb := "保存为相册"
		if id == assistPlay95 {
			verb = "保存并使用此相册轮换桌面"
		}
		text := fmt.Sprintf("确认将预览中的全部 %d 张照片%s？\r\n相册「%s」将保存固定的照片路径，之后不会随人物授权、标签和评分变化。", len(u.refs), verb, name)
		if !albumConfirm(u.h, text) || assistantForm95 != u {
			return nil
		}
		return u.save(name, id == assistPlay95)
	case assistClean95:
		return openScoreCleanup()
	case 2:
		closeAssistant95()
	default:
		if id >= assistExample95 && id < assistExample95+uintptr(len(assistantExamples95)) {
			setText(u.input, assistantExamples95[id-assistExample95])
		}
	}
	return nil
}
func assistantProc95(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := assistantForm95; u != nil && u.h == h {
		switch msg {
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			return drawControl(l)
		case wmCommand:
			if w&0xffff == assistInput95 && w>>16 == 0x300 {
				u.reset()
			} else if w>>16 == 0 {
				if e := u.action(w & 0xffff); e != nil && u == assistantForm95 {
					setText(u.status, e.Error())
				}
			}
			return 0
		case wmTimer:
			if w == assistTimer95 {
				u.tick()
				return 0
			}
		case wmDestroy:
			panelClosed(h)
			u.stop()
			assistantForm95 = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
