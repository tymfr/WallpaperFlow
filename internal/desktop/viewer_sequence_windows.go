package desktop

import (
	"fmt"
	"image"
	"runtime"
	"slices"
	"time"
)

// Keep a stable, path-only snapshot. Rescoring a photo can immediately
// reorder the page behind us. Browsing never advances the wallpaper queue.
type viewerSequence struct {
	quick    bool
	lastPick *quickUndo
	focus    bool
	paths    []string
	index    int
	review   map[string]string // explicit sensitive review requires a fresh hash
	studio   map[string]viewerScore
	neighbor *viewerNeighbors
	undo     *viewerUndo
}
type viewerScore struct {
	digest string
	score  int
}

func pageSequence(count, index int, pathAt func(int) string) viewerSequence {
	if index < 0 || index >= count {
		return viewerSequence{}
	}
	paths := make([]string, count)
	for i := range paths {
		paths[i] = pathAt(i)
	}
	return viewerSequence{paths: paths, index: index}
}

func galleryViewer(bounds rect) error {
	var thumbs *galleryThumbs
	if gallery.view != nil {
		thumbs = gallery.view.thumbs
	}
	return gallerySequence().open(bounds, thumbs)
}
func gallerySequence() viewerSequence {
	v := gallery.view
	if v != nil {
		if len(v.compare) > 0 {
			s := pageSequence(len(v.compare), slices.Index(v.compare, gallery.pick), func(i int) string {
				index := v.compare[i]
				if index < 0 || index >= len(gallery.tiles) {
					return ""
				}
				return gallery.tiles[index].item.Path
			})
			return s
		}
	}
	return pageSequence(len(gallery.tiles), gallery.pick, func(i int) string { return gallery.tiles[i].item.Path })
}

// Limit synchronous file checks and native combo entries on large shoots.
func studySequenceBounds(n, index int) (int, int) {
	if index < 0 || index >= n {
		return 0, 0
	}
	start := max(0, min(index-50, n-101))
	return start, min(n, start+101)
}
func (s viewerSequence) studyContext(path string) []string {
	if s.review != nil || s.index < 0 || s.index >= len(s.paths) || s.paths[s.index] != path {
		return nil
	}
	lo, hi := studySequenceBounds(len(s.paths), s.index)
	var paths []string
	for _, p := range s.paths[lo:hi] {
		if studyAllowed(p) {
			paths = append(paths, p)
		}
	}
	return paths
}

func photoSequence(paths []string, index int) viewerSequence {
	if index < 0 || index >= len(paths) {
		return viewerSequence{}
	}
	return viewerSequence{paths: slices.Clone(paths), index: index}
}

func (s viewerSequence) open(bounds rect, thumbs *galleryThumbs) error {
	if len(s.paths) == 0 {
		return nil
	}
	if catViewer.window != 0 && !mayExitViewer(catViewer.window) {
		return nil
	}
	if e := s.prepare(bounds, thumbs); e != nil {
		return e
	}
	showPhotoViewer()
	return nil
}

func (s viewerSequence) prepare(bounds rect, thumbs *galleryThumbs) error {
	if s.index < 0 || s.index >= len(s.paths) || !s.allowed(s.paths[s.index]) {
		return errLocalOnly
	}
	if err := registerCatalogViewer(); err != nil {
		return err
	}
	closePhotoViewer()
	catViewer.sequence = s
	path := s.paths[s.index]
	item := viewerItem(path)
	var thumb *image.RGBA
	if thumbs != nil && s.review == nil {
		key := item.Thumb
		if key == "" {
			key = path
		}
		thumb = thumbs.get(key)
	}
	if err := createPhotoWindow(path, bounds, viewerSize(item)); err != nil {
		return err
	}
	return startViewerLoad(path, item, thumb)
}

func viewerItem(path string) CatalogItem {
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if row := c.rows[catKey(path)]; row != nil {
			return row.CatalogItem
		}
	}
	return CatalogItem{Path: path}
}

func viewerPending(path string) bool {
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if row := c.rows[catKey(path)]; row != nil {
			return sensitivePending(row.Digest)
		}
	}
	return false
}

