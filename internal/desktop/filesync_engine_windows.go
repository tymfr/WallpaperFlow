package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const syncArchive = ".shijing-history"
const syncImages = "jpg jpeg jpe png gif bmp tif tiff webp avif heic heif jxl raw cr2 cr3 arw dng nef nrw orf raf rw2 pef srw psd"

type syncTask struct {
	Name, A, B, Extensions  string
	Both, Recursive, Delete bool
	Kind, Frequency         int
	Base                    map[string]string
}
type syncFile struct {
	Path, Hash string
	Size       int64
	Time       time.Time
}
type syncChange struct {
	Left, Right       syncFile
	Action            string
	Reverse, KeepBoth bool
}
type syncPreview struct {
	Rows []syncChange
	Same map[string]string
}

func (c syncChange) pair() (syncFile, syncFile) {
	if c.Reverse {
		return c.Right, c.Left
	}
	return c.Left, c.Right
}
func (t syncTask) filter() map[string]bool {
	if t.Kind == 1 {
		return nil
	}
	s := syncImages
	if t.Kind == 2 {
		s = t.Extensions
	}
	m := map[string]bool{}
	for _, v := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return strings.ContainsRune(" ,;，；\t", r) }) {
		if ext := strings.TrimLeft(v, "*."); ext != "" {
			m["."+ext] = true
		}
	}
	return m
}
func (t syncTask) validate() error {
	if strings.TrimSpace(t.Name) == "" || !filepath.IsAbs(t.A) || !filepath.IsAbs(t.B) {
		return fmt.Errorf("请填写任务名并选择两个文件夹")
	}
	if t.Kind < 0 || t.Kind > 2 || t.Frequency < 0 || t.Frequency > 3 || t.Kind == 2 && len(t.filter()) == 0 {
		return fmt.Errorf("请检查文件类型和同步频率")
	}
	a, b := strings.ToLower(filepath.Clean(t.A)), strings.ToLower(filepath.Clean(t.B))
	for _, p := range [][2]string{{a, b}, {b, a}} {
		if r, e := filepath.Rel(p[0], p[1]); e == nil && (r == "." || filepath.IsLocal(r)) {
			return fmt.Errorf("不能同步相同或相互嵌套的目录")
		}
	}
	return nil
}
func syncLink(i os.FileInfo) bool {
	d, ok := i.Sys().(*syscall.Win32FileAttributeData)
	return i.Mode()&os.ModeSymlink != 0 || ok && d.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
func syncParents(dir string) error {
	for {
		i, e := os.Lstat(dir)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if e == nil && (!i.IsDir() || syncLink(i)) {
			return fmt.Errorf("目录无效或包含链接：%s", dir)
		}
		next := filepath.Dir(dir)
		if next == dir {
			return nil
		}
		dir = next
	}
}

type syncReader struct {
	ctx context.Context
	r   io.Reader
}

func (r syncReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(b)
}
func syncDigest(ctx context.Context, path string, out io.Writer) (syncFile, error) {
	i, e := os.Lstat(path)
	if e != nil {
		return syncFile{}, e
	}
	if !i.Mode().IsRegular() || syncLink(i) {
		return syncFile{}, fmt.Errorf("无法同步链接或特殊文件：%s", path)
	}
	f, e := os.Open(path)
	if e != nil {
		return syncFile{}, e
	}
	defer f.Close()
	h := sha256.New()
	if out != nil {
		out = io.MultiWriter(h, out)
	} else {
		out = h
	}
	n, e := io.Copy(out, syncReader{ctx, f})
	if e != nil {
		return syncFile{}, e
	}
	after, e := f.Stat()
	if e != nil {
		return syncFile{}, e
	}
	if n != i.Size() || !i.ModTime().Equal(after.ModTime()) || !os.SameFile(i, after) {
		return syncFile{}, fmt.Errorf("文件正在变化：%s", path)
	}
	return syncFile{path, fmt.Sprintf("%x", h.Sum(nil)), n, i.ModTime()}, nil
}
func (t syncTask) scan(ctx context.Context) (syncPreview, error) {
	p := syncPreview{Same: map[string]string{}}
	if e := t.validate(); e != nil {
		return p, e
	}
	filter := t.filter()
	files := map[string]syncChange{}
	for side, root := range []string{t.A, t.B} {
		if !privacyLocalPath(root) {
			return p, fmt.Errorf("请选择本地磁盘上的普通文件夹：%s", root)
		}
		if e := syncParents(root); e != nil {
			return p, e
		}
		e := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if path == root {
				if !d.IsDir() {
					return fmt.Errorf("请选择文件夹：%s", path)
				}
				return nil
			}
			i, e := d.Info()
			if e != nil {
				return e
			}
			if syncLink(i) || strings.EqualFold(d.Name(), syncArchive) || strings.HasPrefix(d.Name(), ".shijing-tmp-") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if !t.Recursive {
					return filepath.SkipDir
				}
				return nil
			}
			if filter != nil && !filter[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			rel, e := filepath.Rel(root, path)
			if e != nil {
				return e
			}
			key := strings.ToLower(rel)
			c := files[key]
			if side == 0 && c.Left.Hash != "" || side == 1 && c.Right.Hash != "" {
				return fmt.Errorf("存在仅大小写不同的同名文件：%s", rel)
			}
			if side == 1 && c.Left.Hash == "" && !t.Both && (!t.Delete || t.Base[key] == "") {
				return nil
			}
			v, e := syncDigest(ctx, path, nil)
			if e != nil {
				return e
			}
			if side == 0 {
				c.Left = v
				c.Right.Path = filepath.Join(t.B, rel)
			} else {
				c.Right = v
				if c.Left.Path == "" {
					c.Left.Path = filepath.Join(t.A, rel)
				}
			}
			files[key] = c
			return nil
		})
		if e != nil {
			return p, e
		}
	}
	for k, c := range files {
		a, b, old := c.Left.Hash, c.Right.Hash, t.Base[k]
		switch {
		case a == b:
			p.Same[k] = a
			continue
		case a == "" || b == "":
			c.Reverse = a == ""
			if old != "" && t.Delete && (a == "" || t.Both) {
				if a+b != old {
					c.Action = "冲突"
				} else {
					c.Action = "删除"
					c.Reverse = b == ""
				}
			} else {
				c.Action = "新增"
			}
		case old != "" && b == old:
			c.Action = "更新"
		case old != "" && a == old && t.Both:
			c.Action = "更新"
			c.Reverse = true
		default:
			c.Action = "冲突"
		}
		p.Rows = append(p.Rows, c)
	}
	sort.Slice(p.Rows, func(i, j int) bool {
		a, b := p.Rows[i], p.Rows[j]
		if (a.Action == "冲突") != (b.Action == "冲突") {
			return a.Action == "冲突"
		}
		return a.Left.Path < b.Left.Path
	})
	return p, nil
}

