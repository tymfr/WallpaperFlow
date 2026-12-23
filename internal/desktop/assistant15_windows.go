package desktop

import (
	"fmt"
	"os"
	"photo-rotator/internal/photolab"
	"runtime"
	"strings"
	"unsafe"
)

func threads15() int { return min(4, max(1, runtime.NumCPU()/2)) }
func modelStatus15(m coachModel) string {
	var mem struct {
		Size, Load  uint32
		Total, Free uint64
		Other       [5]uint64
	}
	mem.Size = uint32(unsafe.Sizeof(mem))
	kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&mem)))
	status := fmt.Sprintf("CPU %d 线程 · 推理用 %d 线程 · 可用内存 %.1f GiB", runtime.NumCPU(), threads15(), float64(mem.Free)/(1<<30))
	var need int64
	for _, p := range []string{m.weights, m.projector} {
		if p == "" {
			return status + "。选择 GGUF 主模型与配套投影后估算内存。"
		}
		s, e := os.Stat(p)
		if e != nil {
			return status + "。模型文件不可读。"
		}
		need += s.Size()
	}
	status += fmt.Sprintf(" · 模型文件 %.1f GiB", float64(need)/(1<<30))
	if uint64(need)+(2<<30) > mem.Free {
		return status + "。内存余量偏小，建议使用较小模型或离线解答。"
	}
	return status + "。运行时还需要上下文与图像缓存。"
}
func evidence15(v photolab.Vision) string {
	if v.Cols <= 0 || v.Rows <= 0 {
		return "无可靠画面统计。"
	}
	msg := fmt.Sprintf("预览测量：高光约 %.1f%%，暗部约 %.1f%%，%s，%s。", 100*v.Highlights, 100*v.Shadows, v.Light, v.Tone)
	if v.Confidence > 0 {
		msg += fmt.Sprintf("估计视觉重心距左 %.0f%%、距顶 %.0f%%，不等同于主体。", v.X*100, v.Y*100)
	}
	return msg
}
func localAdvice15(q string, v photolab.Vision) string {
	if v.Rows == 0 || v.Cols == 0 {
		return ""
	}
	a := review13(v)
	switch {
	case strings.Contains(q, "曝光") || strings.Contains(q, "过曝") || strings.Contains(q, "欠曝"):
		return a[1] + "\r\n\r\n在看图页点「原片」检查红蓝警示，再点一次预览明暗平衡。"
	case strings.Contains(q, "构图") || strings.Contains(q, "裁剪"):
		return a[0] + "\r\n\r\n" + a[2]
	case strings.Contains(q, "色调") || strings.Contains(q, "色彩"):
		t := "先用中性区域核对白平衡，保留环境色。"
		if strings.Contains(v.Tone, "暖") {
			t = "如果想保留暖光，先只校正主体肤色，对比背景的暖色层次。"
		} else if strings.Contains(v.Tone, "冷") {
			t = "若中性物体也偏蓝，尝试略提高色温，再比较冷暖关系。"
		}
		return v.Tone + " · " + v.Light + "。" + t
	}
	return ""
}

type months15 map[int]map[string]int

func (m months15) add(month int, tone string) {
	if tone == "" || month <= 0 {
		return
	}
	if m[month] == nil {
		m[month] = map[string]int{}
	}
	m[month][tone]++
}
func (m months15) top(month int) string {
	total, best, name := 0, 0, ""
	for k, n := range m[month] {
		total += n
		if n > best || n == best && k < name {
			best, name = n, k
		}
	}
	if total < 3 || best*2 <= total {
		return ""
	}
	return fmt.Sprintf(" · %s %d/%d", name, best, total)
}
