package desktop

import (
	"context"
	"fmt"
	"runtime"
	"sync/atomic"

	"photo-rotator/internal/culling"
)

// Only the selected paths cross the UI/worker boundary. Recheck permissions,
// file identity and sensitive flags in cullAnalyze just like a directory scan.
func scanWorkSelection(ctx context.Context, paths []string, count *atomic.Int64) (out cullSet) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		out.err = err
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	seen := map[string]bool{}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return cullSet{err: err}
		}
		count.Add(1)
		shot, info, e := cullAnalyze(ctx, path)
		if e != nil {
			out.skipped++
			continue
		}
		info.duplicate = seen[shot.Digest]
		if info.duplicate {
			out.duplicates++
		}
		seen[shot.Digest] = true
		out.shots = append(out.shots, shot)
		out.info = append(out.info, info)
	}
	if err := ctx.Err(); err != nil {
		return cullSet{err: err}
	}
	out.groups = culling.GroupByScene(out.shots)
	return
}
func (u *photoDesk) choose() error {
	if u.active != gallery.window || gallery.window == 0 || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	var paths []string
	for _, item := range galleryBatch() {
		if !item.Broken && cullAllowed(item.Path) {
			paths = append(paths, item.Path)
		}
	}
	if len(paths) == 0 {
		return noResults95()
	}
	if cullUI != nil && cullUI.stop != nil {
		return fmt.Errorf("选片任务仍在运行，请在对比选片中查看进度。")
	}
	if err := u.show(idCullHub, true); err != nil {
		return err
	}
	c := cullUI
	if c == nil || c.h != u.active || c.stop != nil {
		return nil
	}
	c.cols = 2
	if len(paths) == 1 {
		c.cols = 1
	}
	c.undo105 = nil
	c.scanPaths("", paths)
	return nil
}
func (u *photoDesk) returnKept() error {
	if cullUI == nil || cullUI.stop != nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	var paths []string
	for i, shot := range cullUI.set.shots {
		if cullUI.book.Marks[cullUI.set.info[i].key] == cullKeep && cullAllowed(shot.Path) && !sensitivePending(shot.Digest) {
			paths = append(paths, shot.Path)
		}
	}
	if len(paths) == 0 {
		return fmt.Errorf("按 P 保留照片后，即可在图库中查看。")
	}
	u.keptPaths = paths
	if gallery.view != nil {
		delete(gallery.view.locations, workKept)
	}
	return u.show(workKept, true)
}
