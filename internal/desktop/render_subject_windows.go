package desktop

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"photo-rotator/internal/art"
	"slices"
	"sync"
	"unsafe"
)

// MIT, Shiqi Yu, 2020. Original model, license in tools/models/LICENSE-YuNet.txt.
var subjectYuNet = art.SubjectYuNet

// Coordinates are relative to the oriented source. No identity, face crop,
// landmark or face coordinates are written to disk.
type subjectBox struct{ x, y, w, h float64 }
type subjectAnalysis struct {
	faces   []subjectBox
	weights [24 * 24]float64
}

var subjectMemo struct {
	sync.Mutex
	key  [32]byte
	last subjectAnalysis
}

func clearSubjectMemo() {
	subjectMemo.Lock()
	defer subjectMemo.Unlock()
	subjectMemo.key = [32]byte{}
	subjectMemo.last = subjectAnalysis{}
}

func detectSubjects(src renderBitmap) ([]subjectBox, error) {
	faces, err := detectSubjectPoints(src, nil, false)
	out := make([]subjectBox, len(faces))
	for i, f := range faces {
		out[i] = f.subjectBox
	}
	return out, err
}

type facePoints struct {
	subjectBox
	confidence float64
	points     [5][2]float64
}

func detectSubjectPoints(src renderBitmap, s *clipSession, landmarks bool) ([]facePoints, error) {
	return detectSubjectRegion(src, src.size.box(), s, landmarks, .78)
}
func detectSubjectRegion(src renderBitmap, areaBox renderBox, s *clipSession, landmarks bool, threshold float64) ([]facePoints, error) {
	const side = 640
	const area = side * side
	var err error
	if s == nil {
		if fmt.Sprintf("%x", sha256.Sum256(subjectYuNet)) != "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4" {
			return nil, fmt.Errorf("YuNet 模型校验失败。")
		}
		s, err = openOrtGraph("", subjectYuNet)
		if err != nil {
			return nil, err
		}
		defer s.close()
	}
	// Keep the aspect ratio. YuNet consumes BGR float pixels without
	// normalization; padding on the right/bottom is black.
	_, to := renderLayout(renderSize{areaBox.w, areaBox.h}, renderSize{side, side}, "fit")
	sample, err := renderSample(src, areaBox, renderSize{to.w, to.h})
	if err != nil {
		return nil, err
	}
	input := make([]float32, area*3)
	for y := 0; y < to.h; y++ {
		for x := 0; x < to.w; x++ {
			for c := range 3 {
				input[c*area+y*side+x] = float32(sample[4*(y*to.w+x)+c])
			}
		}
	}
	var names []string
	var buffers [][]float32
	prefixes := []string{"cls", "obj", "bbox"}
	if landmarks {
		prefixes = append(prefixes, "kps")
	}
	for k, prefix := range prefixes {
		for _, stride := range []int{8, 16, 32} {
			count := area / (stride * stride)
			if k == 3 {
				count *= 10
			}
			if k == 2 {
				count *= 4
			}
			names = append(names, fmt.Sprintf("%s_%d", prefix, stride))
			buffers = append(buffers, make([]float32, count))
		}
	}
	err = s.runOutputs(names, buffers, clipInput{"input", unsafe.Pointer(&input[0]), uintptr(len(input) * 4), 1, []int64{1, 3, side, side}})
	if err != nil {
		return nil, err
	}
	var boxes []facePoints
	for k, stride := range []int{8, 16, 32} {
		columns := side / stride
		for i, cls := range buffers[k] {
			score := math.Sqrt(float64(cls * buffers[k+3][i]))
			if !(score >= threshold) {
				continue
			}
			b := buffers[k+6][4*i:]
			sx, sy := float64(stride)/float64(to.w), float64(stride)/float64(to.h)
			cx := (float64(i%columns) + float64(b[0])) * sx
			cy := (float64(i/columns) + float64(b[1])) * sy
			if cx <= 0 || cy <= 0 || cx >= 1 || cy >= 1 {
				continue
			}
			w, h := math.Exp(float64(b[2]))*sx, math.Exp(float64(b[3]))*sy
			if !(w > 0 && h > 0 && w < 2 && h < 2) {
				continue
			}
			left, top := max(0, cx-w/2), max(0, cy-h/2)
			face := facePoints{subjectBox: subjectBox{left, top, min(1, cx+w/2) - left, min(1, cy+h/2) - top}, confidence: score}
			if landmarks {
				for j := range face.points {
					p := buffers[9+k][i*10+j*2:]
					face.points[j] = [2]float64{(float64(i%columns) + float64(p[0])) * sx * float64(src.size.w), (float64(i/columns) + float64(p[1])) * sy * float64(src.size.h)}
				}
			}
			boxes = append(boxes, face)
		}
	}
	slices.SortFunc(boxes, func(a, b facePoints) int {
		if a.confidence > b.confidence {
			return -1
		}
		if a.confidence < b.confidence {
			return 1
		}
		return 0
	})
	var result []facePoints
	for _, b := range boxes {
		dup := false
		for _, r := range result {
			inter := b.intersection(r.subjectBox)
			if inter > .3*(b.w*b.h+r.w*r.h-inter) {
				dup = true
				break
			}
		}
		if !dup {
			result = append(result, b)
		}
		if len(result) == 24 {
			break
		}
	}
	return result, nil
}

