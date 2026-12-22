package desktop

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const recycleDir = ".WallpaperFlow-Recycle"

func readRecycle() (recycleBook, error) {
	b := recycleBook{}
	err := readJSON("recycle.json", &b)
	return b, err
}

func albumFileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validateAlbumPath(path string, dirs []string) error {
	if !photoFile(path) || !pathUnder(path, dirs) || filepath.Clean(path) != path || strings.Contains(strings.TrimPrefix(path, filepath.VolumeName(path)), ":") || strings.HasPrefix(path, "\\\\.") || strings.HasPrefix(path, "\\\\?") {
		return fmt.Errorf("不在当前图库内的普通图片路径。")
	}
	for p := filepath.Dir(path); p != filepath.Dir(p); p = filepath.Dir(p) {
		if strings.EqualFold(filepath.Base(p), recycleDir) {
			return fmt.Errorf("图片已在回收站内。")
		}
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("不移动链接或重解析目录内的图片。")
		}
	}
	return nil
}

func checkAlbumFile(path, digest string, size int64) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || fi.Size() != size || len(digest) != 64 {
		return fmt.Errorf("文件类型或大小已变化，请重新扫描。")
	}
	actual, err := albumFileHash(path)
	if err != nil {
		return err
	}
	if actual != digest {
		return fmt.Errorf("文件已变化，请重新扫描后再操作。")
	}
	return nil
}

func checkRecycleFolder(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("回收站位置不是普通目录。")
	}
	return nil
}

func (b *recycleBook) move(path, digest string, size int64, dirs []string) error {
	return b.moveMarked(path, digest, size, dirs, 0, "", reviewScore{-1, -1})
}
func (b *recycleBook) moveMarked(path, digest string, size int64, dirs []string, batch int64, reason string, score reviewScore) error {
	if err := validateAlbumPath(path, dirs); err != nil {
		return err
	}
	if err := checkAlbumFile(path, digest, size); err != nil {
		return err
	}
	folder := filepath.Join(filepath.Dir(path), recycleDir)
	if err := os.Mkdir(folder, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err := checkRecycleFolder(folder); err != nil {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	r := recycleRecord{Path: path, Stored: filepath.Join(folder, hex.EncodeToString(nonce[:])+".wfitem"), Digest: digest, Size: size, At: time.Now().Unix(), Batch: batch, Reason: reason, AIPlus: score.ai + 1, MinePlus: score.mine + 1}
	// Persist the original name before the atomic rename; a crash cannot
	// strand a moved file without recovery metadata.
	next := recycleBook{Records: append(slices.Clone(b.Records), r)}
	if err := atomicJSON(dataPath("recycle.json"), next); err != nil {
		return err
	}
	if err := windows.MoveFile(wide(r.Path), wide(r.Stored)); err != nil {
		return errors.Join(err, atomicJSON(dataPath("recycle.json"), b))
	}
	*b = next
	return nil
}
func (b *recycleBook) restore(index int, dirs []string) error {
	if index < 0 || index >= len(b.Records) {
		return fmt.Errorf("请选择回收记录。")
	}
	r := b.Records[index]
	if r.Restored != 0 {
		return fmt.Errorf("图片已恢复。")
	}
	if err := validateAlbumPath(r.Path, dirs); err != nil {
		return err
	}
	folder := filepath.Join(filepath.Dir(r.Path), recycleDir)
	name := filepath.Base(r.Stored)
	token, err := hex.DecodeString(strings.TrimSuffix(name, ".wfitem"))
	if err != nil || len(token) != 16 || !strings.HasSuffix(name, ".wfitem") || filepath.Join(folder, name) != r.Stored {
		return fmt.Errorf("回收记录中的路径无效。")
	}
	if err := checkRecycleFolder(folder); err != nil {
		return err
	}
	if err := checkAlbumFile(r.Stored, r.Digest, r.Size); err != nil {
		return err
	}
	if err := windows.MoveFile(wide(r.Stored), wide(r.Path)); err != nil {
		return fmt.Errorf(tr("原位置不可用或已存在同名文件，未覆盖：%w"), err)
	}
	b.Records[index].Restored = time.Now().Unix()
	if err := atomicJSON(dataPath("recycle.json"), b); err != nil {
		return fmt.Errorf(tr("图片已恢复，更新记录失败：%w"), err)
	}
	return nil
}
func albumProtected(path string) bool {
	if strings.EqualFold(path, prefs.SafeImage) || pathIndex(prefs.Favorites, path) >= 0 {
		return true
	}
	for _, p := range allLists() {
		if pathIndex(p.shown, path) >= 0 {
			return true
		}
		for _, locked := range p.locks {
			if strings.EqualFold(path, locked) {
				return true
			}
		}
	}
	return false
}
func recycleCandidate(item CatalogItem) (recycleRecord, error) {
	c := catalogLive.Load()
	if c == nil {
		return recycleRecord{}, fmt.Errorf("图库未就绪。")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(item.Path)]
	if r == nil || len(r.Digest) != 64 || r.Broken || r.Path != item.Path || item.Modified != r.Modified || item.Size != r.Size || r.Thumb != item.Thumb {
		return recycleRecord{}, fmt.Errorf("图片信息已变化或索引未完成，请重新扫描。")
	}
	return recycleRecord{Path: r.Path, Digest: r.Digest, Size: r.Size}, nil
}

func confirmRecycle(h uintptr, items []CatalogItem, keep *CatalogItem) error {
	if privateMode() || len(items) == 0 {
		return nil
	}
	if len(items) > 50 {
		return fmt.Errorf("单次最多回收 50 张，请分批选择。")
	}
	var survivor recycleRecord
	var err error
	msg := tr("确认移到拾景回收站？\n可在「重复管理 → 回收记录」恢复。保留副本仍占用原盘空间。\n")
	if keep != nil {
		survivor, err = recycleCandidate(*keep)
		if err != nil {
			return err
		}
		msg += tr("\n保留   ") + keep.Path + "\n"
	}
	if len(items) > 1 {
		msg += tr("\n请逐张核对，同组近似图片可能是不同作品。\n")
	}
	batch := make([]recycleRecord, 0, len(items))
	for _, it := range items {
		r, err := recycleCandidate(it)
		if err != nil {
			return err
		}
		if strings.EqualFold(r.Path, survivor.Path) || albumProtected(r.Path) {
			return fmt.Errorf(tr("不能回收保留项、正在显示的图片、安全壁纸或收藏图片。\n%s"), r.Path)
		}
		msg += tr("\n移入   ") + r.Path
		batch = append(batch, r)
	}
	if !albumConfirm(h, msg) {
		return nil
	}
	b, err := readRecycle()
	if err != nil {
		return err
	}
	if keep != nil {
		if err := validateAlbumPath(survivor.Path, activeDirs()); err != nil {
			return err
		}
		if err := checkAlbumFile(survivor.Path, survivor.Digest, survivor.Size); err != nil {
			return fmt.Errorf(tr("保留图片不可用：%w"), err)
		}
	}
	defer func() { rescan(); duplicatesRefresh() }()
	for i, r := range batch {
		if albumProtected(r.Path) {
			return fmt.Errorf(tr("已移入 %d 张。正在使用的图片已跳过。"), i)
		}
		if err := b.move(r.Path, r.Digest, r.Size, activeDirs()); err != nil {
			return fmt.Errorf(tr("已移入 %d 张，遇到错误后停止：%w"), i, err)
		}
	}
	return nil
}
