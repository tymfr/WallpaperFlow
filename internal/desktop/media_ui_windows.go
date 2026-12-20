package desktop

import (
	"fmt"
	"strings"
)

const (
	mediaClass = "WallpaperFlowMedia"
	mediaW     = 618
	mediaH     = 494
	mediaPick  = 6650 + iota
	mediaSave
	mediaOff
)

var mediaForm struct {
	registered                                                      bool
	path, video, clock, date, calendar, power, full, screen, status uintptr
	ids                                                             []string
}

func openMedia() error {
	if privateMode() {
		return nil
	}
	if mediaWindow == 0 {
		if !mediaForm.registered {
			if err := register(mediaClass, mediaProc, whiteBrush); err != nil {
				return err
			}
			mediaForm.registered = true
		}
		h, err := centered(mediaClass, "拾景 · 动态桌面", mediaW, mediaH, 0x02c80000)
		if err != nil {
			return err
		}
		setupMedia(h)
	}
	displayForm(mediaWindow)
	return nil
}
func setupMedia(h uintptr) {
	mediaWindow = h
	text := func(value string, y int32, bold bool) uintptr {
		ctl := formControl(h, "STATIC", value, 0x4080, 24, y, 570, 26, 0)
		if bold {
			send(ctl, 0x30, boldFont, 1)
		}
		return ctl
	}
	check := func(title string, x, y, w int32, on bool) uintptr {
		ctl := formControl(h, "BUTTON", title, 0x10003, x, y, w, 30, 0)
		setTick(ctl, on)
		return ctl
	}
	button := func(id uintptr, title string, x, y, w int32) {
		formControl(h, "BUTTON", title, 0x1000b, x, y, w, 36, id)
	}
	o := mediaState.options
	text("动态桌面", 20, true)
	mediaForm.video = check("静音循环播放视频", 24, 57, 226, o.Video)
	choices := []string{"所有显示器"}
	mediaForm.ids = []string{""}
	current := 0
	for i, m := range displays.screens {
		choices = append(choices, fmt.Sprintf(tr("显示器 %d    %d × %d"), i+1, m.bounds.Right-m.bounds.Left, m.bounds.Bottom-m.bounds.Top))
		mediaForm.ids = append(mediaForm.ids, m.id)
		if m.id == o.Screen {
			current = i + 1
		}
	}
	if o.Screen != "" && current == 0 {
		choices = append(choices, "已断开的显示器")
		mediaForm.ids = append(mediaForm.ids, o.Screen)
		current = len(choices) - 1
	}
	mediaForm.screen = formCombo(h, 267, 58, 327, choices, 0)
	setSelection(mediaForm.screen, current)
	mediaForm.path = formControl(h, "EDIT", o.Path, 0x810080, 24, 105, 438, 30, 0)
	button(mediaPick, "浏览…", 477, 102, 117)
	text("支持系统可解码的 MP4 和 WebM，建议使用 1080p 视频。", 151, false)
	text("右上角组件", 198, true)
	mediaForm.clock = check("时钟", 24, 233, 131, o.Clock)
	mediaForm.date = check("日期", 173, 233, 144, o.Date)
	mediaForm.calendar = check("月历", 330, 233, 177, o.Calendar)
	text("自动暂停与恢复", 279, true)
	mediaForm.full = check("游戏或全屏应用", 24, 312, 226, o.PauseFull)
	mediaForm.power = check("电量 ≤ 25% 或节电模式", 263, 312, 331, o.PauseBattery)
	mediaForm.status = text(localizedMediaStatus(mediaState.note), 376, false)
	if mediaState.failure != "" {
		setText(mediaForm.status, localizedMediaStatus(mediaState.failure))
	}
	button(mediaOff, "全部关闭", 24, 433, 133)
	button(mediaSave, "保存并应用", 438, 433, 156)
}
func mediaAction(id uintptr) error {
	switch id {
	case 2:
		send(mediaWindow, wmClose, 0, 0)
	case mediaPick:
		h := mediaWindow
		path, err := chooseLocalFile(h, "video", editText(mediaForm.path))
		if err != nil {
			return err
		}
		if h == mediaWindow && path != "" {
			setText(mediaForm.path, path)
			setTick(mediaForm.video, true)
		}
	case mediaSave, mediaOff:
		o := mediaOptions{Path: strings.Trim(editText(mediaForm.path), "\""), Video: ticked(mediaForm.video), Clock: ticked(mediaForm.clock), Date: ticked(mediaForm.date), Calendar: ticked(mediaForm.calendar), PauseFull: ticked(mediaForm.full), PauseBattery: ticked(mediaForm.power), Screen: mediaForm.ids[selected(mediaForm.screen)]}
		if id == mediaOff {
			o.Video = false
			o.Clock = false
			o.Date = false
			o.Calendar = false
		}
		if err := o.validate(); err != nil {
			return err
		}
		if err := atomicJSON(dataPath("media.json"), o); err != nil {
			return err
		}
		mediaReset()
		mediaState.options = o
		mediaState.failure = ""
		mediaTick()
		if id == mediaOff {
			send(mediaWindow, wmClose, 0, 0)
		}
	}
	return nil
}
func mediaProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if h == mediaWindow && w>>16 == 0 && !privateMode() {
			if err := mediaAction(w & 0xffff); err != nil {
				setText(mediaForm.status, localizedMediaStatus(err.Error()))
			}
		}
	case wmDestroy:
		mediaWindow = 0
		mediaForm.status = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
