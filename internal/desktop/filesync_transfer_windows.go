package desktop

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type remoteRun struct {
	ctx         context.Context
	task        syncTask
	side        [2]*syncStore
	meter       *syncMeter
	result      *syncResult
	pool        *remotePool
	fromPreview bool
}

func (t syncTask) runRemote(ctx context.Context, grant networkPermit, plan *syncPreview, r *syncResult) error {
	if err := t.validate(); err != nil {
		return err
	}
	ctx, stop, err := syncNetworkContext(ctx, grant)
	if err != nil {
		return err
	}
	defer stop()
	w := remoteRun{ctx: ctx, task: t, meter: syncMeterFor(ctx), result: r, fromPreview: plan != nil}
	w.meter.begin("连接服务器", t.Ends[0].label()+" ↔ "+t.Ends[1].label(), 0)
	if err := w.connect(); err != nil {
		return err
	}
	w.pool = &remotePool{lanes: []*remoteRun{&w}, limit: t.workerLimit()}
	defer func() {
		for _, lane := range w.pool.lanes {
			lane.close()
		}
	}()
	if plan == nil {
		r.plan = syncPreview{Same: map[string]string{}}
		if e := w.scan(); e != nil {
			return e
		}
		if r.preview {
			sort.SliceStable(r.plan.Rows, func(i, j int) bool { return r.plan.Rows[i].Action == "冲突" && r.plan.Rows[j].Action != "冲突" })
			return nil
		}
	} else {
		for _, s := range w.side {
			if _, err := s.list(""); err != nil {
				return err
			}
		}
		r.plan = *plan
		r.identical = syncIdenticalCount(plan.Same)
	}
	return w.execute()
}
func (w *remoteRun) hash(side int, f *syncFile) error {
	w.meter.begin("校验同名文件", f.Path, f.Size)
	r, e := w.side[side].read(f.Path)
	if e != nil {
		return e
	}
	h := sha256.New()
	n, e := io.CopyBuffer(h, syncReader{w.ctx, io.LimitReader(r, f.Size+1), w.meter, false}, w.meter.buffer())
	if e = errors.Join(e, r.Close()); e != nil {
		return e
	}
	if n != f.Size {
		return fmt.Errorf("文件大小已变化：%s", f.Path)
	}
	f.Pending = false
	f.Hash = fmt.Sprintf("%x", h.Sum(nil))
	return nil
}
func (w *remoteRun) check(side int, f syncFile) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	s := w.side[side]
	if err := s.ensureExisting(parentSync(f.Path)); err != nil {
		if !f.exists() && errors.Is(err, errSyncFolderMissing) {
			return nil
		}
		return err
	}
	now, e := s.lookup(f.Path)
	if e != nil {
		return e
	}
	if now.dir || now.exists() != f.exists() || now.Size != f.Size || !now.Time.Equal(f.Time) {
		return fmt.Errorf("文件已变化，请重新扫描：%s", f.Path)
	}
	return nil
}

var errSyncFolderMissing = errors.New("目录不存在")

func (s *syncStore) ensureExisting(dir string) error {
	if s.dirs[dir] || dir == "" {
		return nil
	}
	if err := s.ensureExisting(parentSync(dir)); err != nil {
		return err
	}
	entry, err := s.lookup(dir)
	if err != nil {
		return err
	}
	if !entry.exists() {
		return fmt.Errorf("%w：%s", errSyncFolderMissing, dir)
	}
	if !entry.dir {
		return fmt.Errorf("目录已变化：%s", dir)
	}
	s.dirs[dir] = true
	return nil
}

// A size-only match must not masquerade as a verified copy. It can help
// identify a later change in length, but cannot justify deleting the remaining
// file or resolving two different digests in a subsequent full comparison.
const syncSizeOnly = "size-only:"

func (w *remoteRun) skipContent(old string, c syncChange) (string, bool) {
	if w.task.FullCheck || c.Left.Size != c.Right.Size {
		return "", false
	}
	if c.Left.Path == c.Right.Path {
		// Keep the last confirmed baseline so full checks can still detect
		// a same-size edit after any number of quick scans.
		if old != "" && !strings.HasPrefix(old, syncSizeOnly) && w.task.Base[syncAlias+strings.ToLower(c.Left.Path)] == "" {
			return old, true
		}
		return syncSizeOnly + syncBaseline(c.Left, c.Right), true
	}
	// A numbered copy from "keep both" is not a same-name match.
	if w.unchanged(old, c) {
		return old, true
	}
	return "", false
}

