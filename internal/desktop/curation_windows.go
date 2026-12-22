package desktop

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
)

type curationRule struct {
	name               string
	resolution, retain int
}

var curationRules = []curationRule{
	{"推荐", 80, 70},
	{"严格", 100, 85},
	{"宽松", 60, 55},
}

func curatedDir(dirs []string) string {
	if len(dirs) == 0 || !filepath.IsAbs(dirs[0]) {
		return ""
	}
	return filepath.Join(dirs[0], "甄选")
}

func curationScreens(monitors []monitor) []renderSize {
	var screens []renderSize
	for _, m := range monitors {
		r := m.bounds
		s := renderSize{int(r.Right - r.Left), int(r.Bottom - r.Top)}
		if s.valid() {
			screens = append(screens, s)
		}
	}
	if len(screens) == 0 {
		return []renderSize{{1920, 1080}}
	}
	return screens
}

// A single screen must meet BOTH constraints. For a fill crop, retained
// area is the ratio of the narrower aspect ratio to the wider one.
func (r curationRule) matches(src renderSize, screens []renderSize) bool {
	for _, s := range screens {
		if !s.valid() || !src.valid() || src.w*100 < s.w*r.resolution || src.h*100 < s.h*r.resolution {
			continue
		}
		a, b := int64(src.w)*int64(s.h), int64(src.h)*int64(s.w)
		if min(a, b)*100 >= max(a, b)*int64(r.retain) {
			return true
		}
	}
	return false
}

type curationRequest struct {
	source, dest string
	screens      []renderSize
	rule         curationRule
	skipFlat     bool
	excluded     []string
}
type curationStats struct {
	existing, scanned, copied, mismatch, flat, duplicate, excluded, failed int
	lastError                                                              string
}

func (s *curationStats) failure(path string, err error) {
	s.failed++
	s.lastError = filepath.Base(path) + " · " + err.Error()
}

// Test the spread of each colour channel separately so saturated scenes
// with little variation in luminance can still pass.
func flatSample(pixels []byte) bool {
	n := int64(len(pixels) / 4)
	for c := 0; c < 3; c++ {
		var sum, squares int64
		for i := c; i < len(pixels); i += 4 {
			v := int64(pixels[i])
			sum += v
			squares += v * v
		}
		if n*squares-sum*sum >= n*n*36 {
			return false
		}
	}
	return true
}

func (q curationRequest) qualifies(path string, s *curationStats) (bool, error) {
	// renderOpen reports the EXIF-corrected size. No need to rotate or
	// re-encode the original to measure overall colour distribution.
	img, err := renderOpen(path, false)
	if err != nil {
		return false, err
	}
	defer img.close()
	if !q.rule.matches(img.size, q.screens) {
		s.mismatch++
		return false, nil
	}
	raw := img.size
	if o := img.orientation(); o >= 5 && o <= 8 {
		raw = renderSize{raw.h, raw.w}
	}
	data, err := renderSample(img, raw.box(), raw.fit(144))
	if err != nil {
		return false, err
	}
	if q.skipFlat && flatSample(data) {
		s.flat++
		return false, nil
	}
	return true, nil
}

type curationReader struct {
	ctx context.Context
	f   *os.File
}

func (r curationReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.f.Read(p)
}
func curationHash(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, curationReader{ctx, f})
	return string(h.Sum(nil)), err
}

// Read only metadata during the directory walk. Decode no pixels for an
// existing copy, and hash a destination file only when its size matches.
type curationIndex struct {
	pending map[int64][]string
	seen    map[string]string
}

func (idx curationIndex) match(ctx context.Context, src string, size int64) (string, bool, error) {
	paths, possible := idx.pending[size]
	if !possible {
		return "", false, nil
	}
	digest, err := curationHash(ctx, src)
	if err != nil || idx.seen[digest] != "" {
		return digest, idx.seen[digest] != "", err
	}
	// Prefer the same filename, then check renamed and numbered copies.
	for i, path := range paths {
		if strings.EqualFold(filepath.Base(path), filepath.Base(src)) {
			paths[i], paths[0] = paths[0], paths[i]
			break
		}
	}
	for len(paths) > 0 {
		path := paths[0]
		hash, err := curationHash(ctx, path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", false, fmt.Errorf("核对已有副本失败：%w", err)
		}
		paths = paths[1:]
		idx.pending[size] = paths
		if err == nil {
			idx.seen[hash] = path
			if hash == digest {
				return digest, true, nil
			}
		}
	}
	return digest, false, nil
}

