package desktop

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"strings"
)

const (
	idJourney110    = 28310
	idShoot110      = 28311
	journeyClass110 = "WallpaperFlowPersonalKit110"
)

var topics110 = []string{"审美档案与人工评分", "最低分与轮换策略", "行为学习记录", "收藏与排除", "相机和镜头", "摄影笔记与复拍指导"}
var policies110 = []string{"智能合并 · 冲突保留本机", "智能合并 · 冲突采用导入", "替换全部审美档案 · 其余合并优先导入"}

type journeyUI110 struct {
	h, policy, pass, repeat, summary, status, folder uintptr
	checks                                           [6]uintptr
}

var journeyView110 *journeyUI110
var journeyClassReady110 bool

func closeJourney110() {
	if u := journeyView110; u != nil {
		user.NewProc("DestroyWindow").Call(u.h)
	}
}
func openJourney110() error {
	if privateMode() {
		return errPrivateData
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if journeyView110 != nil {
		displayForm(journeyView110.h)
		return nil
	}
	if !journeyClassReady110 {
		if e := register(journeyClass110, journeyProc110, whiteBrush); e != nil {
			return e
		}
		journeyClassReady110 = true
	}
	h, e := centered(journeyClass110, tr("拾景 · 随身摄影档案"), 766, 652, 0x02ca0000)
	if e != nil {
		return e
	}
	u := &journeyUI110{h: h}
	journeyView110 = u
	themeFrame(h)
	setWindowIcons(h)
	albumText(h, "随身摄影档案    /    让另一台电脑认识我的照片", 24, 19, 713, true)
	albumButton(h, 6, "照片匹配中心", 24, 587, 180)
	albumButton(h, 7, "导出增量…", 220, 587, 154)
	albumText(h, "使用相同密码，选择已共享的完整档案作为基线。", 388, 592, 355, false)
	u.summary = albumText(h, "", 24, 54, 720, false)
	albumText(h, "01     选择要导出或接收的数据", 24, 99, 712, true)
	for i, name := range topics110 {
		b := formControl(h, "BUTTON", name, 0x10003, 25+int32(i%3)*241, 134+int32(i/3)*36, 235, 30, uintptr(20+i))
		u.checks[i] = b
		setTick(b, i != 5)
	}
	albumText(h, "勾选笔记会带走文字。携带相似匹配特征，不含原图、目录配置或人脸特征。", 24, 211, 726, false)
	albumText(h, "02     冲突处理", 24, 258, 201, true)
	u.policy = formCombo(h, 242, 255, 495, policies110, 12)
	setSelection(u.policy, 0)
	albumText(h, "勾选的最低分与轮换策略以导入值为准。行为学习开关保留本机设置。", 24, 295, 713, false)
	albumText(h, "03     档案密码", 24, 335, 180, true)
	albumText(h, "至少 8 个字符。导出时填两次，导入只填第一栏。", 239, 335, 501, false)
	for i, name := range []string{"档案密码", "再次输入"} {
		x := int32(24 + i*364)
		albumText(h, name, x, 380, 92, false)
		b := formControl(h, "EDIT", "", 0x108100a0, x+94, 374, 255, 34, uintptr(30+i))
		send(b, 0xc5, 128, 0)
		if i == 0 {
			u.pass = b
		} else {
			u.repeat = b
		}
	}
	albumButton(h, 3, "导出档案", 24, 429, 158)
	albumButton(h, 4, "导入与预览", 194, 429, 163)
	albumButton(h, 5, "定期导出…", 370, 429, 166)
	albumButton(h, 2, "关闭", 583, 429, 154)
	u.folder = albumText(h, "", 24, 478, 716, false)
	u.status = formControl(h, "STATIC", "", 0x80, 24, 512, 720, 66, 0)
	u.refresh()
	displayForm(h)
	return nil
}
func (u *journeyUI110) refresh() {
	t := tasteCurrent()
	setText(u.summary, fmt.Sprintf("本机    %d 套审美   ·   当前档案 %d 条评分   ·   最低分 %d   ·   %d 张待匹配", 1+len(t.Profiles), len(t.Ratings), prefs.ScoreGate.Minimum, len(prefs.Bind110)))
	if travelSync110.Path != "" {
		setText(u.folder, "定期导出 · "+travelSync110.Path)
		b, _, _ := user.NewProc("GetDlgItem").Call(u.h, 5)
		setText(b, "停止定期导出")
	} else {
		setText(u.folder, "使用密码加密 .wfbak，可通过 U 盘或本地同步目录交换。请另外保存原图。")
		b, _, _ := user.NewProc("GetDlgItem").Call(u.h, 5)
		setText(b, "定期导出…")
	}
	status := syncNotice110
	if _, e := os.Stat(dataPath("pending-restore.json")); e == nil {
		status = "已有待恢复档案。请正常退出并重启拾景后继续。"
	}
	setText(u.status, status)
}
func (u *journeyUI110) scope() uint {
	var mask uint
	for i, b := range u.checks {
		if ticked(b) {
			mask |= 1 << i
		}
	}
	return mask
}
func (u *journeyUI110) active() bool {
	return journeyView110 == u && localProtection.Load() && !privateMode() && vaultGalleryAllowed()
}
func preview110(d archivePayload) string {
	j := d.Journey
	var lines []string
	if j.Scope&shareTaste110 != 0 {
		var f tasteFile
		_ = json.Unmarshal(d.Files["taste.json"], &f)
		n := len(f.Ratings)
		for _, p := range f.Profiles {
			n += len(p.Ratings)
		}
		lines = append(lines, fmt.Sprintf("审美档案 %d 套，人工评分 %d 条", 1+len(f.Profiles), n))
	}
	if j.Scope&shareRules110 != 0 {
		txt := fmt.Sprintf("档案最低分 %d（%s）", j.Gate.Minimum, scoreBasisNames()[j.Gate.Basis])
		if j.Gate.HideUnknown {
			txt += "，跳过未评分"
		} else {
			txt += "，保留未评分"
		}
		if j.Rotation.Valid() {
			txt += "，包含轮换策略"
		}
		lines = append(lines, txt)
	}
	if j.Scope&shareEvents110 != 0 {
		lines = append(lines, fmt.Sprintf("行为学习记录 %d 条", len(j.Events)))
	}
	if j.Scope&shareMarks110 != 0 {
		n := 0
		for _, v := range j.Marks {
			if v == like110 {
				n++
			}
		}
		lines = append(lines, fmt.Sprintf("收藏 %d 张，排除 %d 张", n, len(j.Marks)-n))
	}
	if j.Scope&shareGear110 != 0 {
		lines = append(lines, fmt.Sprintf("器材 %d 套", len(j.Gear.Kits)))
	}
	if j.Scope&shareNotes110 != 0 {
		lines = append(lines, fmt.Sprintf("摄影笔记与练习 %d 条（含用户输入的文字）", len(j.Lessons)))
	}
	return strings.Join(lines, "\r\n")
}
func matchPreview110(j *journey110) (matched, waiting, conflicts int) {
	targets := map[string]uint8{}
	for k, v := range j.Marks {
		targets[k] = v
	}
	for k := range j.Lessons {
		targets[k] |= note110
	}
	waiting = len(targets)
	f := map[string]uint8{}
	for _, p := range prefs.Favorites {
		f[catKey(p)] = like110
	}
	for _, p := range prefs.Excluded {
		f[catKey(p)] = skip110
	}
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		for _, k := range c.paths {
			r := c.rows[k]
			if r == nil || r.Broken || targets[r.Digest] == 0 || vaultHidden(r.Path) || sensitivePending(r.Digest) || !pathUnder(r.Path, current.Directories) {
				continue
			}
			if x := targets[r.Digest] & 3; x != 0 && f[k] != 0 && f[k] != x {
				conflicts++
			}
			matched++
			waiting--
			delete(targets, r.Digest)
		}
	}
	return
}

