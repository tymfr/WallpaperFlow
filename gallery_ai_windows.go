package main

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	clipBytes  = 89117001
	clipHash   = "583fd1110a514667812fee7d684952aaf82a99b959760c8d7dca7e0ab9839299"
	clipRemote = "/Xenova/clip-vit-base-patch32/resolve/main/onnx/vision_model_quantized.onnx"
	aiDownload = 1400 + iota
	aiImport
	aiRemoveClipButton
	aiScan
	aiCancelClipButton
	aiClear
)

var galleryAI struct {
	window, source, scope, location, status, result uintptr
	registered                                      bool
	task                                            *aiJob
	last                                            string
}

type aiJob struct {
	done     chan struct{}
	cancel   context.CancelFunc
	progress chan string
	result   string
	err      error
}

func clipPath() string { return dataPath("models/clip-vision-int8.onnx") }
func verifyClip(path string) error {
	if path == "" {
		return fmt.Errorf("请填写离线模型路径。")
	}
	if err := checkAlbumFile(path, clipHash, clipBytes); err != nil {
		return fmt.Errorf("模型验证失败，请使用指定的 CLIP ViT-B/32 量化视觉模型。%w", err)
	}
	return nil
}
func installClip(ctx context.Context, path, source string, mirror bool, progress func(string)) error {
	return installClipWithFormat(ctx, path, source, mirror, progress, clipDownloadFormat)
}
func installClipWithFormat(ctx context.Context, path, source string, mirror bool, progress func(string), downloadFormat string) error {
	if fi, err := os.Lstat(path); err == nil {
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("模型目标不是普通文件。")
		}
		if verifyClip(path) == nil {
			return nil
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := checkRecycleFolder(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".clip-*.tmp")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if err = f.Close(); err != nil {
		return err
	}
	if source != "" {
		if err = verifyClip(source); err != nil {
			return err
		}
		if err = copyLocalClip(source, temp); err != nil {
			return err
		}
	} else {
		host := "https://huggingface.co"
		if mirror {
			host = "https://hf-mirror.com"
		}
		system, err := windows.GetSystemDirectory()
		if err != nil {
			return err
		}
		exe := filepath.Join(system, "curl.exe")
		if _, err = os.Stat(exe); err != nil {
			return fmt.Errorf("此系统没有 curl.exe，请使用离线导入。")
		}
		cmd := exec.CommandContext(ctx, exe, "--disable", "--fail", "--silent", "--location", "--proto", "=https", "--proto-redir", "=https", "--connect-timeout", "20", "--max-time", "1800", "--max-filesize", fmt.Sprint(clipBytes), "--output", temp, host+clipRemote)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		if err = cmd.Start(); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
	waitDownload:
		for {
			select {
			case e := <-done:
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if e != nil {
					return fmt.Errorf("下载未完成，请更换来源或离线导入。%w", e)
				}
				break waitDownload
			case <-ticker.C:
				if stat, e := os.Stat(temp); e == nil {
					progress(fmt.Sprintf(downloadFormat, float64(stat.Size())/1e6))
				}
			}
		}
	}
	if err = verifyClip(temp); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, err = os.Lstat(path); err == nil {
		return fmt.Errorf("模型目录已有未通过验证的文件，请检查后重试。")
	}
	return windows.MoveFile(wide(temp), wide(path))
}
func copyLocalClip(source, temp string) error {
	ok, _, e := kernel.NewProc("CopyFileW").Call(uintptr(unsafe.Pointer(wide(source))), uintptr(unsafe.Pointer(wide(temp))), 0)
	if ok == 0 {
		return e
	}
	return nil
}
func uninstallClip(path string) error {
	if err := verifyClip(path); err != nil {
		return err
	}
	return os.Remove(path)
}
func openGalleryAI() error {
	if privateMode() {
		return nil
	}
	u := &galleryAI
	if u.window == 0 {
		const class = "WallpaperFlowLocalAI"
		if !u.registered {
			if err := register(class, aiProc, whiteBrush); err != nil {
				return err
			}
			u.registered = true
		}
		h, err := centered(class, "拾景 · 本地 AI", 650, 502, 0x02c80000)
		if err != nil {
			return err
		}
		setupAI(h)
	}
	displayForm(u.window)
	return nil
}
func setupAI(h uintptr) {
	u := &galleryAI
	u.window = h
	albumText(h, "本地图片识别   ·   CLIP ViT-B/32", 24, 20, 590, true)
	albumText(h, "可选组件约 89 MB。仅下载模型时联网，图片与标签保留在本机。", 24, 56, 604, false)
	u.status = albumText(h, "", 24, 90, 604, true)
	u.source = formCombo(h, 24, 132, 294, []string{"模型来源   ·   Hugging Face", "模型来源   ·   HF Mirror 镜像"}, 0)
	albumButton(h, aiDownload, "下载并安装", 330, 126, 142)
	albumButton(h, aiRemoveClipButton, "卸载模型", 484, 126, 140)
	u.location = formControl(h, "EDIT", "", 0x810080, 24, 182, 446, 30, 0)
	user.NewProc("SendMessageW").Call(u.location, 0x1501, 0, uintptr(unsafe.Pointer(wide(tr("离线导入 vision_model_quantized.onnx 的完整路径")))))
	albumButton(h, aiImport, "离线导入", 484, 178, 140)
	albumText(h, "自动标签   ·   可用于搜索和智能相册", 24, 244, 604, true)
	albumText(h, "人像、风景、城市、建筑、汽车、动物、海边、雪景、夜景等。预测可能有误。", 24, 281, 604, false)
	u.scope = formCombo(h, 24, 321, 294, []string{"图库当前选中图片", "筛选结果中的未识别图片", "全部图库中的未识别图片"}, 0)
	albumButton(h, aiScan, "开始识别", 330, 315, 142)
	albumButton(h, aiCancelClipButton, "取消任务", 484, 315, 140)
	u.result = formControl(h, "STATIC", "", 0x80, 24, 372, 602, 65, 0)
	setText(u.result, u.last)
	albumButton(h, aiClear, "清除模型标签", 24, 445, 174)
	albumButton(h, 2, "返回图库", 484, 445, 140)
	aiRefresh()
}
func aiRefresh() {
	u := &galleryAI
	if u.window == 0 {
		return
	}
	state := "未安装   ·   可下载或从本地导入"
	if fi, err := os.Lstat(clipPath()); err == nil && fi.Size() == clipBytes {
		state = "模型已就绪   ·   每次加载前校验 SHA-256"
	}
	if _, err := clipAPI(); err != nil {
		state = galleryError(err)
	}
	setText(u.status, state)
	for _, id := range []uintptr{aiDownload, aiImport, aiRemoveClipButton, aiScan, aiCancelClipButton, aiClear} {
		h, _, _ := user.NewProc("GetDlgItem").Call(u.window, id)
		flag := uintptr(0)
		if (u.task != nil) == (id == aiCancelClipButton) {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(h, flag)
	}
}
func aiAction(id uintptr) error {
	u := &galleryAI
	if id == 2 {
		send(u.window, wmClose, 0, 0)
		return nil
	}
	if u.task != nil {
		if id == aiCancelClipButton {
			u.task.cancel()
		}
		return nil
	}
	path := clipPath()
	src, mirror := "", selected(u.source) == 1
	var items []CatalogItem
	switch id {
	case aiImport:
		src = strings.Trim(editText(u.location), "\"")
		if !filepath.IsAbs(src) {
			return fmt.Errorf("请填写离线模型的完整路径。")
		}
	case aiRemoveClipButton:
		if !albumConfirm(u.window, tr("卸载本地模型？已识别的标签将保留。")) {
			return nil
		}
	case aiClear:
		if !albumConfirm(u.window, tr("清除所有模型自动标签？手动标签和原图将保留。")) {
			return nil
		}
	case aiDownload:
		if _, err := clipAPI(); err != nil {
			return err
		}
	case aiScan:
		switch selected(u.scope) {
		case 0:
			if t, ok := selectedTile(); ok {
				items = append(items, t.item)
			}
		case 1:
			for _, t := range gallery.tiles {
				if !t.item.Broken && len(t.item.AutoTags) == 0 {
					items = append(items, t.item)
				}
			}
		case 2:
			for _, item := range catalogItems() {
				if !item.Broken && len(item.AutoTags) == 0 {
					items = append(items, item)
				}
			}
		}
		if len(items) == 0 {
			return fmt.Errorf("当前没有待识别的图片。")
		}
		if len(items) > 1 && !albumConfirm(u.window, fmt.Sprintf(tr("将在本地识别 %d 张图片，并保存预测标签。手动标签和原图保持不变。"), len(items))) {
			return nil
		}
	default:
		return nil
	}
	if aiStatus().Running {
		return fmt.Errorf("请先在 AI 工作台暂停并结束正在运行的任务。")
	}
	if privateMode() || u.window == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &aiJob{cancel: cancel, done: make(chan struct{}), progress: make(chan string, 1)}
	u.task = j
	u.last = tr("任务准备中，关闭本窗口后仍可在后台运行。")
	setText(u.result, u.last)
	aiRefresh()
	// Freeze formats on the UI thread. The background worker never reads appearance.
	downloadFormat, scanFormat, resultFormat := tr(clipDownloadFormat), tr(clipScanFormat), tr(clipResultFormat)
	go func() {
		defer close(j.done)
		progress := func(s string) {
			select {
			case j.progress <- s:
			default:
			}
		}
		switch id {
		case aiImport, aiDownload:
			j.err = installClipWithFormat(ctx, path, src, mirror, progress, downloadFormat)
			if j.err == nil {
				aiNewPhotos.Store(true)
			}
			j.result = "模型安装完成。"
		case aiRemoveClipButton:
			j.err = uninstallClip(path)
			j.result = "模型已卸载。"
		case aiScan:
			j.result, j.err = scanWithClipFormats(ctx, path, items, progress, scanFormat, resultFormat)
		case aiClear:
			j.err = clearClipTags(ctx)
			j.result = "自动标签已清除。"
		}
	}()
	return nil
}
func galleryAITick() {
	u := &galleryAI
	j := u.task
	if j == nil {
		return
	}
	select {
	case msg := <-j.progress:
		u.last = msg
	default:
	}
	select {
	case <-j.done:
		j.cancel()
		u.task = nil
		u.last = galleryMessage(j.result)
		if j.err != nil {
			u.last = galleryError(j.err)
		}
		if errors.Is(j.err, context.Canceled) {
			u.last = tr("已取消。完成的图片标签已保留。")
		}
		aiRefresh()
		galleryReload(false)
	default:
	}
	if u.window != 0 {
		setText(u.result, u.last)
	}
}
func stopGalleryAI() {
	if galleryAI.window != 0 {
		user.NewProc("DestroyWindow").Call(galleryAI.window)
	}
	if j := galleryAI.task; j != nil {
		j.cancel()
		<-j.done
		galleryAI.task = nil
	}
	galleryAI.last = ""
}
func aiProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if !privateMode() && w>>16 == 0 {
			if err := aiAction(w & 0xffff); err != nil {
				popupText(h, galleryError(err))
			}
		}
	case wmDestroy:
		galleryAI.window = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
