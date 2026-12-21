package desktop

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Lifecycle and apply calls are owned by the main Win32 thread. The single
// preload worker processes only the most recent pending request. It never
// touches the desktop, application controls, or the screensaver bitmap.
type renderJob struct {
	screens []monitor
	paths   photoSet
	opt     RenderOptions
}

type renderRequest struct {
	before, after renderJob
}

func (r renderRequest) fades() bool {
	a, b := r.before, r.after
	return b.opt.Fade && a.opt.Fade && len(a.paths) > 0 && slices.Equal(b.screens, a.screens) && !slices.Equal(a.paths, b.paths)
}

type preparedFade struct {
	request renderRequest
	frames  []photoSet
	dispose func()
}

func (p *preparedFade) close() {
	if p.dispose != nil {
		p.dispose()
	}
	*p = preparedFade{}
}

func (p *preparedFade) matches(r renderRequest) bool {
	return len(p.frames) > 0 && r.after.opt.Effect == p.request.after.opt.Effect && slices.Equal(r.before.paths, p.request.before.paths) &&
		slices.Equal(r.after.paths, p.request.after.paths) && slices.Equal(r.after.screens, p.request.after.screens)
}

type renderMeta struct {
	stamp  int64
	length int64
	size   renderSize
}
type renderService struct {
	frames     frameMemory
	dir        string
	token      uintptr
	requests   chan renderRequest
	stop, done chan struct{}
	mu         sync.Mutex
	last       renderJob
	originals  photoSet
	metadata   map[string]renderMeta
	fadeMu     sync.Mutex
	staged     preparedFade
}

var renderer *renderService

func renderInit(base string) error {
	renderStop()
	if base == "" {
		return fmt.Errorf("请指定壁纸缓存目录")
	}
	dir := filepath.Join(base, "render")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	token, err := initGraphics()
	if err != nil {
		return err
	}
	renderer = &renderService{dir: dir, token: token, requests: make(chan renderRequest, 1), stop: make(chan struct{}), done: make(chan struct{}), metadata: make(map[string]renderMeta)}
	renderer.frames.load(base)
	go renderer.run()
	return nil
}

func renderStop() {
	s := renderer
	if s == nil {
		return
	}
	renderer = nil
	close(s.stop)
	<-s.done
	s.staged.close()
	clearSubjectMemo()
	gdip.NewProc("GdiplusShutdown").Call(s.token)
}

func renderDisplay(m monitor) renderSize {
	return renderSize{int(m.bounds.Right - m.bounds.Left), int(m.bounds.Bottom - m.bounds.Top)}
}

func renderOrder(queue []string, shown photoSet, screens []monitor) []string {
	s := renderer
	if s == nil || len(queue) < 2 || len(screens) == 0 {
		return queue
	}
	sizes := make([]renderSize, len(screens))
	for i, m := range screens {
		sizes[i] = renderDisplay(m)
	}
	if len(s.metadata) > 8192 {
		clear(s.metadata)
	}
	known := map[string]renderSize{}
	return renderRank(queue, shown, sizes, func(path string) renderSize {
		if size, ok := known[path]; ok {
			return size
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return renderSize{}
		}
		rec, ok := s.metadata[path]
		if !ok || rec.stamp != info.ModTime().UnixNano() || rec.length != info.Size() {
			rec = renderMeta{stamp: info.ModTime().UnixNano(), length: info.Size()}
			if b, err := renderOpen(path, false); err == nil {
				rec.size = b.size
				b.close()
			}
			s.metadata[path] = rec
		}
		known[path] = rec.size
		return rec.size
	})
}

func normalizedRender(opt RenderOptions) RenderOptions {
	switch opt.Mode {
	case "fit", "fill", "blur", "smart", "center", "panorama", "subject", "portrait-blur":
	default:
		opt.Mode = "native"
	}
	if opt.Mode == "subject" || opt.Mode == "panorama" && opt.Portrait {
		opt.Subject = true
	}
	if opt.Brightness <= 0 || opt.Brightness > 100 {
		opt.Brightness = 100
	}
	return opt
}
func (o RenderOptions) direct() bool { return o.Mode == "native" && o.Brightness == 100 }

