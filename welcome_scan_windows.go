package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

//go:embed internal/art/welcome/*.jpg
var welcomeArt embed.FS

// The empty state uses the bundled artwork without creating a local library.
var welcomeCover = sync.OnceValue(func() []byte {
	p := samplePixels("1.jpg", coverW, welcomeH)
	shadeCover(p)
	return p
})
var landscapeIcon = sync.OnceValue(func() []byte { return samplePixels("1.jpg", 50, 38) })
var travelIcon = sync.OnceValue(func() []byte { return samplePixels("4.jpg", 50, 38) })

func samplePixels(name string, w, h int) []byte {
	f, err := welcomeArt.Open("internal/art/welcome/" + name)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		return nil
	}
	b := img.Bounds()
	out := make([]byte, w*h*4)
	width := b.Dy() * w / h
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := img.At((b.Dx()-width)/2+x*width/w, y*b.Dy()/h).RGBA()
			i := 4 * (y*w + x)
			out[i], out[i+1], out[i+2], out[i+3] = byte(b>>8), byte(g>>8), byte(r>>8), 255
		}
	}

	return out
}

func shadeCover(p []byte) {
	for i := 0; i+3 < len(p); i += 4 {
		y := i / (4 * coverW)
		k := min(100, 26+(welcomeH-y)*74/171)
		for j := 0; j < 3; j++ {
			p[i+j] = byte(int(p[i+j]) * k / 100)
		}
	}
}

// Only an explicit request for an example installs sample photos. Never
// replace a file in the user's data folder, even if it has the same name.
func exampleFolder(group int) (string, error) {
	dir := dataPath(filepath.Join("Samples", []string{"Scenery", "Travel"}[group]))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("%d.jpg", 3*group+i)
		data, err := welcomeArt.ReadFile("internal/art/welcome/" + name)
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = os.Remove(path)
			return "", err
		}
	}
	return dir, nil
}

type welcomeResult struct {
	photos                    []string
	cover                     []byte
	done, limited, unreadable bool
}

// Keep the first run bounded. The regular catalog takes over after Start.
// Each generation owns its channel so a removed folder can never reappear.
func scanWelcome(ctx context.Context, dirs []string, limit int) <-chan welcomeResult {
	ch := make(chan welcomeResult, 1)
	go func() {
		defer close(ch)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		token, err := initGraphics()
		if err != nil {
			ch <- welcomeResult{done: true, unreadable: true}
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		result := welcomeResult{}
		publish := func() {
			snapshot := result
			snapshot.photos = slices.Clone(result.photos)
			select {
			case <-ch:
			default:
			}
			ch <- snapshot
		}
		seen := make(map[string]bool)
		for _, dir := range dirs {
			if !filepath.IsAbs(dir) || !privacyLocalPath(dir) {
				result.unreadable = true
				continue
			}
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if ctx.Err() != nil {
					return fs.SkipAll
				}
				if err != nil {
					result.unreadable = true
					return nil
				}
				if d.IsDir() && (strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") || !privacyLocalPath(path) || vaultHidden(path)) {
					return fs.SkipDir
				}
				if !d.Type().IsRegular() || !photoFile(path) || vaultHidden(path) || !privacyLocalEntry(d) {
					return nil
				}
				key := catKey(path)
				if seen[key] {
					return nil
				}
				seen[key] = true
				w, h := int32(16), int32(10)
				if len(result.photos) == 0 {
					w, h = coverW, welcomeH
				}
				pixels := previewPixels(path, w, h, false).image
				if len(pixels) != int(w*h*4) {
					result.unreadable = true
					return nil
				}
				if len(result.photos) == 0 {
					shadeCover(pixels)
					result.cover = pixels
				}
				result.photos = append(result.photos, path)
				if len(result.photos) >= limit {
					result.limited = true
					return fs.SkipAll
				}
				publish()
				return nil
			})
			if ctx.Err() != nil {
				return
			}
			if result.limited {
				break
			}
		}
		result.done = true
		publish()
	}()
	return ch
}
