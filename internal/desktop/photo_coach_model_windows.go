package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"image"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Executable and model paths are session-only and come from explicit file
// picks, never from albums, imported preferences, command lines or PATH.
type coachModel struct {
	exe, weights, projector string
	digest                  [32]byte
}

var errCoachModel = errors.New("请选择本机可信的 llama-mtmd-cli.exe、GGUF 主模型及匹配的视觉投影")

func coachFile(h uintptr, program bool) (string, error) {
	name, pattern := "选择本地 GGUF 文件", "*.gguf"
	if program {
		name, pattern = "选择可信的 llama.cpp 工具", "llama-mtmd-cli.exe"
	}
	var buf [32768]uint16
	var filter []uint16
	for _, s := range []string{name, pattern, ""} {
		filter = append(filter, windows.StringToUTF16(s)...)
	}
	d := localFileDialog{owner: h, filter: &filter[0], index: 1, file: &buf[0], maxFile: uint32(len(buf)), title: wide(name), flags: 0x0208180c}
	d.size = uint32(unsafe.Sizeof(d))
	com := windows.NewLazySystemDLL("comdlg32.dll")
	if ok, _, _ := com.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&d))); ok == 0 {
		if code, _, _ := com.NewProc("CommDlgExtendedError").Call(); code != 0 {
			return "", errCoachModel
		}
		return "", nil
	}
	return windows.UTF16ToString(buf[:]), nil
}

// Deny replacements of the selected binary while checking its fingerprint and
// starting it. A digest detects later changes; it does not vouch for a tool.
func lockCoachTool(path string) (*os.File, [32]byte, error) {
	var sum [32]byte
	if !strings.EqualFold(filepath.Base(path), "llama-mtmd-cli.exe") || !privacyLocalPath(path) {
		return nil, sum, errCoachModel
	}
	handle, err := windows.CreateFile(wide(path), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, sum, errCoachModel
	}
	f := os.NewFile(uintptr(handle), path)
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 || stat.Size() > 256<<20 {
		f.Close()
		return nil, sum, errCoachModel
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		f.Close()
		return nil, sum, errCoachModel
	}
	copy(sum[:], hash.Sum(nil))
	return f, sum, nil
}
func validCoachWeights(path string) bool {
	if !strings.EqualFold(filepath.Ext(path), ".gguf") || !privacyLocalPath(path) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var sig [4]byte
	_, err = io.ReadFull(f, sig[:])
	return err == nil && string(sig[:]) == "GGUF"
}

