package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type proofJob18 struct {
	project int
	list    []inspirationShot
	dir     string
	html    bytes.Buffer
	index   int
	pending <-chan []byte
}

func proofID18(s inspirationShot) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("proof18/"+s.Digest)))[:12]
}
func receive18(p *inspirationProject, text string) (int, error) {
	fields := strings.Fields(text)
	bad := errors.New("选择码无效，或照片已不属于当前项目。")
	if len(fields) < 2 || len(fields) > 41 || fields[0] != "WF18" {
		return 0, bad
	}
	ids := map[string]int{}
	for i, s := range p.Shots {
		if s.Own && s.Digest != "" {
			ids[proofID18(s)] = i
		}
	}
	selected := map[int]bool{}
	for _, k := range fields[1:] {
		i, ok := ids[k]
		if !ok || selected[i] {
			return 0, bad
		}
		s := p.Shots[i]
		if sensitivePending(s.Digest) || vaultHidden(s.Path) || viewerPending(s.Path) {
			return 0, bad
		}
		selected[i] = true
	}
	for i := range selected {
		p.Shots[i].Pick18 = true
	}
	return len(selected), nil
}

const proofHead18 = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="Content-Security-Policy" content="default-src 'none';img-src data:;style-src 'unsafe-inline';script-src 'unsafe-inline';base-uri 'none';form-action 'none'"><title>拾景 · 作品校样</title><style>body{margin:auto;max-width:1280px;padding:24px;background:#161719;color:#eee;font:16px/1.65 system-ui}main{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(320px,100%),1fr));gap:20px}article{background:#232629;border:2px solid transparent;border-radius:10px;padding:10px}article:has(input:checked){border-color:#82b8f5}img{width:100%;height:42vh;object-fit:contain;cursor:zoom-in}label{display:block;padding:10px;cursor:pointer}footer{position:sticky;bottom:0;background:#161719;padding:14px 0}textarea{display:block;box-sizing:border-box;width:100%;background:#292d32;color:#d3e7ff;border:1px solid #63758a;padding:10px}dialog{padding:0;border:0;background:#161719;width:96vw}dialog img{height:86vh;cursor:zoom-out}dialog::backdrop{background:#000e}</style><h1>作品校样</h1><p>点击照片放大，勾选想保留的作品。请在关闭前复制底部选择码发给摄影师。此页面不会联网或自动发送。</p><main>`
const proofEnd18 = `</main><footer><b>已选 0 张</b><textarea readonly aria-label="选择码" placeholder="勾选后在这里复制选择码"></textarea></footer><dialog><img alt="选中作品大图"></dialog><script>const box=document.querySelector("textarea"),d=document.querySelector("dialog");document.addEventListener("change",()=>{const v=Array.from(document.querySelectorAll("input:checked"),i=>i.value);box.value=v.length?"WF18 "+v.join(" "):"";document.querySelector("b").textContent="已选 "+v.length+" 张 · 点击下方全选复制"});box.onclick=()=>box.select();document.querySelectorAll("article img").forEach(i=>i.onclick=()=>{d.querySelector("img").src=i.src;d.showModal()});d.onclick=()=>d.close()</script></html>`

func proofImage18(s inspirationShot) []byte {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if vaultHidden(s.Path) || !privacyLocalPath(s.Path) || sensitivePending(s.Digest) {
		return nil
	}
	token, e := initGraphics()
	if e != nil {
		return nil
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	check := func() bool {
		raw, e := curationHash(context.Background(), s.Path)
		return e == nil && hex.EncodeToString([]byte(raw)) == s.Digest
	}
	if !check() {
		return nil
	}
	im, e := renderOpen(s.Path, true)
	if e != nil {
		return nil
	}
	defer im.close()
	_, fit := renderLayout(im.size, renderSize{min(1440, im.size.w), min(1440, im.size.h)}, "fit")
	px, e := renderSample(im, im.size.box(), renderSize{fit.w, fit.h})
	if e != nil || !check() {
		return nil
	}
	for i := 0; i < len(px); i += 4 {
		px[i], px[i+2] = px[i+2], px[i]
		px[i+3] = 255
	}
	var b bytes.Buffer
	if jpeg.Encode(&b, &image.RGBA{Pix: px, Stride: fit.w * 4, Rect: image.Rect(0, 0, fit.w, fit.h)}, &jpeg.Options{Quality: 84}) != nil {
		return nil
	}
	return b.Bytes()
}
func (j *proofJob18) appendImage(data []byte) {
	if j.index == 0 {
		j.html.WriteString(proofHead18)
	}
	fmt.Fprintf(&j.html, `<article><img alt="作品 %02d" src="data:image/jpeg;base64,%s"><label><input type="checkbox" value="%s"> 选择作品 %02d</label></article>`, j.index+1, base64.StdEncoding.EncodeToString(data), proofID18(j.list[j.index]), j.index+1)
	j.index++
}
func (u *studyUI) startProof18(list []inspirationShot) error {
	if u.delivery18 != nil {
		u.delivery18 = nil
		setText(u.controls[proof18], "导出离线校样册")
		u.notice = "已取消导出。"
		return nil
	}
	var selected []inspirationShot
	for _, s := range list {
		if s.Stage18 == 2 {
			selected = append(selected, s)
		}
	}
	if len(selected) == 0 || len(selected) > 40 {
		return errors.New("请将 1–40 张作品标为「校样」，再导出。")
	}
	dir, e := chooseFolder(u.h, "保存离线校样册")
	if e != nil || dir == "" || photoStudio != u {
		return e
	}
	if !privacyLocalPath(dir) || vaultHidden(dir) {
		return errLocalOnly
	}
	if !albumConfirm(u.h, fmt.Sprintf("导出 %d 张「校样」照片的无加密预览到本地 HTML？文件持有人可以查看和保存图片。不会发送给任何人。", len(selected))) || photoStudio != u || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	u.delivery18 = &proofJob18{project: u.inspiration.index, list: selected, dir: dir}
	setText(u.controls[proof18], "取消导出")
	return nil
}
func (u *studyUI) advance18() {
	j := u.delivery18
	finish := func(s string) {
		u.delivery18 = nil
		setText(u.controls[proof18], "导出离线校样册")
		u.notice = s
		u.refresh()
	}
	if privateMode() || !vaultGalleryAllowed() || vaultHidden(j.dir) || !privacyLocalPath(j.dir) {
		finish("导出已停止。")
		return
	}
	if j.index < len(j.list) {
		s := j.list[j.index]
		if !u.stillProof18(s) || !studyAllowed(s.Path) || sensitivePending(s.Digest) || viewerPending(s.Path) {
			finish("作品不可用，未导出。")
			return
		}
		if j.pending == nil {
			ch := make(chan []byte, 1)
			j.pending = ch
			go func() { ch <- proofImage18(s) }()
			u.notice = fmt.Sprintf("正在生成预览 %d / %d", j.index+1, len(j.list))
			u.refresh()
			return
		}
		select {
		case data := <-j.pending:
			if len(data) == 0 {
				finish("原图已变更或无法读取，未导出。")
				return
			}
			j.appendImage(data)
			j.pending = nil
		default:
		}
		return
	}
	for _, s := range j.list {
		if !u.stillProof18(s) || !studyAllowed(s.Path) || sensitivePending(s.Digest) || viewerPending(s.Path) {
			finish("作品已不可用，未导出。")
			return
		}
	}
	j.html.WriteString(proofEnd18)
	name := "WallpaperFlow-" + time.Now().Format("20060102-150405") + ".html"
	path := filepath.Join(j.dir, name)
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		finish("无法新建校样册，请检查目录权限或稍后重试。")
		return
	}
	_, e = f.Write(j.html.Bytes())
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		os.Remove(path)
		finish("校样册写入失败。")
		return
	}
	finish("已导出 " + name)
}
func (u *studyUI) stillProof18(s inspirationShot) bool {
	i := u.delivery18.project
	if i < 0 || i >= len(u.book.Projects) {
		return false
	}
	for _, it := range u.book.Projects[i].Shots {
		if it.Path == s.Path && it.Digest == s.Digest && it.Own && it.Stage18 == 2 {
			return true
		}
	}
	return false
}
