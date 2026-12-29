package desktop

const (
	idClean85 = 17530 + iota
	idRecycle85
	idTrain85
	idPhoto85
	idDesktop85
)

func init() {
	for zh, en := range map[string]string{"智能清理": "Smart cleanup", "拾景回收站": "Recycle bin", "审美对练": "Taste pairs", "双图点评": "Photo critique", "桌面导演": "Desktop studio"} {
		english[zh] = en
	}
}

// Keep command IDs independent of visual position. The first seven commands
// own popup arrows, the four shortcuts below them have no secondary menu.
type railLayout struct {
	Order  [7]uint8
	Hidden uint16
	Tools  [4]uint8
}

var extraTools = []deskLink{
	{idPeople, "人物相册", "\ue716"},
	{idScoreBrowser, "AI 评分浏览器", "\ue735"},
	{idClean85, "智能清理", "\ue9d9"},
	{idRecycle85, "拾景回收站", "\ue74d"},
	{idTrain85, "审美对练", "\ue8b3"},
	{idPhoto85, "双图点评", "\ue91b"},
	{idFileSync, "文件同步", "\ue895"},
	{idRetouch, "AI 人像精修", "\ue790"},
}

func (r railLayout) primary() [7]uint8 {
	seen := [7]bool{}
	for _, i := range r.Order {
		if i >= 7 || seen[i] {
			return [7]uint8{0, 1, 2, 3, 4, 5, 6}
		}
		seen[i] = true
	}
	return r.Order
}
func (r railLayout) visible(i int) bool { return i == 0 || i == 6 || r.Hidden&(1<<i) == 0 }
func (r railLayout) tools() [4]uint8 {
	var taken uint16
	for _, t := range r.Tools {
		if int(t) >= 4+len(extraTools) || taken&(1<<t) != 0 {
			return [4]uint8{0, 1, 2, 3}
		}
		taken |= 1 << t
	}
	return r.Tools
}
func toolAt(i uint8) deskLink {
	if i < 4 {
		return deskLinks[int(i)+7]
	}
	return extraTools[i-4]
}
func (r *railLayout) swapTool(slot int, next uint8) {
	order := r.tools()
	for i, k := range order {
		if k == next {
			order[i] = order[slot]
		}
	}
	order[slot] = next
	r.Tools = order
}
func (r *railLayout) promote(i uint8) {
	order := r.primary()
	for k, n := range order {
		if n == i {
			copy(order[1:k+1], order[:k])
			order[0] = i
			r.Order = order
		}
	}
	r.Hidden &^= 1 << i
}
func customizeRail() {
	a := appearance
	r := &a.Home.Rail
	labels := []navItem{}
	checks := map[uintptr]bool{}
	for _, i := range r.primary() {
		if !primarySlot(int(i)) {
			continue
		}
		id := uintptr(i) + 1
		labels = append(labels, navItem{id, tr(deskLinks[i].name) + "   ›"})
		checks[id] = r.visible(int(i))
	}
	labels = append(labels, navItem{})
	for i, k := range r.tools() {
		labels = append(labels, navItem{uintptr(20 + i), iqText("替换  ·  ", "Replace  ·  ") + tr(toolAt(k).name)})
	}
	labels = append(labels, navItem{}, navItem{9, iqText("恢复默认导航", "Reset sidebar")})
	n := navPopup(idHomeMode, labels, checks)
	switch {
	case n == 9:
		*r = railLayout{}
	case n >= 1 && n <= 7:
		i := int(n) - 1
		opts := []navItem{{1, iqText("移至首位", "Move to top")}}
		if i != 0 && i != 6 {
			label := iqText("从侧栏隐藏", "Hide from sidebar")
			if !r.visible(i) {
				label = iqText("显示在侧栏", "Show in sidebar")
			}
			opts = append(opts, navItem{2, label})
		}
		switch navPopup(idHomeMode, opts, nil) {
		case 1:
			r.promote(uint8(i))
		case 2:
			r.Hidden ^= 1 << i
		default:
			return
		}
	case n >= 20 && n < 24:
		var list []navItem
		for i := 0; i < 4+len(extraTools); i++ {
			list = append(list, navItem{uintptr(1 + i), tr(toolAt(uint8(i)).name)})
		}
		k := navPopup(idHomeMode, list, nil)
		if k == 0 {
			return
		}
		r.swapTool(int(n-20), uint8(k-1))
	default:
		return
	}
	describeError(saveHome(a))
}
func (r railLayout) place(show bool) {
	x, w := int32(12), int32(160)
	if appearance.CompactRail {
		x, w = 10, 48
	}
	pos := int32(78)
	for _, key := range r.primary() {
		i := int(key)
		on := show && primarySlot(i) && r.visible(i)
		link := deskLinks[i]
		width := w
		if !appearance.CompactRail {
			width -= 34
		}
		moveHome(link.id, x, pos, width, 37)
		deskShow(controlID(link.id), on)
		arrow := idNavGroup + uintptr(homeGroups[i])
		moveHome(arrow, 138, pos, 34, 37)
		deskShow(controlID(arrow), on && !appearance.CompactRail)
		if primarySlot(i) && r.visible(i) {
			pos += 39
		}
	}
	deskShow(controlID(idPeopleTop105), false)
	order := r.tools()
	step := min(int32(39), (board.Bottom-58-pos-40)/6)
	if step < 28 {
		step = 39
	}
	for i := 0; i < 4+len(extraTools); i++ {
		id := toolAt(uint8(i)).id
		visible := false
		for j, k := range order {
			if int(k) == i {
				moveHome(id, x, pos+40+int32(j)*step, w, step-2)
				visible = true
			}
		}
		if (id == idFileSync || id == idRetouch) && !visible && pos+40+6*step <= board.Bottom-58 {
			row := int32(4)
			if id == idRetouch {
				row = 5
			}

			moveHome(id, x, pos+40+row*step, w, step-2)
			visible = true
		}
		deskShow(controlID(id), show && visible)
	}
}
func (r railLayout) divider() int32 {
	y := int32(352)
	for i := range r.primary() {
		if !primarySlot(i) || !r.visible(i) {
			y -= 39
		}
	}
	return y
}
