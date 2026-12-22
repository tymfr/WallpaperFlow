package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
)

func galleryKey95(m message) bool {
	if (m.ID != 0x100 && m.ID != 0x104) || gallery.window == 0 || !belongs(gallery.window, m.Window) || gallery.view == nil {
		return false
	}
	var id uintptr
	switch {
	case m.ID == 0x104 && (m.WParam == 0x25 || m.WParam == 0x27) && keyPressed(18):
		id = gPrev95
		if m.WParam == 0x27 {
			id = gNext95
		}
	case m.ID == 0x100 && m.WParam == vkFullscreen:
		id = gView
	case m.ID == 0x100 && keyPressed(17) && !keyPressed(18) && slices.Contains([]uintptr{'T', 'W', 'D', 'N', 9}, m.WParam):
		if m.LParam&(1<<30) == 0 {
			if err := gallery.view.key(m.WParam, true, keyPressed(16)); err != nil {
				popupText(gallery.window, galleryError(err))
			}
		}
		return true
	default:
		return false
	}
	if m.LParam&(1<<30) == 0 {
		if err := galleryAction(id); err != nil {
			popupText(gallery.window, galleryError(err))
		}
	}
	return true
}

func (v *galleryView) switchTab95(index int) {
	b := &v.browser
	if index < 0 || index >= len(b.tabs) || index == b.active {
		return
	}
	v.savePage95()
	b.active = index
	v.restorePage95()
}

func (v *galleryView) browserAction95(id uintptr) error {
	b := &v.browser
	if privateMode() || !vaultGalleryAllowed() || len(b.tabs) == 0 {
		return nil
	}
	switch id {
	case gPrev95, gNext95:
		v.savePage95()
		if b.current().navigate(id == gNext95) {
			v.restorePage95()
		}
	case gNew95:
		return v.newTab95(tab95{page: galleryPosition{filter: 2, folded: v.folded}})
	case gClose95:
		if len(b.tabs) <= 1 {
			return nil
		}
		b.tabs = slices.Delete(b.tabs, b.active, b.active+1)
		b.active = min(b.active, len(b.tabs)-1)
		v.restorePage95()
	case gTabs95:
		var labels []string
		for i := range b.tabs {
			name := b.tabs[i].title()
			if i == b.active {
				name = "✓ " + name
			}
			labels = append(labels, name)
		}
		labels = append(labels, "", iqText("复制当前标签页", "Duplicate this tab"), iqText("关闭其他标签页", "Close other tabs"), iqText("浏览快捷键", "Browser shortcuts"))
		n := pickMenu(gallery.window, labels)
		if n <= 0 || gallery.view != v || len(b.tabs) == 0 {
			return nil
		}
		switch n - len(b.tabs) {
		case 2:
			v.savePage95()
			return v.newTab95(tab95{page: b.current().page, source: b.current().source})
		case 3:
			b.tabs = []tab95{*b.current()}
			b.active = 0
			v.updateTabs95()
		case 4:
			popupText(gallery.window, iqText("Ctrl + T  新标签页     Ctrl + W  关闭标签页\nCtrl + Tab  切换标签页，按住 Shift 反向\nAlt + ← / →  后退或前进\nCtrl + D  加入跨页对比（最多 4 张）\nCtrl + N  独立窗口     Enter  全屏查看", "Ctrl + T / W   New / close tab\nCtrl + Tab   Next tab, Shift to reverse\nAlt + ← / →   Back / forward\nCtrl + D   Pin up to 4 photos\nCtrl + N   Pop out     Enter   Fullscreen"))
		default:
			v.switchTab95(n - 1)
		}
	case gDetach95:
		var paths []string
		for _, t := range gallery.tiles {
			if len(t.group) > 0 {
				paths = append(paths, t.group...)
			} else {
				paths = append(paths, t.item.Path)
			}
		}
		refs := galleryRefs95(paths)
		if len(refs) == 0 {
			return noResults95()
		}
		current, _ := selectedTile()
		return openBoard95(gallerySource95{b.current().title(), refs}, current.item.Path)
	case gPin95:
		items := galleryBatch()
		if len(items) > 4 {
			return pinLimit95()
		}
		var paths []string
		for _, item := range items {
			paths = append(paths, item.Path)
		}
		return v.pin95(galleryRefs95(paths))
	case gCompare95:
		b.prunePins95()
		v.updateTabs95()
		choices := []string{iqText("加入所选图片    Ctrl + D", "Pin selection    Ctrl + D"), iqText("开始跨页对比", "Compare pins"), iqText("清空对比", "Clear pins"), ""}
		for _, pin := range b.pins {
			choices = append(choices, iqText("移除  ·  ", "Remove  ·  ")+filepath.Base(pin.path))
		}
		n := pickMenu(gallery.window, choices)
		if gallery.view != v || n == 0 {
			return nil
		}
		switch n {
		case 1:
			return v.browserAction95(gPin95)
		case 2:
			return v.comparePins95()
		case 3:
			b.pins = nil
		default:
			if i := n - 5; i >= 0 && i < len(b.pins) {
				b.pins = slices.Delete(b.pins, i, i+1)
			}
		}
		v.updateTabs95()
	default:
		if id >= gTab95 && id < gPin95 {
			v.switchTab95(b.first + int(id-gTab95))
		}
	}
	return nil
}
func noResults95() error {
	return fmt.Errorf("%s", iqText("没有可浏览的照片，请检查索引及隐私设置。", "No available photos. Check indexing and privacy settings."))
}
func pinLimit95() error {
	return fmt.Errorf("%s", iqText("跨页对比最多可加入 4 张图片，请先移除一张。", "Comparison supports up to four photos. Remove a pin first."))
}
func (b *browser95) prunePins95() {
	b.pins = slices.DeleteFunc(b.pins, func(ref galleryRef95) bool {
		_, ok := ref.item()
		return !ok
	})
}
func (v *galleryView) pin95(refs []galleryRef95) error {
	if len(refs) == 0 {
		return noResults95()
	}
	v.browser.prunePins95()
	next := slices.Clone(v.browser.pins)
	for _, ref := range refs {
		if !slices.Contains(next, ref) {
			next = append(next, ref)
		}
	}
	if len(next) > 4 {
		return pinLimit95()
	}
	v.browser.pins = next
	v.updateTabs95()
	return nil
}
func (v *galleryView) comparePins95() error {
	s := &gallerySource95{iqText("跨页对比", "Pinned photos"), slices.Clone(v.browser.pins)}
	if len(s.refs) < 2 {
		return fmt.Errorf("%s", iqText("请在不同页面按 Ctrl + D 加入至少两张照片。", "Press Ctrl + D in any tab to pin at least two photos."))
	}
	if len(s.items()) != len(s.refs) {
		return noResults95()
	}
	if err := v.openResults95(s.title, s.refs); err != nil {
		return err
	}
	if err := v.key('A', true, false); err != nil {
		return err
	}
	return v.toggleCompare()
}
