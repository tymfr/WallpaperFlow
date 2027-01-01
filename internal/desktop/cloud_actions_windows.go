package desktop

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"photo-rotator/internal/lanshare"
	"strconv"
	"strings"
	"time"
)

func (v *cloudHub20) command(id, event uintptr) {
	if event == 1 {
		switch id {
		case chDirection, chPeer:
			if i := selected(v.controls[chPeer]); i < len(v.peers) {
				v.peer = v.peers[i]
			}
			v.word = ""
			v.page = 0
			v.refresh(true)
		case chAction:
			cloudSet20(v.controls[chApply], "执行")
			deskShow(v.controls[chScore], v.tab == chTransfers && selected(v.controls[chAction]) == 1)
		}
		return
	}
	if id >= chTiles && id < chTiles+8 {
		i := int(id) - chTiles
		if i >= len(v.cards()) {
			return
		}
		card := v.cards()[i]
		if v.tab == chDevices {
			if card.key == "local" {
				if err := openLANShare(); err == nil {
					_ = openLANDetails(lanManage)
				}
				return
			}
			if card.key == "setup" {
				v.command(chSetup, 0)
				return
			}
			v.selected = card.key
			v.status(card.person.label() + "    ·    在下方选择操作后点「执行」")
			if event == 5 {
				v.showTransfers(card.key, 0, "")
				return
			}
		} else if event == 5 {
			v.full(card)
			return
		} else if event == 0 {
			if v.chosen[card.key] {
				delete(v.chosen, card.key)
			} else {
				v.chosen[card.key] = true
			}
			v.status(card.title + "    " + card.line)
		}
		v.redraw()
		return
	}
	if event != 0 {
		return
	}
	c := cloudCurrent20()
	var err error
	switch id {
	case 2:
		closeHub20()
		return
	case chSetup:
		err = openLANShare()
	case chProfile:
		if c == nil {
			v.status("请在「加入与目录」先启动共享，再选择要同步的资料。")
			return
		}
		personalOpen20(v.h, c.group)
	case chDevices, chTransfers, chReview:
		v.peer, v.word = "", ""
		setSelection(v.controls[chDirection], 0)
		v.status("")
		v.switchTo(id)
	case chPrev, chNext:
		if id == chPrev {
			v.page = max(0, v.page-1)
		} else if (v.page+1)*v.pageSize() < len(v.current) {
			v.page++
		}
		if v.tab == chDevices {
			v.selected = ""
		}
		if v.tab == chDevices && len(v.cards()) > 0 {
			v.selected = v.cards()[0].key
		}
		v.renderPage()
	case chRefresh:
		v.word = ""
		v.refresh(true)
	case chSync:
		if sharing == nil {
			err = openLANShare()
		} else {
			signalCloud20()
			v.status("已安排核对，进行中的传输会继续。")
		}
	case chSettings:
		if c == nil {
			err = openLANShare()
		} else {
			err = v.settings(c)
		}
	case chSelect:
		all := len(v.cards()) > 0
		for _, r := range v.cards() {
			all = all && v.chosen[r.key]
		}
		for _, r := range v.cards() {
			if all {
				delete(v.chosen, r.key)
			} else {
				v.chosen[r.key] = true
			}
		}
		v.redraw()
	case chOpen:
		for _, r := range v.current {
			if v.chosen[r.key] {
				v.full(r)
				return
			}
		}
		v.status("请先选择照片，也可以直接双击缩略图。")
	case chReset:
		err = openScoreRecycle()
	case chApply:
		action := selected(v.controls[chAction])
		switch v.tab {
		case chDevices:
			err = v.deviceAction(c, action)
		case chReview:
			err = v.review(c, action)
		case chTransfers:
			err = v.transferAction(c, action)
		}
	}
	if err != nil && v == hub20 {
		v.status(err.Error())
	}
}
func (v *cloudHub20) redraw() {
	for i := range v.cards() {
		user.NewProc("InvalidateRect").Call(v.controls[chTiles+uintptr(i)], 0, 0)
	}
	v.updateCounter()
}
func (v *cloudHub20) renderPage() {
	var paths []string
	for i := range 8 {
		btn := v.controls[chTiles+uintptr(i)]
		deskShow(btn, i < len(v.cards()))
		if i < len(v.cards()) {
			r := v.cards()[i]
			cloudSet20(btn, r.title)
			if r.path != "" {
				paths = append(paths, r.path)
			}
		}
	}
	if v.tab != chDevices {
		v.thumbs.update(paths)
	}
	v.redraw()
}
func (v *cloudHub20) full(card cloudCard20) {
	if !cloudPhotoOK20(card) {
		v.status("本机无原图、内容已变化或记录已过期。")
		return
	}
	if e := viewPhoto(card.path); e != nil {
		v.status(e.Error())
	}
}
func (v *cloudHub20) popup(btn uintptr, labels []string, checks []bool) int {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, s := range labels {
		flags := uintptr(0)
		if i < len(checks) && checks[i] {
			flags = 8
		}
		menuItem(menu, uintptr(i+1), s, flags)
	}
	r := windowBounds(v.controls[btn])
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(r.Left), uintptr(r.Bottom), 0, v.h, 0)
	if hub20 != v || privateMode() || vaultLocked() {
		return 0
	}
	return int(id)
}
func (v *cloudHub20) settings(c *cloudState20) error {
	x := c.cfg
	id := v.popup(chSettings, []string{"仅允许已批准的设备", "收发全组排除与回收请求", "电池、会议或全屏时自动降载", "不限速", "收发合计上限 1 MiB/s", "收发合计上限 5 MiB/s", "收发合计上限 20 MiB/s", "管理共享目录", "电脑与备注", "启动与共享码", "收发列表与搜索"}, []bool{x.Strict, x.Review, !x.ManualSpeed, x.Speed == 0, x.Speed == 1, x.Speed == 5, x.Speed == 20})
	if c != cloudCurrent20() || id == 0 {
		return nil
	}
	switch id {
	case 1:
		if !albumConfirm(v.h, "切换设备批准模式？开启时仅允许列表中已手动批准的电脑，其他电脑暂停传输。关闭后同码电脑可加入。只与可信设备共用共享码。") {
			return nil
		}
	case 2:
		if !x.Review && !albumConfirm(v.h, "向同组已启用此选项的设备发送排除或回收请求，并接收对方的请求？只按图片内容匹配，各台仍须确认。永久删除不会同步。") {
			return nil
		}
	case 8, 9, 11:
		if e := openLANShare(); e != nil {
			return e
		}
		return openLANDetails(map[int]uintptr{8: lanManage, 9: lanDevices, 11: lanRecords}[id])
	case 10:
		return openLANShare()
	}
	if c != cloudCurrent20() || v != hub20 || privateMode() || vaultLocked() {
		return nil
	}
	prev := c.cfg
	switch id {
	case 1:
		c.cfg.Strict = !x.Strict
	case 2:
		c.cfg.Review = !x.Review
		if !c.cfg.Review {
			c.cfg.Pending = map[string]cloudIntent20{}
			c.cfg.Out = map[string]cloudIntent20{}
		}
	case 3:
		c.cfg.ManualSpeed = !x.ManualSpeed
	case 4, 5, 6, 7:
		c.cfg.Speed = []int{0, 1, 5, 20}[id-4]
	}
	if e := c.persist(); e != nil {
		c.cfg = prev
		return e
	}
	sharing.disk.setLANSpeed(c.cfg.Speed, !c.cfg.ManualSpeed)
	c.invalidate()
	signalCloud20()
	v.refresh(true)
	v.status("已保存本组设置。关闭请求不恢复已处理的照片。")
	return nil
}
func (v *cloudHub20) deviceAction(c *cloudState20, action int) error {
	if c == nil {
		return openLANShare()
	}
	if action == 6 {
		if e := openLANShare(); e != nil {
			return e
		}
		return openLANDetails(lanDevices)
	}
	if action == 8 {
		path, err := selectedPreviewPath(desk.selected)
		if err != nil {
			return err
		}
		r, ok := ratingSource(path)
		if !ok || path == "" {
			return errors.New("当前照片尚未完成索引，请稍后重试")
		}
		id := v.popup(chApply, []string{"本机排除", "本机回收", "全组排除", "全组回收"}, nil)
		if id == 0 {
			return nil
		}
		return v.change(c, []cloudCard20{{digest: r.Digest, path: path}}, id+1)
	}
	var r cloudCard20
	for _, it := range v.current {
		if it.key == v.selected {
			r = it
			break
		}
	}
	if r.key == "local" {
		if e := openLANShare(); e != nil {
			return e
		}
		return openLANDetails(lanManage)
	}
	if r.key == "" || r.key == "setup" {
		return openLANShare()
	}
	switch action {
	case 0:
		v.showTransfers(r.key, 0, "")
	case 1, 2:
		if !r.person.online || r.stat.At.IsZero() || !sharing.disk.AllowDevice(r.person.id) {
			return errors.New("请先连接、允许设备并完成首次核对")
		}
		ids, info := r.stat.Need, "本机缺少 · 尚未收到的照片只显示摘要，选择后可优先接收。"
		if action == 2 {
			ids, info = r.stat.Offer, "对方缺少 · 对方下次同步时将按其接收规则补齐。"
		}
		v.showTransfers(r.key, 0, "")
		v.current = cloudDiff20(ids, c)
		clear(v.chosen)
		v.page = 0
		v.renderPage()
		v.status(info)
		cloudSet20(v.heading, "图库差异")
		if action == 1 {
			for i := range v.current {
				v.current[i].stat.Device = r.person.id
				v.current[i].stat.Failed = 1
			}
			setSelection(v.controls[chAction], 6)
			cloudSet20(v.controls[chApply], "优先接收")
		}
	case 3, 4:
		if r.person.id == "" {
			return errors.New("尚无稳定设备标识，请更新对端并重新连接")
		}
		before := c.cfg.Access
		c.cfg.Access = maps.Clone(before)
		if action == 3 {
			c.cfg.Access[r.person.id] = 1
		} else {
			c.cfg.Access[r.person.id] = -1
		}
		if e := c.persist(); e != nil {
			c.cfg.Access = before
			return e
		}
		signalCloud20()
		v.refresh(true)
		v.status("已更新设备许可。设备 ID 用于同组识别，移除不可信成员请更换共享码。")
	case 5:
		sharing.session.Retry(r.person.id, r.stat.Failures)
		signalCloud20()
		v.status("已安排优先重试。")
	case 7:
		hint := "已连接 · 如进度停滞，请检查接收目录、剩余空间和网络权限。"
		if !r.person.online {
			hint = "未发现 · 检查同一子网、共享码、系统时间、UDP/TCP 48536 及网络隔离。"
		} else if !sharing.disk.AllowDevice(r.person.id) {
			hint = "此设备尚未获准，请先选择「允许这台电脑」。"
		} else if r.stat.Error != "" {
			hint = r.stat.Error
		} else if !lanAvailable(lanAuto.cfg.destination()) {
			hint = "接收目录不可用，请打开「选项 → 管理共享目录」检查。"
		}
		v.status(hint)
	}
	return nil
}
func (v *cloudHub20) selection() []cloudCard20 {
	var out []cloudCard20
	for _, r := range v.current {
		if v.chosen[r.key] && (r.stat.At.IsZero() || time.Since(r.stat.At) < lanRetention) {
			out = append(out, r)
		}
	}
	return out
}
func (v *cloudHub20) transferAction(c *cloudState20, action int) error {
	rows := v.selection()
	if action == 7 {
		paths := []string{}
		for _, r := range v.current {
			if r.path != "" && !vaultHidden(r.path) && !sensitivePending(r.digest) && (r.stat.At.IsZero() || time.Since(r.stat.At) < lanRetention) {
				paths = append(paths, r.path)
			}
		}
		return openGalleryPaths95("同享 · 收发浏览", paths)
	}
	if len(rows) == 0 {
		return errors.New("请先选择要处理的图片")
	}
	if len(rows) > 50 {
		return errors.New("每次最多选择 50 张")
	}
	if action == 6 {
		if sharing == nil {
			return errors.New("请先启动同享")
		}
		n := 0
		for _, r := range rows {
			if id, ok := cloudID20(r.digest); ok && r.stat.Failed > 0 {
				sharing.session.Retry(r.stat.Device, []lanshare.ID{id})
				n++
			}
		}
		if n == 0 {
			return errors.New("请先选择接收失败或待收的照片")
		}
		signalCloud20()
		v.status(fmt.Sprintf("已安排优先接收 %d 张", n))
		return nil
	}
	return v.change(c, rows, action)
}
func (v *cloudHub20) change(c *cloudState20, rows []cloudCard20, action int) error {
	if v != hub20 || c != cloudCurrent20() || !vaultGalleryAllowed() || privateMode() || vaultLocked() {
		return errOffline
	}
	score := 0
	if action == 1 {
		var e error
		score, e = strconv.Atoi(editText(v.controls[chScore]))
		if e != nil || score < 0 || score > 100 {
			return errors.New("请输入 0 到 100 的整数评分")
		}
	}
	if action >= 4 && (c == nil || !c.cfg.Review) {
		return errors.New("请在「选项」开启全组排除与回收请求，其他电脑也需要开启")
	}
	if action >= 2 {
		s := map[int]string{2: "本机排除并取消收藏，保留原图", 3: "移入本机拾景回收站，停止自动补回", 4: "本机排除并取消收藏，同时发送全组排除请求", 5: "移入本机拾景回收站，同时发送全组回收请求"}[action]
		if !albumConfirm(v.h, fmt.Sprintf("%s？共选中 %d 项。\n%s\n其他设备需各自确认，不会永久删除。", s, len(rows), rows[0].path)) {
			return nil
		}
	}
	if v != hub20 || c != cloudCurrent20() || !vaultGalleryAllowed() || privateMode() || vaultLocked() {
		return errOffline
	}
	count := 0
	var last error
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.digest] {
			continue
		}
		seen[r.digest] = true
		if !cloudPhotoOK20(r) {
			last = errors.New("照片不可用或内容已变化")
			continue
		}
		if action >= 4 && (c.files[r.digest] != r.path || len(c.cfg.Out) >= 4096 || !c.cfg.Review) {
			last = errors.New("请核对共享目录或清理旧请求")
			continue
		}
		var e error
		switch action {
		case 0:
			if pathIndex(prefs.Favorites, r.path) < 0 {
				e = markFavorite(r.path)
			}
		case 1:
			if source, ok := ratingSource(r.path); ok && source.Digest == r.digest {
				e = savePhotoRating(r.path, source, score, false)
			} else {
				e = errors.New("请等待图库索引完成")
			}
		case 2, 3, 4, 5:
			e = processCloudPhoto20(r, action == 3 || action == 5)
		}
		if e != nil {
			last = e
			continue
		}
		if action >= 4 {
			c.cfg.Out[r.digest] = cloudIntent20{r.digest, lanshare.NewCode(), action == 5}
		}
		count++
	}
	if action >= 4 {
		c.invalidate()
		if e := c.persist(); e != nil {
			return errors.New("已处理本机照片，但保存请求失败")
		}
		signalCloud20()
	}
	v.redraw()
	msg := fmt.Sprintf("已处理 %d 张", count)
	if last != nil {
		msg += "  ·  部分跳过  " + last.Error()
	}
	v.status(msg)
	return nil
}
func processCloudPhoto20(r cloudCard20, bin bool) error {
	if !bin {
		if pathIndex(prefs.Excluded, r.path) >= 0 {
			return nil
		}
		return excludePhoto(r.path)
	}
	if e := checkWallpaperAction(r.path, true); e != nil {
		return e
	}
	info, e := os.Stat(r.path)
	if e != nil {
		return e
	}
	b, e := readRecycle()
	if e != nil {
		return e
	}
	return recycleWallpaper(&b, recycleRecord{Path: r.path, Digest: r.digest, Size: info.Size()}, -1)
}
func (v *cloudHub20) review(c *cloudState20, action int) error {
	if c == nil || !c.cfg.Review {
		return errors.New("请先启动同享并开启全组请求")
	}
	rows := v.selection()
	if len(rows) == 0 || len(rows) > 50 {
		return errors.New("请选择 1 至 50 项")
	}
	if action == 0 {
		var names []string
		for _, r := range rows {
			if !strings.HasPrefix(r.key, "self:") {
				names = append(names, r.title+" · "+r.path)
			}
		}
		if len(names) == 0 {
			return errors.New("发出的请求可撤回，请选择收到的请求")
		}
		if !albumConfirm(v.h, "确认按下列请求处理本机照片？排除会取消收藏，回收后可在本机恢复。\n"+strings.Join(names, "\n")) {
			return nil
		}
	}
	if hub20 != v || c != cloudCurrent20() || !c.cfg.Review || privateMode() || vaultLocked() || !vaultGalleryAllowed() {
		return errOffline
	}
	n := 0
	reason := ""
	for _, r := range rows {
		if action == 2 {
			if strings.HasPrefix(r.key, "self:") && c.cfg.Out[r.digest] == r.intent {
				delete(c.cfg.Out, r.digest)
				n++
			}
			continue
		}
		peer, _, _ := strings.Cut(r.key, ":")
		if c.cfg.Pending[r.key] != r.intent || strings.HasPrefix(r.key, "self:") {
			continue
		}
		if action == 0 {
			if !sharing.disk.AllowDevice(peer) || c.files[r.digest] != r.path || !cloudPhotoOK20(r) {
				reason = "未获许可或本机文件已变化"
				continue
			}
			if e := processCloudPhoto20(r, r.intent.Bin); e != nil {
				reason = e.Error()
				continue
			}
		}
		delete(c.cfg.Pending, r.key)
		c.cfg.Done[r.key+":"+r.intent.Token] = true
		n++
	}
	if e := c.persist(); e != nil {
		return e
	}
	c.invalidate()
	signalCloud20()
	v.refresh(true)
	v.status(fmt.Sprintf("已处理 %d 项 · 不符合条件的请求保留待核对  %s", n, reason))
	return nil
}