// galleryThumbs holds Windows BGRA. Re-encode just visible pixel data and
// leave the UI copy unchanged. No original path/metadata is passed to the CLI.
func coachJPEG(src *image.RGBA) ([]byte, error) {
	if src == nil || src.Bounds().Empty() {
		return nil, errors.New("请先选择照片，等待预览载入")
	}
	im := image.NewRGBA(src.Rect)
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			c := src.RGBAAt(x, y)
			c.R, c.B = c.B, c.R
			im.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if e := jpeg.Encode(&b, im, &jpeg.Options{Quality: 90}); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

type coachOutput struct{ buf bytes.Buffer }

func (b *coachOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > 64<<10 {
		return 0, errors.New("模型输出过长")
	}
	return b.buf.Write(data)
}
func runCoachModel(ctx context.Context, m coachModel, root string, jpg []byte, prompt string) (string, error) {
	if !privacyLocalPath(root) || len(jpg) == 0 || len(prompt) > 16<<10 || strings.EqualFold(m.weights, m.projector) || !validCoachWeights(m.weights) || !validCoachWeights(m.projector) {
		return "", errCoachModel
	}
	exe, digest, e := lockCoachTool(m.exe)
	if e != nil {
		return "", e
	}
	defer exe.Close()
	if digest != m.digest {
		return "", errors.New("本机程序已变化，请重新选择并确认")
	}
	dir, e := os.MkdirTemp(root, "wf-coach-")
	if e != nil {
		return "", errors.New("无法创建本机临时目录")
	}
	defer os.RemoveAll(dir)
	imgPath, txtPath := filepath.Join(dir, "preview.jpg"), filepath.Join(dir, "prompt.txt")
	if os.WriteFile(imgPath, jpg, 0600) != nil || os.WriteFile(txtPath, []byte(prompt), 0600) != nil {
		return "", errors.New("无法写入临时预览")
	}
	cmd := exec.CommandContext(ctx, m.exe, "--offline", "-m", m.weights, "--mmproj", m.projector, "--image", imgPath, "-f", txtPath, "-n", "512", "-c", "4096", "-t", strconv.Itoa(threads15()))
	cmd.Dir = filepath.Dir(m.exe)
	// Do not inherit llama.cpp overrides (RPC, prompt cache, logs, etc.).
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "WINDIR=" + os.Getenv("WINDIR"), "PATH=" + filepath.Join(os.Getenv("SystemRoot"), "System32"), "TEMP=" + dir, "TMP=" + dir, "LLAMA_ARG_OFFLINE=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.WaitDelay = 2 * time.Second
	var output coachOutput
	cmd.Stdout = &output
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", errors.New("问答已取消或超过 3 分钟")
	}
	if err != nil {
		return "", errors.New("模型执行失败，请检查版本、配套投影、内存及运行库")
	}
	answer := strings.TrimSpace(strings.ToValidUTF8(output.buf.String(), ""))
	answer = strings.ReplaceAll(answer, "\x00", "")
	if answer == "" {
		return "", errors.New("模型没有返回内容，请尝试离线分析")
	}
	return answer, nil
}

func (u *coachUI) askModel(q string) error {
	if u.cancel != nil {
		u.cancel()
		return nil
	}
	if q == "" {
		return errors.New("请输入摄影问题")
	}
	m := u.model
	if m.exe == "" || m.weights == "" || m.projector == "" {
		u.show(3)
		return errCoachModel
	}
	if !u.currentFile() {
		return errors.New("请确认参考图，并等待解析完成")
	}
	source, digest := u.path, u.digest
	thumb := u.thumbs.get(source)
	if thumb == nil {
		return errors.New("请先选择照片，等待预览载入")
	}
	message := fmt.Sprintf("仅本次运行以下第三方程序？\n%s\n\n参考图   %s\n模型   %s\n投影   %s\n\n将提供去除元数据的预览图、曝光参数和问题。第三方程序可访问本机资源，请仅使用可信工具和模型。临时文件将在结束时清理。", m.exe, filepath.Base(source), filepath.Base(m.weights), filepath.Base(m.projector))
	message += "\n\n" + modelStatus15(m)
	if !albumConfirm(u.h, message) || coachView != u || u.path != source || u.digest != digest || !u.currentFile() || u.model != m || editText(u.question) != q {
		return nil
	}
	jpg, err := coachJPEG(thumb)
	if err != nil {
		return err
	}
	prompt := "用简洁中文直接回答摄影师的问题，最多三条。每条按「画面位置、可见依据、可以尝试的操作」组织。明确区分文件记录、画面推测和建议。看不清的细节说明无法判断，不给审美总分。不要臆测相机型号、拍摄参数或人物身份。照片记录（空白表示未知） " + u.ex.Summary() + "。" + u.simContext() + "。" + evidence15(u.vision) + "。问题 " + q
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	u.cancel = cancel
	done := make(chan string, 1)
	u.done = done
	setText(u.buttons[coModelAsk], "取消推理")
	u.answer("正在运行本机模型，可随时取消。")
	go func() {
		defer cancel()
		out, e := runCoachModel(ctx, m, os.TempDir(), jpg, prompt)
		if e != nil {
			done <- e.Error()
			return
		}
		done <- "本机模型推测 · 请对照原片核实\n\n" + out
	}()
	return nil
}
