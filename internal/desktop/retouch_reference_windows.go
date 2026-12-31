package desktop

import (
	"fmt"
	"slices"
)

func rtStyleName(s rtSettings) string {
	k := s.Beauty.Kind
	if k >= 1 && k <= len(rtLooks) {
		return rtLooks[k-1]
	}
	return "自定义"
}

func (u *rtUI) beginReference(path string) {
	ch := make(chan rtRefResult, 1)
	u.analyzing = ch
	u.notice = "正在分析参考图的皮肤与光影…"
	go func() {
		p, err := rtAnalyzeReference(path)
		ch <- rtRefResult{p, err, path}
	}()
}

func (u *rtUI) applyReference(profile rtProfile) {
	s := u.settings()
	if s.Beauty.Kind == 0 {
		saved := s.Body
		s = rtLook(1)
		s.Body = saved
	}
	if s.Match.Target.Count == 0 {
		s.Match = rtMatch{Strength: 85, Channels: [4]bool{true, true, true, true}}
	}
	s.Match.Target = profile
	u.remember()
	u.set(s)
	u.show = false
	u.compare = false
	u.refPanel = true
}

func (u *rtUI) saveStyle() error {
	s := u.settings()
	if s.Match.Target.Count == 0 {
		if err := atomicJSON(dataPath("portrait-preset.json"), s); err != nil {
			return err
		}
		u.custom = s
		u.notice = "已保存到「我的预设」"
		return nil
	}
	idx := slices.Index(u.references, s)
	if idx < 0 {
		next := append(slices.Clone(u.references), s)
		if err := atomicJSON(dataPath("portrait-styles.json"), next); err != nil {
			return err
		}
		idx = len(u.references)
		u.references = next
	}
	u.notice = fmt.Sprintf("已保存为「参考 %02d · %s」· 可在预设菜单中调用", idx+1, rtStyleName(s))
	return nil
}

func (u *rtUI) applySelected(s rtSettings, opts rtOptions) {
	for i := range u.items {
		if u.items[i].Selected {
			e := &u.items[i].Edit
			e.Options = opts
			e.Base = s
			e.Faces = nil
		}
	}
	u.undo = nil
	u.redo = nil
	u.changed()
}
