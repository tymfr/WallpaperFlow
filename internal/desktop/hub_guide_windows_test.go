package desktop

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestOfflineGuideCoverage(t *testing.T) {
	previous := appearance.Language
	defer func() { appearance.Language = previous }()
	for _, language := range []int{0, 1, 2} {
		appearance.Language = language
		var all strings.Builder
		for section, topics := range offlineGuide {
			for index, topic := range topics {
				article := offlineText(section, index)
				if topic.zh == "" || topic.en == "" || len(topic.steps) != len(topic.stepsEN) || len(article) < 50 || strings.Contains(article, "://") {
					t.Fatal(language, section, index)
				}
				all.WriteString(article)
			}
		}
		if !strings.Contains(all.String(), "Ctrl+K") {
			t.Fatal("search shortcut")
		}
		if language == 0 {
			for _, key := range []string{"桌面 → 作品欣赏 → 私人精选", "图库 → 搜索与分类 → 智能整理", "隐私中心 → 本机数据 → 密码备份与恢复 → 仅迁移审美", "重启拾景生效", "跨设备迁移仅替换审美，保留本机设置", "Ctrl+Z", "每日计划", "审美档案"} {
				if !strings.Contains(all.String(), key) {
					t.Fatal(key)
				}
			}
		}
	}
	if offlineText(-1, 0) != "" || offlineText(1, 1000) != "" {
		t.Fatal("invalid topic")
	}
}

func TestOfflineGuideAndWelcomeNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	saved, oldWizard, oldLanguage := hub, wizard, appearance.Language
	defer func() { hub, wizard, appearance.Language = saved, oldWizard, oldLanguage }()
	appearance.Language = 0
	wizard = welcomeUI{}
	if !strings.Contains(welcomeFirstTip(), "示例") {
		t.Fatal("first run hint")
	}
	wizard.dirs = []string{"sample"}
	if !strings.Contains(welcomeFirstTip(), "离线") {
		t.Fatal("offline help hint")
	}
	wizard.second = true
	if !strings.Contains(welcomeFirstTip(), "Ctrl+K") {
		t.Fatal("discovery hint")
	}
	wizard.more = true
	if welcomeFirstTip() != "" {
		t.Fatal("advanced controls overlap hint")
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WFOfflineGuideTest"
	if err := register(cls, hubProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, hubWidth, hubHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupHub(h, idHelp)
	for _, section := range []int{0, 1, 0} {
		send(h, wmCommand, guideHow+uintptr(section), 0)
		if hub.section != section || int(send(hub.topic, 0x146, 0, 0)) != len(offlineGuide[section]) {
			t.Fatal("wrong group", section)
		}
		for i := range offlineGuide[section] {
			setSelection(hub.topic, i)
			send(h, wmCommand, guideTopic|1<<16, hub.topic)
			if editText(hub.article) != offlineText(section, i) {
				t.Fatal("wrong article", section, i)
			}
		}
	}
}
