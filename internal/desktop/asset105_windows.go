package desktop

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const dc105 = "http://purl.org/dc/elements/1.1/"
const rdf105 = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"

func encodeTags105(tags []string) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="%s"><rdf:Description rdf:about="" xmlns:dc="%s"><dc:subject><rdf:Bag>`, rdf105, dc105)
	for _, s := range tags {
		b.WriteString("<rdf:li>")
		if e := xml.EscapeText(&b, []byte(s)); e != nil {
			return nil, e
		}
		b.WriteString("</rdf:li>")
	}
	b.WriteString("</rdf:Bag></dc:subject></rdf:Description></rdf:RDF></x:xmpmeta>")
	return b.Bytes(), nil
}
func decodeTags105(b []byte) ([]string, error) {
	if len(b) > 1<<20 {
		return nil, errPrivateData
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var tags []string
	var stack []xml.Name
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := len(stack)
			if n >= 32 {
				return nil, errPrivateData
			}
			if n >= 2 && stack[n-2] == (xml.Name{Space: dc105, Local: "subject"}) && stack[n-1] == (xml.Name{Space: rdf105, Local: "Bag"}) && t.Name == (xml.Name{Space: rdf105, Local: "li"}) {
				var v string
				if e = d.DecodeElement(&v, &t); e != nil {
					return nil, e
				}
				v = strings.TrimSpace(v)
				if len([]rune(v)) > 64 || strings.ContainsAny(v, "\r\n\x00") {
					return nil, errPrivateData
				}
				if v != "" && !slices.Contains(tags, v) {
					tags = append(tags, v)
				}
				if len(tags) > 32 {
					return nil, errPrivateData
				}
			} else {
				stack = append(stack, t.Name)
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.Directive:
			return nil, errPrivateData
		}
	}
	if len(tags) == 0 {
		return nil, fmt.Errorf("未发现可导入的 XMP 关键词。")
	}
	return tags, nil
}

func checkAsset105(p, d string, roots []string) error {
	if !privacyLocalPath(p) || vaultHidden(p) || sensitivePending(d) || validateAlbumPath(p, roots) != nil {
		return errLocalOnly
	}
	for dir := filepath.Dir(p); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if safeFolder(dir) != nil {
			return errLocalOnly
		}
	}
	if !regular105(p) {
		return errLocalOnly
	}
	v, e := curationHash(context.Background(), p)
	if e != nil || hex.EncodeToString([]byte(v)) != d {
		return fmt.Errorf("文件已变化，请刷新索引。")
	}
	return nil
}
func regular105(path string) bool {
	a, err := windows.GetFileAttributes(wide(path))
	return err == nil && a&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_DEVICE) == 0
}
func readXMP105(p string) ([]string, error) {
	if !regular105(p) {
		return nil, fmt.Errorf("未找到可用的同名 XMP 文件。")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil {
		return nil, e
	}
	return decodeTags105(b)
}
func writeXMP105(p string, tags []string) error {
	if len(tags) == 0 {
		return fmt.Errorf("请先在图库添加手动标签。")
	}
	b, e := encodeTags105(tags)
	if e != nil {
		return e
	}
	if _, e = decodeTags105(b); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(p), ".wf-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if windows.MoveFile(wide(f.Name()), wide(p)) != nil {
		return fmt.Errorf("写入失败，已有的 XMP 文件不会被覆盖。")
	}
	return nil
}
func versions105(rows []catalogRow, active string) []result105 {
	byKey := map[string][]int{}
	for i, r := range rows {
		k := r.SimilarTo
		if k == "" {
			k = r.DuplicateOf
		}
		if k == "" {
			k = r.Path
		}
		key := catKey(k)
		byKey[key] = append(byKey[key], i)
	}
	groups := []result105{}
	for _, list := range byKey {
		current := slices.ContainsFunc(list, func(i int) bool { return strings.EqualFold(active, rows[i].Path) })
		if len(list) < 2 && !current {
			continue
		}
		slices.SortStableFunc(list, func(i, j int) int {
			a, b := rows[i], rows[j]
			if a.HealthMark != b.HealthMark {
				if a.HealthMark {
					return 1
				}
				return -1
			}
			if a.Width*a.Height != b.Width*b.Height {
				if a.Width*a.Height > b.Width*b.Height {
					return -1
				}
				return 1
			}
			return b.Quality - a.Quality
		})
		g := result105{label: fmt.Sprintf("%d 张 · %s", len(list), filepath.Base(rows[list[0]].Path))}
		if current {
			g.label = "★ 当前 · " + g.label
		}
		var info strings.Builder
		seen := map[string]bool{}
		var extra int64
		for j, i := range list {
			r := rows[i]
			note := ""
			if seen[r.Digest] {
				note += " · 内容重复"
				extra += r.Size
			}
			seen[r.Digest] = true
			if r.HealthMark {
				note += " · 疑似水印"
			}
			fmt.Fprintf(&info, "%d   %d×%d · %.2f MB · 画质 %d%s   %s\n", j+1, r.Width, r.Height, float64(r.Size)/1e6, r.Quality, note, r.Path)
			g.refs = append(g.refs, galleryRef95{r.Path, r.Digest})
		}
		g.info = fmt.Sprintf("完全重复副本占用 %.2f MB · 优先检查第 1 张，结合水印风险、尺寸与画质排序。\n", float64(extra)/1e6) + info.String()
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b result105) int {
		if strings.HasPrefix(a.label, "★") != strings.HasPrefix(b.label, "★") {
			if strings.HasPrefix(a.label, "★") {
				return -1
			}
			return 1
		}
		return strings.Compare(a.label, b.label)
	})
	return groups
}
func openAssets105() error {
	groups := versions105(visibleRows105(), flowPath(flowSlot()))
	return showReport105(report105{input: true, title: "版本比较与关键词", summary: "当前壁纸和相似版本组 · 重复容量仅供复核。归档支持预览、命名副本、撤销。", hint: "下方填组内序号（默认 1）。XMP 仅交换手动关键词，同名文件不覆盖。", groups: groups, actions: []string{"导出 XMP", "导入 XMP", "归档与命名", "资产中心"}, handle: assetAction105})
}
func assetAction105(i int, g result105, index string) error {
	if i == 2 {
		return openCraft(idArchiveDesk)
	}
	if i == 3 {
		return openAssets95()
	}
	n := 1
	if index != "" {
		n, _ = strconv.Atoi(index)
	}
	if n < 1 || n > len(g.refs) {
		return fmt.Errorf("请输入有效的组内序号。")
	}
	ref := g.refs[n-1]
	r, ok := scoreRow(ref.path)
	if !ok || r.Digest != ref.digest {
		return errLocalOnly
	}
	side := strings.TrimSuffix(r.Path, filepath.Ext(r.Path)) + ".xmp"
	if e := checkAsset105(r.Path, r.Digest, current.Directories); e != nil {
		return e
	}
	tags := slices.Clone(r.Tags)
	verb := "新建 XMP"
	if i == 1 {
		var e error
		tags, e = readXMP105(side)
		if e != nil {
			return e
		}
		verb = "合并至图库"
	}
	h := reportUI105.h
	if !albumConfirm(h, fmt.Sprintf("%s？\r\n%s\r\n%s\r\n%s", verb, r.Path, side, strings.Join(tags, "、"))) || reportUI105.h != h || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	if e := checkAsset105(r.Path, r.Digest, current.Directories); e != nil {
		return e
	}
	next, ok := scoreRow(ref.path)
	if !ok || next.Digest != r.Digest || !slices.Equal(next.Tags, r.Tags) {
		return errLocalOnly
	}
	if i == 1 {
		latest, e := readXMP105(side)
		if e != nil || !slices.Equal(tags, latest) {
			return errLocalOnly
		}
		if e = catalogTags(r.Path, append(slices.Clone(r.Tags), tags...)); e != nil {
			return e
		}
	} else if e := writeXMP105(side, tags); e != nil {
		return e
	}
	setText(reportUI105.status, "已完成 · "+verb)
	return nil
}
