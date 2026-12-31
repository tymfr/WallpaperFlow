package desktop

import (
	"crypto/sha256"
	"fmt"
	"golang.org/x/sys/windows"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const rtJournal = "portrait-export.json"

type rtItem struct {
	Path, Output, Error string
	Size, Modified      int64
	Edit                rtEdit
	Selected, Done      bool
}
type rtQueue struct {
	Items  []rtItem
	Dest   string
	Cursor int
	Digest string
}

func (q *rtQueue) save() error           { return atomicJSON(dataPath(rtJournal), q) }
func rtPick(h uintptr) ([]string, error) { return rtPickPhotos(h, false) }
func rtPickPhotos(h uintptr, reference bool) ([]string, error) {
	buf := make([]uint16, 1024*1024)
	filter := utf16.Encode([]rune("照片\x00*.jpg;*.jpeg;*.png;*.bmp;*.tif;*.tiff\x00\x00"))
	d := localFileDialog{owner: h, filter: &filter[0], index: 1, file: &buf[0], maxFile: uint32(len(buf)), title: wide("添加照片 · 可按 Ctrl 或 Shift 多选"), flags: 0x02881a0c}
	d.size = uint32(unsafe.Sizeof(d))
	if reference {
		d.title = wide("选择一张参考人像 · 仅提取皮肤统计值")
		d.flags &^= 0x200
	}
	dll := syscall.NewLazyDLL("comdlg32.dll")
	ok, _, _ := dll.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&d)))
	if ok == 0 {
		if code, _, _ := dll.NewProc("CommDlgExtendedError").Call(); code != 0 {
			return nil, fmt.Errorf("选择照片失败 %d", code)
		}
		return nil, nil
	}
	var names []string
	for len(buf) > 0 && buf[0] != 0 {
		i := 0
		for i < len(buf) && buf[i] != 0 {
			i++
		}
		names = append(names, string(utf16.Decode(buf[:i])))
		if i == len(buf) {
			break
		}
		buf = buf[i+1:]
	}
	if len(names) > 1 {
		for i := 1; i < len(names); i++ {
			names[i] = filepath.Join(names[0], names[i])
		}
		names = names[1:]
	}
	return names, nil
}
func rtCollect(paths []string, deep bool, dest string, base rtSettings) ([]rtItem, error) {
	var a []rtItem
	for _, root := range paths {
		if err := privateInput(root); err != nil {
			return a, err
		}
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if path != root && (!deep || d.Name() == "精修" || strings.EqualFold(dest, path)) {
					return filepath.SkipDir
				}
				return nil
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".jpg", ".jpeg", ".png", ".tif", ".tiff", ".bmp":
			default:
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			a = append(a, rtItem{Path: path, Selected: true, Edit: rtEdit{Base: base}, Modified: info.ModTime().UnixNano(), Size: info.Size()})
			return nil
		})
		if err != nil {
			return a, err
		}
	}
	return a, nil
}
func (it rtItem) valid() error {
	if err := privateInput(it.Path); err != nil {
		return err
	}
	st, err := os.Stat(it.Path)
	if err != nil {
		return err
	}
	if st.Size() != it.Size || st.ModTime().UnixNano() != it.Modified {
		return fmt.Errorf("原图已更改，请重新导入")
	}
	return nil
}
func rtMatches(path, digest string) bool {
	if digest == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	return err == nil && fmt.Sprintf("%x", hash.Sum(nil)) == digest
}

// Persist the expected output digest before publishing. A crash between rename
// and cursor commit can then be reconciled without trusting a same-named file.
func (q *rtQueue) export(it *rtItem) error {
	if it.Output != "" && privateInput(it.Output) == nil && rtMatches(it.Output, q.Digest) {
		return nil
	}
	if err := it.valid(); err != nil {
		return err
	}
	p, err := rtLoad(it.Path, it.Edit)
	if err != nil {
		return err
	}
	manual := len(it.Edit.Manual) > 0 || len(it.Edit.Local) > 0 || len(it.Edit.Strokes) > 0
	if len(p.faces) == 0 && !manual && !(it.Edit.Options.Body && p.seg != nil) {
		return fmt.Errorf("未定位到完整人脸")
	}
	if p.missed > 0 && !manual {
		return fmt.Errorf("部分人脸定位不可靠，请复核")
	}
	pix, _ := p.render(it.Edit, false, 0)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+2] = pix[i+2], pix[i]
	}
	dir := q.Dest
	if dir == "" {
		dir = filepath.Join(filepath.Dir(it.Path), "精修")
	}
	if err = privateInput(dir); err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".portrait-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	err = enc.Encode(io.MultiWriter(f, hash), &image.NRGBA{Pix: pix, Stride: p.size.w * 4, Rect: image.Rect(0, 0, p.size.w, p.size.h)})
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if err = it.valid(); err != nil {
		return err
	}
	stem := strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path)) + "_精修"
	for n := 1; ; n++ {
		name := stem
		if n > 1 {
			name += fmt.Sprintf("_v%d", n)
		}
		it.Output = filepath.Join(dir, name+".png")
		if _, err = os.Stat(it.Output); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		q.Digest = fmt.Sprintf("%x", hash.Sum(nil))
		if err = q.save(); err != nil {
			return err
		}
		return windows.MoveFile(wide(f.Name()), wide(it.Output))
	}
}
func (q *rtQueue) step() error {
	i := q.Cursor
	if i < 0 || i >= len(q.Items) {
		return fmt.Errorf("无待处理照片")
	}
	it := &q.Items[i]
	fail := q.export(it)
	it.Done = fail == nil
	it.Error = ""
	if fail != nil {
		it.Error = fail.Error()
	}
	q.Cursor++
	q.Digest = ""
	return q.save()
}
