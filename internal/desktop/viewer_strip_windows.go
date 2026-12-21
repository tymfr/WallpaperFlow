package desktop

import "fmt"

func (d *viewerDeck) tools() []viewerTool {
	v, s := catViewer.canvas, catViewer.sequence
	y := v.h - 242
	if s.focus {
		y = v.h - 195
	} else if s.undo != nil || s.lastPick != nil {
		y -= 46
	}
	if v.w < 490 || y < 185 || s.review != nil {
		return nil
	}
	text := iqText("播放  F5", "Play  F5")
	if d.playing {
		text = iqText("暂停  F5", "Pause  F5")
	}
	mode := []string{iqText("循环", "Loop"), iqText("随机", "Shuffle"), iqText("播完停止", "Once")}[d.order-deckLoop]
	buttons := []viewerTool{
		{action: 0x74, text: text},
		{action: 'O', text: fmt.Sprintf("%s  ·  %ds  ▾", mode, d.delay)},
		{action: 'L', text: iqText("胶片  L", "Strip  L")},
		{action: 'I', text: iqText("信息  I", "Info  I")},
	}
	if len(s.paths) < 2 {
		buttons = []viewerTool{{action: 'O', text: iqText("查看选项  ▾", "Options  ▾")}, buttons[3]}
	}
	margin := int32(22)
	if y < (v.h-64)/2+28 && y+38 > (v.h-64)/2-28 {
		margin = 72
	}
	width := min(int32(141), (v.w-2*margin)/int32(len(buttons)))
	for i := range buttons {
		x := (v.w-width*int32(len(buttons)))/2 + int32(i)*width
		buttons[i].box = rect{x + 3, y, x + width - 3, y + 38}
	}
	return buttons
}

func (d *viewerDeck) stripBounds() rect {
	if !d.strip || len(catViewer.sequence.paths) < 2 {
		return rect{}
	}
	tools := d.tools()
	if len(tools) == 0 || tools[0].box.Top < 233 {
		return rect{}
	}
	v := catViewer.canvas
	y := tools[0].box.Top - 94
	left := max(int32(38), (v.w-880)/2)
	if y < (v.h-64)/2+28 && y+85 > (v.h-64)/2-28 {
		left = max(int32(72), left)
	}
	return rect{left, y, v.w - left, y + 85}
}

func stripCells(area rect, n, index int) (first int, cells []rect, track rect) {
	if area.Right-area.Left < 120 || n < 2 {
		return
	}
	count := min(n, int((area.Right-area.Left-20)/84))
	first = max(0, min(index-count/2, n-count))
	width := min(int32(106), (area.Right-area.Left-16)/int32(count))
	for i := range count {
		left := (area.Left+area.Right-width*int32(count))/2 + int32(i)*width
		cells = append(cells, rect{left + 3, area.Top + 8, left + width - 3, area.Bottom - 21})
	}
	track = rect{area.Left + 13, area.Bottom - 17, area.Right - 13, area.Bottom - 2}
	return
}
func stripHit(area rect, p point, n, index int) int {
	first, cells, track := stripCells(area, n, index)
	if track.contains(p) {
		return min(n-1, int(float64(p.X-track.Left)*float64(n)/float64(track.Right-track.Left-1)))
	}
	for i, b := range cells {
		if b.contains(p) {
			return first + i
		}
	}
	return -1
}

func (d *viewerDeck) awaitingThumbs() bool {
	t := d.thumbs
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.queue) > 0 || t.loading != "" || t.dirty
}

func (d *viewerDeck) paint(dc uintptr) {
	r, s := &catViewer.rating, catViewer.sequence
	if r.hidden || s.review != nil || r.path == "" || privateMode() || vaultLocked() {
		return
	}
	for _, tool := range d.tools() {
		color, edge, ink := uintptr(0x101d2c), uintptr(0x375362), uintptr(0xf2f7fc)
		if tool.action == 0x74 || tool.action == 'L' && d.strip {
			color, edge, ink = 0x163832, 0x407665, 0x91f4dc
		}
		box(dc, tool.box, color, edge, 19)
		label(dc, tool.box, tool.text, smallFont, ink, 1|0x8000)
	}
	area := d.stripBounds()
	if area.Right == 0 {
		return
	}
	first, cells, track := stripCells(area, len(s.paths), s.index)
	if len(cells) == 0 {
		return
	}
	if d.thumbs == nil {
		d.thumbs = newGalleryThumbs()
	}
	box(dc, area, 0x0c1827, 0x375362, 18)
	// The sequence is immutable. Resolve eligible thumbnail keys only when
	// the visible slice changes, never once per drag or playback repaint.
	if d.firstThumb != first || len(d.thumbKeys) != len(cells) {
		d.firstThumb = first
		d.thumbKeys = make([]string, len(cells))
		for i := range cells {
			path := s.paths[first+i]
			if !s.allowed(path) || viewerPending(path) {
				continue
			}
			item := viewerItem(path)
			key := item.Thumb
			if key == "" {
				key = path
			}
			if !item.Broken && !vaultHidden(key) && privacyLocalPath(key) {
				d.thumbKeys[i] = key
			}
		}
	}
	keys := d.thumbKeys
	for i, cell := range cells {
		index := first + i
		path := s.paths[index]
		color := uintptr(0x23374a)
		if index == s.index {
			color = 0x75ead5
		}
		box(dc, cell, color, color, 7)
		inner := rect{cell.Left + 3, cell.Top + 3, cell.Right - 3, cell.Bottom - 3}
		if vaultHidden(path) || viewerPending(path) || vaultHidden(keys[i]) {
			keys[i] = ""
		}
		if key := keys[i]; key != "" {
			if im := d.thumbs.get(key); im != nil {
				drawGalleryImage(dc, im, inner)
				continue
			}
		}
		box(dc, inner, 0x17273b, 0x17273b, 2)
		label(dc, inner, fmt.Sprint(index+1), smallFont, 0xb1c4d8, 1)
	}
	if d.thumbs.update(keys) {
		user.NewProc("SetTimer").Call(catViewer.window, viewerPanelTimer, 120, 0)
	}
	track.Top += 6
	track.Bottom = track.Top + 3
	box(dc, track, 0x334a61, 0x334a61, 2)
	x := track.Left + int32(float64(s.index)*float64(track.Right-track.Left-7)/float64(len(s.paths)-1))
	box(dc, rect{track.Left, track.Top, x + 7, track.Bottom}, 0x77ebd4, 0x77ebd4, 2)
	box(dc, rect{x, track.Top - 2, x + 7, track.Bottom + 2}, 0xadfff0, 0xadfff0, 4)
}
