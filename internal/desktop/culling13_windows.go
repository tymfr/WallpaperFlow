package desktop

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/culling"
	"slices"
	"strings"
)

func jpeg13(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".jpg" || ext == ".jpeg"
}
func rawFile13(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".nef", ".nrw", ".arw", ".cr2", ".cr3", ".raf", ".orf", ".rw2", ".pef", ".srw", ".dng", ".3fr", ".iiq":
		return true
	}
	return false
}
func stem13(path string) string { return strings.ToLower(strings.TrimSuffix(path, filepath.Ext(path))) }
func recordRaw13(pairs map[string]string, path string) {
	key := stem13(path)
	if _, ok := pairs[key]; ok {
		pairs[key] = ""
		return
	}
	pairs[key] = path
}
func (u *cullStudio) showWeights13(on bool) {
	u.advanced = on
	for i := range cullFields {
		deskShow(u.controls[cuWeight+uintptr(i)], on)
	}
	deskShow(u.controls[cuApply], on)
	deskShow(u.controls[cuImport15], !on)
	setText(u.controls[cuAdvanced], map[bool]string{true: "收起权重", false: "选片权重"}[on])
}
func keeperSummary13(info []cullInfo, marks map[string]int) []string {
	type tally struct{ all, kept int }
	rows := map[string]tally{}
	raw := 0
	for _, v := range info {
		if v.raw13 != "" {
			raw++
		}
		if v.focal13 == "" {
			continue
		}
		r := rows[v.focal13]
		r.all++
		if marks[v.key] == cullKeep {
			r.kept++
		}
		rows[v.focal13] = r
	}
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if d := rows[b].all - rows[a].all; d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	out := []string{fmt.Sprintf("含 RAW   %d 组", raw), "焦距       保留 / 总数"}
	for _, k := range keys[:min(3, len(keys))] {
		r := rows[k]
		out = append(out, fmt.Sprintf("%s   %d/%d  %.0f%%", k, r.kept, r.all, float64(r.kept)*100/float64(r.all)))
	}
	if len(rows) == 0 {
		out = append(out, "暂无焦距记录")
	}
	return out
}

type rating13 struct {
	shot  culling.Shot
	raw   string
	stars int
}

func writeRating13(raw string, stars int) error {
	if !rawFile13(raw) || stars < 1 || stars > 5 {
		return os.ErrInvalid
	}
	dest := strings.TrimSuffix(raw, filepath.Ext(raw)) + ".xmp"
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="%d"/></rdf:RDF></x:xmpmeta>`, stars)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(dest)
	}
	return err
}
func exportRatings13(ctx context.Context, jobs []rating13) string {
	done, skip := 0, 0
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		s := j.shot
		if (!jpeg13(s.Path) && s.Path != j.raw) || stem13(s.Path) != stem13(j.raw) || !cullAllowed(s.Path) || !cullAllowed(j.raw) || sensitivePending(s.Digest) {
			skip++
			continue
		}
		st, err := os.Lstat(j.raw)
		if err != nil || !st.Mode().IsRegular() {
			skip++
			continue
		}
		hash, err := curationHash(ctx, s.Path)
		if err != nil || hex.EncodeToString([]byte(hash)) != s.Digest || ctx.Err() != nil || writeRating13(j.raw, j.stars) != nil {
			skip++
			continue
		}
		done++
	}
	return fmt.Sprintf("XMP 新建 %d 份 · 已存在、文件变化或不可写 %d 份 · 未处理 %d 份", done, skip, len(jobs)-done-skip)
}
func (u *cullStudio) exportStars13() {
	var jobs []rating13
	for i, s := range u.set.shots {
		v := u.set.info[i]
		if n := u.book.Stars[v.key]; n > 0 && n <= 5 && v.raw13 != "" && u.book.Marks[v.key] != cullReject {
			jobs = append(jobs, rating13{s, v.raw13, n})
		}
	}
	if len(jobs) == 0 {
		u.notice = "请给 RAW 或已配对的 JPG 打星。淘汰项和多 RAW 同名项会跳过。"
		return
	}
	if !albumConfirm(u.h, fmt.Sprintf("为本次扫描中 %d 个已打星的 RAW在原目录新建 .xmp 旁车文件？包括筛选外，跳过淘汰项和已有 XMP，不修改原图。", len(jobs))) || cullUI != u || privateMode() || !vaultGalleryAllowed() || u.stop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan string, 1)
	u.xmpDone = ch
	u.stop = cancel
	u.notice = "正在校验文件 并导出星级…"
	go func() { ch <- exportRatings13(ctx, jobs) }()
}
