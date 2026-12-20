package photolab

import (
	"fmt"
	"image"
	"math"
	"sort"
)

// Vision contains measurements of one orientation-corrected frame. All ratios
// and coordinates use [0,1], origin at the top left. Confidence is the strength
// of evidence for ONE distinct area of visual interest, not a probability of
// correct object recognition. At zero confidence the box is absent.
type Vision struct {
	X, Y, Left, Top, Right, Bottom, Confidence float64
	Thirds, Symmetry, Space                    float64
	Brightness, Contrast, Shadows, Highlights  float64
	Saturation, Warmth                         float64
	Composition, Light, Tone                   string
	Insights                                   []string
	Histogram, Red, Green, Blue                [256]uint32
	Palette                                    []Swatch
	Lines                                      []Segment
	// Row-major maps. Heat = relative salience (0-255), Mask = likely
	// subject (255 inside), Depth = unknown/far/middle/near (0/1/2/3).
	Cols, Rows        int
	Heat, Mask, Depth []byte
}

// Swatch is an average sRGB color and its share of sampled pixels.
type Swatch struct {
	R, G, B uint8
	Share   float64
}

// Segment endpoints in frame coordinates, with a relative support score.
type Segment struct {
	X1, Y1, X2, Y2, Strength float64
}

func visionUnit(f float64) float64 { return min(1, max(0, f)) }

// Analyze samples at most 160x160 pixels, independently of the encoded photo
// size. All working memory is per call. It neither retains nor alters src.
func Analyze(src image.Image) Vision {
	v := Vision{X: .5, Y: .5, Warmth: .5, Composition: "特征不足", Light: "亮度均衡", Tone: "中性·中间调"}
	if src == nil || src.Bounds().Empty() {
		v.Insights = []string{"缺少可用图像，无法判断构图。"}
		return v
	}
	frame := v.sample(src)
	v.Lines = frame.lines()
	v.locate(frame)
	v.describe()
	v.explainGeometry()
	v.explainPalette()
	return v
}

type visionColor struct{ r, g, b float64 }

func (a visionColor) add(b visionColor) visionColor {
	return visionColor{a.r + b.r, a.g + b.g, a.b + b.b}
}

func (a visionColor) scale(k float64) visionColor {
	return visionColor{a.r * k, a.g * k, a.b * k}
}

func (a visionColor) diff(b visionColor) float64 {
	return .3*math.Abs(a.r-b.r) + .5*math.Abs(a.g-b.g) + .2*math.Abs(a.b-b.b)
}

type visionFrame struct {
	w, h int
	pix  []visionColor
	y    []float64
	mean visionColor
}

func (v *Vision) sample(src image.Image) visionFrame {
	b := src.Bounds()
	scale := min(1, 160/float64(max(b.Dx(), b.Dy())))
	w, h := max(1, int(math.Round(scale*float64(b.Dx())))), max(1, int(math.Round(scale*float64(b.Dy()))))
	n := float64(w * h)
	f := visionFrame{w, h, make([]visionColor, w*h), make([]float64, w*h), visionColor{}}
	var sum, sq, lr, tb float64
	for y := 0; y < h; y++ {
		py := b.Min.Y + int((float64(y)+.5)*float64(b.Dy())/float64(h))
		for x := 0; x < w; x++ {
			px := b.Min.X + int((float64(x)+.5)*float64(b.Dx())/float64(w))
			r, g, blue, a := src.At(px, py).RGBA()
			// RGBA() returns premultiplied values. Clamp before compositing
			// since a raw decoder buffer may contain RGB under zero alpha.
			a = min(a, 65535)
			bg := (65535 - a) / 2
			r, g, blue = (min(r, a)+bg)>>8, (min(g, a)+bg)>>8, (min(blue, a)+bg)>>8
			c := visionColor{float64(r), float64(g), float64(blue)}
			f.mean = f.mean.add(c)
			lum := .2126*c.r + .7152*c.g + .0722*c.b
			f.pix[y*w+x], f.y[y*w+x] = c, lum
			v.Histogram[int(math.Round(lum))]++
			v.Red[r]++
			v.Green[g]++
			v.Blue[blue]++
			sum += lum
			sq += lum * lum
			if lum <= 51 {
				v.Shadows++
			} else if lum >= 204 {
				v.Highlights++
			}
			if hi := max(c.r, c.g, c.b); hi > 0 {
				v.Saturation += (hi - min(c.r, c.g, c.b)) / hi
			}
			// Opposite half means with the center row/column ignored.
			lr += lum * float64(max(-1, min(1, 2*x+1-w)))
			tb += lum * float64(max(-1, min(1, 2*y+1-h)))
		}
	}
	f.mean = f.mean.scale(1 / n)
	v.Brightness = visionUnit(sum / n / 255)
	v.Contrast = visionUnit(2 * math.Sqrt(max(0, sq/n-(sum/n)*(sum/n))) / 255)
	v.Shadows, v.Highlights, v.Saturation = v.Shadows/n, v.Highlights/n, visionUnit(v.Saturation/n)
	v.Warmth = visionUnit(.5 + (f.mean.r-f.mean.b)/510)
	v.Palette = visionPalette(f.pix)
	lr /= float64(max(1, w/2*h))
	tb /= float64(max(1, h/2*w))
	switch {
	case math.Abs(lr) > math.Abs(tb) && lr > 15:
		v.Light = "右侧较亮"
	case math.Abs(lr) > math.Abs(tb) && lr < -15:
		v.Light = "左侧较亮"
	case tb > 15:
		v.Light = "下方较亮"
	case tb < -15:
		v.Light = "上方较亮"
	}
	hue, tone := "中性", "中间调"
	if v.Warmth < .47 {
		hue = "冷调"
	} else if v.Warmth > .53 {
		hue = "暖调"
	}
	if v.Brightness < .35 {
		tone = "暗调"
	} else if v.Brightness > .65 {
		tone = "明调"
	}
	v.Tone = hue + "·" + tone
	return f
}