func (b subjectBox) intersection(other subjectBox) float64 {
	return max(0, min(b.x+b.w, other.x+other.w)-max(b.x, other.x)) * max(0, min(b.y+b.h, other.y+other.h)-max(b.y, other.y))
}

// Combine border-color contrast and local detail so that even non-face
// subjects can guide the crop on machines without an ONNX runtime.
func subjectMap(p []byte) (out [24 * 24]float64) {
	if len(p) != 96*96*4 {
		return
	}
	var border [3]float64
	n := 0
	for y := range 96 {
		for x := range 96 {
			if x >= 4 && x < 92 && y >= 4 && y < 92 {
				continue
			}
			n++
			for c := range 3 {
				border[c] += float64(p[4*(y*96+x)+c])
			}
		}
	}
	for c := range 3 {
		border[c] /= float64(n)
	}
	var sum float64
	for y := 1; y < 95; y++ {
		for x := 1; x < 95; x++ {
			i := 4 * (y*96 + x)
			var value float64
			for c := range 3 {
				grad := math.Abs(float64(p[i+c-4])-float64(p[i+c+4])) + math.Abs(float64(p[i+c-384])-float64(p[i+c+384]))
				value += min(150, grad) + .45*math.Abs(float64(p[i+c])-border[c])
			}
			value = value * value
			out[(y/4)*24+x/4] += value
			sum += value
		}
	}
	if sum > 0 {
		for i := range out {
			out[i] /= sum
		}
	}
	return
}

func analyzeSubject(path string, src renderBitmap) subjectAnalysis {
	if path == "" {
		a, _ := measureSubject(src)
		return a
	}
	subjectMemo.Lock()
	defer subjectMemo.Unlock()
	var key [32]byte
	if info, err := os.Stat(path); err == nil {
		key = sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())))
		if key == subjectMemo.key {
			return subjectMemo.last
		}
	}
	a, err := measureSubject(src)
	if err == nil {
		subjectMemo.key, subjectMemo.last = key, a
	}
	return a
}

func measureSubject(src renderBitmap) (subjectAnalysis, error) {
	p, _ := renderSample(src, src.size.box(), renderSize{96, 96})
	a := subjectAnalysis{weights: subjectMap(p)}
	var err error
	a.faces, err = detectSubjects(src)
	return a, err
}

type subjectFrame struct{ from, to renderBox }

func subjectScreens(all rect, monitors []monitor) []subjectBox {
	if len(monitors) < 2 {
		return []subjectBox{{0, 0, 1, 1}}
	}
	w, h := float64(all.Right-all.Left), float64(all.Bottom-all.Top)
	screens := make([]subjectBox, 0, len(monitors))
	for _, m := range monitors {
		b := m.bounds
		screens = append(screens, subjectBox{float64(b.Left-all.Left) / w, float64(b.Top-all.Top) / h, float64(b.Right-b.Left) / w, float64(b.Bottom-b.Top) / h})
	}
	return screens
}

// YuNet returns a face rectangle. Include hair, side contours and chin,
// clipping the estimate only at the original photograph's boundaries.
func headRegion(face subjectBox) subjectBox {
	l, t := max(0., face.x-.36*face.w), max(0., face.y-.65*face.h)
	r, b := min(1., face.x+1.36*face.w), min(1., face.y+1.30*face.h)
	return subjectBox{l, t, r - l, b - t}
}