func renderPreload(screens []monitor, paths photoSet, opt RenderOptions) {
	s := renderer
	if s == nil || len(paths) == 0 {
		return
	}
	j := renderJob{slices.Clone(screens), slices.Clone(paths), normalizedRender(opt)}
	select {
	case <-s.requests:
	default:
	}
	select {
	case s.requests <- renderRequest{before: s.last, after: j}:
	default:
	}
}

func (s *renderService) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)
	for {
		select {
		case <-s.stop:
			return
		case request := <-s.requests:
			job := request.after
			if job.opt.direct() {
				// Native mode keeps the exact original files. Warm the filesystem
				// cache, bounding reads even for very large originals.
				for _, path := range job.paths {
					if len(s.requests) > 0 {
						break
					}
					if f, err := os.Open(path); err == nil {
						io.CopyN(io.Discard, f, 8<<20)
						f.Close()
					}
				}
			}
			images, err := s.prepare(job, true)
			if err != nil || len(images) == 0 || len(s.requests) > 0 {
				continue
			}
			request.after.paths = images
			s.stageTransition(request)
		}
	}
}

func (s *renderService) stageTransition(request renderRequest) {
	s.fadeMu.Lock()
	defer s.fadeMu.Unlock()
	if request.fades() && s.staged.matches(request) {
		return
	}
	s.staged.close()
	if !request.fades() {
		return
	}
	select {
	case <-s.stop:
		return
	default:
	}
	frames, cleanup := s.transition(request.before.paths, request.after.paths, request.after.screens, request.after.opt.Effect)
	s.staged = preparedFade{request, frames, cleanup}
}

// Transfer ownership to apply. The worker is never allowed to remove a
// transition image currently being passed to Windows.
func (s *renderService) takeTransition(request renderRequest) preparedFade {
	s.fadeMu.Lock()
	defer s.fadeMu.Unlock()
	if s.staged.matches(request) {
		result := s.staged
		s.staged = preparedFade{}
		return result
	}
	s.staged.close()
	frames, cleanup := s.transition(request.before.paths, request.after.paths, request.after.screens, request.after.opt.Effect)
	return preparedFade{request, frames, cleanup}
}

func (s *renderService) prepare(j renderJob, preloading bool) (photoSet, error) {
	if j.opt.Mode == "panorama" && len(j.screens) > 1 {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.preparePanorama(j)
	}
	screens := j.screens
	if len(screens) == 0 {
		screens = []monitor{{}}
	}
	if j.opt.direct() && !slices.ContainsFunc(j.paths, assetFormat) {
		// Keep native mirroring as one path unless a screen has a saved crop.
		custom := false
		for i, m := range screens {
			if len(j.paths) > 0 && s.frames.lookup(j.paths[i%len(j.paths)], m.id).Mode != "" {
				custom = true
				break
			}
		}
		if !custom {
			return slices.Clone(j.paths), nil
		}
	}
	if len(j.paths) != 1 && len(j.paths) != len(screens) {
		return nil, fmt.Errorf("屏幕与图片数量不匹配")
	}
	// A shared original can require different output dimensions per monitor.
	output := make(photoSet, len(screens))
	for i, m := range screens {
		if preloading {
			select {
			case <-s.stop:
				return nil, nil
			default:
			}
			if len(s.requests) > 0 {
				return nil, nil
			}
		}
		path := j.paths[i%len(j.paths)]
		s.mu.Lock()
		file, err := s.prepareMonitor(path, m, j.opt)
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		output[i] = file
	}
	return output, nil
}

// In portrait-adaptation mode, landscape originals go directly to Windows.
// Query the EXIF-aware dimensions, which may differ from an old thumbnail.
func (s *renderService) prepareMonitor(path string, m monitor, opt RenderOptions) (string, error) {
	if privateInput(path) != nil || vaultHidden(path) {
		return "", errLocalOnly
	}
	size := renderDisplay(m)
	if f := s.frames.lookup(path, m.id); f.Mode != "" && size.valid() {
		return s.prepareFile(path, size, opt, f)
	}
	if opt.direct() && !assetFormat(path) {
		return path, nil
	}
	if opt.Mode == "portrait-blur" {
		image, err := renderOpen(path, false)
		if err != nil {
			return "", err
		}
		horizontal := image.size.w >= image.size.h
		image.close()
		if horizontal && !assetFormat(path) {
			return path, nil
		}
	}
	return s.prepareFile(path, size, opt, framingSetting{}, m)
}

