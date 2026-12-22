package desktop

import "fmt"

const (
	idPeopleTop105 = 28200
	idDeskSet105   = 28201
	idWork105      = 28210
	idDirector105  = 28220
	idSeries105    = 28221
	idTaste105     = 28222

	idAsset105  = 28224
	idMentor105 = 28225
)

type workspace105 struct {
	Home    homeLayout
	Compact bool
	Ready   bool
}

func (a *appearanceSettings) workspace105(action int) bool {
	switch {
	case action >= 30 && action <= 32:
		a.Layouts105[action-30] = workspace105{a.Home, a.CompactRail, true}
	case action >= 40 && action <= 42:
		saved := a.Layouts105[action-40]
		if !saved.Ready {
			return false
		}
		a.Home, a.CompactRail = saved.Home, saved.Compact
	case action >= 50 && action <= 53:
		a.Home.Simple = false
		a.Home.HideShortcuts = false
		a.Home.Space105 = action - 50
	default:
		return false
	}
	return true
}
func spaceNames105() []string {
	return []string{iqText("专业视图", "Pro view"), iqText("选片空间", "Culling"), iqText("人物空间", "People"), iqText("桌面空间", "Desktop")}
}
func workspaceMenu105() error {
	a := appearance
	var list []navItem
	for i, s := range spaceNames105() {
		list = append(list, navItem{uintptr(50 + i), s})
	}
	list = append(list, navItem{})
	for i, w := range a.Layouts105 {
		if w.Ready {
			list = append(list, navItem{uintptr(40 + i), fmt.Sprintf(iqText("载入布局 %d", "Load layout %d"), i+1)})
		}
	}
	list = append(list, navItem{})
	for i, w := range a.Layouts105 {
		label := iqText("保存布局 %d", "Save layout %d")
		if w.Ready {
			label = iqText("覆盖布局 %d", "Overwrite layout %d")
		}
		list = append(list, navItem{uintptr(30 + i), fmt.Sprintf(label, i+1)})
	}
	if !a.workspace105(int(navPopup(idHomeMode, list, map[uintptr]bool{uintptr(50 + a.Home.Space105): !a.Home.Simple}))) {
		return nil
	}
	return saveHome(a)
}
func workspaceLinks105(space int) []navItem {
	switch space {
	case 1:
		return []navItem{{idInbox95, "新片收件箱"}, {idCullHub, "专业选片"}, {idScoreBrowser, "AI 评分浏览器"}, {idPhoto85, "双图点评"}, {idStudy95, "摄影研究室"}, {idAssets95, "数字资产中心"}}
	case 2:
		return []navItem{{idPeople, "人物相册"}, {idLibrary, "我的图库"}, {idAssistant95, "本地影像助理"}, {idAlbums, "智能相册"}, {idProfiles95, "分屏规则"}, {idPrivacyCenter, "隐私中心"}}
	case 3:
		return []navItem{{idDirector105, "桌面导演"}, {idProfiles95, "分屏规则"}, {idRotationHub, "轮换管理"}, {idDisplaySettings, "显示器设置"}, {idSpaces, "桌面空间"}, {idSafe, "安全壁纸"}}
	}
	return nil
}
func workspaceAction105(id uintptr) (bool, error) {
	if id == idPeopleTop105 {
		return true, command(idPeople)
	}
	if id < idWork105 || id >= idWork105+6 {
		return false, nil
	}
	links := workspaceLinks105(appearance.Home.Space105)
	if int(id-idWork105) >= len(links) || privateMode() {
		return true, nil
	}
	return true, command(links[id-idWork105].id)
}
func workspaceButton105(d drawItem) bool {
	id := uintptr(d.ID)
	if id == idPeopleTop105 {
		glassButtonBase(d, flowRail())
		r := d.Bounds
		fg := glassText()
		if flowHot(d) || peopleWindow() != 0 {
			fg = flowInk()
			box(d.DC, r, flowWash(), flowWash(), 13)
		}
		if appearance.CompactRail {
			label(d.DC, r, "\ue716", desk.symbol, fg, 1)
		} else {
			label(d.DC, rect{8, 0, 43, r.Bottom}, "\ue716", desk.symbol, fg, 1)
			label(d.DC, rect{46, 0, r.Right, r.Bottom}, iqText("人物", "People"), font, fg, 0x8000)
		}
		return true
	}
	if id < idWork105 || id >= idWork105+6 {
		return false
	}
	glassButtonBase(d, flowRail())
	fill := flowRail()
	if flowHot(d) || d.State&1 != 0 {
		fill = flowWash()
	}
	box(d.DC, d.Bounds, fill, glassLine(), 16)
	label(d.DC, d.Bounds, editText(d.Window), smallFont, readable95(glassText(), fill), 1|0x8000)
	if d.State&0x210 == 0x10 {
		flowFocusRing(d.DC, d.Bounds)
	}
	return true
}
