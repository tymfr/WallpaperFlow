package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
)

// Only a stored copy explicitly listed in our recycle journal is eligible.
// The original path may have been reused after recycling.
func recycleTarget(r recycleRecord, dirs []string) error {
	if r.Restored != 0 || !filepath.IsAbs(r.Path) || !privacyLocalPath(r.Path) || !privacyLocalPath(r.Stored) || vaultHidden(r.Path) || sensitivePending(r.Digest) {
		return errLocalOnly
	}
	if err := validateAlbumPath(r.Path, dirs); err != nil {
		return err
	}
	folder := filepath.Join(filepath.Dir(r.Path), recycleDir)
	name := filepath.Base(r.Stored)
	nonce, err := hex.DecodeString(strings.TrimSuffix(name, ".wfitem"))
	if err != nil || len(nonce) != 16 || !strings.HasSuffix(name, ".wfitem") || filepath.Join(folder, name) != r.Stored {
		return errPrivateData
	}
	for p := r.Stored; ; p = filepath.Dir(p) {
		attrs, e := windows.GetFileAttributes(wide(p))
		if e != nil {
			return e
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errPrivateData
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	return checkRecycleFolder(folder)
}

// Bind the digest check and final deletion to the same non-reparse handle.
// No fallback to deleting by filename, even when the file is locked.
func purgeRecord(book *recycleBook, index int, dirs []string) error {
	if index < 0 || index >= len(book.Records) || privateMode() || !vaultGalleryAllowed() {
		return errLocalOnly
	}
	r := book.Records[index]
	if err := recycleTarget(r, dirs); err != nil {
		return err
	}
	h, e := windows.CreateFile(wide(r.Stored), windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return e
	}
	f := os.NewFile(uintptr(h), r.Stored)
	defer f.Close()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 || info.NumberOfLinks != 1 {
		return errPrivateData
	}
	hash := sha256.New()
	n, e := io.Copy(hash, f)
	if e != nil {
		return e
	}
	if n != r.Size || hex.EncodeToString(hash.Sum(nil)) != r.Digest {
		return errors.New(iqText("回收文件已变化，已停止。", "Recycled file changed. Stopped."))
	}
	if err := rememberPurge20(r.Digest); err != nil {
		return err
	}
	flag := [4]byte{1}
	if err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &flag[0], uint32(len(flag))); err != nil {
		return err
	}
	next := recycleBook{Records: slices.Delete(slices.Clone(book.Records), index, index+1)}
	if e = atomicJSON(dataPath("recycle.json"), next); e != nil {
		flag[0] = 0
		return errors.Join(e, windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &flag[0], uint32(len(flag))))
	}
	*book = next
	return nil
}

func updateScoreBin(rows []scoreEntry, permanent bool, ask func(string) bool) (int, error) {
	if privateMode() || !vaultGalleryAllowed() || len(rows) < 1 || len(rows) > 50 {
		return 0, errors.New(iqText("请一次选择 1–50 张图片。", "Select 1–50 photos."))
	}
	title := iqText("恢复所选照片到原目录？", "Restore to the original folders?")
	if permanent {
		title = iqText("永久删除所选回收文件？此操作无法撤销，也不会进入 Windows 回收站。", "Permanently delete these files? This bypasses the Windows Recycle Bin and cannot be undone.")
	}
	var names []string
	var bytes int64
	for i, it := range rows {
		if it.record.Stored == "" || it.record.Restored != 0 || vaultHidden(it.record.Path) {
			return 0, errPrivateData
		}
		if i < 6 {
			names = append(names, it.record.Path)
		}
		bytes += it.record.Size
	}
	if len(rows) > len(names) {
		names = append(names, "…")
	}
	if !ask(fmt.Sprintf("%s\n\n%d %s  ·  %.2f MB\n%s", title, len(rows), iqText("张", "files"), float64(bytes)/(1<<20), strings.Join(names, "\n"))) {
		return 0, nil
	}
	if privateMode() || !vaultGalleryAllowed() {
		return 0, errLocalOnly
	}
	releaseScorePreviews()
	b, e := readRecycle()
	if e != nil {
		return 0, e
	}
	for _, it := range rows {
		if !slices.Contains(b.Records, it.record) {
			return 0, errPrivateData
		}
		if e = recycleTarget(it.record, activeDirs()); e != nil {
			return 0, e
		}
	}
	for i, it := range rows {
		idx := slices.Index(b.Records, it.record)
		if permanent {
			e = purgeRecord(&b, idx, activeDirs())
		} else {
			e = b.restore(idx, activeDirs())
		}
		if e != nil {
			return i, e
		}
	}
	return len(rows), nil
}