func (s *renderService) preparePanorama(j renderJob) (photoSet, error) {
	if len(j.paths) == 0 {
		return nil, fmt.Errorf("未选择全景图片")
	}
	all, err := monitorUnion(j.screens)
	if err != nil {
		return nil, err
	}
	path := j.paths[0]
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	out := make(photoSet, len(j.screens))
	var src renderBitmap
	defer func() { src.close() }()
	canvas := renderSize{int(all.Right - all.Left), int(all.Bottom - all.Top)}
	var frame subjectFrame
	var layout, work []subjectBox
	if j.opt.Subject {
		layout = subjectScreens(all, j.screens)
		for _, mon := range j.screens {
			work = append(work, monitorSubjectArea(mon))
		}
	}
	for i, m := range j.screens {
		key := sha256.Sum256([]byte(fmt.Sprintf("span-v6|%v|%s|%d|%d|%v|%v|%d|%v|%t", struct {
			Area  []subjectBox
			Icons int32
		}{work, labIcons.Load()}, path, info.ModTime().UnixNano(), info.Size(), all, m.bounds, j.opt.Brightness, layout, j.opt.Portrait)))
		name := filepath.Join(s.dir, fmt.Sprintf("wall-%x.jpg", key[:16]))
		if stat, e := os.Stat(name); e == nil && stat.Mode().IsRegular() && stat.Size() > 0 {
			out[i] = name
			now := time.Now()
			os.Chtimes(name, now, now)
			continue
		}
		if src.h == 0 {
			src, err = renderOpen(path, true)
			if err != nil {
				return nil, err
			}
			if j.opt.Subject {
				if src.size.h >= src.size.w {
					frame = fitSingleScreen(src.size, canvas, layout)
				} else {
					analysis := analyzeSubject(path, src)
					frame = frameWithWork(src.size, canvas, analysis, layout, work)
				}
			} else {
				frame.from, frame.to = renderLayout(src.size, canvas, "fill")
			}
		}
		b, e := renderCanvas(renderDisplay(m))
		if e != nil {
			return nil, e
		}
		if j.opt.Subject {
			// Let GDI+ clip the same virtual image into each monitor-sized
			// buffer. This avoids allocating a full multi-display bitmap.
			x, y := int(all.Left-m.bounds.Left), int(all.Top-m.bounds.Top)
			to := frame.to
			background := to != canvas.box()
			if background {
				e = renderBackdropRegion(b, src, j.opt.Brightness, renderBox{x, y, canvas.w, canvas.h})
			}
			to.x += x
			to.y += y
			if e == nil {
				e = b.draw(src, frame.from, to, j.opt.Brightness, !background)
			}
		} else {
			e = b.draw(src, panoramaBox(all, m.bounds, frame.from), b.size.box(), j.opt.Brightness, true)
		}
		if e == nil {
			out[i], e = s.publishBitmap(b, name)
		}
		b.close()
		if e != nil {
			return nil, e
		}
	}
	return out, nil
}

func (s *renderService) prepareFile(path string, size renderSize, opt RenderOptions, frame framingSetting, screens ...monitor) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("图片路径指向目录")
	}
	mode := opt.Mode
	var safe subjectBox
	if opt.Mode == "subject" && len(screens) > 0 {
		safe = monitorSubjectArea(screens[0])
		mode += fmt.Sprint("work-v2", safe, labIcons.Load())
	}
	if frame.Mode != "" {
		mode = fmt.Sprintf("custom|%v", frame)
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("v3|%s|%d|%d|%d|%d|%d|%s", path, info.ModTime().UnixNano(), info.Size(), size.w, size.h, opt.Brightness, mode)))
	name := filepath.Join(s.dir, fmt.Sprintf("wall-%x.jpg", key[:16]))
	if cached, e := os.Stat(name); e == nil && cached.Mode().IsRegular() && cached.Size() > 0 {
		now := time.Now()
		os.Chtimes(name, now, now)
		return name, nil
	}
	b, err := renderCompose(path, size, opt, frame, safe)
	if err != nil {
		return "", err
	}
	defer b.close()
	return s.publishBitmap(b, name)
}

