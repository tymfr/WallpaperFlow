package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ':' cannot appear in a Windows relative filename. A one-way task keeps
// the source name intact and remembers which numbered target belongs to it.
const syncAlias = ":version:"

func syncVersionStem(path string) (string, string) {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	if i := strings.LastIndex(strings.ToLower(filepath.Base(stem)), "_v"); i > 0 {
		base := filepath.Base(stem)
		if n, err := strconv.Atoi(base[i+2:]); err == nil && n > 0 {
			stem = filepath.Join(filepath.Dir(stem), base[:i])
		}
	}
	return stem, ext
}
func syncNames(ctx context.Context, t syncTask, rel string) (string, string, error) {
	stem, ext := syncVersionStem(rel)
	var names []string
	for n := 1; len(names) < 2; n++ {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		candidate := fmt.Sprintf("%s_v%d%s", stem, n, ext)
		free := true
		for _, root := range []string{t.A, t.B} {
			_, err := os.Lstat(filepath.Join(root, candidate))
			if err == nil {
				free = false
				break
			}
			if !os.IsNotExist(err) {
				return "", "", err
			}
		}
		if free {
			names = append(names, candidate)
		}
	}
	return names[0], names[1], nil
}
func (p syncPreview) keepVersions(ctx context.Context, t syncTask, c syncChange, rel string) error {
	v1, v2, e := syncNames(ctx, t, rel)
	if e != nil {
		return e
	}
	a, b := c.Left, c.Right
	if !a.exists() || !b.exists() {
		return fmt.Errorf("两个版本必须都存在")
	}
	// Stage the cross-folder copies first. Never replace an existing version.
	if e = syncCopy(ctx, &a, syncFile{Path: filepath.Join(t.B, v1)}, false); e != nil {
		return e
	}
	if t.Both {
		if e = syncCopy(ctx, &b, syncFile{Path: filepath.Join(t.A, v2)}, false); e != nil {
			return e
		}
	}
	for _, file := range []syncFile{a, b} {
		if e = ctx.Err(); e != nil {
			return e
		}
		if e = syncParents(filepath.Dir(file.Path)); e != nil {
			return e
		}
		i, err := os.Lstat(file.Path)
		if err != nil || !i.Mode().IsRegular() || syncLink(i) || i.Size() != file.Size || !i.ModTime().Equal(file.Time) {
			return fmt.Errorf("文件已变化，已保留原件和新副本：%s", file.Path)
		}
	}
	if e = syncMove(b.Path, filepath.Join(t.B, v2)); e != nil {
		return e
	}
	if t.Both {
		if e = syncMove(a.Path, filepath.Join(t.A, v1)); e != nil {
			if err := syncMove(filepath.Join(t.B, v2), b.Path); err != nil {
				return fmt.Errorf("右侧文件已保留为 %s：%w", v2, e)
			}
			return e
		}
		p.Same[strings.ToLower(v1)] = syncBaseline(a, a)
		p.Same[strings.ToLower(v2)] = syncBaseline(b, b)
	} else {
		k := strings.ToLower(rel)
		p.Same[k] = syncBaseline(a, a)
		p.Same[syncAlias+k] = filepath.Base(v1)
	}
	return nil
}
