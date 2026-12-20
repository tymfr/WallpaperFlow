package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows reports times for all threads in 100 ns units. Normalize to
// whole-machine capacity, not to one busy logical processor.
var processUsage struct {
	sync.Mutex
	last  time.Time
	cpu   uint64
	value string
}

func cpuPercent(elapsed time.Duration, ticks uint64, cpus int) float64 {
	if elapsed <= 0 || cpus < 1 {
		return 0
	}
	return min(100, 100*float64(ticks)*100/float64(elapsed)/float64(cpus))
}

func resourceSummary() string {
	processUsage.Lock()
	defer processUsage.Unlock()
	now := time.Now()
	if processUsage.value != "" && now.Sub(processUsage.last) < time.Second {
		return processUsage.value
	}
	process := windows.CurrentProcess()
	var counters struct {
		size, pageFaults uint32
		peak, working    uintptr
		quota            [6]uintptr
	}
	counters.size = uint32(unsafe.Sizeof(counters))
	ok, _, _ := syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(process), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	memory := tr("不可用")
	if ok != 0 {
		memory = fmt.Sprintf("%.1f MB", float64(counters.working)/(1<<20))
	}
	var creation, exit, kernelTime, userTime windows.Filetime
	cpu := tr("采样中")
	if err := windows.GetProcessTimes(process, &creation, &exit, &kernelTime, &userTime); err == nil {
		ticks := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
		total := ticks(kernelTime) + ticks(userTime)
		if !processUsage.last.IsZero() && total >= processUsage.cpu {
			cpu = fmt.Sprintf("%.1f%%", cpuPercent(now.Sub(processUsage.last), total-processUsage.cpu, runtime.NumCPU()))
		}
		processUsage.cpu = total
		processUsage.last = now
	} else {
		cpu = tr("不可用")
	}
	processUsage.value = tr("内存 ") + memory + "   ·   CPU " + cpu
	return processUsage.value
}

type fileChoice struct {
	title, filter, ext, dir, name string
	save                          bool
}

func makeFileChoice(kind, initial string) (fileChoice, error) {
	var choice fileChoice
	switch kind {
	case "backup", "restore":
		choice.title = "从密码备份恢复"
		choice.ext = "wfbak"
		choice.filter = tr("拾景密码备份 (*.wfbak)") + "\x00*.wfbak\x00\x00"
		if kind == "backup" {
			choice.save = true
			choice.title = "保存密码备份"
			choice.name = "拾景.wfbak"
		}
	case "art-music":
		choice.title = "选择本地背景音乐"
		choice.filter = tr("音频文件 (*.mp3, *.wav)") + "\x00*.mp3;*.wav\x00\x00"
	case "video":
		choice.title = "选择视频壁纸"
		choice.filter = tr("视频文件 (*.mp4, *.webm)") + "\x00*.mp4;*.webm\x00\x00"
	case "image", "vault", "study":
		choice.title = "选择安全壁纸"
		if kind == "study" {
			choice.title = "选择摄影作品"
		}
		if kind == "vault" {
			choice.title = "选择私密图片"
		}
		choice.filter = tr("图片文件 (*.jpg, *.jpeg, *.png, *.bmp)") + "\x00*.jpg;*.jpeg;*.png;*.bmp\x00\x00"
		if kind == "study" {
			choice.filter = tr("图片文件与相机原片") + "\x00*.jpg;*.jpeg;*.png;*.bmp;*.webp;*.avif;*.heic;*.heif;*.cr3;*.arw;*.dng;*.nef\x00\x00"
		}
	case "import", "export":
		choice.filter = tr("JSON 设置文件 (*.json)") + "\x00*.json\x00\x00"
		choice.ext = "json"
		choice.title = "导入设置"
		if kind == "export" {
			choice.save = true
			choice.title = "导出设置"
			choice.name = "相片轮换设置.json"
		}
	default:
		return choice, fmt.Errorf("不支持的文件选择类型 %q", kind)
	}
	choice.title = tr(choice.title)
	if initial != "" {
		if strings.ContainsRune(initial, 0) {
			return choice, fmt.Errorf("初始路径无效")
		}
		path, err := filepath.Abs(initial)
		if err != nil {
			return choice, err
		}
		if stat, err := os.Stat(path); err == nil && stat.IsDir() {
			choice.dir = path
		} else {
			choice.dir = filepath.Dir(path)
			if !choice.save || strings.EqualFold(filepath.Ext(path), ".json") {
				choice.name = filepath.Base(path)
			}
		}
	}
	return choice, nil
}

