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

func validateKeys(keys shortcuts) error {
	if keys.Disabled {
		return nil
	}
	if !keys.Next.supported() || !keys.Previous.supported() {
		return errors.New("请选择有效的组合键。")
	}
	if keys.Next == keys.Previous {
		return errors.New("上一张和下一张不能使用相同的快捷键。")
	}
	return nil
}

func startKeys(config shortcuts) error {
	keys := config.effective()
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
			{keys.Next, idNext, "下一张"}, {keys.Previous, idPrev, "上一张"},
		} {
			k := binding.key
			ok, _, err := user.NewProc("RegisterHotKey").Call(0, binding.id, uintptr(k.Modifiers|0x4000), uintptr(k.Key))
			if ok != 0 {
				defer user.NewProc("UnregisterHotKey").Call(0, binding.id)
				continue
			}
			// Only the two requested Windows-reserved chords may use the fallback.
			if !k.reservedDefault() || !errors.Is(err, syscall.Errno(1409)) {
				ready <- fmt.Errorf("“%s”的组合键不可用，请更换。%v", binding.label, err)
				return
			}
			service.compat = true
			fallback.ids[k.Key-'N'] = binding.id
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
			if msg.ID == 0x312 && (msg.WParam == idNext || msg.WParam == idPrev) {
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
	keys = keys.effective()
	if err := validateKeys(keys); err != nil {
		return err
	}
	if !keys.Disabled && vaultState.base != "" && (keys.Next == vaultState.cfg.Key || keys.Previous == vaultState.cfg.Key) {
		return errors.New(tr("该组合已用于快捷保护，请选择其他按键。"))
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
		next := current
		next.Hotkeys = keys
		if err = next.save(); err == nil {
			current = next
			keysProblem = nil
			return nil
		}
		stopKeys()
	}
	keysProblem = startKeys(old.Hotkeys)
	return errors.Join(err, keysProblem)
}

// Accessed exclusively by the shortcut thread. Only N / P paired with
// exactly Ctrl + Win are eligible. No key sequence or text is collected.
type keyFallback struct {
	target uintptr
	ids    [3]uintptr
	held   [3]bool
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
	if code == 0 && event != nil && (*event == 'N' || *event == 'P') {
		i := *event - 'N'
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
