package desktop

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	wmShortcut = 0x8002
	modAlt     = 1
	modCtrl    = 2
	modShift   = 4
	modWin     = 8
)

type keyService struct {
	thread uintptr
	done   chan struct{}
	compat bool
}

var keysRunning keyService
var keysProblem error

func (k shortcut) supported() bool {
	return k.Modifiers > 0 && k.Modifiers <= 15 && k.Modifiers != modShift &&
		((k.Key >= 'A' && k.Key <= 'Z') || (k.Key >= '0' && k.Key <= '9') || (k.Key >= 0x70 && k.Key <= 0x7a) || k.Key == 0x21 || k.Key == 0x22 || k.Key == 0x25 || k.Key == 0x27)
}

func (k shortcut) reservedDefault() bool {
	return k.Modifiers == modCtrl|modWin && (k.Key == 'N' || k.Key == 'P')
}

const (
	deleteLeftID  = safeKeyID + 3
	deleteRightID = safeKeyID + 4
)

func (k shortcut) screenDelete() bool {
	return k.Modifiers == modCtrl|modWin && (k.Key == 'L' || k.Key == 'R')
}

func (k shortcuts) full() shortcuts {
	k = k.effective()
	if k.Left == (shortcut{}) {
		k.Left = shortcut{10, 'L'}
	}
	if k.Right == (shortcut{}) {
		k.Right = shortcut{10, 'R'}
	}
	if k.Safe == (shortcut{}) {
		k.Safe = shortcut{10, 'B'}
	}
	if k.Restore == (shortcut{}) {
		k.Restore = shortcut{14, 'R'}
	}
	if k.Lock == (shortcut{}) {
		k.Lock = shortcut{3, 'L'}
	}
	return k
}
func (k shortcuts) list() []shortcut {
	k = k.full()
	return []shortcut{k.Next, k.Previous, k.Left, k.Right, k.Safe, k.Restore, k.Lock}
}
func validateKeys(keys shortcuts) error {
	if keys.Disabled {
		return nil
	}
	return validateBindings(keys.list())
}
func validateBindings(list []shortcut) error {
	seen := map[shortcut]int{}
	for i, k := range list {
		if !k.supported() {
			return errors.New(tr("请选择有效的组合键。"))
		}
		if j, ok := seen[k]; ok {
			return fmt.Errorf(iqText("「%s」和「%s」不能使用同一快捷键。", "%s and %s need different shortcuts."), keyTitles()[j], keyTitles()[i])
		}
		seen[k] = i
	}
	return nil
}
func startKeys(config shortcuts) error {
	keys := config.full()
	if err := validateKeys(keys); err != nil {
		return err
	}
	if keys.Disabled {
		return nil
	}
	service := keyService{done: make(chan struct{})}
	ready := make(chan error)
	// Keep the keyboard message loop independent of photo decoding and Explorer.
	go func(target uintptr) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(service.done)
		var msg message
		user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
		service.thread, _, _ = kernel.NewProc("GetCurrentThreadId").Call()
		fallback = keyFallback{target: target}
		for _, binding := range []struct {
			key   shortcut
			id    uintptr
			label string
		}{
			{keys.Left, deleteLeftID, "左屏回收"},
			{keys.Right, deleteRightID, "右屏回收"},
			{keys.Next, idNext, "下一张"}, {keys.Previous, idPrev, "上一张"},
		} {
			k := binding.key
			ok, _, err := user.NewProc("RegisterHotKey").Call(0, binding.id, uintptr(k.Modifiers|0x4000), uintptr(k.Key))
			if ok != 0 {
				defer user.NewProc("UnregisterHotKey").Call(0, binding.id)
				continue
			}
			// Only the requested Windows-reserved chords may use the fallback.
			if (!k.reservedDefault() && !k.screenDelete()) || !errors.Is(err, syscall.Errno(1409)) {
				ready <- fmt.Errorf("“%s”的组合键不可用，请更换。%v", binding.label, err)
				return
			}
			service.compat = true
			fallback.ids[k.Key-'L'] = binding.id
		}
		if service.compat {
			hook, _, err := user.NewProc("SetWindowsHookExW").Call(13, reservedCallback, instance, 0)
			if hook == 0 {
				ready <- fmt.Errorf("无法启用系统占用的快捷键，请改用其他组合。%w", err)
				return
			}
			defer user.NewProc("UnhookWindowsHookEx").Call(hook)
		}
		ready <- nil
		for {
			ok, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ok) <= 0 {
				return
			}
			if msg.ID == 0x312 && (msg.WParam == idNext || msg.WParam == idPrev || msg.WParam == deleteLeftID || msg.WParam == deleteRightID) {
				postShortcut.Call(target, wmShortcut, msg.WParam, service.thread)
			} else {
				user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
			}
		}
	}(mainWindow)
	if err := <-ready; err != nil {
		<-service.done
		return err
	}
	keysRunning = service
	return nil
}