func screenPixels(s subjectBox, dst renderSize) renderBox {
	l, t := int(math.Round(s.x*float64(dst.w))), int(math.Round(s.y*float64(dst.h)))
	r, b := int(math.Round((s.x+s.w)*float64(dst.w))), int(math.Round((s.y+s.h)*float64(dst.h)))
	return renderBox{l, t, r - l, b - t}
}

// Use a single physical monitor for the sharp foreground when the seams
// or gaps of a panorama leave no safe spanning crop. The backdrop still spans.
func fitSingleScreen(src, dst renderSize, screens []subjectBox) subjectFrame {
	var best subjectFrame
	for _, screen := range screens {
		area := screenPixels(screen, dst)
		if area.w < 1 || area.h < 1 {
			continue
		}
		from, to := renderLayout(src, renderSize{area.w, area.h}, "portrait-blur")
		if to.w*to.h > best.to.w*best.to.h {
			to.x += area.x
			to.y += area.y
			best = subjectFrame{from, to}
		}
	}
	if best.to.w == 0 {
		best.from, best.to = renderLayout(src, dst, "portrait-blur")
	}
	return best
}

// Check the actual integer transform used by GDI+, not just the continuous
// optimizer. Every complete head must fit on a single physical display.
func (f subjectFrame) keepsHeads(src, dst renderSize, faces, screens []subjectBox) bool {
	for _, face := range faces {
		h := headRegion(face)
		project := func(x float64, n, offset, span, start, length int) float64 {
			return float64(start) + (x*float64(n)-float64(offset))*float64(length)/float64(span)
		}
		x := func(v float64) float64 { return project(v, src.w, f.from.x, f.from.w, f.to.x, f.to.w) }
		y := func(v float64) float64 { return project(v, src.h, f.from.y, f.from.h, f.to.y, f.to.h) }
		left, right, top, bottom := x(h.x), x(h.x+h.w), y(h.y), y(h.y+h.h)
		ok := false
		const eps = 1e-6
		for _, screen := range screens {
			b := screenPixels(screen, dst)
			if left+eps >= float64(b.x) && right <= float64(b.x+b.w)+eps && top+eps >= float64(b.y) && bottom <= float64(b.y+b.h)+eps {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func pixelFrame(chosen subjectBox, src, dst renderSize) subjectFrame {
	axis := func(pos, span float64, srcN, dstN int) (int, int, int, int) {
		first, last := max(0, pos), min(1, pos+span)
		a := min(srcN-1, max(0, int(math.Round((first-pos)*float64(srcN)/span))))
		b := min(srcN, max(a+1, int(math.Round((last-pos)*float64(srcN)/span))))
		c := min(dstN-1, max(0, int(math.Round(first*float64(dstN)))))
		d := min(dstN, max(c+1, int(math.Round(last*float64(dstN)))))
		return a, b - a, c, d - c
	}
	var f subjectFrame
	f.from.x, f.from.w, f.to.x, f.to.w = axis(chosen.x, chosen.w, src.w, dst.w)
	f.from.y, f.from.h, f.to.y, f.to.h = axis(chosen.y, chosen.h, src.h, dst.h)
	return f
}

// Evaluate composition in display coordinates. A face is protected only
// when one monitor contains it. Two half faces across a seam do not count.
func usableSubjectArea(bounds, work rect) subjectBox {
	w, h := float64(bounds.Right-bounds.Left), float64(bounds.Bottom-bounds.Top)
	x, y := max(bounds.Left, work.Left), max(bounds.Top, work.Top)
	r, b := min(bounds.Right, work.Right), min(bounds.Bottom, work.Bottom)
	if w <= 0 || h <= 0 || float64(r-x) < .65*w || float64(b-y) < .65*h {
		return subjectBox{0, 0, 1, 1}
	}
	return subjectBox{float64(x-bounds.Left) / w, float64(y-bounds.Top) / h, float64(r-x) / w, float64(b-y) / h}
}
func iconReserve(screen subjectBox, style int32) subjectBox {
	switch style {
	case 1:
		return subjectBox{screen.x + .81*screen.w, screen.y, .19 * screen.w, screen.h}
	case 2:
		return subjectBox{screen.x, screen.y, .30 * screen.w, screen.h}
	case 3:
		return subjectBox{}
	}
	return subjectBox{screen.x, screen.y, .16 * screen.w, screen.h}
}
func monitorSubjectArea(m monitor) subjectBox {
	work, ok := workForRect(m.bounds)
	if !ok {
		return subjectBox{0, 0, 1, 1}
	}
	return usableSubjectArea(m.bounds, work)
}
func frameSubjects(src, dst renderSize, a subjectAnalysis, screens []subjectBox) subjectFrame {
	return frameWithWork(src, dst, a, screens, nil)
}
func frameWithWork(src, dst renderSize, a subjectAnalysis, screens, work []subjectBox) subjectFrame {
	icons := make([]subjectBox, len(screens))
	rightIcons := make([]subjectBox, len(screens))
	style := labIcons.Load()
	for i, s := range screens {
		icons[i] = iconReserve(s, style)
		if style == 4 {
			rightIcons[i] = iconReserve(s, 1)
		}
	}
	usable := make([]subjectBox, len(screens))
	for i, s := range screens {
		usable[i] = s
		if i < len(work) && work[i].w > 0 && work[i].h > 0 {
			b := work[i]
			usable[i] = subjectBox{s.x + b.x*s.w, s.y + b.y*s.h, b.w * s.w, b.h * s.h}
		}
	}
	fit := min(float64(dst.w)/float64(src.w), float64(dst.h)/float64(src.h))
	fill := max(float64(dst.w)/float64(src.w), float64(dst.h)/float64(src.h))
	zooms := []float64{1}
	if len(a.faces) > 0 {
		zooms = append(zooms, .94, .86, .74, .60, .47, .34, .23, fit/fill)
	}
	best := math.Inf(-1)
	var chosen subjectFrame
	for _, z := range zooms {
		if z < fit/fill && z < .74 {
			continue
		}
		w, h := float64(src.w)*fill*z/float64(dst.w), float64(src.h)*fill*z/float64(dst.h)
		nx, ny := 48, 48
		if math.Abs(w-1) < .0001 {
			nx = 0
		}
		if math.Abs(h-1) < .0001 {
			ny = 0
		}
		if len(a.faces) > 0 {
			nx = min(nx, 24)
			ny = min(ny, 24)
		}
		for i := 0; i <= nx; i++ {
			for j := 0; j <= ny; j++ {
				x, y := (1-w)*float64(i)/float64(max(1, nx)), (1-h)*float64(j)/float64(max(1, ny))
				penalty := .04 * (math.Abs(x-(1-w)/2) + math.Abs(y-(1-h)/2))
				score := z*2.25 - penalty
				if len(a.faces) > 0 {
					for _, f := range a.faces {
						box := subjectBox{x + f.x*w, y + f.y*h, f.w * w, f.h * h}
						keep := 0.
						for idx, s := range screens {
							free := box.intersection(usable[idx]) / (box.w * box.h)
							full := box.intersection(s) / (box.w * box.h)
							icon := (box.intersection(icons[idx]) + box.intersection(rightIcons[idx])) / (box.w * box.h)
							cx, cy := (box.x+box.w/2-s.x)/s.w, (box.y+box.h/2-s.y)/s.h
							keep = max(keep, full*12+free*2-icon*.9-.32*(math.Abs(cx-.56)+math.Abs(cy-.4)))
						}
						score += keep
					}
				} else {
					for k, weight := range a.weights {
						if weight == 0 {
							continue
						}
						px := x + (float64(k%24)+.5)*w/24
						py := y + (float64(k/24)+.5)*h/24
						for idx, s := range screens {
							u, v := (px-s.x)/s.w, (py-s.y)/s.h
							if u < 0 || u > 1 || v < 0 || v > 1 {
								continue
							}
							reward := 1 - .8*((u-.56)*(u-.56)+(v-.47)*(v-.47))
							safe := usable[idx]
							if px < safe.x || px > safe.x+safe.w || py < safe.y || py > safe.y+safe.h {
								reward *= .20
							}
							if icons[idx].w > 0 && px >= icons[idx].x && px < icons[idx].x+icons[idx].w || rightIcons[idx].w > 0 && px >= rightIcons[idx].x && px < rightIcons[idx].x+rightIcons[idx].w {
								reward *= .44
							}
							score += weight * reward
							break
						}
					}
				}
				if score > best {
					frame := pixelFrame(subjectBox{x, y, w, h}, src, dst)
					if frame.keepsHeads(src, dst, a.faces, screens) {
						best, chosen = score, frame
					}
				}
			}
		}
		// Never trade a safe full-screen crop for a better icon margin.
		if z == 1 && chosen.to == dst.box() {
			return chosen
		}
	}
	if chosen.to.w == 0 {
		return fitSingleScreen(src, dst, screens)
	}
	return chosen
}