// Use both endpoint stamps from the last successful match. The two clocks
// need not agree. Legacy hashes, missing times and coarse FTP LIST dates
// cannot establish an unchanged pair.
func (w *remoteRun) unchanged(old string, c syncChange) bool {
	if old == "" || w.task.FullCheck || c.Left.Time.IsZero() || c.Right.Time.IsZero() {
		return false
	}
	if alias := w.task.Base[syncAlias+strings.ToLower(c.Left.Path)]; alias != "" && alias != path.Base(c.Right.Path) {
		return false
	}
	for _, s := range w.side {
		if s.ftp != nil && !s.ftp.IsTimePreciseInList() {
			return false
		}
	}
	return syncUnchanged(old, c.Left, false) && syncUnchanged(old, c.Right, true)
}

type remoteDir struct {
	dir         string
	left, right bool
}

func (w *remoteRun) scan() error {
	stack := []remoteDir{{"", true, true}}
	var equalSize, other []syncChange
	t := w.task
	filter := t.filter()
	for len(stack) > 0 {
		// Read a bounded batch of directories. All comparison decisions
		// are made by the coordinator before any destination is modified.
		n := min(len(stack), w.pool.limit)
		batch := stack[len(stack)-n:]
		stack = stack[:len(stack)-n]
		listings := make([][2]map[string]syncEntry, n)
		if err := w.parallel(n, func(lane *remoteRun, j int) error {
			d := batch[j]
			lane.meter.begin("比对目录", "/"+d.dir, 0)
			for i, present := range []bool{d.left, d.right} {
				if !present {
					continue
				}
				if err := w.ctx.Err(); err != nil {
					return err
				}
				rows, e := lane.side[i].list(d.dir)
				if e != nil {
					return fmt.Errorf("%s /%s：%w", t.Ends[i].label(), d.dir, e)
				}
				listings[j][i] = rows
			}
			return nil
		}); err != nil {
			return err
		}
		for _, lists := range listings {
			names := map[string]bool{}
			for k := range lists[0] {
				names[k] = true
			}
			if t.Both || t.Delete {
				for k := range lists[1] {
					names[k] = true
				}
			}
			for name := range names {
				if e := w.ctx.Err(); e != nil {
					return e
				}
				if name == syncArchive || strings.HasPrefix(name, ".shijing-tmp-") {
					continue
				}
				a, b := lists[0][name], lists[1][name]
				if a.blocked || b.blocked {
					continue
				}
				rel := a.Path
				if rel == "" {
					rel = b.Path
				}
				if a.exists() && b.exists() && (a.dir != b.dir || a.Path != b.Path) {
					return fmt.Errorf("目录与文件重名或大小写不一致：%s", rel)
				}
				if a.dir || b.dir {
					if t.Recursive {
						stack = append(stack, remoteDir{rel, a.dir, b.dir})
					}
					continue
				}
				if filter != nil && !filter[path.Ext(name)] {
					continue
				}
				key := strings.ToLower(rel)
				old := t.Base[key]
				if !a.exists() && !t.Both && (!t.Delete || old == "") {
					continue
				}
				if a.exists() && !b.exists() && !t.Both {
					alias := t.Base[syncAlias+key]
					k := strings.ToLower(alias)
					if syncNameOK(alias) && !lists[0][k].exists() {
						v := lists[1][k]
						if v.exists() && !v.blocked && !v.dir {
							b = v
							w.result.plan.Same[syncAlias+key] = alias
						}
					}
				}
				if !a.exists() {
					a.Path = rel
				}
				if !b.exists() {
					b.Path = rel
				}
				c := syncChange{Left: a.syncFile, Right: b.syncFile}
				w.meter.discovered()
				if a.exists() && b.exists() {
					if a.Size == b.Size {
						if baseline, ok := w.skipContent(old, c); ok {
							w.result.plan.Same[key] = baseline
							w.result.identical++
							w.meter.reused()
							continue
						}
						equalSize = append(equalSize, c)
					} else {
						other = append(other, c)
					}
				} else if old != "" && t.Delete && (!a.exists() || t.Both) {
					other = append(other, c)
				} else {
					c.Action = "新增"
					c.Reverse = !a.exists()
					w.result.plan.Rows = append(w.result.plan.Rows, c)
				}
			}
		}
	}
	w.meter.comparing(len(equalSize))
	if err := w.parallel(len(equalSize), func(lane *remoteRun, i int) error {
		c := &equalSize[i]
		if err := lane.hash(0, &c.Left); err != nil {
			return err
		}
		if err := lane.hash(1, &c.Right); err != nil {
			return err
		}
		w.meter.checked()
		if c.Left.Hash == c.Right.Hash {
			w.pool.results.Lock()
			w.result.plan.Same[strings.ToLower(c.Left.Path)] = syncBaseline(c.Left, c.Right)
			w.result.identical++
			w.pool.results.Unlock()
			w.meter.matched()
		}
		return nil
	}); err != nil {
		return err
	}
	for _, c := range append(other, equalSize...) {
		if e := w.ctx.Err(); e != nil {
			return e
		}
		key := strings.ToLower(c.Left.Path)
		both := c.Left.exists() && c.Right.exists()
		if both && c.Left.Hash != "" && c.Left.Hash == c.Right.Hash {
			continue
		}
		old := t.Base[key]
		if stamps, quick := strings.CutPrefix(old, syncSizeOnly); quick {
			old = ""
			if both && c.Left.Size != c.Right.Size {
				old = stamps
			}
		}
		left := syncUnchanged(old, c.Left, false)
		right := syncUnchanged(old, c.Right, true)
		switch {
		case !both:
			c.Reverse = !c.Right.exists()
			if left || right {
				c.Action = "删除"
			} else {
				c.Action = "冲突"
			}
		case !t.Both && c.Left.Size != c.Right.Size || right && !left:
			c.Action = "更新"
		case t.Both && left && !right:
			c.Action = "更新"
			c.Reverse = true
		default:
			c.Action = "冲突"
		}
		w.result.plan.Rows = append(w.result.plan.Rows, c)
	}
	return nil
}
func (w *remoteRun) apply(c syncChange) error {
	r := w.result
	k := strings.ToLower(c.Left.Path)
	if c.Action == "冲突" || c.Action == "跳过" {
		if old := w.task.Base[k]; old != "" {
			r.plan.Same[k] = old
		}
		r.skip++
		w.meter.completed(true)
		return nil
	}
	if w.ctx.Err() != nil {
		return w.ctx.Err()
	}
	if w.fromPreview && c.Left.Hash != "" && c.Right.Hash != "" {
		// Remote timestamps may only have second precision. Recheck a stale
		// same-size preview before choosing either version.
		for i, f := range []syncFile{c.Left, c.Right} {
			if err := w.check(i, f); err != nil {
				return err
			}
			expected := f.Hash
			if err := w.hash(i, &f); err != nil {
				return err
			}
			if f.Hash != expected {
				return fmt.Errorf("文件已变化，请重新扫描：%s", f.Path)
			}
		}
	}
	if c.KeepBoth {
		if err := w.versions(c); err != nil {
			return err
		}
	} else {
		from := 0
		if c.Reverse {
			from = 1
		}
		src, dst := c.pair()
		updated, err := w.copy(from, src, dst, c.Action == "删除")
		if err != nil {
			return fmt.Errorf("%s：%w", c.Left.Path, err)
		}
		w.pool.results.Lock()
		defer w.pool.results.Unlock()
		if c.Action != "删除" {
			if from == 0 {
				r.plan.Same[k] = syncBaseline(src, updated)
			} else {
				updated.Hash = src.Hash
				r.plan.Same[k] = syncBaseline(updated, src)
			}
		}
	}
	r.done++
	w.meter.completed(false)
	return nil
}
func (w *remoteRun) copy(from int, src, dst syncFile, remove bool) (syncFile, error) {
	a, b := w.side[from], w.side[1-from]
	dir := parentSync(dst.Path)
	if err := w.check(from, src); err != nil {
		return dst, err
	}
	if err := b.mkdir(dir); err != nil {
		return dst, err
	}
	// FTP has no definitive "not found" response on all servers. A failed
	// MLST can require a complete listing. For new files move() already
	// performs a fresh check immediately before publishing the unique temp.
	ftpNew := b.ftp != nil && !dst.exists() && !remove
	if !ftpNew || w.fromPreview {
		if err := w.check(1-from, dst); err != nil {
			return dst, err
		}
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return dst, err
	}
	temp := path.Join(dir, fmt.Sprintf(".shijing-tmp-%x", nonce))
	if !remove {
		w.meter.begin("传输文件", src.Path, src.Size)
		in, e := a.read(src.Path)
		if e != nil {
			return dst, e
		}
		var reader io.Reader = in
		if a.sftp != nil && src.Size > 32<<10 {
			// Give the SFTP client a multi-packet read even when the writer
			// pulls just 32 KiB. Bound speculative reads to the expected size.
			reader = bufio.NewReaderSize(io.LimitReader(in, src.Size+1), 256<<10)
		}
		counter := &io.LimitedReader{R: syncReader{w.ctx, reader, w.meter, true}, N: src.Size + 1}
		e = b.write(temp, counter)
		e = errors.Join(e, in.Close())
		if e != nil || counter.N != 1 {
			b.removeTemp(temp)
			if e == nil {
				e = fmt.Errorf("来源大小已变化")
			}
			return dst, e
		}
		defer func() {
			if temp != "" {
				b.removeTemp(temp)
			}
		}()
		b.touch(temp, src.Time)
		uploaded, e := b.lookup(temp)
		if e != nil {
			return dst, e
		}
		if !uploaded.exists() || uploaded.Size != src.Size {
			return dst, fmt.Errorf("临时文件大小不匹配")
		}
	}
	if e := w.check(from, src); e != nil {
		return dst, e
	}
	if !ftpNew {
		if e := w.check(1-from, dst); e != nil {
			return dst, e
		}
	}
	var backup string
	if dst.exists() {
		archive := path.Join(dir, syncArchive, fmt.Sprintf("%s-%x", time.Now().Format("20060102-150405"), nonce[:5]))
		if e := b.mkdir(archive); e != nil {
			return dst, e
		}
		backup = path.Join(archive, path.Base(dst.Path))
		if e := b.move(dst.Path, backup); e != nil {
			return dst, e
		}
	}
	if remove {
		return dst, nil
	}
	if e := b.move(temp, dst.Path); e != nil {
		if backup != "" {
			if restore := b.move(backup, dst.Path); restore != nil {
				return dst, fmt.Errorf("写入失败，旧版本位于 %s：%w", backup, e)
			}
		}
		return dst, e
	}
	temp = ""
	final, e := b.lookup(dst.Path)
	if e != nil {
		return dst, e
	}
	if !final.exists() || final.Size != src.Size {
		return dst, fmt.Errorf("发布后文件大小不匹配")
	}
	return final.syncFile, nil
}
func (w *remoteRun) versions(c syncChange) error {
	for i, f := range []syncFile{c.Left, c.Right} {
		if err := w.check(i, f); err != nil {
			return err
		}
	}
	stem, ext := syncVersionStem(filepath.FromSlash(c.Left.Path))
	var names []string
	for n := 1; len(names) < 2; n++ {
		if e := w.ctx.Err(); e != nil {
			return e
		}
		rel := fmt.Sprintf("%s_v%d%s", filepath.ToSlash(stem), n, ext)
		free := true
		for _, s := range w.side {
			v, e := s.lookup(rel)
			if e != nil {
				return e
			}
			if v.exists() {
				free = false
				break
			}
		}
		if free {
			names = append(names, rel)
		}
	}
	a, b := names[0], names[1]
	v1, e := w.copy(0, c.Left, syncFile{Path: a}, false)
	if e != nil {
		return e
	}
	var v2 syncFile
	if w.task.Both {
		v2, e = w.copy(1, c.Right, syncFile{Path: b}, false)
		if e != nil {
			return e
		}
	}
	if e = w.check(0, c.Left); e != nil {
		return e
	}
	if e = w.check(1, c.Right); e != nil {
		return e
	}
	if e = w.side[1].move(c.Right.Path, b); e != nil {
		return e
	}
	base := w.result.plan.Same
	if w.task.Both {
		if e = w.side[0].move(c.Left.Path, a); e != nil {
			restore := w.side[1].move(b, c.Right.Path)
			return errors.Join(e, restore)
		}
		base[strings.ToLower(a)] = syncBaseline(c.Left, v1)
		v2.Hash = c.Right.Hash
		base[strings.ToLower(b)] = syncBaseline(v2, c.Right)
	} else {
		k := strings.ToLower(c.Left.Path)
		base[k] = syncBaseline(c.Left, v1)
		base[syncAlias+k] = path.Base(a)
	}
	return nil
}
