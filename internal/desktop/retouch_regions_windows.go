package desktop

import "math"

const (
	rtEar = iota
	rtNeck
	rtShoulder
	rtArm
	rtHand
	rtFinger
	rtLeg
)

var rtParts = [7]string{"耳朵", "颈部", "锁骨肩膀", "手臂", "手背", "手指", "腿部"}
var rtBodyDefaults = rtBodySettings{Set: true, Mode: 2, Controls: rtBodyModes[1], Regions: [7]int{85, 90, 85, 80, 75, 65, 80}}

type rtBodySettings struct {
	Set, Off bool
	Mode     int
	Separate bool
	Controls [11]int
	Regions  [7]int
}

func (s rtSettings) bodySettings() rtBodySettings {
	if !s.Body.Set {
		return rtBodyDefaults
	}
	a := s.Body
	if a.Mode == 0 {
		a.Mode = 2
		copy(a.Controls[5:], rtBodyModes[1][5:])
	}
	return a
}

type rtRegion struct {
	owner      uint16
	part       uint8
	confidence uint8
	jaw        uint8
	inside     bool
}
type rtBodyMap struct {
	w, h, step   int
	pixels       []rtRegion
	weights      []rtSkinWeights
	warning      string
	hands, poses int
}
type rtSubject struct {
	face rtFrame
	pose rtSkeleton
}