func (q curationRequest) process(ctx context.Context, path, dest string, entry fs.DirEntry, idx curationIndex, s *curationStats) error {
	if pathIndex(q.excluded, path) >= 0 {
		s.excluded++
		return nil
	}
	info, err := entry.Info()
	if err != nil {
		return err
	}
	digest, duplicate, err := idx.match(ctx, path, info.Size())
	if err != nil {
		return err
	}
	if duplicate {
		s.duplicate++
		return nil
	}
	pass, err := q.qualifies(path, s)
	if !pass || err != nil {
		return err
	}
	if digest == "" {
		digest, err = curationHash(ctx, path)
		if err != nil {
			return err
		}
	}
	var target string
	copied, err := copyCuratedTo(ctx, path, dest, digest, info.Size(), &target)
	if err != nil {
		return err
	}
	// An empty bucket still signals that this size has known digests.
	if _, ok := idx.pending[info.Size()]; !ok {
		idx.pending[info.Size()] = nil
	}
	idx.seen[digest] = target
	if copied {
		s.copied++
	} else {
		s.duplicate++
	}
	return nil
}

// Publish complete files only. MoveFile fails if a name already exists,
// including when another writer creates it during the copy.
func copyCurated(ctx context.Context, src, dest, digest string, size int64) (bool, error) {
	return copyCuratedTo(ctx, src, dest, digest, size, nil)
}

func copyCuratedTo(ctx context.Context, src, dest, digest string, size int64, output *string) (bool, error) {
	return copyNamed105(ctx, src, dest, digest, size, output, filepath.Base(src))
}
func copyNamed105(ctx context.Context, src, dest, digest string, size int64, output *string, base string) (bool, error) {
	if !filepath.IsLocal(base) || base == "." || filepath.Base(base) != base || strings.Contains(base, ":") || !strings.EqualFold(filepath.Ext(src), filepath.Ext(base)) {
		return false, errPrivateData
	}
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	temp, err := os.CreateTemp(dest, ".curate-*.tmp")
	if err != nil {
		return false, err
	}
	defer os.Remove(temp.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(temp, h), curationReader{ctx, in})
	closeErr := temp.Close()
	if err != nil {
		return false, err
	}
	if closeErr != nil {
		return false, closeErr
	}
	if string(h.Sum(nil)) != digest {
		return false, errors.New("复制期间原图发生变化")
	}
	ext := filepath.Ext(base)
	for i := 1; ; i++ {
		if err = ctx.Err(); err != nil {
			return false, err
		}
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(base, ext), i, ext)
		}
		target := filepath.Join(dest, name)
		if output != nil {
			*output = target
		}
		err = windows.MoveFile(wide(temp.Name()), wide(target))
		if errors.Is(err, fs.ErrExist) {
			// A matching copy might have appeared after the initial walk.
			if fi, e := os.Lstat(target); e == nil && fi.Mode().IsRegular() && fi.Size() == size {
				other, e := curationHash(ctx, target)
				if e != nil || other == digest {
					return false, e
				}
			}
			continue
		}
		if err != nil {
			return false, fmt.Errorf("保存副本失败：%w", err)
		}
		return true, nil
	}
}

func (q curationRequest) run(ctx context.Context, report func(curationStats)) (s curationStats, err error) {
	if !filepath.IsAbs(q.source) || !filepath.IsAbs(q.dest) {
		return s, errors.New("请指定完整的来源路径并先保存壁纸目录。")
	}
	if err = ctx.Err(); err != nil {
		return s, err
	}
	src, err := filepath.EvalSymlinks(filepath.Clean(q.source))
	if err != nil {
		return s, err
	}
	info, err := os.Stat(src)
	if err != nil {
		return s, err
	}
	if !info.IsDir() {
		return s, errors.New("来源必须是文件夹。")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(q.dest))
	if err != nil {
		return s, fmt.Errorf("无法访问第一个壁纸目录：%w", err)
	}
	dest := filepath.Join(parent, filepath.Base(q.dest))
	if err = os.Mkdir(dest, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return s, err
	}
	output, err := os.Lstat(dest)
	if err != nil {
		return s, err
	}
	if !output.IsDir() || output.Mode()&os.ModeSymlink != 0 {
		return s, errors.New("甄选路径已被文件或链接占用，请检查目标目录。")
	}
	if os.SameFile(info, output) || pathUnder(src, []string{dest}) {
		return s, errors.New("请选择甄选目录以外的来源文件夹。")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return s, err
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	idx := curationIndex{pending: make(map[int64][]string), seen: make(map[string]string)}
	err = filepath.WalkDir(dest, func(path string, d fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			return e
		}
		if !d.Type().IsRegular() || !photoFile(path) {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		idx.pending[info.Size()] = append(idx.pending[info.Size()], path)
		s.existing++
		report(s)
		return nil
	})
	if err != nil {
		return s, fmt.Errorf("检查已有副本失败：%w", err)
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			if path == src {
				return e
			}
			s.failure(path, e)
			report(s)
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") {
				return fs.SkipDir
			}
			if strings.EqualFold(path, dest) {
				return fs.SkipDir
			}
			if f, statErr := d.Info(); statErr == nil && os.SameFile(f, output) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !photoFile(path) {
			return nil
		}
		s.scanned++
		e = q.process(ctx, path, dest, d, idx, &s)
		if e != nil && ctx.Err() == nil {
			s.failure(path, e)
		}
		report(s)
		return ctx.Err()
	})
	return s, err
}