func viewerSize(item CatalogItem) renderSize {
	return renderSize{max(1, item.Width), max(1, item.Height)}
}

func (s viewerSequence) allowed(path string) bool {
	if privateMode() || vaultLocked() || vaultHidden(path) || !privacyLocalPath(path) {
		return false
	}
	if s.review != nil {
		return s.review[path] != ""
	}
	return true
}

func (s viewerSequence) at(step int) int {
	n := len(s.paths)
	if n < 2 {
		return -1
	}
	return (s.index + step + n) % n
}

func finishViewedPhoto(event string) {
	path := aiViewed.path
	aiViewed.path = ""
	if path != "" && catViewer.sequence.review == nil && !catViewer.deck.historyCleared && !catViewer.deck.automatic && !catViewer.rating.edited && !catViewer.rating.changed() && !vaultLocked() && !privateMode() && !vaultHidden(path) && !viewerPending(path) {
		elapsed := time.Since(aiViewed.start)
		viewerLearning(path, event, elapsed)
		if elapsed >= 12*time.Second {
			_ = aiPrefer(path, 2)
		}
	}
}

func moveViewer(h uintptr, direction int) {
	moveViewerTo(h, direction, false)
}

func moveViewerTo(h uintptr, direction int, auto bool) {
	s := &catViewer.sequence
	if h == 0 || h != catViewer.window || len(s.paths) < 2 || catViewer.rating.sliding || catViewer.dragging {
		return
	}
	if privateMode() || vaultLocked() || vaultHidden(catViewer.rating.path) {
		closePhotoViewer()
		return
	}
	if !mayLeaveViewer(h, true) {
		return
	}
	if h != catViewer.window || privateMode() || vaultLocked() {
		return
	}
	index := s.at(direction)
	if index < 0 || index == s.index {
		return
	}
	path := s.paths[index]
	if !s.allowed(path) || s.review == nil && viewerPending(path) {
		catViewer.deck.stop(h)
		catViewer.rating.notice = tr("此图片不可用，请返回列表刷新")
		catViewer.rating.reveal(h)
		catViewer.rating.redraw(h)
		return
	}
	var thumb *image.RGBA
	if n := s.neighbor; n != nil && !viewerPending(path) {
		select {
		case thumb = <-n.images[path]:
		default:
		}
	}
	bounds := windowBounds(h)
	item := viewerItem(path)
	if !auto {
		catViewer.deck.stop(h)
	}
	event := "next"
	if direction < 0 {
		event = "prev"
	}
	if auto {
		catViewer.deck.automatic = true
	}
	finishViewedPhoto(event)
	catViewer.deck.automatic = auto
	catViewer.deck.zoomRecorded = false
	releaseViewerImage()
	s.index = index
	setupViewerPhoto(path, bounds, viewerSize(item))
	catViewer.rating.caption.start(h, path)
	if catViewer.deck.info != nil {
		catViewer.deck.showInfo()
	}
	if err := startViewerLoad(path, item, thumb); err != nil {
		describeError(err)
		return
	}
	if auto {
		catViewer.rating.hidden = true
	} else {
		catViewer.rating.reveal(h)
	}
	catViewer.rating.redraw(h)
	user.NewProc("UpdateWindow").Call(h)
}

func startViewerLoad(path string, item CatalogItem, thumb *image.RGBA) error {
	job := &viewerLoad{thumb: thumb, stop: make(chan struct{}), result: make(chan viewerResult), initial: catViewer.canvas, verify: catViewer.sequence.review[path]}
	if job.verify == "" && thumb == nil && item.Thumb != "" && item.Thumb != path {
		job.placeholder = make(chan *image.RGBA, 1)
		job.thumbPath = item.Thumb
	}
	catViewer.loading = job
	if timer, _, err := user.NewProc("SetTimer").Call(catViewer.window, viewerLoadTimer, 16, 0); timer == 0 {
		closePhotoViewer()
		return err
	}
	var saved framingSetting
	if f := catViewer.frame; f.length > 0 && renderer != nil {
		saved = renderer.frames.lookup(path, f.screen.id)
	}
	go job.decode(path, saved)
	return nil
}

