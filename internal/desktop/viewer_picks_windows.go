package desktop

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"photo-rotator/internal/assets"
)

type quickUndo struct {
	record        recycleRecord
	action        uintptr
	favorite      bool
	before, after assets.Mark
	existed       bool
}

func missingPick(path string) bool { _, err := os.Lstat(path); return os.IsNotExist(err) }

func starRatings() (map[string]assets.Mark, error) {
	if !localProtection.Load() || privateMode() || vaultLocked() {
		return nil, errLocalOnly
	}
	marks := map[string]assets.Mark{}
	if e := readJSON(assetBookFile, &marks); e != nil {
		return nil, e
	}
	if marks == nil {
		return nil, errPrivateData
	}
	return marks, nil
}
func commitStars(marks map[string]assets.Mark) error { return saveStarRatings(marks, false) }
func saveStarRatings(marks map[string]assets.Mark, keepPage bool) error {
	if !localProtection.Load() || privateMode() || vaultLocked() {
		return errLocalOnly
	}
	if err := atomicJSON(dataPath(assetBookFile), marks); err != nil {
		return err
	}
	if u := assetUI; u != nil {
		u.ratings = marks
		if keepPage && selected(u.filter) == 0 {
			u.show(u.page, jobSelection(u.rows))
		} else {
			u.search()
		}
	}
	return nil
}
func ratePicks(records []recycleRecord, stars int) (*quickUndo, error) {
	if len(records) == 0 || stars < 1 || stars > 5 {
		return nil, errPrivateData
	}
	marks, e := starRatings()
	if e != nil {
		return nil, e
	}
	var u quickUndo
	for _, r := range records {
		if len(r.Digest) != 64 || sensitivePending(r.Digest) || vaultHidden(r.Path) || !privacyLocalPath(r.Path) {
			return nil, errLocalOnly
		}
		if err := checkAlbumFile(r.Path, r.Digest, r.Size); err != nil {
			return nil, err
		}
		u.record = r
		u.before, u.existed = marks[r.Digest]
		u.after = u.before
		u.after.Stars = stars
		marks[r.Digest] = u.after
	}
	return &u, commitStars(marks)
}
func basketStars(h uintptr, records []recycleRecord) error {
	n := pickMenu(h, []string{"★", "★★", "★★★", "★★★★", "★★★★★"})
	if n == 0 || !albumConfirm(h, fmt.Sprintf(iqText("将收藏篮 %d 张照片标记为 %d 星？同内容共享星级。", "Set %d photos to %d stars? Identical copies share ratings."), len(records), n)) {
		return nil
	}
	if gallery.window != h || !slices.Equal(records, pickBasket) {
		return changedPhotoError()
	}
	_, e := ratePicks(records, n)
	if e == nil {
		setText(gallery.progress, iqText("本机星级已保存", "Stars saved"))
	}
	return e
}
func quickHint() string {
	return iqText("快选 K · 1–5 星 · B 入篮 · X 排除 · Del 删除 · Ctrl+Z 撤销", "K Picks · 1–5 ★ · B Basket · X Exclude · Del Trash · Ctrl+Z Undo")
}
func togglePicks(h uintptr) {
	s, r := &catViewer.sequence, &catViewer.rating
	if s.review != nil || catViewer.comparison != nil || privateMode() || vaultLocked() {
		return
	}
	catViewer.deck.stop(h)
	if r.changed() {
		r.notice = tr("未保存 · 按回车或点击保存评分")
	} else {
		s.quick = !s.quick
		if s.quick {
			s.focus = false
			r.notice = quickHint()
		} else {
			r.notice = iqText("已退出快速选片", "Quick picks off")
		}
	}
	r.reveal(h)
	r.redraw(h)
}
func (u *quickUndo) restore() error {
	r := u.record
	if privateMode() || vaultLocked() || vaultHidden(r.Path) || !privacyLocalPath(r.Path) || sensitivePending(r.Digest) {
		return errLocalOnly
	}
	if u.action == viewRecycle {
		b, e := readRecycle()
		if e != nil {
			return e
		}
		index := slices.Index(b.Records, r)
		if index < 0 {
			return changedPhotoError()
		}
		if e = b.restore(index, activeDirs()); e != nil {
			return e
		}
		rescan()
		refreshRecycleViews()
		return nil
	}
	if err := checkAlbumFile(r.Path, r.Digest, r.Size); err != nil {
		return err
	}
	switch u.action {
	case viewExclude:
		if pathIndex(prefs.Excluded, r.Path) < 0 {
			return changedPhotoError()
		}
		next := prefs
		next.Excluded = togglePath(next.Excluded, r.Path)
		if u.favorite && pathIndex(next.Favorites, r.Path) < 0 {
			next.Favorites = togglePath(next.Favorites, r.Path)
		}
		if e := saveLibraryChange(next); e != nil {
			return e
		}
		for _, p := range allLists() {
			if allowed(r.Path) && pathUnder(r.Path, p.dirs) && pathIndex(p.queue, r.Path) < 0 {
				p.queue = append(p.queue, r.Path)
			}
		}
		refreshPanel()
	case 'B':
		i := slices.Index(pickBasket, r)
		if i < 0 {
			return changedPhotoError()
		}
		pickBasket = slices.Delete(pickBasket, i, i+1)
		notifyBasket()
	default:
		marks, e := starRatings()
		if e != nil {
			return e
		}
		if marks[r.Digest] != u.after {
			return changedPhotoError()
		}
		if u.existed {
			marks[r.Digest] = u.before
		} else {
			delete(marks, r.Digest)
		}
		return commitStars(marks)
	}
	return nil
}

