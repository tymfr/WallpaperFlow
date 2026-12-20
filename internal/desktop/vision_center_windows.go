package desktop

import (
	"fmt"
	"strings"
	"unsafe"

	"photo-rotator/internal/vision"
)

func openVisionCenter() error {
	if err := openAIDesk(); err != nil {
		return err
	}
	if studio != nil && !privateMode() && !studio.editing {
		studio.setTab(adModels)
	}
	return nil
}

var visionModes = []string{"自动 · 全部已装模型", "轻量 · CLIP", "标准 · CLIP + NIMA"}

func visionDeviceSummary(d vision.Device) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("%s  ·  %d 逻辑处理器", d.CPU, d.Threads))
	if d.Total > 0 {
		lines = append(lines, fmt.Sprintf("内存 %.1f GiB  ·  可用 %.1f GiB  ·  拾景工作集 %d MiB", float64(d.Total)/(1<<30), float64(d.Available)/(1<<30), d.WorkingSet>>20))
	}
	for _, g := range d.GPUs {
		lines = append(lines, fmt.Sprintf("%s  ·  专用显存 %d MiB", g.Name, g.Dedicated>>20))
	}
	if len(d.GPUs) == 0 {
		lines = append(lines, "未检测到可报告的硬件显卡")
	}
	mode := vision.Recommend(d.Threads, d.Available)
	lines = append(lines, "", "建议选择「"+visionModes[mode]+"」", "依据逻辑处理器与可用内存建议。显存仅供参考，当前使用 CPU 本机推理。", "", "轻量模式使用 CLIP 识图。标准模式额外启用 NIMA 画质评分。", "自动模式还会使用已安装的中文语义模型。切换保留已有索引。", "仅在线安装时请求模型包，导入和加载模型时校验 SHA-256。")
	return strings.Join(lines, "\n")
}

func (u *studioUI) showDevice() {
	report := visionDeviceSummary(vision.Inspect())
	user.NewProc("MessageBoxW").Call(u.h, uintptr(unsafe.Pointer(wide(report))), uintptr(unsafe.Pointer(wide("拾景 · 设备与模型建议"))), 0x40)
}