func rtSubjectFor(m rtMesh, s rtSkeleton) rtSubject {
	scale := max(1., rtDist(m[10], m[152]))
	dx, dy := (m[152].x-m[10].x)/scale, (m[152].y-m[10].y)/scale
	return rtSubject{rtFrame{rtXY{(m[10].x + m[152].x) / 2, (m[10].y + m[152].y) / 2}, scale, dy, -dx}, s}
}
func rtLine(q, a, b rtXY) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	f := rtClip(((q.x-a.x)*dx + (q.y-a.y)*dy) / max(1, dx*dx+dy*dy))
	return math.Hypot(q.x-a.x-f*dx, q.y-a.y-f*dy)
}
func (s rtSkeleton) probability(q rtXY) float64 {
	if len(s.mask) == 0 {
		return 0
	}
	x, y := s.frame.local(q.x, q.y)
	if x < -.5 || x >= .5 || y < -.5 || y >= .5 {
		return 0
	}
	return rtClip(.5 + .18*float64(s.mask[int((y+.5)*256)*256+int((x+.5)*256)]))
}
func (a rtPalm) part(q rtXY) int {
	if rtDist(q, a.center) > 2.2*a.size {
		return -1
	}
	if a.refined {
		for f := 1; f <= 17; f += 4 {
			for k := f; k < f+3; k++ {
				if rtLine(q, a.tips[k], a.tips[k+1]) < a.size*.15 {
					return rtFinger
				}
			}
		}
		if rtLine(q, a.tips[0], a.tips[9]) < a.size*.5 {
			return rtHand
		}
	}
	if rtDist(q, a.center) < .66*a.size {
		return rtHand
	}
	return -1
}
func (s rtSubject) score(q rtXY, hand *rtPalm) (int, float64) {
	x, y := s.face.local(q.x, q.y)
	x = math.Abs(x)
	p := s.pose
	prob := p.probability(q)
	if hand != nil {
		wrist := hand.points[0]
		if hand.refined {
			wrist = hand.tips[0]
		}
		near := 0.
		for _, i := range []int{15, 16} {
			if p.visible[i] {
				near = max(near, 1-rtDist(wrist, p.joint[i])/max(.76*s.face.side, hand.size*1.6))
			}
		}
		return rtHand, near*2 + prob*.5 + .32/(1+math.Hypot(x, y))
	}
	if x > .23 && x < .64 && y > -.21 && y < .33 {
		return rtEar, 1.55 - x*.5 + prob*.25
	}
	if x < .39 && y > .24 && y < 1.05 {
		return rtNeck, 1.55 - x + prob*.25
	}
	best, part := 0., rtArm
	for _, pair := range [][3]int{{11, 12, rtShoulder}, {11, 13, rtArm}, {12, 14, rtArm}, {13, 15, rtArm}, {14, 16, rtArm}, {23, 25, rtLeg}, {24, 26, rtLeg}, {25, 27, rtLeg}, {26, 28, rtLeg}} {
		i, j := pair[0], pair[1]
		if !p.visible[i] || !p.visible[j] {
			continue
		}
		width := .33 * s.face.side
		if pair[2] == rtLeg {
			width *= 1.45
		}
		if v := 1 - rtLine(q, p.joint[i], p.joint[j])/width; v > best {
			best, part = v, pair[2]
		}
	}
	if best == 0 {
		if y > 2.9 {
			part = rtLeg
		} else if x < 1.12 && y > .5 && y < 1.42 {
			part = rtShoulder
		}
	}
	return part, best + .84*prob + .22/(1+math.Hypot(x, y-1))
}
func rtOwner(q rtXY, subjects []rtSubject, hands []rtPalm) (int, int) {
	var hand *rtPalm
	part := -1
	for i := range hands {
		if v := hands[i].part(q); v >= 0 {
			hand = &hands[i]
			part = v
			break
		}
	}
	best, second, id, region := 0., 0., -1, 0
	for i, s := range subjects {
		k, v := s.score(q, hand)
		if v > best {
			second = best
			best, id, region = v, i, k
		} else {
			second = max(second, v)
		}
	}
	if id < 0 || len(subjects) > 1 && (best < .52 || best-second < .23) {
		return -1, 0
	}
	if hand != nil {
		region = part
	}
	return id, region
}
func (p *rtPhoto) bodyMap() rtBodyMap {
	d := p.detectBodies()
	step := max(1, (max(p.size.w, p.size.h)+959)/960)
	m := rtBodyMap{w: (p.size.w + step - 1) / step, h: (p.size.h + step - 1) / step, step: step, warning: d.warning, hands: len(d.palms)}
	m.pixels = make([]rtRegion, m.w*m.h)
	subjects := make([]rtSubject, len(p.faces))
	exclude := make([]float32, m.w*m.h)
	safe := make([]float32, len(exclude))
	for i := range safe {
		safe[i] = 1
	}
	for i, face := range p.faces {
		subjects[i] = rtSubjectFor(face, d.poses[i])
		if len(d.poses[i].mask) > 0 {
			m.poses++
		}
		for k, v := range face {
			face[k] = rtXY{v.x / float64(step), v.y / float64(step)}
		}
		rtGuard(safe, m.w, m.h, face)
		rtPoly(exclude, m.w, m.h, &face, rtOutline, 1)
	}
	for j := range m.h {
		for i := range m.w {
			k := j*m.w + i
			x, y := min(p.size.w-1, i*step+step/2), min(p.size.h-1, j*step+step/2)
			pix := p.src[4*(y*p.size.w+x):]
			f, b, hair := p.seg.sample(x, y, pix)
			if hair > .25 || f+b < .35 {
				continue
			}
			q := rtXY{float64(x), float64(y)}
			if safe[k] == 0 {
				continue
			}
			id, part := rtOwner(q, subjects, d.palms)
			if id < 0 {
				continue
			}
			jaw := uint8(0)
			if part == rtNeck || part == rtEar {
				jaw = rtJawBand(q, &p.faces[id], subjects[id].face.side)
				if jaw != 0 {
					part = rtNeck
				}
			}
			if exclude[k] > 0 && jaw == 0 && (b < .63 || part != rtHand && part != rtFinger) {
				continue
			}
			confidence := b
			if part == rtEar || part == rtNeck {
				confidence += f
			}
			if confidence < .36 {
				continue
			}
			m.pixels[k] = rtRegion{uint16(id + 1), uint8(part), rtByte(255 * rtClip((confidence-.36)/.39) * rtClip((.25-hair)*6)), jaw, jaw > 0 && exclude[k] > 0}
		}
	}
	m.weights = m.feather(p.faces)
	p.bodyInfo.Store(&m)
	return m
}
