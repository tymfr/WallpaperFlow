package desktop

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"math"
	"runtime"
	"slices"
)

// Opt-in, ephemeral measurement of the largest detected face. Never create
// identity descriptors or persist coordinates, crops or exposure samples.
func studyPortrait(path, digest string) <-chan string {
	out := make(chan string, 1)
	select {
	case flowDecoders <- struct{}{}:
	default:
		out <- "解码器忙，请稍后再试。"
		return out
	}
	go func() {
		defer func() { <-flowDecoders }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		text := "照片已变化或不可用，请重新打开。"
		defer func() { out <- text }()
		if !privacyLocalPath(path) || vaultHidden(path) || sensitivePending(digest) {
			return
		}
		raw, err := curationHash(context.Background(), path)
		if err != nil || hex.EncodeToString([]byte(raw)) != digest {
			return
		}
		token, err := initGraphics()
		if err != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		im, err := renderOpen(path, true)
		if err != nil {
			return
		}
		defer im.close()
		faces, err := detectSubjectPoints(im, nil, true)
		if err != nil {
			text = "本机人像定位模型不可用，仍可使用明暗图层。"
			return
		}
		text = "未定位到足够清晰的脸部，请用明暗图层观察主体。"
		if len(faces) == 0 {
			return
		}
		f := slices.MaxFunc(faces, func(a, b facePoints) int { return cmp.Compare(a.w*a.h, b.w*b.h) })
		w, h := float64(im.size.w), float64(im.size.h)
		cx, cy := (f.points[0][0]+f.points[1][0])/(2*w), (f.points[0][1]+f.points[1][1])/(2*h)
		crop := renderBox{int(f.x * w), int(f.y * h), int(f.w * w), int(f.h * h)}
		if !(cx > 0 && cx < 1 && cy > 0 && cy < 1) || crop.w < 24 || crop.h < 24 {
			return
		}
		px, e := renderSample(im, crop, renderSize{48, 48})
		if e != nil {
			return
		}
		text = fmt.Sprintf("眼线距顶 %.0f%%，距左 %.0f%%。", cy*100, cx*100) + studyFaceLight(px)
	}()
	return out
}
func studyFaceLight(px []byte) string {
	if len(px) != 48*48*4 {
		return "曝光信息不足。"
	}
	// Sample the middle third, avoiding hair, ears and the high-contrast eye line.
	mean := func(x0, x1 int) float64 {
		var total float64
		for y := 23; y < 34; y++ {
			for x := x0; x < x1; x++ {
				j := (y*48 + x) * 4
				total += .0722*float64(px[j]) + .7152*float64(px[j+1]) + .2126*float64(px[j+2])
			}
		}
		return total / float64(11*(x1-x0))
	}
	l, r := mean(9, 21), mean(27, 39)
	if math.Abs(l-r) < 14 {
		return "面部两侧明暗接近。试用窗边柔光，让轮廓保留层次。"
	}
	side := "画面左侧"
	if r > l {
		side = "画面右侧"
	}
	return side + "脸部较亮。模拟侧光时可在暗侧加反光板。"
}