// Split the highest-variance color population across its widest channel at
// the mean. A flat photo yields a single swatch, not five identical ones.
func visionPalette(pix []visionColor) []Swatch {
	type cluster struct {
		total, squares visionColor
		count          int
	}
	var bins [5]cluster
	index := make([]byte, len(pix))
	k := 1
	for {
		clear(bins[:])
		for i, c := range pix {
			b := &bins[index[i]]
			b.total = b.total.add(c)
			b.squares = b.squares.add(visionColor{c.r * c.r, c.g * c.g, c.b * c.b})
			b.count++
		}
		if k == len(bins) {
			break
		}
		var best, cut float64
		var id, channel int
		for i, b := range bins[:k] {
			n := float64(b.count)
			sum := [3]float64{b.total.r, b.total.g, b.total.b}
			for ch, sq := range [3]float64{b.squares.r, b.squares.g, b.squares.b} {
				variation := sq - sum[ch]*sum[ch]/n
				if variation > best && variation > 64*n {
					best, id, channel, cut = variation, i, ch, sum[ch]/n
				}
			}
		}
		if best == 0 {
			break
		}
		for i, c := range pix {
			if int(index[i]) == id && [3]float64{c.r, c.g, c.b}[channel] > cut {
				index[i] = byte(k)
			}
		}
		k++
	}
	out := make([]Swatch, k)
	for i, b := range bins[:k] {
		c := b.total.scale(1 / float64(b.count))
		out[i] = Swatch{uint8(c.r + .5), uint8(c.g + .5), uint8(c.b + .5), float64(b.count) / float64(len(pix))}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Share > out[j].Share })
	return out
}

func (v *Vision) describe() {
	if v.Confidence > 0 {
		if v.Thirds >= .65 {
			v.Composition = "三分法"
		} else if math.Hypot(v.X-.5, v.Y-.5) < .105 {
			v.Composition = "中心构图"
		} else if v.Space >= .5 {
			v.Composition = "留白构图"
		} else {
			v.Composition = "偏置构图"
		}
		v.Insights = append(v.Insights, fmt.Sprintf("视觉重心估计在距左边 %.0f%%、距顶部 %.0f%% 处，与三分交点的接近度 %.0f%%。", 100*v.X, 100*v.Y, 100*v.Thirds))
	} else if v.Contrast >= .05 || len(v.Lines) != 0 {
		v.Composition = "多重重心"
		v.Insights = append(v.Insights, "视觉线索分散，无法可靠圈定唯一主体。")
	} else {
		v.Insights = append(v.Insights, "可辨细节较少，暂不推断主体或空间关系。")
	}
	if v.Symmetry >= .8 {
		if v.Confidence == 0 || math.Abs(v.X-.5) < .09 {
			v.Composition = "对称构图"
		}
		v.Insights = append(v.Insights, "左右镜像区域的颜色接近，试着沿中轴观察两边的呼应。")
	}
	if len(v.Lines) > 0 {
		s := v.Lines[0]
		kind := "对角线"
		if math.Abs(s.Y1-s.Y2) < .08 {
			kind = "水平分割"
		} else if math.Abs(s.X1-s.X2) < .08 {
			kind = "垂直分割"
		}
		if s.Strength >= .55 && (v.Confidence < .3 || kind == "对角线") {
			v.Composition = kind
		}
		v.Insights = append(v.Insights, "主要长边缘呈"+kind+"趋势。对照引导线图层，检查画面边缘的干扰。")
	}
	v.Insights = append(v.Insights,
		fmt.Sprintf("低纹理、低显著性区域约占 %.0f%%，可作为留白参考。", 100*v.Space),
		fmt.Sprintf("%s。暗部约 %.0f%%，高光约 %.0f%%。亮区可能来自背景，不能据此确定灯位。", v.Light, v.Shadows*100, v.Highlights*100))
	if v.Confidence > 0 {
		v.Insights = append(v.Insights, "轮廓与层次依据颜色、纹理及位置估计，不能确定真实物体边界或距离。")
	}
}
