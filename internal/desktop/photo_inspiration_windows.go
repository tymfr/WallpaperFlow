package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	psInspire = 19141 + iota
	psGrowth
	psInspect
	psProject
	psProjectNew
	psProjectRemove
	psProjectAdd
	psProjectDelete
	psProjectMy
	psProjectView
	psProjectSave
	psProjectGrid
	psProjectBack
	psProjectTitle
	psProjectWhy
	psProjectLight
	psProjectPose
	psProjectPlace
	psProjectGear
	psProjectWhen
	psProjectReview
)

type inspirationProject struct {
	Ready15 uint8 `json:",omitempty"`
	Fields  [8]string
	Shots   []inspirationShot
}
type inspirationShot struct {
	Stage18                                                  uint8  `json:",omitempty"`
	Pick18                                                   bool   `json:",omitempty"`
	Lens18                                                   string `json:",omitempty"`
	Path, Digest, Composition, Tone, Light, Captured, Linked string
	Focal, Aperture                                          float64
	Own                                                      bool
}

type inspirationPanel struct {
	index int
	dirty bool
}

var inspirationLabels = [...]string{"计划名称", "灵感与构图", "光线与色彩", "动作与姿态", "地点与机位", "器材与参数", "拍摄时间", "拍后复盘"}

func (u *studyUI) setupProjects(btn func(uintptr, uintptr, string, int32, int32, int32), combo func(uintptr, uintptr, int32, int32, int32, []string)) {
	combo(psProject, psInspire, 25, 121, 223, nil)
	btn(psProjectNew, psInspire, "新建", 257, 116, 87)
	btn(psProjectDelete, psInspire, "删除计划", 354, 116, 113)
	btn(psProjectSave, psInspire, "保存", 475, 116, 102)
	btn(psProjectAdd, psInspire, "＋ 参考图", 26, 368, 129)
	btn(psProjectMy, psInspire, "＋ 我的作品", 165, 368, 135)
	combo(psProjectGrid, psInspire, 26, 414, 274, nil)
	btn(psProjectView, psInspire, "查看关联图", 26, 456, 139)
	btn(psProjectRemove, psInspire, "取消关联", 175, 456, 125)
	btn(psProjectBack, psGrowth, "分析喜欢的", 760, 460, 156)
	for i := range inspirationLabels {
		id := psProjectTitle + uintptr(i)
		y := int32(168 + i*41)
		u.controls[id] = formControl(u.h, "EDIT", "", 0x00800000|0x10000|0x80, 439, y, 482, 30, id)
		send(u.controls[id], 0xc5, 500, 0)
		u.pages[id] = psInspire
	}
}
func (u *studyUI) loadProject(i int) {
	u.binding = true
	defer func() { u.binding = false }()
	names := make([]string, 0, len(u.book.Projects)+1)
	for j, p := range u.book.Projects {
		names = append(names, fmt.Sprintf("%02d   %s", j+1, p.Fields[0]))
	}
	names = append(names, "＋ 未命名计划")
	i = min(max(i, 0), len(names)-1)
	u.inspiration = inspirationPanel{index: i}
	setRawChoices(u.controls[psProject], names)
	setSelection(u.controls[psProject], i)
	var p inspirationProject
	if i < len(u.book.Projects) {
		p = u.book.Projects[i]
	}
	for j, t := range p.Fields {
		setText(u.controls[psProjectTitle+uintptr(j)], t)
	}
	var images []string
	for _, s := range p.Shots {
		role := "参考"
		if s.Own {
			role = "作品"
		}
		name := "不可用"
		if !vaultHidden(s.Path) && !sensitivePending(s.Digest) && !viewerPending(s.Path) {
			name = filepath.Base(s.Path)
		}
		images = append(images, role+" · "+name)
	}
	setRawChoices(u.controls[psProjectGrid], images)
	if len(images) > 0 {
		setSelection(u.controls[psProjectGrid], 0)
	}
}
func (u *studyUI) project() inspirationProject {
	var p inspirationProject
	if i := u.inspiration.index; i >= 0 && i < len(u.book.Projects) {
		p = u.book.Projects[i]
		p.Shots = slices.Clone(p.Shots)
	}
	for i := range p.Fields {
		p.Fields[i] = strings.TrimSpace(editText(u.controls[psProjectTitle+uintptr(i)]))
	}
	return p
}

