package desktop

import (
	"fmt"
	"strings"

	"photo-rotator/internal/photolab"
)

const shootLamp20 = 30472

// A relative lighting plan, never a claim to recover light positions from
// pixel brightness. Left and right follow the photographer facing the subject.
type light20 struct {
	side           int
	manual, scenic bool
}

func (l light20) direction() string {
	switch l.side {
	case -1:
		return "左前方"
	case 1:
		return "右前方"
	default:
		return "正面柔光"
	}
}

func (l light20) caption() string {
	prefix := "建议"
	if l.manual {
		prefix = "试拍"
	}
	return prefix + " · " + l.direction() + "  ↻"
}

func (l *light20) cycle() {
	if !l.manual {
		l.manual = true
		if l.side == -1 {
			l.side = 1
		} else {
			l.side = -1
		}
	} else if l.side == -1 {
		l.side = 1
	} else if l.side == 1 {
		l.side = 0
	} else {
		l.manual = false
	}
}

func (l light20) stamp() string {
	if !l.manual {
		return ""
	}
	return "\r\n试拍主光   " + l.direction()
}

func recallLight20(extra string) light20 {
	line, _, _ := strings.Cut(extra, "\n")
	for side := -1; side <= 1; side++ {
		l := light20{manual: true, side: side}
		if strings.TrimSpace(line) == strings.TrimSpace(l.stamp()) {
			return l
		}
	}
	return light20{}
}

func (l light20) guidance(light string) string {
	observed := "亮度没有明确的左右倾向"
	if light == "左侧较亮" || light == "右侧较亮" {
		observed = "画面" + light
	}
	if light == "" {
		observed = "缺少亮度分析"
	}
	setup := "试用正面漫射光，检查暗部是否仍有层次。"
	if l.side != 0 {
		setup = "从相机看，将主光放在主体" + l.direction() + "约 45°，略高于视线。先只开主光，再由暗侧加反光板，比较阴影。"
		if l.scenic {
			setup = "从相机看，等阳光从主体" + l.direction() + "约 45° 照向场景，比较纹理与阴影。必要时包围曝光。"
		}
	}
	return "布光建议   " + observed + "，无法单凭亮度确定光源。" + setup
}

func frameAdvice20(v photolab.Vision) string {
	if v.Confidence < .25 || v.X < 0 || v.X > 1 {
		return "构图试拍   未识别出稳定重心。先对齐四条画框边缘，再拍居中和三分位置各一张。"
	}
	if v.X < .42 {
		return "构图试拍   重心偏左，主体靠左侧三分线，给画面右侧留白。"
	}
	if v.X > .58 {
		return "构图试拍   重心偏右，主体靠右侧三分线，给画面左侧留白。"
	}
	return "构图试拍   重心接近中央，先居中取景，再检查两侧线条是否平衡。"
}

func (l light20) paint(dc uintptr, line func(int32, int32, int32, int32, uintptr), dot func(int32, int32, int32, uintptr)) {
	const cx, sy = 847, 159
	key := int32(cx + 58*l.side)
	ky := int32(189)
	if l.side == 0 {
		ky = 195
	}
	line(key, ky, cx, sy, studyGold)
	line(cx, sy, cx, sy+12, studyDim)
	dot(cx, sy, 7, studyGold)
	dot(key, ky, 6, studyGold)
	box(dc, rect{839, 219, 855, 230}, studyMint, studyMint, 4)
	label(dc, rect{860, 211, 928, 237}, "相机", smallFont, studyMint, 0)
	left := key - 27
	if l.side == 0 {
		left = key + 18
	}
	label(dc, rect{left, 195, left + 54, 217}, "主光", smallFont, studyGold, 1)
	if l.side != 0 && !l.scenic {
		fill := int32(cx - 58*l.side)
		line(fill, ky, cx, sy, studyDim)
		line(fill-6, ky-5, fill+6, ky+5, studyDim)
		label(dc, rect{fill - 29, 195, fill + 29, 217}, "反光板", smallFont, studyDim, 1)
	}
}

func (l light20) html() string {
	x := 165 + 110*l.side
	y := 66
	tx := x
	caption := "先用正面漫射柔光试拍。观察高光和暗部层次。"
	fill := ""
	if l.side == 0 {
		tx = x + 34
	} else if !l.scenic {
		caption = "先只拍主光，再加入反光板。对比暗部层次与高光细节。"
		fx := 330 - x
		fill = fmt.Sprintf(`<path d="M%d 66L165 29" stroke="#85a4b8" stroke-dasharray="4 4"/><text x="%d" y="88">反光板</text>`, fx, fx)
	} else {
		caption = "观察光线变化与景物的纹理。必要时包围曝光。"
	}
	return fmt.Sprintf(`<h2>布光试拍</h2><article><small>%s · 从相机看向主体</small><svg viewBox="0 0 330 118" xmlns="http://www.w3.org/2000/svg" aria-label="主光方向建议"><g fill="#ddebf2" font-size="12" text-anchor="middle">%s<circle cx="165" cy="29" r="7" fill="#ffcb87"/><path d="M%d %dL165 29" stroke="#ffcb87" stroke-width="2"/><circle cx="%d" cy="%d" r="5" fill="#ffcb87"/><text x="165" y="15">主体</text><text x="%d" y="88">主光</text><rect x="157" y="90" width="16" height="9" rx="2" fill="#68ead0"/><text x="165" y="114">相机</text></g></svg>%s</article>`, l.direction(), fill, x, y, x, y, tx, caption)
}