func stopKeys() {
	if keysRunning.thread == 0 {
		return
	}
	user.NewProc("PostThreadMessageW").Call(keysRunning.thread, 0x12, 0, 0)
	<-keysRunning.done
	keysRunning = keyService{}
}

func saveKeys(keys shortcuts) error {
	return saveBindings(keys, vaultState.cfg.Key)
}
func saveBindings(keys shortcuts, protect shortcut) error {
	keys = keys.effective()
	if err := validateKeys(keys); err != nil {
		return err
	}
	if !keys.Disabled && vaultState.base != "" {
		if err := validateBindings(append(keys.list(), protect)); err != nil {
			return err
		}
	}
	old := current
	if services {
		vaultUnregister()
		defer vaultRegister(mainWindow)
		unregisterSafetyKeys()
		defer registerSafetyKey()
	}
	stopKeys()
	err := startKeys(keys)
	if err == nil {
		if services && !keys.Disabled {
			list := append(keys.list(), protect)
			if vaultState.base == "" {
				list = list[:7]
			}
			for i := 4; i < len(list); i++ {
				k := list[i]
				ok, _, _ := user.NewProc("RegisterHotKey").Call(mainWindow, 0x5360, uintptr(k.Modifiers)|0x4000, uintptr(k.Key))
				if ok == 0 {
					err = fmt.Errorf(iqText("「%s」的组合键已被占用。", "Shortcut in use for %s."), keyTitles()[i])
					break
				}
				user.NewProc("UnregisterHotKey").Call(mainWindow, 0x5360)
			}
		}
		next := current
		next.Hotkeys = keys
		if err == nil {
			err = next.save()
		}
		if err == nil && vaultState.base != "" && protect != vaultState.cfg.Key {
			cfg := vaultState.cfg
			cfg.Key = protect
			if err = vaultSave(cfg); err != nil {
				err = errors.Join(err, old.save())
			}
		}
		if err == nil {
			current = next
			keysProblem = nil
			return nil
		}
		stopKeys()
	}
	keysProblem = startKeys(old.Hotkeys)
	return errors.Join(err, keysProblem)
}

// Accessed exclusively by the shortcut thread. Only L / R / N / P paired with
// exactly Ctrl + Win are eligible. No key sequence or text is collected.
type keyFallback struct {
	target uintptr
	ids    [7]uintptr
	held   [7]bool
}

var (
	fallback         keyFallback
	reservedCallback = syscall.NewCallback(reservedKey)
	nextHook         = user.NewProc("CallNextHookEx")
	keyState         = user.NewProc("GetAsyncKeyState")
	postShortcut     = user.NewProc("PostMessageW")
)

func keyPressed(vk uintptr) bool {
	state, _, _ := keyState.Call(vk)
	return state&0x8000 != 0
}

func reservedKey(code int32, msg uintptr, event *uint32) uintptr {
	if code == 0 && event != nil && (*event == 'L' || *event == 'R' || *event == 'N' || *event == 'P') {
		i := *event - 'L'
		id := fallback.ids[i]
		if id != 0 {
			if msg == 0x101 || msg == 0x105 {
				if fallback.held[i] {
					fallback.held[i] = false
					return 1
				}
			} else if msg == 0x100 || msg == 0x104 {
				if fallback.held[i] {
					return 1
				}
				if keyPressed(0x11) && (keyPressed(0x5b) || keyPressed(0x5c)) && !keyPressed(0x10) && !keyPressed(0x12) {
					fallback.held[i] = true
					tid, _, _ := kernel.NewProc("GetCurrentThreadId").Call()
					postShortcut.Call(fallback.target, wmShortcut, id, tid)
					return 1
				}
			}
		}
	}
	v, _, _ := nextHook.Call(0, uintptr(code), msg, uintptr(unsafe.Pointer(event)))
	return v
}
