package desktop

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"photo-rotator/internal/assets"
)

func assetSidecarPaths(path string) []string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext) + ".xmp"
	full := path + ".xmp"
	switch strings.ToLower(ext) {
	case ".cr3",
		".nef",
		".arw",
		".dng":
		return []string{base, full}
	}
	return []string{full, base}
}
func validSidecarPath(path string) bool {
	if len(path) < 4 || path[1] != ':' || !privacyLocalPath(path) || vaultHidden(path) {
		return false
	}
	switch windows.GetDriveType(wide(path[:3])) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
		return true
	}
	return false
}
func readSidecar(path string) ([]byte, error) {
	if !validSidecarPath(path) {
		return nil, errLocalOnly
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > assets.MaxPacket {
		return nil, assets.ErrUnsupported
	}
	b, err := io.ReadAll(io.LimitReader(f, assets.MaxPacket+1))
	if len(b) > assets.MaxPacket {
		return nil, assets.ErrUnsupported
	}
	return b, err
}

func assetSidecar(x assetEntry, mark assets.Mark, write bool) (assets.Mark, string, error) {
	if !photoFile(x.path) || !validSidecarPath(x.path) {
		return mark, "", errLocalOnly
	}
	st, err := os.Stat(x.path)
	if err != nil {
		return mark, "", err
	}
	c := catalogLive.Load()
	if c == nil {
		return mark, "", errLocalOnly
	}
	c.mu.RLock()
	row := c.rows[catKey(x.path)]
	same := row != nil && row.Digest == x.digest && row.Size == st.Size() && row.Stamp == st.ModTime().UnixNano()
	c.mu.RUnlock()
	if !same {
		return mark, "", errors.New(tr("原片已发生变化，请重新索引。"))
	}
	names := assetSidecarPaths(x.path)
	if !write {
		for _, p := range names {
			b, e := readSidecar(p)
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				return mark, "", e
			}
			m, e := assets.Merge(b, mark)
			return m, filepath.Base(p), e
		}
		return mark, "", errors.New(tr("未找到相邻的 XMP 文件。"))
	}
	p := names[0]
	newer, e := mark.Packet()
	if e != nil {
		return mark, "", e
	}
	previous, e := readSidecar(p)
	exists := e == nil
	if exists {
		if !assets.Owned(previous) {
			return mark, "", errors.New(tr("已有第三方 XMP。为保留未知元数据，未覆盖文件。"))
		}
		if bytes.Equal(previous, newer) {
			return mark, filepath.Base(p), nil
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return mark, "", e
	}
	f, e := os.CreateTemp(filepath.Dir(p), ".wf-xmp-*.tmp")
	if e != nil {
		return mark, "", e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(newer)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return mark, "", e
	}
	if !validSidecarPath(p) || vaultHidden(x.path) || privateMode() {
		return mark, "", errLocalOnly
	}
	var flags uint32 = windows.MOVEFILE_WRITE_THROUGH
	if exists {
		check, err := readSidecar(p)
		if err != nil || !bytes.Equal(check, previous) {
			return mark, "", assets.ErrUnsupported
		}
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	// Creation never overwrites a newly arrived file.
	e = windows.MoveFileEx(wide(f.Name()), wide(p), flags)
	return mark, filepath.Base(p), e
}

func init() {
	for zh, en := range map[string]string{
		"拾景 · 影像资产": "WallpaperFlow · Photo assets",
		"影像资产":      "Photo assets",
		"全部格式":      "All formats",
		"相机原片":      "Camera RAW",
		"全部标记":      "All marks",
		"已评星":       "Rated",
		"未评星":       "Unrated",
		"五星":        "Five stars",
		"带色标":       "Labeled",
		"已拒绝":       "Rejected",
		"红色":        "Red",
		"黄色":        "Yellow",
		"绿色":        "Green",
		"蓝色":        "Blue",
		"紫色":        "Purple",
		"搜索文件名":     "Search",
		"重试解码":      "Retry codecs",
		"刷新索引":      "Refresh list",
		"拒绝":        "Reject",
		"无色标":       "No label",
		"保存本机标记":    "Save locally",
		"查看原图":      "View original",
		"导入 XMP":    "Import XMP",
		"导出 XMP":    "Export XMP",
		"正在读取图库索引…": "Reading the library index…",
		"星级与色标按图片内容共享。只有导出才写入同目录 XMP，保留第三方侧车。": "Identical files share ratings and labels. Only Export writes an XMP sidecar. Third-party data stays intact.",
		"正在重新索引，扫描结束后请刷新。":                     "Indexing. Refresh when the scan finishes.",
		"已导出": "Exported",
		"已保存本机标记，原文件不变。":                                             "Marks saved locally. Original unchanged.",
		"%d 张  ·  总计 %s  ·  扩展格式 %s  ·  重复副本 %s":                     "%d files  ·  %s total  ·  %s extended formats  ·  %s duplicate copies",
		"无法读取，请检查文件及 Windows RAW、HEIF、WebP 或 AV1 解码扩展":               "Check the file and Windows RAW, HEIF, WebP or AV1 codecs.",
		"空间按文件长度统计，不等于可释放容量。RAW、HEIF、AVIF 与 WebP 需相应的 Windows 解码扩展。": "Logical sizes only. RAW, HEIF, AVIF and WebP require compatible Windows codecs.",
		"XMP 标记无效或不兼容，原文件保持不变。":                                      "Unsupported XMP marks. File unchanged.",
		"未找到相邻的 XMP 文件。":                                             "No adjacent XMP sidecar.",
		"原片已发生变化，请重新索引。":                                             "Original changed. Rescan before continuing.",
		"已有第三方 XMP。为保留未知元数据，未覆盖文件。":                                  "Existing third-party XMP left intact.",
		"无法读取 · 请检查文件或 Windows 解码扩展":                                 "Unreadable · Check the file or Windows codecs",
		"图片文件与相机原片":                                                  "Pictures and camera RAW",
		"图片尺寸无效或过大":                                                  "Invalid or oversized dimensions",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