// MoveFile never overwrites a file that appeared after the preview.
func syncMove(a, b string) error {
	from, e := syscall.UTF16PtrFromString(a)
	if e != nil {
		return e
	}
	to, e := syscall.UTF16PtrFromString(b)
	if e != nil {
		return e
	}
	return syscall.MoveFile(from, to)
}
func syncCopy(ctx context.Context, src, dst syncFile, remove bool) error {
	dir := filepath.Dir(dst.Path)
	if e := syncParents(dir); e != nil {
		return e
	}
	if e := syncParents(filepath.Dir(src.Path)); e != nil {
		return e
	}
	var temp string
	if !remove {
		if e := os.MkdirAll(dir, 0755); e != nil {
			return e
		}
		f, e := os.CreateTemp(dir, ".shijing-tmp-")
		if e != nil {
			return e
		}
		temp = f.Name()
		defer os.Remove(temp)
		actual, e := syncDigest(ctx, src.Path, f)
		if e == nil {
			e = f.Sync()
		}
		if err := f.Close(); e == nil {
			e = err
		}
		if e != nil {
			return e
		}
		if actual.Hash != src.Hash {
			return fmt.Errorf("来源已变化，请重新扫描")
		}
		if e = os.Chtimes(temp, actual.Time, actual.Time); e != nil {
			return e
		}
	}
	var backup string
	if dst.Hash != "" {
		check, e := syncDigest(ctx, dst.Path, nil)
		if e != nil {
			return e
		}
		if check.Hash != dst.Hash {
			return fmt.Errorf("目标已变化，请重新扫描")
		}
		archive := filepath.Join(dir, syncArchive, time.Now().Format("20060102-150405.000000000"))
		if e = syncParents(archive); e != nil {
			return e
		}
		if e = os.MkdirAll(archive, 0755); e != nil {
			return e
		}
		backup = filepath.Join(archive, filepath.Base(dst.Path))
		if remove {
			if _, e = os.Lstat(src.Path); !os.IsNotExist(e) {
				return fmt.Errorf("来源已变化，请重新扫描")
			}
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		if e = syncMove(dst.Path, backup); e != nil {
			return e
		}
	}
	if remove {
		return nil
	}
	if e := syncMove(temp, dst.Path); e != nil {
		if backup != "" {
			if err := syncMove(backup, dst.Path); err != nil {
				return fmt.Errorf("%v，旧文件位于 %s", e, backup)
			}
		}
		return e
	}
	return nil
}
func (p syncPreview) apply(ctx context.Context, t syncTask) (int, int, error) {
	for _, root := range []string{t.A, t.B} {
		if !privacyLocalPath(root) {
			return 0, 0, errLocalOnly
		}
		if i, e := os.Stat(root); e != nil || !i.IsDir() {
			return 0, 0, fmt.Errorf("文件夹已不可用：%s", root)
		}
	}
	done, skip := 0, 0
	for _, c := range p.Rows {
		if e := ctx.Err(); e != nil {
			return done, skip, e
		}
		rel, e := filepath.Rel(t.A, c.Left.Path)
		if e != nil {
			return done, skip, e
		}
		k := strings.ToLower(rel)
		if c.Action == "冲突" || c.Action == "跳过" {
			skip++
			if t.Base[k] != "" {
				p.Same[k] = t.Base[k]
			}
			continue
		}
		src, dst := c.pair()
		if c.KeepBoth {
			ext := filepath.Ext(rel)
			copyName := strings.TrimSuffix(rel, ext) + time.Now().Format(" (副本 20060102-150405.000)") + ext
			if e = syncCopy(ctx, dst, syncFile{Path: filepath.Join(t.B, copyName)}, false); e != nil {
				return done, skip, e
			}
			if t.Both {
				if e = syncCopy(ctx, dst, syncFile{Path: filepath.Join(t.A, copyName)}, false); e != nil {
					return done, skip, e
				}
				p.Same[strings.ToLower(copyName)] = dst.Hash
			}
		}
		if e = syncCopy(ctx, src, dst, c.Action == "删除"); e != nil {
			return done, skip, fmt.Errorf("%s：%w", rel, e)
		}
		if c.Action != "删除" {
			p.Same[k] = src.Hash
		}
		done++
	}
	return done, skip, nil
}
