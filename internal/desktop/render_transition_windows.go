package desktop

import (
	"os"
)

// Fade only wallpaper pixels, never screenshots, windows, or desktop icons.
// Intermediate frames are intentionally bounded, and are disposed of as
// soon as the OS acknowledges the final high-resolution wallpaper.
func renderFramePixels(path string, size renderSize) ([]byte, error) {
	src, err := renderOpen(path, true)
	if err != nil {
		return nil, err
	}
	defer src.close()
	from, _ := renderLayout(src.size, size, "fill")
	return renderSample(src, from, size)
}

func renderMix(dest, from, to []byte, amount int) {
	for i, v := range from {
		dest[i] = byte((int(v)*(256-amount) + int(to[i])*amount + 128) >> 8)
	}
}

func (s *renderService) fadeFrame(size renderSize, pixels []byte) (string, error) {
	dst, err := renderCanvas(size)
	if err != nil {
		return "", err
	}
	defer dst.close()
	if _, err = dst.pixels(pixels); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(s.dir, "fade-*.jpg")
	if err != nil {
		return "", err
	}
	if err = f.Close(); err == nil {
		err = dst.saveJPEG(f.Name(), 92)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func mixTransition(dst, from, to []byte, size renderSize, amount, effect int) {
	switch effect {
	case 2:
		stride := size.w * 4
		offset := (size.w * amount / 256) * 4
		for row := 0; row < size.h; row++ {
			base := row * stride
			copy(dst[base:], from[base+offset:base+stride])
			copy(dst[base+stride-offset:], to[base:base+offset])
		}
	case 3:
		offset := size.w * 4 * (size.h - size.h*amount/256)
		copy(dst[:offset], from[:offset])
		copy(dst[offset:], to[offset:])
	default:
		renderMix(dst, from, to, amount)
	}
}

func (s *renderService) transition(from, to photoSet, screens []monitor, effect int) ([]photoSet, func()) {
	var temporary []string
	cleanup := func() {
		for _, path := range temporary {
			os.Remove(path)
		}
	}
	weights := []int{28, 90, 166, 228}
	frames := make([]photoSet, len(weights))
	// Leave locked and unchanged monitors untouched, even during transitions.
	count := max(1, len(screens))
	for i := range frames {
		frames[i] = make(photoSet, count)
	}
	for i := 0; i < count; i++ {
		old, next := from[i%len(from)], to[i%len(to)]
		if old == next {
			continue
		}
		size := renderSize{1280, 720}
		if len(screens) > 0 && renderDisplay(screens[i]).valid() {
			size = renderDisplay(screens[i]).fit(1280)
		}
		a, err := renderFramePixels(old, size)
		if err != nil {
			cleanup()
			return nil, nil
		}
		b, err := renderFramePixels(next, size)
		if err != nil {
			cleanup()
			return nil, nil
		}
		pixels := make([]byte, len(a))
		for k, weight := range weights {
			mixTransition(pixels, a, b, size, weight, effect)
			file, err := s.fadeFrame(size, pixels)
			if err != nil {
				cleanup()
				return nil, nil
			}
			temporary = append(temporary, file)
			frames[k][i] = file
		}
	}
	for i := range frames {
		for j, path := range frames[i] {
			if path == "" {
				frames[i][j] = to[j%len(to)]
			}
		}
	}
	return frames, cleanup
}