func (b *studyBook) changeProject(i int, p inspirationProject, remove bool) error {
	if privateMode() || !vaultGalleryAllowed() || i < 0 || i > len(b.Projects) || remove && i == len(b.Projects) {
		return errLocalOnly
	}
	next := slices.Clone(b.Projects)
	if remove {
		next = slices.Delete(next, i, i+1)
	} else {
		if p.Fields[0] == "" {
			p.Fields[0] = fmt.Sprintf("拍摄计划 %02d", i+1)
		}
		for _, s := range p.Fields {
			if len([]rune(s)) > 500 {
				return errStudySave
			}
		}
		if i == len(next) {
			next = append(next, p)
		} else {
			next[i] = p
		}
	}
	candidate := *b
	candidate.Projects = next
	if err := candidate.save(); err != nil {
		return err
	}
	b.Projects = next
	return nil
}

func (p *inspirationProject) link(r photoRecord, own bool, now time.Time) error {
	if r.Digest == "" || r.Error != "" || sensitivePending(r.Digest) || !studyAllowed(r.Path) {
		return errLocalOnly
	}
	for _, s := range p.Shots {
		if s.Digest == r.Digest {
			return errors.New("计划中已有这张图。若要更改角色，请先取消关联。")
		}
	}
	p.Shots = append(p.Shots, inspirationShot{
		Path: r.Path, Digest: r.Digest, Own: own, Linked: now.Format(time.DateOnly),
		Composition: r.Vision.Composition, Light: r.Vision.Light, Tone: r.Vision.Tone,
		Lens18: r.EXIF.Lens, Focal: r.EXIF.Focal, Aperture: r.EXIF.Aperture, Captured: r.EXIF.Captured})
	return nil
}
func (u *studyUI) flushProject() error {
	if !u.inspiration.dirty {
		return nil
	}
	i := u.inspiration.index
	if err := u.book.changeProject(i, u.project(), false); err != nil {
		return err
	}
	u.inspiration.dirty = false
	// Keep the active edit and selected linked photograph intact while autosaving.
	u.binding = true
	defer func() { u.binding = false }()
	box := u.controls[psProject]
	sel := selected(box)
	names := []string{}
	for j, p := range u.book.Projects {
		names = append(names, fmt.Sprintf("%02d   %s", j+1, p.Fields[0]))
	}
	setRawChoices(box, append(names, "＋ 未命名计划"))
	setSelection(box, max(sel, 0))
	return nil
}
func (u *studyUI) projectAction(id uintptr) error {
	i := u.inspiration.index
	switch id {
	case psProjectBack:
		return u.action(psLike)
	case psGrowth, psInspire, psInspect:
		u.page(id)
		return nil
	case psProject:
		u.loadProject(selected(u.controls[id]))
		return nil
	case psProjectGrid:
		return nil
	case psProjectNew:
		u.loadProject(len(u.book.Projects))
		user.NewProc("SetFocus").Call(u.controls[psProjectTitle])
		return nil
	}
	p := u.project()
	j := selected(u.controls[psProjectGrid])
	switch id {
	case psProjectDelete:
		if i >= len(u.book.Projects) {
			return nil
		}
		if !albumConfirm(u.h, "删除这个计划和其中的关联记录？不会删除原图。") || u != photoStudio {
			return nil
		}
	case psProjectAdd, psProjectMy:
		if !u.shot.valid() {
			return errors.New("请先选择一张照片，等待读取完成。")
		}
		r := u.shot.rec
		r.Path = u.shot.path
		if err := p.link(r, id == psProjectMy, time.Now()); err != nil {
			return err
		}
		j = len(p.Shots) - 1
	case psProjectView, psProjectRemove:
		if j < 0 || j >= len(p.Shots) {
			return errors.New("请先关联并选择一张照片。")
		}
		if id == psProjectView {
			s := p.Shots[j]
			if sensitivePending(s.Digest) || !studyAllowed(s.Path) {
				return errLocalOnly
			}
			u.selectShot(s.Path)
			u.notice = "已打开关联路径。文件如有替换，请核对并重新关联。"
			return nil
		}
		p.Shots = slices.Delete(p.Shots, j, j+1)
	default:
		if id != psProjectSave {
			return nil
		}
	}
	if err := u.book.changeProject(i, p, id == psProjectDelete); err != nil {
		return err
	}
	u.loadProject(i)
	if j >= 0 && j < len(p.Shots) && id != psProjectDelete {
		setSelection(u.controls[psProjectGrid], j)
	}
	u.notice = "灵感库已保存，原图未修改。"
	return nil
}

func (u *studyUI) paintInspire(dc uintptr) {
	box(dc, rect{20, 157, 940, 505}, studyCard, studyLine, 16)
	u.showShot(dc, &u.shot, rect{26, 166, 300, 329}, false)
	studyLineText(dc, 29, 334, 299, filepath.Base(u.shot.path), studyMint)
	for i, s := range inspirationLabels {
		studyLineText(dc, 329, 171+int32(i*41), 432, s, studyDim)
	}

}
