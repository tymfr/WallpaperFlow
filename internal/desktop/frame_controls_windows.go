package desktop

import "fmt"

type viewerFrame struct {
	screen        monitor
	index         int
	stamp, length int64
	notice        string
}

func (f *viewerFrame) save(reset bool) {
	if renderer == nil || f.length == 0 || catViewer.loading != nil {
		return
	}
	if f.index >= len(displays.screens) || displays.screens[f.index] != f.screen {
		f.notice = tr("显示器已变化，请重新打开")
		return
	}
	path := catViewer.rating.path
	frame := catViewer.canvas.framing()
	frame.Stamp, frame.Length = f.stamp, f.length
	if reset {
		frame = framingSetting{}
	}
	if err := renderer.frames.save(path, f.screen.id, frame); err != nil {
		f.notice = tr("构图保存失败，请重试")
		return
	}
	f.notice = tr("已记住此屏构图")
	if reset {
		viewerAutoFrame(path)
		f.notice = tr("已恢复默认构图")
	}
	// Never interrupt rotation to redisplay an image the user has moved past.
	if panoramaActive() {
		f.notice = tr("已保存，退出全景跨屏后生效")
	} else if wall != nil && services && !privateMode() && !vaultLocked() && playlistPhoto(f.index) == path && flowPath(f.index) == path && len(wall.shown) == screenCount() {
		if err := applyCurrentGroup(wall.shown); err != nil {
			f.notice = tr("已保存，当前桌面应用失败")
		} else {
			wallpaperChanged()
			refreshPanel()
		}
	}
}
func frameControlRects(w int32) (save, reset, note rect) {
	x, y := w-214, int32(20)
	if w < 500 {
		y = 72
		x = w - 22
	}
	save = rect{x - 134, y, x, y + 44}
	reset = rect{x - 278, y, x - 144, y + 44}
	note = rect{max(8, x-465), y + 52, x, y + 86}
	return
}
func (f *viewerFrame) click(p point) bool {
	if f.length == 0 {
		return false
	}
	save, reset, _ := frameControlRects(catViewer.canvas.w)
	if !save.contains(p) && !reset.contains(p) {
		return false
	}
	f.save(reset.contains(p))
	return true
}
func (f *viewerFrame) paint(dc uintptr) {
	if f.length == 0 || catViewer.loading != nil {
		return
	}
	v := catViewer.canvas
	save, reset, note := frameControlRects(v.w)
	box(dc, save, 0x77ebd4, 0x77ebd4, 22)
	label(dc, save, tr("记住构图")+"  ·  S", smallFont, 0x09211f, 1)
	box(dc, reset, 0x101d2c, 0x35465b, 22)
	label(dc, reset, tr("默认构图")+"  ·  D", smallFont, 0xf2f7fc, 1)
	info := f.notice
	if info == "" {
		info = tr("滚轮缩放，拖动调整位置")
		if w, _ := v.size(); w > 1.5*float64(v.imageW) {
			info = tr("放大较多，清晰度可能下降")
		}
	}
	box(dc, note, 0x101d2c, 0x35465b, 17)
	label(dc, note, fmt.Sprintf(tr("显示器 %d"), f.index+1)+fmt.Sprintf("   ·   %.0f%%   ·   ", v.zoom*100)+info, smallFont, 0xd4e6f6, 1|0x8000)
}
func init() {
	for zh, en := range map[string]string{
		"记住构图": "Save frame", "默认构图": "Reset frame", "已记住此屏构图": "Frame saved", "已恢复默认构图": "Frame reset", "滚轮缩放，拖动调整位置": "Scroll to zoom, drag to pan", "放大较多，清晰度可能下降": "Zoom may soften details", "构图保存失败，请重试": "Could not save frame", "显示器已变化，请重新打开": "Display changed. Reopen the photo.", "已保存，退出全景跨屏后生效": "Saved. Exit panorama to apply.", "已保存，当前桌面应用失败": "Saved. Could not apply now.",
	} {
		english[zh] = en
	}
}
