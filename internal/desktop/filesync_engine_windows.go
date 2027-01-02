package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const syncArchive = ".shijing-history"
const syncImages = "jpg jpeg jpe png gif bmp tif tiff webp avif heic heif jxl raw cr2 cr3 arw dng nef nrw orf raf rw2 pef srw psd"

type syncTask struct {
	Ends                    [2]syncEndpoint
	Name, A, B, Extensions  string
	Both, Recursive, Delete bool
	Kind, Frequency         int
	RemoteWorkers           int  `json:",omitempty"`
	FullCheck               bool `json:",omitempty"`
	Base                    map[string]string
}
type syncFile struct {
	Path, Hash string
	Size       int64
	Time       time.Time
	Pending    bool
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

func (f syncFile) exists() bool { return f.Pending || f.Hash != "" }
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
	if strings.TrimSpace(t.Name) == "" || t.A == "" || t.B == "" {
		return fmt.Errorf("请填写任务名并选择两个文件夹")
	}
	if t.Kind < 0 || t.Kind > 2 || t.Frequency < 0 || t.Frequency > 3 || t.Kind == 2 && len(t.filter()) == 0 {
		return fmt.Errorf("请检查文件类型和同步频率")
	}
	if t.remote() {
		return t.validateEndpoints()
	}
	if !filepath.IsAbs(t.A) || !filepath.IsAbs(t.B) {
		return fmt.Errorf("请选择两个本地文件夹")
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
	ctx     context.Context
	r       io.Reader
	meter   *syncMeter
	copying bool
}

func (r syncReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	n, e := r.r.Read(b)
	r.meter.advance(n, r.copying)
	return n, e
}

// Metadata covers transfers which did not require reading a second file.
// Retain compatibility with legacy SHA-256-only baselines.
func syncStamp(f syncFile) string {
	return strconv.FormatInt(f.Size, 10) + ":" + strconv.FormatInt(f.Time.UnixNano(), 10)
}
func syncIdenticalCount(base map[string]string) int {
	n := 0
	for k := range base {
		if !strings.HasPrefix(k, syncAlias) {
			n++
		}
	}
	return n
}
func syncBaseline(a, b syncFile) string { return syncStamp(a) + "|" + syncStamp(b) + "|" + a.Hash }
func syncUnchanged(base string, f syncFile, right bool) bool {
	if base == "" || !f.exists() {
		return false
	}
	left, rest, ok := strings.Cut(base, "|")
	if !ok {
		return f.Hash != "" && f.Hash == base
	}
	other, digest, _ := strings.Cut(rest, "|")
	if digest != "" && f.Hash != "" {
		return digest == f.Hash
	}
	if right {
		return other == syncStamp(f)
	}
	return left == syncStamp(f)
}
func syncRead(ctx context.Context, expected syncFile, out io.Writer, digest bool) (syncFile, error) {
	path := expected.Path
	i, e := os.Lstat(path)
	if e == nil && (i.Size() != expected.Size || !i.ModTime().Equal(expected.Time)) {
		return syncFile{}, fmt.Errorf("文件已变化，请重新扫描：%s", path)
	}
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
	meter := syncMeterFor(ctx)
	copying := out != nil
	phase := "校验同名文件"
	if copying {
		phase = "复制文件"
	}
	meter.begin(phase, path, i.Size())
	var h hash.Hash
	if digest {
		h = sha256.New()
		if out == nil {
			out = h
		} else {
			out = io.MultiWriter(h, out)
		}
	}
	reader := syncReader{ctx, f, meter, copying}
	var n int64
	if dest, ok := out.(*os.File); ok && i.Size() >= 8<<20 && !strings.EqualFold(filepath.VolumeName(dest.Name()), filepath.VolumeName(path)) {
		n, e = syncPipeline(reader, out, meter.buffer())
	} else {
		// Hide os.File.ReadFrom so the reusable buffer is actually used.
		n, e = io.CopyBuffer(struct{ io.Writer }{out}, reader, meter.buffer())
	}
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
	if h != nil {
		expected.Hash = fmt.Sprintf("%x", h.Sum(nil))
		expected.Pending = false
	}
	return expected, nil
}
func (t syncTask) scan(ctx context.Context) (syncPreview, error) {
	return t.compare(ctx, nil)
}

// Enumerate one directory pair at a time. Publish additions immediately,
// deferring all full-file comparisons until new files have been transferred.
func (t syncTask) compare(ctx context.Context, result *syncResult) (syncPreview, error) {
	p := syncPreview{Same: map[string]string{}}
	if e := t.validate(); e != nil {
		return p, e
	}
	for _, root := range []string{t.A, t.B} {
		if !privacyLocalPath(root) {
			return p, fmt.Errorf("请选择本地磁盘上的普通文件夹：%s", root)
		}
		if e := syncParents(root); e != nil {
			return p, e
		}
		if i, e := os.Stat(root); e != nil || !i.IsDir() {
			return p, fmt.Errorf("文件夹已不可用：%s", root)
		}
	}
	meter := syncMeterFor(ctx)
	filter := t.filter()
	dirs := []string{""}
	var pending, differing []syncChange
	for len(dirs) > 0 {
		rel := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		meter.begin("比对目录", filepath.Join(t.A, rel), 0)
		type pair struct {
			entries [2]os.DirEntry
			blocked bool
		}
		entries := map[string]pair{}
		var keys []string
		for side, root := range []string{t.A, t.B} {
			if err := ctx.Err(); err != nil {
				return p, err
			}
			dir := filepath.Join(root, rel)
			// ReadDir on a file handle avoids sorting large directories.
			f, e := os.Open(dir)
			if os.IsNotExist(e) && rel != "" {
				continue
			}
			if e != nil {
				return p, e
			}
			list, e := f.ReadDir(-1)
			f.Close()
			if e != nil {
				return p, e
			}
			for _, d := range list {
				if err := ctx.Err(); err != nil {
					return p, err
				}
				key := strings.ToLower(d.Name())
				if key == syncArchive || strings.HasPrefix(key, ".shijing-tmp-") {
					continue
				}
				item, ok := entries[key]
				if !ok {
					keys = append(keys, key)
				}
				if item.entries[side] != nil {
					return p, fmt.Errorf("存在仅大小写不同的同名文件：%s", d.Name())
				}
				item.entries[side] = d
				if d.Type()&os.ModeSymlink != 0 || !d.IsDir() && !d.Type().IsRegular() {
					item.blocked = true
				}
				entries[key] = item
			}
		}
		for _, name := range keys {
			if e := ctx.Err(); e != nil {
				return p, e
			}
			item := entries[name]
			if item.blocked {
				continue
			}
			a, b := item.entries[0], item.entries[1]
			if a == nil && !t.Both && !t.Delete {
				continue
			}
			first := a
			if first == nil {
				first = b
			}
			path := filepath.Join(rel, first.Name())
			if !t.Both && a != nil && b == nil && !a.IsDir() {
				// Reuse the target chosen by a previous one-way "keep both".
				key := strings.ToLower(path)
				alias := t.Base[syncAlias+key]
				if alias != "" && filepath.IsLocal(alias) && filepath.Base(alias) == alias {
					aliased := entries[strings.ToLower(alias)]
					if !aliased.blocked && aliased.entries[0] == nil && aliased.entries[1] != nil && !aliased.entries[1].IsDir() {
						b = aliased.entries[1]
						item.entries[1] = b
						p.Same[syncAlias+key] = alias
					}
				}
			}
			if a != nil && b != nil && a.IsDir() != b.IsDir() {
				return p, fmt.Errorf("文件与文件夹重名：%s", path)
			}
			if first.IsDir() {
				if t.Recursive {
					safe := true
					for _, d := range item.entries {
						if d != nil {
							i, e := d.Info()
							if e != nil {
								return p, e
							}
							if syncLink(i) {
								safe = false
							}
						}
					}
					if safe {
						dirs = append(dirs, path)
					}
				}
				continue
			}
			if filter != nil && !filter[filepath.Ext(name)] {
				continue
			}
			key := strings.ToLower(path)
			old := t.Base[key]
			if a == nil && !t.Both && old == "" {
				continue
			}
			c := syncChange{Left: syncFile{Path: filepath.Join(t.A, path)}, Right: syncFile{Path: filepath.Join(t.B, path)}}
			if b != nil {
				c.Right.Path = filepath.Join(t.B, rel, b.Name())
			}
			blocked := false
			for side, entry := range item.entries {
				if entry == nil {
					continue
				}
				info, e := entry.Info()
				if e != nil {
					return p, e
				}
				if syncLink(info) {
					blocked = true
					break
				}
				v := &c.Left
				if side == 1 {
					v = &c.Right
				}
				v.Size = info.Size()
				v.Time = info.ModTime()
				v.Pending = true
			}
			if blocked {
				continue
			}
			meter.discovered()
			if a != nil && b != nil || old != "" && t.Delete && (a == nil || t.Both) {
				if a != nil && b != nil && c.Left.Size == c.Right.Size {
					pending = append(pending, c)
				} else {
					differing = append(differing, c)
				}
				continue
			}
			c.Action = "新增"
			c.Reverse = a == nil
			src := &c.Left
			if c.Reverse {
				src = &c.Right
			}

			if result == nil {
				p.Rows = append(p.Rows, c)
				continue
			}
			_, dst := c.pair()
			if e := syncCopy(ctx, src, dst, false); e != nil {
				return p, fmt.Errorf("%s：%w", path, e)
			}
			p.Same[key] = syncBaseline(*src, *src)
			result.done++
			meter.completed(false)
		}
	}
	meter.comparing(len(pending) + len(differing))
	for _, c := range append(differing, pending...) {
		if err := ctx.Err(); err != nil {
			return p, err
		}
		key := strings.ToLower(syncRelative(t, c))
		old := t.Base[key]
		both := c.Left.exists() && c.Right.exists()
		if both && c.Left.Size == c.Right.Size {
			for _, f := range []*syncFile{&c.Left, &c.Right} {
				v, e := syncRead(ctx, *f, nil, true)
				if e != nil {
					return p, e
				}
				*f = v
			}
			if c.Left.Hash == c.Right.Hash {
				p.Same[key] = syncBaseline(c.Left, c.Right)
				meter.checked()
				meter.matched()
				if result != nil {
					result.identical++
				}
				continue
			}
		}
		meter.checked()
		leftSame, rightSame := syncUnchanged(old, c.Left, false), syncUnchanged(old, c.Right, true)
		switch {
		case !both:
			c.Reverse = !c.Right.exists()
			if leftSame || rightSame {
				c.Action = "删除"
			} else {
				c.Action = "冲突"
			}
		case !t.Both && c.Left.Size != c.Right.Size:
			c.Action = "更新"
		case rightSame && !leftSame:
			c.Action = "更新"
		case t.Both && leftSame && !rightSame:
			c.Action = "更新"
			c.Reverse = true
		default:
			c.Action = "冲突"
		}
		if result != nil && c.Action == "更新" {
			src, dst := c.pair()
			if e := syncCopy(ctx, &src, dst, false); e != nil {
				return p, e
			}
			p.Same[key] = syncBaseline(src, src)
			result.done++
			meter.completed(false)
			continue
		}
		p.Rows = append(p.Rows, c)
	}
	if result == nil {
		sort.Slice(p.Rows, func(i, j int) bool {
			a, b := p.Rows[i], p.Rows[j]
			if (a.Action == "冲突") != (b.Action == "冲突") {
				return a.Action == "冲突"
			}
			return a.Left.Path < b.Left.Path
		})
	}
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
func syncCopy(ctx context.Context, src *syncFile, dst syncFile, remove bool) error {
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
		actual, e := syncRead(ctx, *src, f, src.Hash != "" && dst.exists() && src.Size == dst.Size)
		if e == nil && dst.exists() {
			e = f.Sync()
		}
		if err := f.Close(); e == nil {
			e = err
		}
		if e != nil {
			return e
		}
		if src.Pending && (actual.Size != src.Size || !actual.Time.Equal(src.Time)) || !src.Pending && actual.Hash != src.Hash {
			return fmt.Errorf("来源已变化，请重新扫描")
		}
		*src = actual
		if e = os.Chtimes(temp, actual.Time, actual.Time); e != nil {
			return e
		}
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	var backup string
	if dst.exists() {
		if dst.Hash != "" && !remove && src.Size == dst.Size {
			check, e := syncRead(ctx, dst, nil, true)
			if e != nil {
				return e
			}
			if check.Hash != dst.Hash {
				return fmt.Errorf("目标已变化，请重新扫描")
			}
		} else {
			i, e := os.Lstat(dst.Path)
			if e != nil || !i.Mode().IsRegular() || syncLink(i) || i.Size() != dst.Size || !i.ModTime().Equal(dst.Time) {
				return fmt.Errorf("目标已变化，请重新扫描")
			}
		}
		var e error
		archive := filepath.Join(dir, syncArchive)
		if e = syncParents(archive); e != nil {
			return e
		}
		if e = os.MkdirAll(archive, 0755); e != nil {
			return e
		}
		// A Windows clock tick can cover multiple changes to the same file.
		// Reserve a unique directory atomically even on coarse clocks.
		version, e := os.MkdirTemp(archive, time.Now().Format("20060102-150405.000-"))
		if e != nil {
			return e
		}
		backup = filepath.Join(version, filepath.Base(dst.Path))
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
	meter := syncMeterFor(ctx)
	meter.applying(len(p.Rows))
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
			meter.completed(true)
			if t.Base[k] != "" {
				p.Same[k] = t.Base[k]
			}
			continue
		}
		src, dst := c.pair()
		if c.KeepBoth {
			if e = p.keepVersions(ctx, t, c, rel); e != nil {
				return done, skip, fmt.Errorf("%s：%w", rel, e)
			}
			done++
			meter.completed(false)
			continue
		}
		if e = syncCopy(ctx, &src, dst, c.Action == "删除"); e != nil {
			return done, skip, fmt.Errorf("%s：%w", rel, e)
		}
		if c.Action != "删除" {
			p.Same[k] = syncBaseline(src, src)
		}
		done++
		meter.completed(false)
	}
	return done, skip, nil
}

// Alternate between two bounded buffers on different volumes. Join the
// outstanding write before reusing its buffer, including on error/cancel.
func syncPipeline(r io.Reader, w io.Writer, buf []byte) (int64, error) {
	half := len(buf) / 2
	blocks := [2][]byte{buf[:half], buf[half:]}
	writes := make(chan []byte)
	result := make(chan error, 1)
	go func() {
		for b := range writes {
			n, e := w.Write(b)
			if e == nil && n != len(b) {
				e = io.ErrShortWrite
			}
			result <- e
		}
	}()
	defer close(writes)
	var total int64
	for i := 0; ; i++ {
		b := blocks[i%2]
		n, e := r.Read(b)
		if i > 0 {
			if err := <-result; err != nil {
				return total, err
			}
		}
		if n > 0 {
			writes <- b[:n]
			total += int64(n)
		}
		if e != nil || n == 0 {
			if n > 0 {
				if err := <-result; err != nil {
					return total, err
				}
			}
			if e == io.EOF {
				e = nil
			} else if e == nil {
				e = io.ErrNoProgress
			}
			return total, e
		}
	}
}
