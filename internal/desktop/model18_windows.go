package desktop

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

var gpu18 = sync.OnceValue(func() string {
	var d struct {
		Size    uint32
		Name    [32]uint16
		Model   [128]uint16
		Flags   uint32
		ID, Key [128]uint16
	}
	d.Size = uint32(unsafe.Sizeof(d))
	for i := uintptr(0); i < 32; i++ {
		ok, _, _ := user.NewProc("EnumDisplayDevicesW").Call(0, i, uintptr(unsafe.Pointer(&d)), 0)
		if ok == 0 {
			break
		}
		if d.Flags&4 != 0 {
			return "主显示适配器   " + windows.UTF16ToString(d.Model[:])
		}
	}
	return "未识别主显示适配器"
})

func bundle18(dir string) (coachModel, error) {
	var m coachModel
	if !privacyLocalPath(dir) || vaultHidden(dir) {
		return m, errLocalOnly
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return m, e
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		name := strings.ToLower(entry.Name())
		path := filepath.Join(dir, entry.Name())
		if name == "llama-mtmd-cli.exe" {
			m.exe = path
			continue
		}
		if !strings.HasSuffix(name, ".gguf") {
			continue
		}
		target := &m.weights
		if strings.Contains(name, "mmproj") {
			target = &m.projector
		}
		if *target != "" {
			return coachModel{}, errors.New("目录中有多套模型，请逐项选择。")
		}
		*target = path
	}
	if m.exe == "" || !validCoachWeights(m.weights) || !validCoachWeights(m.projector) {
		return coachModel{}, errCoachModel
	}
	f, digest, e := lockCoachTool(m.exe)
	if e != nil {
		return coachModel{}, e
	}
	f.Close()
	m.digest = digest
	return m, nil
}