// Preload only two disposable thumbnails, never adjacent full-resolution
// bitmaps. Each is at most 352x264x4 bytes. Foreground loading shares the
// decoder, so rapid navigation cannot start multiple native decodes.
type viewerNeighbors struct {
	stop   chan struct{}
	images map[string]chan *image.RGBA
	done   chan struct{}
}

func viewerThumb(source string) *image.RGBA {
	if source == "" || vaultHidden(source) || !privacyLocalPath(source) {
		return nil
	}
	im, _, _, _ := catThumbnail(source)
	if im != nil {
		for i := 0; i < len(im.Pix); i += 4 {
			im.Pix[i], im.Pix[i+2] = im.Pix[i+2], im.Pix[i]
		}
	}
	return im
}
func (s *viewerSequence) cancelNeighbors() {
	if n := s.neighbor; n != nil {
		close(n.stop)
		s.neighbor = nil
	}
}

func (s *viewerSequence) preload() {
	s.cancelNeighbors()
	if len(s.paths) < 2 || s.review != nil || privateMode() || vaultLocked() {
		return
	}
	n := &viewerNeighbors{stop: make(chan struct{}), done: make(chan struct{}), images: map[string]chan *image.RGBA{}}
	var sources []CatalogItem
	for _, step := range []int{1, -1} {
		path := s.paths[s.at(step)]
		if n.images[path] != nil || path == s.paths[s.index] || !s.allowed(path) {
			continue
		}
		item := viewerItem(path)
		if item.Broken || viewerPending(path) {
			continue
		}
		if item.Thumb == "" || item.Thumb == path {
			// No speculative full-image reads for missing metadata or large files.
			if item.Width <= 0 || item.Height <= 0 || int64(item.Width)*int64(item.Height) > 2_100_000 || item.Size > 8<<20 {
				continue
			}
			item.Thumb = path
		}
		item.Path = path
		n.images[path] = make(chan *image.RGBA, 1)
		sources = append(sources, item)
	}
	if len(sources) == 0 {
		return
	}
	s.neighbor = n
	go func() {
		defer close(n.done)
		select {
		case studioDecoder <- struct{}{}:
			defer func() { <-studioDecoder }()
		case <-n.stop:
			return
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		token, err := initGraphics()
		if err != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		for _, item := range sources {
			select {
			case <-n.stop:
				return
			default:
			}
			if vaultHidden(item.Path) || !privacyLocalPath(item.Path) {
				continue
			}
			im := viewerThumb(item.Thumb)
			select {
			case <-n.stop:
				return
			default:
			}
			if im != nil && !vaultHidden(item.Path) {
				n.images[item.Path] <- im
			}
		}
	}()
}

func (s viewerSequence) controls(w, h int32) (prev, next, count rect) {
	if len(s.paths) < 2 || w < 350 || h < 260 {
		return
	}
	mid := (h - 64) / 2
	prev = rect{18, mid - 28, 66, mid + 28}
	next = rect{w - 66, mid - 28, w - 18, mid + 28}
	if w >= 720 && catViewer.loading == nil {
		count = rect{22, 20, 195, 64}
	}
	return
}

func (s viewerSequence) paint(dc uintptr) {
	a, b, c := s.controls(catViewer.canvas.w, catViewer.canvas.h)
	if a.Right == 0 {
		return
	}
	for _, r := range []rect{a, b, c} {
		if r.Right != 0 {
			box(dc, r, 0x101d2c, 0x35465b, 22)
		}
	}
	label(dc, a, "‹", headingFont, 0xf2f7fc, 1)
	label(dc, b, "›", headingFont, 0xf2f7fc, 1)
	if c.Right != 0 {
		label(dc, c, fmt.Sprintf("←  %d  /  %d  →", s.index+1, len(s.paths)), smallFont, 0x77ebd4, 1)
	}
}

func (s viewerSequence) click(h uintptr, p point) bool {
	a, b, _ := s.controls(catViewer.canvas.w, catViewer.canvas.h)
	if a.contains(p) {
		moveViewer(h, -1)
		return true
	}
	if b.contains(p) {
		moveViewer(h, 1)
		return true
	}
	return false
}
