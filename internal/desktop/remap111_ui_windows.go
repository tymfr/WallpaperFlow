package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type remapView111 struct {
	vault                                           *vaultIndex
	sensitive                                       *map[string]int
	h, old, dest, summary, report, apply, pick, add uintptr
	roots                                           []string
	ready                                           *remapPlan111
	task                                            chan remapResult111
	cancel                                          context.CancelFunc
}
type remapResult111 struct {
	plan   remapPlan111
	commit bool
	err    error
}

var remapUI111 *remapView111
var remapRegistered111 bool

func closeRemap111() {
	if u := remapUI111; u != nil {
		user.NewProc("DestroyWindow").Call(u.h)
	}
}
func openRemap111() error {
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	if remapUI111 != nil {
		displayForm(remapUI111.h)
		return nil
	}
	s, e := remapLocalRead111()
	if e != nil {
		return e
	}
	const cls = "WallpaperFlowLocalRemap111"
	if !remapRegistered111 {
		if e = register(cls, remapProc111, whiteBrush); e != nil {
			return e
		}
		remapRegistered111 = true
	}
	h, e := centered(cls, tr("拾景 · 目录映射与路径修复"), 770, 555, 0x02ca0000)
	if e != nil {
		return e
	}
	u := &remapView111{h: h, roots: s.roots(), vault: vaultProtected.Load(), sensitive: sensitiveFlags.Load()}
	remapUI111 = u
	themeFrame(h)
	setWindowIcons(h)
	albumText(h, "本机目录映射    /    修复失效路径", 24, 23, 530, true)
	u.add = albumButton(h, 6, "仅添加目录…", 587, 16, 159)
	albumText(h, "旧目录", 24, 78, 90, true)
	names := slices.Clone(u.roots)
	for i, name := range names {
		if pathIndex(s.cfg.Directories, name) < 0 {
			names[i] = "历史记录  ·  " + name
		}
	}
	u.old = formCombo(h, 114, 74, 632, names, 12)
	albumText(h, "新目录", 24, 134, 90, true)
	u.dest = albumText(h, "选择目标目录后，自动核对文件内容", 114, 134, 448, false)
	u.pick = albumButton(h, 3, "选择并预览…", 587, 124, 159)
	u.summary = albumText(h, "仅核对收藏、排除、安全壁纸、手动相册和摄影笔记中的照片。", 24, 191, 720, true)
	u.report = formControl(h, "EDIT", "选择旧目录和对应的新目录，可以同时修复改名的照片。\r\n\r\n旧目录离线时，使用已有的图库索引或笔记指纹。没有校验记录或副本不唯一时，保留旧路径。", 0xa00844, 24, 228, 722, 173, 0)
	formControl(h, "STATIC", "只修改本机绑定与可确认的引用，不复制或移动文件。应用前会创建备份。\r\n如果只需增加另一台电脑的图片目录，请点「仅添加目录」，再保存目录设置。", 0x80, 24, 420, 722, 55, 0)
	albumButton(h, 2, "关闭", 422, 490, 136)
	u.apply = albumButton(h, 4, "应用映射", 574, 490, 172)
	u.controls()
	displayForm(h)
	return nil
}
func (u *remapView111) controls() {
	enable := func(h uintptr, on bool) {
		var v uintptr
		if on {
			v = 1
		}
		user.NewProc("EnableWindow").Call(h, v)
	}
	idle := u.cancel == nil
	enable(u.old, idle)
	enable(u.pick, idle && len(u.roots) > 0)
	enable(u.add, idle)
	enable(u.apply, idle && u.ready != nil)
}

