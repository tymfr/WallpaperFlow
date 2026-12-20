package desktop

import (
	"image"
	"math"
	"strings"
)

var qualityCriteria = [7]string{"分辨率", "清晰度", "屏幕适配", "构图", "色彩", "曝光", "图标可读性"}
var qualityDefaults = [7]int{20, 20, 15, 15, 10, 10, 10}

type qualityRules struct {
	Weights      [7]int
	Minimum      int
	Best, Review bool
}

func (r qualityRules) valid() bool {
	total := 0
	for _, v := range r.Weights {
		if v < 0 || v > 100 {
			return false
		}
		total += v
	}
	return total > 0 && r.Minimum >= 0 && r.Minimum <= 100
}

type qualityResult struct {
	Parts [7]int
	Score int
	Notes string
}

func qualityGrade(s int) string {
	switch {
	case s >= 90:
		return "S"
	case s >= 80:
		return "A"
	case s >= 70:
		return "B"
	case s >= 60:
		return "C"
	default:
		return "D"
	}
}
func qualityScore(img *image.RGBA, width, height int) int {
	return qualityAnalyze(img, renderSize{width, height}, []renderSize{{1920, 1080}}, qualityDefaults).Score
}

// Operates on a bounded thumbnail. The cues are intentionally inspectable:
// local contrast, clipping, salient regions and edge density, not OCR.
func qualityAnalyze(img *image.RGBA, size renderSize, screens []renderSize, weights [7]int) (r qualityResult) {
	if img == nil || !size.valid() || img.Rect.Empty() {
		return r
	}
	clamp := func(v float64) int { return int(math.Round(max(0, min(100, v)))) }
	if len(screens) == 0 {
		screens = []renderSize{{1920, 1080}}
	}
	best := -1
	for _, dst := range screens {
		if !dst.valid() {
			continue
		}
		x, y := float64(size.w)/float64(dst.w), float64(size.h)/float64(dst.h)
		res, fit := clamp(min(x, y)*100), clamp(100*min(x, y)/max(x, y))
		if res+fit > best {
			best = res + fit
			r.Parts[0] = res
			r.Parts[2] = fit
		}
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	prev := make([]int, w)
	var lap, chroma, clip, side, edge, cx, cy, ink, borderInk, skin, sx, sy float64
	var mean, variance float64
	var grid [16]float64
	for y := 0; y < h; y++ {
		left := 0
		for x := 0; x < w; x++ {
			p := img.RGBAAt(x+img.Rect.Min.X, y+img.Rect.Min.Y)
			a, b, c := int(p.R), int(p.G), int(p.B)
			l := (54*a + 183*b + 19*c) >> 8
			mean += float64(l)
			variance += float64(l * l)
			if l < 10 || l > 245 {
				clip++
			}
			chroma += float64(max(a, b, c) - min(a, b, c))
			u, v := (float64(x)+.5)/float64(w), (float64(y)+.5)/float64(h)
			if a > 90 && b > 38 && c > 18 && a > b+14 && b >= c && a-c > 22 && a-c < 136 {
				skin++
				sx += u
				sy += v
			}
			if x > 0 && y > 0 {
				g := math.Abs(float64(l-left)) + math.Abs(float64(l-prev[x]))
				lap += math.Abs(float64(2*l - left - prev[x]))
				grid[(4*y/h)*4+4*x/w] += g
				edge += g
				cx += u * g
				cy += v * g
				if u < .2 {
					side += g
				}
				if g > 98 {
					ink++
					if v > .84 || v < .16 {
						borderInk++
					}
				}
			}
			left = l
			prev[x] = l
		}
	}
	n := float64(w) * float64(h)
	mean /= n
	std := math.Sqrt(max(0, variance/n-mean*mean))
	r.Parts[1] = clamp(15 + 3.5*lap/n + std*.55)
	r.Parts[4] = clamp(35 + std*.8 + chroma/n*.48)
	r.Parts[5] = clamp(106 - 155*clip/n - math.Abs(mean-128)*.29)
	r.Parts[6] = clamp(105 - 1.5*side*5/n)
	if edge > 0 {
		cx /= edge
		cy /= edge
		peak := 0.0
		for _, g := range grid {
			peak = max(peak, g/edge)
		}
		r.Parts[3] = clamp(100 - 120*math.Hypot(cx-.5, cy-.5) - max(0, peak-.35)*80)
	}
	var notes []string
	if r.Parts[1] < 43 {
		notes = append(notes, "细节少或模糊")
	}
	if mean < 40 {
		notes = append(notes, "偏暗")
	} else if mean > 215 {
		notes = append(notes, "偏亮")
	}
	if clip/n > .23 {
		notes = append(notes, "曝光溢出")
	}
	if r.Parts[6] < 45 {
		notes = append(notes, "左侧纹理密集")
	}
	if ink/n > .16 || borderInk/n > .03 && borderInk > ink*.6 {
		notes = append(notes, "疑似密集文字或边缘水印")
		r.Parts[3] = max(0, r.Parts[3]-15)
	}
	if skin/n > .045 && skin/n < .45 {
		x, y := sx/skin, sy/skin
		if x < .22 || x > .78 || y < .15 || y > .85 {
			notes = append(notes, "肤色区域靠边，留意人物裁剪")
			r.Parts[3] = max(0, r.Parts[3]-12)
		}
		if x < .22 {
			r.Parts[6] = max(0, r.Parts[6]-30)
		}
	}
	total, sum := 0, 0
	for i, k := range weights {
		total += k
		sum += k * r.Parts[i]
	}
	if total > 0 {
		r.Score = (sum + total/2) / total
	}
	r.Notes = strings.Join(notes, "、")
	return r
}
