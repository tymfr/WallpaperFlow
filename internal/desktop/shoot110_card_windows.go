package desktop

import (
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Self-contained field notes. Never copy the source image, filesystem path,
// camera serial, GPS metadata, study notes or active HTML from the reference.
func (s shootPanel110) fieldCard110() string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'"><title>拾景 · 拍摄卡</title>
<style>body{max-width:38rem;margin:auto;padding:1.3rem;background:#101922;color:#eaf5fa;font:16px/1.6 system-ui}header{letter-spacing:.1em;color:#64ebcf}h1{font-size:1.6rem}article{background:#192632;padding:1rem;border-radius:1rem}svg{width:100%;display:block;color:#85a4b8}small{color:#ffcb87}p{border-bottom:1px solid #304252;padding-bottom:.7rem;margin:.7rem 0;overflow-wrap:anywhere}p:first-of-type{color:#68ead0} @media print{body,article,p:first-of-type,small,header{background:white;color:black}svg{background:#192632;print-color-adjust:exact}}</style>
<header>拾景 · 摄影工作台</header><h1>现场拍摄卡</h1><article><small>俯视与侧视示意 · 青色为机位，金色为主体</small>`)
	p := s.plan
	x, y := shootXY110(p.Azimuth)
	sub, cam, aim := s.side110()
	end := math.Max(-.04, math.Min(1.1, aim))
	tx := float64(312)
	if aim != end {
		tx = 199 + 113*(end-cam)/(aim-cam)
	}
	fmt.Fprintf(&b, `<svg viewBox="0 0 330 165" xmlns="http://www.w3.org/2000/svg" aria-label="机位与镜头方向"><g stroke="currentColor" fill="none"><circle cx="80" cy="70" r="55" stroke-dasharray="2 4"/><path d="M175 124H327"/></g><circle cx="80" cy="70" r="6" fill="#ffcb87"/><path d="M75 80L80 85L85 80" stroke="#ffcb87" fill="none"/><path d="M312 124V%.2f" stroke-width="5" stroke="#ffcb87"/><g fill="#68ead0" stroke="#68ead0"><path d="M80 70L%.2f %.2f M199 %.2fL%.2f %.2f"/><circle cx="%.2f" cy="%.2f" r="5"/><circle cx="199" cy="%.2f" r="5"/></g><g fill="#ddebf2" font-size="11" text-anchor="middle"><text x="80" y="151">站位 %+.0f°</text><text x="253" y="151">%s</text></g></svg></article>`, 124-sub*97, 80+x*55, 70+y*55, 124-cam*97, tx, 124-end*97, 80+x*55, 70+y*55, 124-cam*97, p.Azimuth, shootAngle110(p))
	b.WriteString(`<h2>布光试拍</h2><article><small>示例方案，现场按阴影方向调整</small><svg viewBox="0 0 330 130" xmlns="http://www.w3.org/2000/svg" aria-label="侧光与反光板示意"><path d="M55 88L152 46M278 90L178 46" stroke="#ffcb87" stroke-dasharray="4 4"/><circle cx="165" cy="40" r="12" fill="#ffcb87"/><g fill="#ddebf2" text-anchor="middle"><text x="165" y="19">主体</text><text x="50" y="109">主光</text><text x="165" y="120">相机</text><text x="275" y="109">反光板</text></g></svg>先只拍主光，再加入反光板。对比暗部层次与高光细节。</article><h2>现场检查</h2><p>□ 核对画面边缘　□ 放大看焦点　□ 检查高光</p>`)
	for _, line := range s.lines {
		b.WriteString("<p>" + html.EscapeString(line) + "</p>")
	}
	b.WriteString("<small>图示不按比例。未校准的机高和方向用平拍示意。先拍一张，再核对透视与留白。</small></html>")
	return b.String()
}

func (s shootPanel110) card110(dir string) (string, error) {
	if privateMode() || !vaultGalleryAllowed() || s.err != nil || len(s.lines) == 0 || vaultHidden(dir) || !filepath.IsAbs(dir) || !privacyLocalPath(dir) || filepath.Clean(dir) != dir {
		return "", errLocalOnly
	}
	for d := dir; d != filepath.Dir(d); d = filepath.Dir(d) {
		if safeFolder(d) != nil {
			return "", errLocalOnly
		}
	}
	f, e := os.CreateTemp(dir, "拾景拍摄卡-"+time.Now().Format("20060102-150405")+"-*.html")
	if e != nil {
		return "", e
	}
	_, e = f.WriteString(s.fieldCard110())
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(f.Name())
		return "", e
	}
	return f.Name(), nil
}
