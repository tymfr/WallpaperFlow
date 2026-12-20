package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows"
)

type aiKitFile struct {
	name, digest string
	size         int64
}

var (
	kitNima  = aiKitFile{"nima-technical.onnx", "a9e72da6c6f73e6566fc7c057f55c34df2e46cbb517197cc43984cbc8d417a84", 12964691}
	kitImage = aiKitFile{"rn50-image.onnx", "e70bb422ffe025c31c74910bf746b17e368ba6516c558c99edcfbece17eab9f9", 39923838}
	kitText  = aiKitFile{"rbt3-text.onnx", "344c0d037516aa8ebe534c27cd841b5ed69bc544d18b88ccaab215cfd7f0b44d", 38736520}
	kitVocab = aiKitFile{"vocab.txt", "45bbac6b341c319adc98a532532882e91a9cefc0329aa57bac9ae761c27b291c", 109540}
	kitLock  sync.Mutex
)

func aiKitFiles(kind string) []aiKitFile {
	switch kind {
	case "nima":
		return []aiKitFile{kitNima}
	case "chinese":
		return []aiKitFile{kitImage, kitText, kitVocab}
	}
	return nil
}

func aiKitDir(kind string) string {
	if len(aiKitFiles(kind)) == 0 {
		return ""
	}
	return dataPath(filepath.Join("models", kind+"-v1"))
}
func nimaPath() string { return filepath.Join(aiKitDir("nima"), kitNima.name) }

// Cheap UI check. The cryptographic check runs on import and before loading
// each ONNX graph, never inside a paint callback or for every picture.
func aiKitReady(kind string) bool {
	dir := aiKitDir(kind)
	if dir == "" {
		return false
	}
	for _, f := range aiKitFiles(kind) {
		fi, e := os.Lstat(filepath.Join(dir, f.name))
		if e != nil || !fi.Mode().IsRegular() || fi.Size() != f.size {
			return false
		}
	}
	return true
}
func verifyKitFile(path string, f aiKitFile) error {
	if err := checkAlbumFile(path, f.digest, f.size); err != nil {
		return fmt.Errorf("%s 校验失败，需重新导入。%w", f.name, err)
	}
	return nil
}
func installAIKit(ctx context.Context, kind, source string, progress func(string)) error {
	kitLock.Lock()
	defer kitLock.Unlock()
	dir := aiKitDir(kind)
	if dir == "" || !filepath.IsAbs(source) {
		return errors.New("请选择模型包所在目录。")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := checkRecycleFolder(d); err != nil {
			return errors.New("模型目录不能为链接。")
		}
	}
	// Stage and verify all files before publishing any. Only roll back files
	// that this invocation created, leaving existing verified files in place.
	var temps, targets []string
	defer func() {
		for _, p := range temps {
			_ = os.Remove(p)
		}
	}()
	for _, f := range aiKitFiles(kind) {
		target := filepath.Join(dir, f.name)
		if _, err := os.Lstat(target); err == nil {
			if err = verifyKitFile(target, f); err != nil {
				return err
			}
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if progress != nil {
			progress("正在校验 " + f.name)
		}
		src := filepath.Join(source, f.name)
		if _, e := os.Stat(src); os.IsNotExist(e) {
			src = filepath.Join(source, kind, f.name)
		}
		tmp, err := stageKitFile(ctx, dir, src, f)
		if err != nil {
			return err
		}
		temps = append(temps, tmp)
		targets = append(targets, target)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, p := range temps {
		if err := windows.MoveFile(wide(p), wide(targets[i])); err != nil {
			for _, path := range targets[:i] {
				_ = os.Remove(path)
			}
			return err
		}
	}
	return nil
}

func stageKitFile(ctx context.Context, dir, source string, info aiKitFile) (string, error) {
	sf, e := os.Lstat(source)
	if e != nil {
		return "", e
	}
	if !sf.Mode().IsRegular() || sf.Size() != info.size {
		return "", fmt.Errorf("%s 文件大小或类型不正确。", info.name)
	}
	in, e := os.Open(source)
	if e != nil {
		return "", e
	}
	defer in.Close()
	tmp, e := os.CreateTemp(dir, ".import-*")
	if e != nil {
		return "", e
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp.Name())
		}
	}()
	for remaining := info.size; remaining > 0; {
		if e = ctx.Err(); e != nil {
			break
		}
		n, err := io.CopyN(tmp, in, min(remaining, int64(1<<20)))
		if err != nil {
			e = err
			break
		}
		remaining -= n
	}
	if e = errors.Join(e, tmp.Close()); e != nil {
		return "", e
	}
	if e = verifyKitFile(tmp.Name(), info); e != nil {
		return "", e
	}
	ok = true
	return tmp.Name(), nil
}

func uninstallAIKit(kind string) error {
	kitLock.Lock()
	defer kitLock.Unlock()
	dir := aiKitDir(kind)
	if dir == "" {
		return errors.New("未知模型组件。")
	}
	var names []string
	for _, f := range aiKitFiles(kind) {
		path := filepath.Join(dir, f.name)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		if checkRecycleFolder(dir) != nil || checkRecycleFolder(filepath.Dir(dir)) != nil {
			return errors.New("模型目录不能为链接。")
		}
		if err := verifyKitFile(path, f); err != nil {
			return err
		}
		names = append(names, path)
	}
	for _, path := range names {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}
