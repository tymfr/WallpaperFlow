package desktop

import (
	"context"
	"photo-rotator/internal/culling"
	"strconv"
	"sync/atomic"
)

const (
	cullStyle = 0x02cf0000
	cullClass = "WallpaperFlow.CullingStudio"
	cullW     = 980
	cullH     = 610
	cullTimer = 14971
)
const (
	cuOpen = 15081 + iota
	cuCancel
	cuFilter
	cuPeople
	cuColumns
	cuFit
	cuOne
	cuEyes
	cuApply
	cuPrev
	cuNext
	cuGroupPrev
	cuGroupNext
	cuKeep
	cuReject
	cuMaybe
	cuClear
	cuExport
	cuPurpose
	cuBatch
	cuInspect
	cuResearch
	cuAdvanced
	cuXMP
	cuImport15
	cuRate
	cuWeight
)

var cullLabels = []string{"未标记", "保留", "淘汰", "待定"}
var cullFields = []string{"清晰度", "构图", "光影", "色彩", "主体表现", "艺术表现", "个人偏好"}
var cullRegistered bool
var cullUI *cullStudio

type cullStudio struct {
	desk                      deskCullLayout
	stripCache                framePool18
	dx, dy                    int32
	anchors                   map[uintptr]point
	sizing, resizePending     bool
	cache18                   framePool18
	first15                   chan cullSet
	advanced                  bool
	xmpDone                   chan string
	summary13                 []string
	undo105                   []cullEdit105
	view                      cullPreview
	kept, peopleMode, purpose int
	h                         uintptr
	controls                  map[uintptr]uintptr
	book                      cullBook
	set                       cullSet
	order, groupIDs           []int
	suggested                 map[int]bool
	pos, cols, zoom, first    int
	x, y                      float64
	count                     atomic.Int64
	stop                      context.CancelFunc
	scanning                  chan cullSet
	exporting                 chan cullExportResult
	peopleResult              chan cullSet
	byPeople                  int
	original                  []culling.Group
	notice                    string
}

func cullingWindow() uintptr {
	if cullUI != nil {
		return cullUI.h
	}
	return 0
}
func closeCullingStudio() {
	if h := cullingWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openCullingStudio() error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if cullUI == nil {
		book, e := readCullBook()
		if e != nil {
			return e
		}
		if !cullRegistered {
			if e := register(cullClass, cullProc, whiteBrush); e != nil {
				return e
			}
			cullRegistered = true
		}
		h, e := centered(cullClass, tr("拾景 · 专业选片"), cullW, cullH, cullStyle)
		if e != nil {
			return e
		}
		setupCull(h, book)
	}
	displayForm(cullUI.h)
	return nil
}
func setupCull(h uintptr, book cullBook) *cullStudio {
	u := &cullStudio{h: h, book: book, cols: 4, x: .5, y: .5, controls: map[uintptr]uintptr{}, notice: "本地选片 · C 切换 2/4/9 图 · 1–5 星 · 0 清星 · 空格 100% · Ctrl+Z 撤销 · 不改原图"}
	cullUI = u
	setWindowIcons(h)
	themeFrame(h)
	u.anchors = make(map[uintptr]point)
	btn := func(id uintptr, text string, x, y, w int32) {
		if x >= 758 || y == 526 {
			u.anchors[id] = point{x, y}
		}
		u.controls[id] = formControl(h, "BUTTON", text, 0x1000b, x, y, w, 33, id)
	}
	btn(cuOpen, "选择目录", 18, 15, 108)
	btn(cuCancel, "停止", 132, 15, 64)
	u.controls[cuFilter] = formCombo(h, 203, 19, 143, []string{"全部作品", "每组推荐", "未标记", "保留", "淘汰", "待定", "重复副本", "需复核", "细节偏少", "慢快门风险", "亮暗占比高"}, cuFilter)
	btn(cuPeople, "按人物", 354, 15, 96)
	btn(cuColumns, "双图对比", 458, 15, 101)
	btn(cuFit, "全图", 567, 15, 72)
	btn(cuOne, "100%", 645, 15, 77)
	btn(cuEyes, "眼部细节", 731, 15, 107)
	btn(cuExport, "导出保留项", 846, 15, 116)
	u.controls[cuPurpose] = formCombo(h, 340, 55, 126, cullPurposes, cuPurpose)
	u.controls[cuBatch] = formCombo(h, 473, 55, 120, cullBatchChoices, cuBatch)
	btn(cuInspect, "诊断", 599, 51, 69)
	btn(cuResearch, "研究", 675, 51, 73)
	for i, v := range book.Weights {
		id := uintptr(i) + cuWeight
		u.anchors[id] = point{899, 150 + int32(i)*34}
		u.controls[id] = formControl(h, "EDIT", strconv.Itoa(v), 0x00812001, 899, 150+int32(i)*34, 47, 25, id)
		send(u.controls[id], 0xc5, 3, 0)
	}
	btn(cuAdvanced, "选片权重", 758, 51, 99)
	btn(cuXMP, "导出 XMP", 864, 51, 98)
	btn(cuImport15, "导入 XMP 星级", 772, 395, 174)
	btn(cuApply, "应用权重并重排", 772, 397, 174)
	u.showWeights13(false)
	btn(cuGroupPrev, "上组", 18, 526, 68)
	btn(cuPrev, "‹  上张", 91, 526, 80)
	btn(cuNext, "下张  ›", 176, 526, 80)
	btn(cuGroupNext, "下组", 261, 526, 68)
	btn(cuKeep, "P   保留", 338, 526, 80)
	btn(cuReject, "X   淘汰", 423, 526, 80)
	btn(cuMaybe, "U   待定", 508, 526, 80)
	btn(cuClear, "撤销标记", 593, 526, 82)
	btn(cuRate, "我评", 680, 526, 78)
	user.NewProc("SetTimer").Call(h, cullTimer, 120, 0)
	return u
}
