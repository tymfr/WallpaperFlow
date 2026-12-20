package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"sync"
)

// No paths or hardware identifiers in the settings file. A different file
// replacing the original at the same path must not inherit an old crop.
type framingSetting struct {
	Mode          string
	Zoom, X, Y    float64
	Stamp, Length int64
}

type frameMemory struct {
	mu    sync.RWMutex
	file  string
	items map[string]framingSetting
	err   error
}

func frameKey(path, screen string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(catKey(path)+"\x00"+screen)))
}
func (f framingSetting) valid() bool {
	return (f.Mode == "fit" || f.Mode == "fill" || f.Mode == "zoom") && f.Zoom >= 1 && f.Zoom <= 32 && f.X >= 0 && f.X <= 1 && f.Y >= 0 && f.Y <= 1 && f.Length > 0
}
func decodeFrameMemory(b []byte) (map[string]framingSetting, error) {
	var m map[string]framingSetting
	bad := errors.New("构图记录损坏，请先恢复备份。")
	if json.Unmarshal(b, &m) != nil || m == nil {
		return nil, bad
	}
	for k, v := range m {
		if _, e := hex.DecodeString(k); len(k) != 64 || e != nil || !v.valid() {
			return nil, bad
		}
	}
	return m, nil
}
func validFrameMemory(b []byte) bool { _, e := decodeFrameMemory(b); return e == nil }
func (s *frameMemory) load(base string) {
	s.file = filepath.Join(base, "frame-memory.json")
	b, e := privacyReadFile(s.file)
	if e == nil {
		s.items, s.err = decodeFrameMemory(b)
	} else if !errors.Is(e, os.ErrNotExist) {
		s.err = e
	}
}
func (s *frameMemory) lookup(path, screen string) framingSetting {
	s.mu.RLock()
	if len(s.items) == 0 {
		s.mu.RUnlock()
		return framingSetting{}
	}
	f, ok := s.items[frameKey(path, screen)]
	s.mu.RUnlock()
	if ok && !vaultHidden(path) && privacyLocalPath(path) {
		if info, e := os.Stat(path); e == nil && f.Stamp == info.ModTime().UnixNano() && f.Length == info.Size() {
			return f
		}
	}
	return framingSetting{}
}
func (s *frameMemory) save(path, screen string, f framingSetting) error {
	if privateMode() || vaultLocked() || vaultHidden(path) || !privacyLocalPath(path) {
		return errLocalOnly
	}
	if s.err != nil {
		return s.err
	}
	if f.Mode != "" {
		if !f.valid() {
			return errors.New("构图范围无效")
		}
		if info, e := os.Stat(path); e != nil || info.ModTime().UnixNano() != f.Stamp || info.Size() != f.Length {
			return errors.New(tr("图片已变化，请重新打开"))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.items)
	if next == nil {
		next = make(map[string]framingSetting)
	}
	key := frameKey(path, screen)
	if f.Mode != "" {
		next[key] = f
	} else {
		delete(next, key)
	}
	if e := atomicJSON(s.file, next); e != nil {
		return e
	}
	s.items = next
	return nil
}

func (v catViewport) framing() framingSetting {
	w, h := v.size()
	pos := func(offset, extent float64) float64 {
		if extent <= .0001 {
			return .5
		}
		return max(0., min(1., -offset/extent))
	}
	f := framingSetting{Mode: "zoom", Zoom: v.zoom, X: pos(v.x, w-float64(v.w)), Y: pos(v.y, h-float64(v.h))}
	if math.Abs(v.zoom-1) < .0001 {
		f.Mode = "fit"
	} else if math.Abs(v.zoom-v.cover()) < .0001 {
		f.Mode = "fill"
	}
	return f
}
func (v *catViewport) applyFraming(f framingSetting) {
	v.zoom = f.Zoom
	switch f.Mode {
	case "fit":
		v.zoom = 1
	case "fill":
		v.zoom = min(32., v.cover())
	}
	w, h := v.size()
	v.x = -(w - float64(v.w)) * f.X
	v.y = -(h - float64(v.h)) * f.Y
	v.keepVisible()
}

// Clip in source coordinates so zooming never allocates a scaled original.
// Any remaining borders receive a blurred copy, without stretching the image.
func (v catViewport) clipped() (from, to renderBox) {
	width, height := v.size()
	x, y := max(v.x, 0), max(v.y, 0)
	w, h := min(width, float64(v.w)), min(height, float64(v.h))
	axis := func(a, length, full float64, pixels int32) (int, int) {
		n := min(int(pixels), max(1, int(math.Round(length*float64(pixels)/full))))
		return min(int(pixels)-n, max(0, int(math.Round(a*float64(pixels)/full)))), n
	}
	from.x, from.w = axis(x-v.x, w, width, v.imageW)
	from.y, from.h = axis(y-v.y, h, height, v.imageH)
	to = renderBox{int(x), int(y), max(1, int(math.Round(w))), max(1, int(math.Round(h)))}
	return
}
func (f framingSetting) layout(src, dst renderSize) (renderBox, renderBox) {
	v := catViewport{imageW: int32(src.w), imageH: int32(src.h), w: int32(dst.w), h: int32(dst.h)}
	v.applyFraming(f)
	return v.clipped()
}
