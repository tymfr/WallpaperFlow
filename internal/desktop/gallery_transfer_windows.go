package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The caller explicitly chooses the destination. Never overwrite an existing
// filename, follow an online placeholder, or remove a protected wallpaper.
func transferOne(it CatalogItem, dest string, move bool) error {
	path := it.Path
	if privateMode() || vaultLocked() || vaultHidden(path) || vaultHidden(dest) || !privacyLocalPath(path) || !privacyLocalPath(dest) || viewerPending(path) {
		return errLocalOnly
	}
	if err := validateAlbumPath(path, activeDirs()); err != nil {
		return err
	}
	if err := checkRecycleFolder(dest); err != nil {
		return err
	}
	for p := dest; p != filepath.Dir(p); p = filepath.Dir(p) {
		if strings.EqualFold(filepath.Base(p), recycleDir) {
			return errLocalOnly
		}
	}
	to := filepath.Join(dest, filepath.Base(path))
	if !privacyLocalPath(to) || vaultHidden(to) {
		return errLocalOnly
	}
	if move && albumProtected(path) {
		return errors.New(tr("正在使用或已收藏的图片不能移动。"))
	}
	r, err := recycleCandidate(it)
	if err != nil {
		return err
	}
	if err = checkAlbumFile(path, r.Digest, r.Size); err != nil {
		return err
	}
	if move {
		return windows.MoveFileEx(wide(path), wide(to), windows.MOVEFILE_COPY_ALLOWED|windows.MOVEFILE_WRITE_THROUGH)
	}
	if ok, _, err := kernel.NewProc("CopyFileW").Call(uintptr(unsafe.Pointer(wide(path))), uintptr(unsafe.Pointer(wide(to))), 1); ok == 0 {
		return err
	}
	return nil
}

func transferPhotos(h uintptr, items []CatalogItem, move bool) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	caption := tr("复制到文件夹…")
	if move {
		caption = tr("移动到文件夹…")
	}
	dest, err := chooseFolder(h, caption)
	if err != nil || dest == "" {
		return 0, err
	}
	if !privacyLocalPath(dest) || vaultHidden(dest) || privateMode() || vaultLocked() {
		return 0, errLocalOnly
	}
	if move && !albumConfirm(h, fmt.Sprintf(tr("确认移动 %d 张图片？不会覆盖同名文件。\n%s"), len(items), dest)) {
		return 0, nil
	}
	if h == 0 || h != gallery.window && h != catViewer.window {
		return 0, nil
	}
	defer rescan()
	count, skipped := 0, 0
	for _, it := range items {
		if err := transferOne(it, dest, move); err != nil {
			if errors.Is(err, os.ErrExist) {
				skipped++
				continue
			}
			return count, fmt.Errorf(tr("已处理 %d 张，出错后停止。%w"), count, err)
		}
		count++
	}
	if skipped > 0 {
		return count, fmt.Errorf(tr("已处理 %d 张，跳过 %d 个同名文件。"), count, skipped)
	}
	return count, nil
}

func drawViewerFit(dc uintptr, b rect, size renderSize, pixels []byte) {
	if size.w < 1 || size.h < 1 || b.Right <= b.Left || b.Bottom <= b.Top || len(pixels) < size.w*size.h*4 {
		return
	}
	_, to := renderLayout(size, renderSize{int(b.Right - b.Left), int(b.Bottom - b.Top)}, "fit")
	info := [10]int32{40, int32(size.w), -int32(size.h), 1 | 32<<16}
	gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("SetBrushOrgEx").Call(dc, 0, 0, 0)
	gdi.NewProc("StretchDIBits").Call(dc, uintptr(int(b.Left)+to.x), uintptr(int(b.Top)+to.y), uintptr(to.w), uintptr(to.h), 0, 0, uintptr(size.w), uintptr(size.h), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
}

func init() {
	english["正在使用或已收藏的图片不能移动。"] = "Cannot move a favorite or active wallpaper."
	english["确认移动 %d 张图片？不会覆盖同名文件。\n%s"] = "Move %d photos without overwriting files?\n%s"
	english["已处理 %d 张，出错后停止。%w"] = "Processed %d. Stopped on error. %w"
	english["已处理 %d 张，跳过 %d 个同名文件。"] = "Processed %d. Skipped %d existing names."
}