func quickNotice(h uintptr, note string) {
	if catViewer.window != h || h == 0 {
		return
	}
	r := &catViewer.rating
	r.notice = note
	r.reveal(h)
	r.redraw(h)
}
func undoPick(h uintptr) error {
	s := &catViewer.sequence
	if s.lastPick == nil {
		return nil
	}
	if catViewer.rating.changed() {
		return fmt.Errorf("%s", tr("未保存 · 按回车或点击保存评分"))
	}
	if err := s.lastPick.restore(); err != nil {
		return err
	}
	s.lastPick = nil
	quickNotice(h, iqText("已撤销上一次快选", "Quick pick undone"))
	return nil
}

func quickPick(h, key uintptr, confirm func(uintptr, string) bool) error {
	r, s := &catViewer.rating, &catViewer.sequence
	path := r.path
	if !s.quick || h == 0 || catViewer.window != h || s.review != nil || privateMode() || vaultLocked() || vaultHidden(path) || viewerPending(path) || !privacyLocalPath(path) {
		return errLocalOnly
	}
	if r.changed() {
		return fmt.Errorf("%s", tr("未保存 · 按回车或点击保存评分"))
	}
	if r.sliding || catViewer.dragging || catViewer.loading != nil || catViewer.image == 0 {
		return fmt.Errorf("%s", tr("正在载入原图…"))
	}
	catViewer.deck.stop(h)
	rec, e := recycleCandidate(viewerItem(path))
	if e != nil {
		return e
	}
	if r.ready && r.source.Digest != "" && r.source.Digest != rec.Digest {
		return changedPhotoError()
	}
	var undo *quickUndo
	var note string
	switch key {
	case '1', '2', '3', '4', '5':
		undo, e = ratePicks([]recycleRecord{rec}, int(key-'0'))
		note = strings.Repeat("★", int(key-'0'))
	case 'B':
		if e = checkAlbumFile(rec.Path, rec.Digest, rec.Size); e != nil {
			return e
		}
		if !slices.Contains(pickBasket, rec) {
			pickBasket = mergeBasket(pickBasket, []recycleRecord{rec})
			undo = &quickUndo{record: rec, action: 'B'}
			notifyBasket()
		}
		note = fmt.Sprintf(iqText("收藏篮 · %d 张", "Basket · %d"), len(pickBasket))
	case viewRecycle, viewExclude:
		favorite := pathIndex(prefs.Favorites, path) >= 0
		if key == viewExclude {
			if e = checkAlbumFile(rec.Path, rec.Digest, rec.Size); e != nil {
				return e
			}
		}
		if err := manageWallpaper(h, path, -1, key == viewRecycle, confirm); err != nil {
			return err
		}
		if key == viewRecycle || h != catViewer.window || path != r.path || pathIndex(prefs.Excluded, path) < 0 {
			return nil
		}
		undo = &quickUndo{record: rec, action: key, favorite: favorite}
		note = iqText("已排除，原图保留", "Excluded. File kept.")
	default:
		return nil
	}
	if e != nil {
		return e
	}
	if h != catViewer.window || path != r.path {
		return nil
	}
	r.edited = true
	s.lastPick = undo
	s.undo = nil
	if s.index+1 < len(s.paths) {
		moveViewer(h, 1)
	}
	quickNotice(h, note+iqText("   ·   快选 K   ·   Ctrl+Z 撤销", "   ·   Quick picks K   ·   Ctrl+Z Undo"))
	return nil
}

// A successful deletion must not leave the old file in a filmstrip,
// automatic slideshow, or navigation snapshot.
func advanceRecycledPick(h uintptr, record recycleRecord) {
	s := &catViewer.sequence
	for step := 1; step < len(s.paths); step++ {
		next := s.paths[s.at(step)]
		if strings.EqualFold(next, record.Path) || !s.allowed(next) || viewerPending(next) {
			continue
		}
		moveViewer(h, step)
		if h != catViewer.window {
			return
		}
		if catViewer.rating.path != next {
			break
		}
		s.paths = slices.DeleteFunc(s.paths, func(p string) bool { return strings.EqualFold(p, record.Path) })
		s.index = slices.Index(s.paths, next)
		catViewer.deck.bag = nil
		catViewer.deck.thumbKeys = nil
		catViewer.deck.firstThumb = -1
		s.undo = nil
		s.lastPick = &quickUndo{record: record, action: viewRecycle}
		quickNotice(h, iqText("已移入回收站    Ctrl+Z 撤销", "Moved to recycle bin    Ctrl+Z Undo"))
		return
	}
	closePhotoViewer()
}

func quickKey(h, key, l uintptr) bool {
	s := &catViewer.sequence
	if key == 'K' {
		if l&(1<<30) == 0 {
			togglePicks(h)
		}
		return true
	}
	if key == 'Z' && s.lastPick != nil {
		state, _, _ := user.NewProc("GetKeyState").Call(17)
		if state&0x8000 == 0 {
			return false
		}
		if l&(1<<30) == 0 {
			if err := undoPick(h); err != nil {
				quickNotice(h, err.Error())
			}
		}
		return true
	}
	if !s.quick {
		return false
	}
	if key >= 0x60 && key <= 0x69 {
		key = key - 0x60 + '0'
	}
	switch key {
	case '1', '2', '3', '4', '5', 'B':
	case 'X':
		key = viewExclude
	case 0x2e:
		key = viewRecycle
	case 13:
		if catViewer.rating.changed() {
			return false
		}
		if l&(1<<30) == 0 {
			viewerAction(h, viewWallpaper)
		}
		return true
	default:
		return false
	}
	if l&(1<<30) == 0 {
		if err := quickPick(h, key, albumConfirm); err != nil {
			quickNotice(h, err.Error())
		}
	}
	return true
}
