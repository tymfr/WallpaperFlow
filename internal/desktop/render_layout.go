package desktop

import (
	"math"
	"slices"
)

type RenderOptions struct {
	Mode       string
	Portrait   bool // Preserve full portrait originals when spanning displays.
	Subject    bool // Keep subject-aware framing when panorama overrides Mode.
	Brightness int
	Fade       bool
	Effect     int
}

type renderSize struct{ w, h int }
type renderBox struct{ x, y, w, h int }

func (s renderSize) valid() bool    { return s.w > 0 && s.h > 0 }
func (s renderSize) box() renderBox { return renderBox{0, 0, s.w, s.h} }
func (s renderSize) fit(maxSide int) renderSize {
	if max(s.w, s.h) <= maxSide {
		return s
	}
	scale := float64(maxSide) / float64(max(s.w, s.h))
	return renderSize{max(1, int(math.Round(float64(s.w)*scale))), max(1, int(math.Round(float64(s.h)*scale)))}
}

func renderCenter(s, inner renderSize) renderBox {
	return renderBox{(s.w - inner.w) / 2, (s.h - inner.h) / 2, inner.w, inner.h}
}

// The source and destination are explicit rectangles. A huge original is
// cropped at 1:1 in center mode, never distorted to fit.
func renderLayout(src, dst renderSize, mode string) (renderBox, renderBox) {
	fitSize := func(a, b renderSize) renderSize {
		scale := min(float64(b.w)/float64(a.w), float64(b.h)/float64(a.h))
		return renderSize{max(1, int(math.Round(float64(a.w)*scale))), max(1, int(math.Round(float64(a.h)*scale)))}
	}
	switch mode {
	case "center":
		crop := renderSize{min(src.w, dst.w), min(src.h, dst.h)}
		return renderCenter(src, crop), renderCenter(dst, crop)
	case "portrait-blur":
		// Leave breathing room even if the hair touches the very first row.
		// Use the entire oriented image, including when detection is unavailable.
		inner := dst
		if src.h >= src.w {
			inner.h -= 2 * (dst.h * 3 / 100)
			inner.w -= 2 * (dst.w * 2 / 100)
		}
		return src.box(), renderCenter(dst, fitSize(src, inner))
	case "fit", "blur":
		return src.box(), renderCenter(dst, fitSize(src, dst))
	default:
		return renderCenter(src, fitSize(dst, src)), dst.box()
	}
}

// Find the crop along the one axis that needs trimming. Sum contrast,
// colour difference and local edge energy over a small BGRA projection.
// Central composition is a tie-breaker in bland or symmetric scenes.
func renderSmartCrop(src renderSize, crop renderBox, data []byte, sample renderSize) renderBox {
	if len(data) != sample.w*sample.h*4 || sample.w < 3 || sample.h < 3 || crop == src.box() {
		return crop
	}
	horizontal := crop.w < src.w
	axis, total, span := sample.w, src.w, crop.w
	if !horizontal {
		axis, total, span = sample.h, src.h, crop.h
	}
	mean := [3]float64{}
	for i := 0; i < len(data); i += 4 {
		for c := range 3 {
			mean[c] += float64(data[i+c])
		}
	}
	for c := range 3 {
		mean[c] /= float64(sample.w * sample.h)
	}
	weights := make([]float64, axis)
	for y := 1; y < sample.h-1; y++ {
		for x := 1; x < sample.w-1; x++ {
			i := (y*sample.w + x) * 4
			var energy float64
			for c := range 3 {
				p := i + c
				dx := float64(data[p+4]) - float64(data[p-4])
				dy := float64(data[p+4*sample.w]) - float64(data[p-4*sample.w])
				dc := float64(data[p]) - mean[c]
				energy += dx*dx + dy*dy + 0.18*dc*dc
			}
			j := x
			if !horizontal {
				j = y
			}
			weights[j] += math.Sqrt(energy)
		}
	}
	fraction := float64(span) / float64(total)
	bestOffset := (total - span) / 2
	best := -1.0
	for k := 0; k <= axis; k++ {
		position := float64(k) / float64(axis)
		mid := position*(1-fraction) + fraction*0.5
		sum := 0.0
		for j, v := range weights {
			distance := math.Abs(((float64(j)+.5)/float64(axis) - mid) * 2 / fraction)
			if distance <= 1 {
				sum += v * (1 - .65*distance*distance)
			}
		}
		score := (1 + sum) * (1 - .28*(position-.5)*(position-.5))
		if score > best {
			best = score
			bestOffset = int(math.Round(position * float64(total-span)))
		}
	}
	if horizontal {
		crop.x = bestOffset
	} else {
		crop.y = bestOffset
	}
	return crop
}

// A downsampled background needs only a short, repeated box filter.
// The sharp foreground is composited after the background is enlarged.
func renderSoften(pixels []byte, size renderSize) {
	temp := make([]byte, len(pixels))
	for range 3 {
		for y := 0; y < size.h; y++ {
			for x := 0; x < size.w; x++ {
				i := (y*size.w + x) * 4
				for c := range 3 {
					n := 0
					for k := -4; k <= 4; k++ {
						n += int(pixels[4*(y*size.w+min(max(x+k, 0), size.w-1))+c])
					}
					temp[i+c] = byte((n + 4) / 9)
				}
			}
		}
		for y := 0; y < size.h; y++ {
			for x := 0; x < size.w; x++ {
				i := (y*size.w + x) * 4
				for c := range 3 {
					n := 0
					for k := -4; k <= 4; k++ {
						n += int(temp[4*(min(max(y+k, 0), size.h-1)*size.w+x)+c])
					}
					pixels[i+c] = byte((n + 4) / 9)
				}
				pixels[i+3] = 255
			}
		}
	}
}

// Score cropping loss first and low-resolution upscaling second. Keep
// the source shuffle order when candidates are of similar quality.
func renderPenalty(image, display renderSize) float64 {
	if !image.valid() || !display.valid() {
		return math.Inf(1)
	}
	x := float64(display.w) / float64(image.w)
	y := float64(display.h) / float64(image.h)
	return math.Abs(math.Log(x/y)) + 0.45*max(0, math.Log(max(x, y)))
}

func renderRank(queue []string, shown photoSet, sizes []renderSize, read func(string) renderSize) []string {
	if len(queue) < 2 || len(sizes) == 0 {
		return queue
	}
	// A bounded pool avoids scanning huge libraries synchronously. Only
	// matched photos move; unmatched photos retain their relative order.
	rest := slices.Clone(queue[:min(len(queue), max(20, 5*len(sizes)))])
	result := make([]string, 0, len(queue))
	for _, screen := range sizes {
		best := -1
		bestScore := math.Inf(1)
		for i, path := range rest {
			if slices.Contains(shown, path) {
				continue
			}
			score := renderPenalty(read(path), screen)
			if score+0.055 < bestScore {
				best, bestScore = i, score
				if score <= 0.055 {
					break
				}
			}
		}
		if best < 0 {
			break
		}
		result = append(result, rest[best])
		rest = slices.Delete(rest, best, best+1)
	}
	result = append(result, rest...)
	return append(result, queue[len(result):]...)
}