func (u *remapView111) start(job func(context.Context) remapResult111) {
	ctx, cancel := context.WithCancel(context.Background())
	task := make(chan remapResult111, 1)
	u.task, u.cancel = task, cancel
	u.ready = nil
	u.controls()
	setText(u.summary, "正在后台核对内容指纹，关闭窗口可以取消…")
	if id, _, e := user.NewProc("SetTimer").Call(u.h, 1, 140, 0); id == 0 {
		cancel()
		u.task, u.cancel = nil, nil
		u.controls()
		setText(u.summary, e.Error())
		return
	}
	go func() { task <- job(ctx) }()
}
func (u *remapView111) tick() {
	select {
	case res := <-u.task:
		user.NewProc("KillTimer").Call(u.h, 1)
		u.cancel()
		u.task, u.cancel = nil, nil
		defer u.controls()
		if res.err != nil {
			setText(u.summary, res.err.Error())
			return
		}
		if res.commit {
			if e := applyRemap111(res.plan); e != nil {
				setText(u.summary, e.Error())
				return
			}
			if matchUI111 != nil && matchUI111.active() {
				matchUI111.refresh("目录已更新。待索引完成后，请再次刷新。")
			}
			if journeyView110 != nil {
				journeyView110.refresh()
			}
			setText(u.summary, "映射已保存，图库正在重新扫描。")
			setText(u.report, "可在「资源中心 → 自动备份」恢复本机配置。")
			u.roots = nil
			setRawChoices(u.old, nil)
			return
		}
		p := &res.plan
		u.ready = p
		setText(u.summary, fmt.Sprintf("新目录 %d 张    ·    可修复 %d 项    ·    保留旧路径 %d 项（含冲突 %d 项）", p.count, len(p.paths), len(p.issues), p.conflicts))
		lines := slices.Clone(p.issues)
		for _, k := range remapSorted111(p.paths) {
			lines = append(lines, "可修复    "+p.req.refs[k].path+"  →  "+p.paths[k])
		}
		if len(lines) > 300 {
			lines = append(lines[:300], "仅列出前 300 条记录。")
		}
		if len(lines) == 0 {
			lines = []string{"没有需要迁移的照片引用。应用后将更新本机目录绑定。"}
		}
		setText(u.report, strings.Join(lines, "\r\n"))
	default:
	}
}
func (u *remapView111) action(id uintptr) error {
	if id == 2 {
		closeRemap111()
		return nil
	}
	if u.cancel != nil {
		return nil
	}
	switch id {
	case 12:
		u.ready = nil
		u.controls()
		setText(u.dest, "请选择对应的新目录")
		setText(u.report, "")
		setText(u.summary, "选择新目录后可预览匹配结果。")
	case 6:
		dir, e := chooseFolder(u.h, tr("添加图片目录"))
		if e != nil || dir == "" || remapUI111 != u {
			return e
		}
		if !rootOK111(dir) || privateMode() || !vaultGalleryAllowed() {
			return errLocalOnly
		}
		closeRemap111()
		addFolders(dir)
	case 3:
		i := selected(u.old)
		if i >= len(u.roots) {
			return nil
		}
		to, e := chooseFolder(u.h, tr("选择新目录并预览"))
		if e != nil || to == "" || remapUI111 != u {
			return e
		}
		u.ready = nil
		u.controls()
		setText(u.dest, to)
		setText(u.report, "")
		local, e := remapLocalRead111()
		if e != nil {
			return e
		}
		req, e := local.request(u.roots[i], to)
		if e != nil {
			return e
		}
		u.start(func(ctx context.Context) remapResult111 {
			p, e := buildRemap111(ctx, req)
			if e == nil {
				local.filter(&p)
			}
			return remapResult111{plan: p, err: e}
		})
	case 4:
		p := u.ready
		if p == nil {
			return nil
		}
		msg := fmt.Sprintf("将旧目录映射到新目录？\r\n%s\r\n→ %s\r\n\r\n修复 %d 项，保留 %d 项旧路径。新目录中的照片可能参与轮换。原文件保持不变。", p.req.from, p.req.to, len(p.paths), len(p.issues))
		if !albumConfirm(u.h, msg) || remapUI111 != u || u.ready != p || privateMode() || !vaultGalleryAllowed() {
			return nil
		}
		u.start(func(ctx context.Context) remapResult111 {
			return remapResult111{plan: *p, commit: true, err: p.validate(ctx)}
		})
	}
	return nil
}
func remapProc111(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := remapUI111; u != nil && u.h == h {
		if (msg == wmCommand || msg == wmTimer || msg == wmPaint) && (privateMode() || !vaultGalleryAllowed() || !localProtection.Load() || u.vault != vaultProtected.Load() || u.sensitive != sensitiveFlags.Load()) {
			closeRemap111()
			return 0
		}
		switch msg {
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			return drawControl(l)
		case wmTimer:
			u.tick()
			return 0
		case wmCommand:
			if w>>16 == 0 || w&0xffff == 12 && w>>16 == 1 {
				if e := u.action(w & 0xffff); e != nil && remapUI111 == u {
					setText(u.summary, e.Error())
				}
			}
			return 0
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			remapUI111 = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
