package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

type sensitiveBook struct {
	Pending  map[string]int
	Reviewed map[string]bool
}

func loadSensitive() (sensitiveBook, error) {
	b := sensitiveBook{Pending: map[string]int{}, Reviewed: map[string]bool{}}
	err := readJSON("sensitive.json", &b)
	if b.Pending == nil {
		b.Pending = map[string]int{}
	}
	if b.Reviewed == nil {
		b.Reviewed = map[string]bool{}
	}
	return b, err
}
func sensitiveStart() {
	sensitiveFlags.Store(nil)
	if b, e := loadSensitive(); e == nil {
		sensitiveFlags.Store(&b.Pending)
	}
}
func (b *sensitiveBook) save() error {
	if e := atomicJSON(dataPath("sensitive.json"), b); e != nil {
		return e
	}
	pending := maps.Clone(b.Pending)
	sensitiveFlags.Store(&pending)
	portraitInvalidate()
	return nil
}

type riskRow struct {
	path, digest string
	flags        int
}
type riskReport struct {
	rows            []riskRow
	checked, missed int
	ocr             bool
	err             error
}

func riskScan(ctx context.Context, ocr bool, reviewed map[string]bool, progress *atomic.Int64) (res riskReport) {
	c := catalogLive.Load()
	if c == nil {
		res.err = errors.New("图库未启动")
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, e := initGraphics()
	if e != nil {
		res.err = e
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	var worker *riskOCR
	if ocr {
		worker, _ = riskOCRStart(ctx)
		res.ocr = worker != nil
		defer worker.close()
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	for i, k := range keys {
		if ctx.Err() != nil || aiPrivate.Load() {
			res.err = context.Canceled
			return
		}
		c.mu.RLock()
		row := c.rows[k]
		if row == nil || row.Broken || row.Digest == "" || reviewed[row.Digest] || vaultHidden(k) {
			c.mu.RUnlock()
			continue
		}
		r := *row
		c.mu.RUnlock()
		if !privacyLocalPath(r.Path) {
			continue
		}
		res.checked++
		progress.Store(int64(res.checked))
		flags := sensitiveText(filepath.Base(r.Path) + " " + strings.Join(r.Tags, " ") + " " + strings.Join(r.AutoTags, " "))
		if sensitiveGPS(r.Path) {
			flags |= riskGPS
		}
		if r.AI != nil && r.AI.People > 2 || slices.Contains(r.AutoTags, "合影") {
			flags |= riskPersonal
		}
		if privacyLocalPath(r.Thumb) {
			if im, _, _, e := catThumbnail(r.Thumb); e == nil && sensitiveQR(im) {
				flags |= riskQR
			}
		}
		if worker != nil {
			if more, ok := worker.inspect(r.Path); ok {
				flags |= more
			} else {
				res.missed++
			}
		}
		if flags != 0 {
			res.rows = append(res.rows, riskRow{r.Path, r.Digest, flags})
		}
		if i%8 == 0 {
			if err := productAIWait(ctx, 8*time.Millisecond); err != nil {
				res.err = err
				return
			}
		}
	}
	return
}

const (
	riskClass  = "WFLocalSensitive"
	riskWidth  = 828
	riskHeight = 521
	riskRun    = 8640 + iota
	riskList
	riskFilter
	riskView
	riskIgnore
	riskHide
	riskClose
	riskRestore
)

type riskUI struct {
	reviewWindow
	list, filter, ocr uintptr
	book              sensitiveBook
	rows              []riskRow
	shown             []int
	cancel            context.CancelFunc
	done              chan riskReport
	progress          atomic.Int64
}

var sensitive *riskUI
var riskRegistered bool

func sensitiveWindow() uintptr {
	if sensitive != nil {
		return sensitive.h
	}
	return 0
}
func closeSensitive() {
	if h := sensitiveWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openSensitive() error {
	if privateMode() {
		return nil
	}
	if sensitive != nil {
		displayForm(sensitive.h)
		return nil
	}
	if !riskRegistered {
		if err := register(riskClass, riskProc, whiteBrush); err != nil {
			return err
		}
		riskRegistered = true
	}
	b, err := loadSensitive()
	if err != nil {
		return err
	}
	h, err := centered(riskClass, tr("拾景 · 敏感图片复核"), riskWidth, riskHeight, 0x02c80000)
	if err != nil {
		return err
	}
	setupSensitive(h, b)
	displayForm(h)
	return nil
}
func setupSensitive(h uintptr, b sensitiveBook) {
	u := &riskUI{book: b}
	sensitive = u
	u.start(h)
	u.button(riskRun, "本地扫描", 648, 18, 154, 40)
	u.button(riskView, "预览所选", 466, 324, 145, 38)
	u.button(riskIgnore, "排除误报", 625, 324, 177, 38)
	u.button(riskHide, "移入私密相册", 466, 376, 336, 38)
	u.button(riskRestore, "重审误报", 466, 454, 147, 38)
	u.button(riskClose, "关闭", 627, 454, 175, 38)
	u.list = formControl(h, "LISTBOX", "", 0xa10101, 24, 130, 420, 292, riskList)
	u.filter = formCombo(h, 24, 82, 420, append([]string{"所有风险线索"}, riskTitles...), riskFilter)
	u.ocr = formControl(h, "BUTTON", tr("启用 Windows 本地 OCR"), 0x10003, 466, 81, 335, 31, 0)
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		for _, k := range c.paths {
			if r := c.rows[k]; r != nil && !vaultHidden(k) && b.Pending[r.Digest] != 0 {
				u.rows = append(u.rows, riskRow{r.Path, r.Digest, b.Pending[r.Digest]})
			}
		}
		c.mu.RUnlock()
	}
	u.notice = tr("仅显示线索，未命中不代表没有风险。")
	u.reload()
}
func (u *riskUI) reload() {
	u.shown = nil
	var names []string
	filter := selected(u.filter)
	for i, r := range u.rows {
		if vaultHidden(r.path) || u.book.Pending[r.digest] == 0 || filter != 0 && r.flags&(1<<(filter-1)) == 0 {
			continue
		}
		u.shown = append(u.shown, i)
		names = append(names, fmt.Sprintf("%04d     %s", i+1, filepath.Base(r.path)))
	}
	jobListSet(u.list, names, 0)
	u.update()
}
func (u *riskUI) selected() *riskRow {
	n := jobSelection(u.list)
	if n < 0 || n >= len(u.shown) {
		return nil
	}
	return &u.rows[u.shown[n]]
}
func (u *riskUI) update() {
	var flag uintptr
	if u.selected() != nil && u.done == nil {
		flag = 1
	}
	for _, id := range []uintptr{riskView, riskIgnore, riskHide} {
		user.NewProc("EnableWindow").Call(u.buttons[id], flag)
	}
	u.redraw()
}
func (u *riskUI) scan() {
	if u.done != nil {
		u.cancel()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan riskReport, 1)
	u.done, u.cancel = out, cancel
	u.progress.Store(0)
	u.notice = tr("本地扫描中…")
	setText(u.buttons[riskRun], tr("取消扫描"))
	user.NewProc("EnableWindow").Call(u.ocr, 0)
	user.NewProc("EnableWindow").Call(u.buttons[riskRestore], 0)
	u.update()
	user.NewProc("SetTimer").Call(u.h, 2, 300, 0)
	useOCR := ticked(u.ocr)
	reviewed := maps.Clone(u.book.Reviewed)
	go func() { out <- riskScan(ctx, useOCR, reviewed, &u.progress) }()
}
func (u *riskUI) poll() {
	select {
	case report := <-u.done:
		u.cancel()
		u.done = nil
		user.NewProc("KillTimer").Call(u.h, 2)
		setText(u.buttons[riskRun], tr("重新扫描"))
		user.NewProc("EnableWindow").Call(u.ocr, 1)
		user.NewProc("EnableWindow").Call(u.buttons[riskRestore], 1)
		if report.err != nil {
			u.notice = localizedJobMessage(report.err.Error())
			u.update()
			return
		}
		u.rows = report.rows
		for _, r := range u.rows {
			u.book.Pending[r.digest] = r.flags
		}
		u.notice = fmt.Sprintf(tr("扫描 %d 张，待复核 %d 张"), report.checked, len(u.rows))
		if ticked(u.ocr) && !report.ocr {
			u.notice += tr(" · OCR 不可用")
		}
		if report.missed > 0 {
			u.notice += fmt.Sprintf(tr(" · OCR 跳过 %d 张"), report.missed)
		}
		if e := u.book.save(); e != nil {
			u.notice = e.Error()
		}
		setSelection(u.filter, 0)
		u.reload()
	default:
		u.notice = fmt.Sprintf(tr("已检查 %d 张…"), u.progress.Load())
		u.redraw()
	}
}
func (u *riskUI) action(id uintptr) error {
	r := u.selected()
	switch id {
	case 2, riskClose:
		closeSensitive()
	case riskRun:
		u.scan()
	case riskList:
		u.update()
	case riskFilter:
		u.reload()
	case riskRestore:
		if u.done != nil {
			return nil
		}
		if !albumConfirm(u.h, tr("清除误报标记并重新扫描？")) || u != sensitive {
			return nil
		}
		u.book.Reviewed = map[string]bool{}
		if e := u.book.save(); e != nil {
			return e
		}
		u.scan()
	case riskHide, riskIgnore, riskView:
		if r == nil || u.done != nil || vaultHidden(r.path) || !privacyLocalPath(r.path) {
			return nil
		}
		if id == riskView {
			s := pageSequence(len(u.shown), jobSelection(u.list), func(i int) string { return u.rows[u.shown[i]].path })
			s.review = make(map[string]string, len(u.shown))
			for _, index := range u.shown {
				row := u.rows[index]
				s.review[row.path] = row.digest
			}
			return s.open(catFullScreen(), nil)
		}
		digest, e := albumFileHash(r.path)
		if e != nil || digest != r.digest {
			return errors.New("图片已变化，请刷新后重试。")
		}
		if id == riskHide {
			if !albumConfirm(u.h, tr("将所选图片加入私密相册？")+"\n"+r.path) || u != sensitive {
				return nil
			}
			if e = vaultHide([]string{r.path}); e != nil {
				return e
			}
		} else {
			if !albumConfirm(u.h, tr("将相同内容标为误报并允许甄选？")) || u != sensitive {
				return nil
			}
			u.book.Reviewed[digest] = true
			delete(u.book.Pending, digest)
		}
		if e = u.book.save(); e != nil {
			return e
		}
		u.reload()
	}
	return nil
}
func (u *riskUI) paint(dc uintptr) {
	box(dc, rect{0, 0, riskWidth, riskHeight}, bg, bg, 0)
	label(dc, rect{24, 8, 613, 63}, tr("敏感图片复核"), desk.title, ink, 0)
	box(dc, rect{466, 130, 803, 307}, white, studioLine, 14)
	title := tr("不自动展示原图")
	var tags []string
	if r := u.selected(); r != nil {
		title = filepath.Base(r.path)
		for i, t := range riskTitles {
			if r.flags&(1<<i) != 0 {
				tags = append(tags, tr(t))
			}
		}
	}
	label(dc, rect{484, 141, 787, 176}, title, boldFont, ink, 0x8000)
	studioWrap(dc, rect{484, 178, 788, 233}, strings.Join(tags, " · "), teal)
	studioWrap(dc, rect{484, 235, 788, 300}, tr("仅在本机检查。结果可能有误，原图不会自动移动。关闭窗口将停止检测。"), muted)
	studioWrap(dc, rect{24, 444, 448, 510}, u.notice, teal)
}
func riskProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := sensitive; u != nil && u.h == h {
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == riskRun || w == riskHide)
		case 0x135, 0x138:
			return formBackground(w)
		case wmTimer:
			if w == 2 {
				u.poll()
			}
			return 0
		case wmCommand:
			if !privateMode() && w&0xffff != 0 && w>>16 <= 1 {
				if e := u.action(w & 0xffff); e != nil && sensitive == u {
					u.notice = localizedJobMessage(e.Error())
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			u.quit()
			sensitive = nil
			return 0
		}
	}
	ret, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return ret
}