// Layout of OPENFILENAMEW including the reserved tail on Vista and later.
type localFileDialog struct {
	size                           uint32
	owner, instance                uintptr
	filter, customFilter           *uint16
	maxCustom, index               uint32
	file                           *uint16
	maxFile                        uint32
	fileTitle                      *uint16
	maxTitle                       uint32
	initialDir, title              *uint16
	flags                          uint32
	offset, extension              uint16
	defaultExt                     *uint16
	data, hook, template, reserved uintptr
	reservedFlags, flagsEx         uint32
}

func chooseLocalFile(owner uintptr, kind, initial string) (string, error) {
	choice, err := makeFileChoice(kind, initial)
	if err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const (
		overwritePrompt = 0x2
		hideReadOnly    = 0x4
		noChangeDir     = 0x8
		pathMustExist   = 0x800
		fileMustExist   = 0x1000
		explorer        = 0x80000
		enableSizing    = 0x800000
		noRecent        = 0x02000000
	)
	buf := make([]uint16, 32768)
	name, err := windows.UTF16FromString(choice.name)
	if err != nil || len(name) > len(buf) {
		return "", fmt.Errorf("初始文件名无效")
	}
	copy(buf, name)
	filter := utf16.Encode([]rune(choice.filter))
	dialog := localFileDialog{
		owner: owner, filter: &filter[0], index: 1, file: &buf[0], maxFile: uint32(len(buf)),
		title: wide(choice.title), flags: hideReadOnly | noChangeDir | pathMustExist | explorer | enableSizing | noRecent,
	}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	if choice.dir != "" {
		dialog.initialDir = wide(choice.dir)
	}
	if choice.ext != "" {
		dialog.defaultExt = wide(choice.ext)
	}
	method := "GetOpenFileNameW"
	if choice.save {
		method = "GetSaveFileNameW"
		dialog.flags |= overwritePrompt
	} else {
		dialog.flags |= fileMustExist
	}
	dll := syscall.NewLazyDLL("comdlg32.dll")
	ok, _, _ := dll.NewProc(method).Call(uintptr(unsafe.Pointer(&dialog)))
	if ok == 0 {
		code, _, _ := dll.NewProc("CommDlgExtendedError").Call()
		if code == 0 {
			return "", nil
		}
		return "", fmt.Errorf("文件选择失败 (0x%X)", code)
	}
	path := windows.UTF16ToString(buf)
	if choice.ext == "wfbak" && !strings.EqualFold(filepath.Ext(path), ".wfbak") {
		return "", fmt.Errorf("请选择 .wfbak 密码备份")
	}
	if choice.ext == "json" && !strings.EqualFold(filepath.Ext(path), ".json") {
		return "", fmt.Errorf("请选择 .json 设置文件")
	}
	if kind == "image" {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".jpg", ".jpeg", ".bmp", ".png":
		default:
			return "", fmt.Errorf("请选择 JPG、JPEG、PNG 或 BMP 图片")
		}
	}
	return path, nil
}

func revealPhoto(path string) error {
	full, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(full)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("请选择图片文件")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if err := hresult("初始化资源管理器", hr); err != nil {
		return err
	}
	defer ole.NewProc("CoUninitialize").Call()
	// A single absolute PIDL (cidl == 0) tells Explorer to select this item
	// in its parent directory. No command line or quoting rules are involved.
	var pidl unsafe.Pointer
	hr, _, _ = shell.NewProc("SHParseDisplayName").Call(uintptr(unsafe.Pointer(wide(full))), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
	if err := hresult("读取图片位置", hr); err != nil {
		return err
	}
	if pidl == nil {
		return fmt.Errorf("资源管理器未找到图片位置")
	}
	defer windows.CoTaskMemFree(pidl)
	hr, _, _ = shell.NewProc("SHOpenFolderAndSelectItems").Call(uintptr(pidl), 0, 0, 0)
	return hresult("打开图片位置", hr)
}
