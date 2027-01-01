package desktop

import "strings"

const (
	idBrief20 = 30460 + iota
	idBriefCloud20
	idBriefInbox20
	idBriefPicks20
	idBriefShoot20
	idBriefTaste20
)

var briefLinks20 = [...]string{"摄影日报", "我的设备", "最近新增", "今日精选", "照着拍", "猜你喜欢"}
var briefGlyphs20 = [...]string{"\ue8a1", "\ue772", "\ue896", "\ue735", "\ue722", "\ue734"}

func init() {
	for i, en := range [...]string{"Daily brief", "Devices", "New arrivals", "Today's picks", "Recreate", "For you"} {
		english[briefLinks20[i]] = en
	}
}

func briefCloudLabel20() string {
	if privateMode() || vaultLocked() {
		return tr(briefLinks20[1])
	}
	return cloudSummary20()
}

// Fit the entire strip into the former search field so even the smallest
// window retains the same photo area, the transport and all monitor tabs.
func briefWidths20(width int32, simple bool) (search int32, sizes [6]int32) {
	if simple {
		return width, sizes
	}
	sizes = [6]int32{80, 66}
	if width >= 340 {
		sizes[1] = 180
	}
	if width >= 570 {
		sizes[2] = 100
	}
	if width >= 684 {
		sizes[3] = 100
	}
	if width >= 750 {
		sizes[4] = 92
	}
	if width >= 860 {
		sizes[5] = 100
	}
	search = width
	for _, size := range sizes {
		if size > 0 {
			search -= size + 8
		}
	}
	return
}

func layoutBrief20(x, width int32) {
	search, sizes := briefWidths20(width, appearance.Home.Simple)
	moveHome(idAskLibrary, x, 15, search, 38)
	x += search
	for i, w := range sizes {
		id := idBrief20 + uintptr(i)
		deskShow(controlID(id), !desk.settings && w > 0)
		if w > 0 {
			moveHome(id, x+8, 15, w, 38)
			x += 8 + w
		}
	}
	flowSetCaption(idBriefCloud20, briefCloudLabel20())
}

func drawBriefLink20(d drawItem) {
	id, r, dc := uintptr(d.ID), d.Bounds, d.DC
	glassButtonBase(d, bg)
	fg, fill, edge := flowInk(), glassSurface(d, white, 148), glassLine()
	if id == idBrief20 {
		fill = glassSurface(d, flowWash(), 220)
		edge = fill
	}
	if flowHot(d) || d.State&0x210 == 0x10 {
		fill = flowWash()
		edge = flowInk()
	}
	fg = readable95(fg, fill)
	box(dc, r, fill, edge, 19)
	title := editText(d.Window)
	if id == idBriefCloud20 && r.Right < 128 {
		// Display the online count or alert even in the narrowest layout.
		if _, tail, ok := strings.Cut(title, "·"); ok {
			title = strings.TrimSpace(tail)
		}
		if strings.HasSuffix(title, "台在线") {
			title = strings.TrimSpace(strings.TrimSuffix(title, "台在线")) + "台"
		} else if strings.Contains(title, "待确认") {
			title = "待审"
		} else if len([]rune(title)) > 3 {
			title = tr("设备")
		}
		if len([]rune(title)) <= 2 {
			label(dc, rect{5, 0, 35, r.Bottom}, briefGlyphs20[1], desk.symbol, fg, 1)
			r.Left = 31
			r.Right -= 6
		}
		label(dc, r, title, smallFont, fg, 1|0x8000)
	} else {
		if appearance.Language != 2 && r.Right >= 92 {
			label(dc, rect{5, 0, 35, r.Bottom}, briefGlyphs20[id-idBrief20], desk.symbol, fg, 1)
			r.Left = 32
			r.Right -= 6
		}
		label(dc, r, title, smallFont, fg, 1|0x8000)
	}
	if d.State&0x210 == 0x10 {
		flowFocusRing(dc, d.Bounds)
	}
}

func openBriefLink20(id uintptr) error {
	if privateMode() || vaultLocked() {
		return errPrivateData
	}
	switch id {
	case idBriefCloud20:
		openCloud20()
	case idBriefInbox20:
		return openInbox95()
	case idBriefPicks20:
		return openJournal()
	case idBriefTaste20:
		return command(idForYou)
	case idBriefShoot20:
		return briefShoot20(nil)
	case idBrief20:
		return openBrief20()
	}
	return nil
}