func (u *journeyUI110) action(id uintptr) error {
	if id == 2 || !u.active() {
		closeJourney110()
		return nil
	}
	if id == 6 {
		return openMatch111()
	}
	if id < 3 || id > 5 && id != 7 {
		return nil
	}
	if id == 5 && travelSync110.Path != "" {
		if albumConfirm(u.h, "停止定期导出？已经保存的档案将保留。") && u.active() {
			if e := stopSync110(); e != nil {
				return e
			}
			u.refresh()
		}
		return nil
	}
	if product.saving != nil {
		return errors.New("请等待当前备份完成。")
	}
	if id == 4 {
		if _, e := os.Stat(dataPath("pending-restore.json")); !os.IsNotExist(e) {
			return errors.New("已有待恢复档案，请先退出并重启拾景。")
		}
	}
	scope := u.scope()
	if scope == 0 {
		return errors.New("请至少选择一类数据。")
	}
	pass, repeat := vaultEntry(u.pass), vaultEntry(u.repeat)
	defer clear(pass)
	defer clear(repeat)
	if !vaultPasswordValid(pass, true) {
		return errors.New("请输入至少 8 个字符的档案密码。")
	}
	if id != 4 && !hmac.Equal(pass, repeat) {
		return errors.New("两次密码不同。")
	}
	if id == 5 {
		return u.beginSync(scope, pass)
	}
	if id == 7 {
		return u.exportDelta111(scope, pass)
	}
	kind := "backup"
	if id == 4 {
		kind = "restore"
	}
	path, e := chooseLocalFile(u.h, kind, "")
	if e != nil || path == "" || !u.active() {
		return e
	}
	if id == 3 {
		a, omitted, e := collectJourney110(scope)
		if e != nil {
			return e
		}
		s := "导出以下数据？\r\n\r\n" + preview110(a.Payload)
		if omitted != 0 {
			s += fmt.Sprintf("\r\n跳过未索引或受保护的项目 %d 条", omitted)
		}
		if !albumConfirm(u.h, s) || !u.active() {
			return nil
		}
		if e = exportOffline(path, pass, a); e != nil {
			return e
		}
		setText(u.status, fmt.Sprintf("已导出加密档案 %.12s · %s", a.Digest, path))
		return nil
	}
	a, e := importOffline(path, pass)
	if e != nil {
		return e
	}
	policy := selected(u.policy)
	if j := a.Payload.Journey; j != nil && j.Base111 != "" && policy == 2 {
		return errors.New("增量包只能智能合并，请选择前两种冲突处理方式。")
	}
	sourceID := a.Digest
	a, e = chooseJourney110(a, scope, policy)
	if e != nil {
		return e
	}
	if photoStudio != nil {
		if e = photoStudio.flush(); e != nil {
			return e
		}
	}
	_, stats, e := journeyFiles110(appBase, a.Payload)
	if e != nil {
		return e
	}
	matched, waiting, conflicts := matchPreview110(a.Payload.Journey)
	prompt := fmt.Sprintf("导入预览   /   %s\r\n\r\n%s\r\n\r\n同名档案评分冲突 %d，笔记 %d，器材 %d\r\n收藏、排除与笔记已匹配 %d 张，待匹配 %d 张，标记冲突 %d 张。\r\n\r\n将先备份本机配置。确认后重启生效，不会替换目录和权限。", policies110[policy], preview110(a.Payload), stats.ratings, stats.notes, stats.gear, matched, waiting, conflicts+stats.marks)
	if id := a.Payload.Journey.Base111; id != "" {
		prompt = fmt.Sprintf("增量合并  ·  请确认已导入基线 %.12s。未包含的记录不变，删除不同步。\r\n\r\n%s", id, prompt)
	} else {
		prompt = fmt.Sprintf("档案编号 %.12s\r\n%s", sourceID, prompt)
	}
	if !albumConfirm(u.h, prompt) || !u.active() || product.saving != nil {
		return nil
	}
	if e = stageJourney110(a); e != nil {
		return e
	}
	setText(u.status, "已安排导入。请从托盘退出并重新启动拾景。缺少的照片会在索引后按内容关联。")
	return nil
}
func stageJourney110(a archiveEnvelope) error {
	if _, e := os.Lstat(dataPath("pending-restore.json")); !os.IsNotExist(e) {
		return errors.New("已有待恢复档案。")
	}
	if !validJourney110(a.Payload) || !localProtection.Load() || privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	if needsSetup {
		if _, e := os.Stat(dataPath("settings.json")); os.IsNotExist(e) {
			for _, name := range []string{"preferences.json", "taste.json", photoNotebookFile, coachData, "ai-settings.json", "dna.json", adaptiveFile} {
				if _, e = os.Stat(dataPath(name)); !os.IsNotExist(e) {
					return errors.New("本机已有数据，请先完成首次引导，再从设置导入以便备份。")
				}
			}
			return atomicJSON(dataPath("pending-restore.json"), a)
		}
	}
	return stageRestore(appBase, a, catalogLive.Load(), max(2, product.conf.Keep), func(int, int) bool { return true })
}
func journeyProc110(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := journeyView110; u != nil && h == u.h {
		switch msg {
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			return drawControl(l)
		case wmCommand:
			if w>>16 == 0 {
				if e := u.action(w & 0xffff); e != nil && u == journeyView110 {
					setText(u.status, e.Error())
				}
			}
			return 0
		case wmDestroy:
			journeyView110 = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