func (s *renderService) publishBitmap(b renderBitmap, name string) (string, error) {
	f, err := os.CreateTemp(s.dir, "building-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = b.saveJPEG(f.Name(), 95); err != nil {
		return "", err
	}
	if err = os.Rename(f.Name(), name); err != nil {
		return "", err
	}
	return name, nil
}

// Only our generated filenames are eligible for eviction. Active images
// survive process exit, since Windows may reload them from their paths.
func (s *renderService) prune(active photoSet) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	var files []os.FileInfo
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		// Remove abandoned temporary outputs only after a new wallpaper
		// has been accepted, and never while a worker might still use one.
		if renderTemporary(name) {
			if info, e := entry.Info(); e == nil && time.Since(info.ModTime()) > 24*time.Hour {
				path := filepath.Join(s.dir, name)
				if !slices.Contains(active, path) {
					os.Remove(path)
				}
			}
			continue
		}
		if len(name) != 41 || !strings.HasPrefix(name, "wall-") || !strings.HasSuffix(name, ".jpg") || strings.Trim(name[5:37], "0123456789abcdef") != "" {
			continue
		}
		if info, e := entry.Info(); e == nil {
			files = append(files, info)
		}
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	var total int64
	budget := productRenderBudget()
	for i, f := range files {
		total += f.Size()
		if i < 96 && total <= budget && time.Since(f.ModTime()) < 30*24*time.Hour {
			continue
		}
		path := filepath.Join(s.dir, f.Name())
		if !slices.Contains(active, path) {
			os.Remove(path)
		}
	}
}

// Called on the main window thread. Serialize eviction with pending output
// generation and protect every image in the last successfully applied group.
func renderPruneForBudget() {
	if s := renderer; s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.prune(s.last.paths)
	}
}
func renderTemporary(name string) bool {
	for _, pattern := range [][2]string{{"fade-", ".jpg"}, {"building-", ".tmp"}} {
		digits, ok := strings.CutPrefix(name, pattern[0])
		if !ok {
			continue
		}
		digits, ok = strings.CutSuffix(digits, pattern[1])
		return ok && len(digits) > 0 && len(digits) <= 10 && strings.Trim(digits, "0123456789") == ""
	}
	return false
}

func renderApply(screens []monitor, paths photoSet, opt RenderOptions, apply func([]monitor, []string) error) error {
	if len(paths) == 0 {
		return fmt.Errorf("没有要显示的壁纸")
	}
	s := renderer
	if s == nil {
		return apply(screens, paths)
	}
	opt = normalizedRender(opt)
	j := renderJob{screens, paths, opt}
	output, err := s.prepare(j, false)
	if err != nil {
		return err
	}
	prior := s.last
	request := renderRequest{prior, renderJob{screens, output, opt}}
	var fade preparedFade
	if request.fades() {
		fade = s.takeTransition(request)
		for _, frame := range fade.frames {
			start := time.Now()
			if err := apply(screens, frame); err != nil {
				break
			}
			time.Sleep(65*time.Millisecond - time.Since(start))
		}
	}
	if err = apply(screens, output); err != nil {
		if len(fade.frames) > 0 {
			if rollback := apply(screens, prior.paths); rollback != nil {
				return fmt.Errorf("壁纸切换失败（%w），恢复时遇到错误（%v）", err, rollback)
			}
			fade.close()
		}
		return err
	}
	fade.close()
	s.last = renderJob{slices.Clone(screens), output, opt}
	s.originals = slices.Clone(paths)
	if !opt.direct() || !prior.opt.direct() || len(prior.paths) == 0 || !slices.Equal(output, paths) {
		renderPruneForBudget()
	}
	return nil
}
