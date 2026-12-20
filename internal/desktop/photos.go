package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

func uniquePaths(paths []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, path := range paths {
		path = filepath.Clean(path)
		key := strings.ToLower(path)
		if !seen[key] {
			seen[key] = true
			out = append(out, path)
		}
	}
	return out
}

func collectPhotos(dirs []string) ([]string, error) {
	var files []string
	var problems []error
	for _, dir := range dirs {
		items, err := scanPhotos(dir)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		files = append(files, items...)
	}
	if len(files) == 0 {
		return nil, errors.Join(problems...)
	}
	// A configured subfolder can also be reached from a parent folder.
	return uniquePaths(files), nil
}

func assetFormat(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cr3", ".nef", ".arw", ".dng", ".heif", ".heic", ".avif", ".webp":
		return true
	}
	return false
}

func photoFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg", ".png", ".bmp":
		return true
	}
	return assetFormat(path)
}

func scanPhotos(dir string) ([]string, error) {
	if !privacyLocalPath(dir) {
		return nil, errLocalOnly
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("请选择文件夹：%s", dir)
	}
	var files []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") || vaultHidden(path) || !privacyLocalPath(path)) {
			return fs.SkipDir
		}
		if d.Type().IsRegular() && photoFile(path) && !vaultHidden(path) && privacyLocalEntry(d) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("目录中没有支持的图片：%s", dir)
	}
	return files, nil
}

func shuffle(files []string, last string) {
	rand.Shuffle(len(files), func(i, j int) {
		files[i], files[j] = files[j], files[i]
	})
	if len(files) > 1 && files[0] == last {
		files[0], files[1] = files[1], files[0]
	}
}
