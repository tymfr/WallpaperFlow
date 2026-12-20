package desktop

import (
	"context"
	"errors"
	"golang.org/x/sys/windows"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// The desktop interop API owns the PIN/biometric prompt. Only the explicit
// Verified result can grant access. Unsupported and canceled requests leave
// the app locked. No Windows credential is captured, stored or compared.
var helloClass = windows.NewLazySystemDLL("combase.dll")
var helloUnavailable = errors.New("Windows Hello 不可用，请使用拾景的 PIN 或密码。")
var helloRejected = errors.New("Windows Hello 验证未完成。")

func helloString(s string) (uintptr, error) {
	units, e := windows.UTF16FromString(s)
	if e != nil {
		return 0, e
	}
	var h uintptr
	result, _, _ := helloClass.NewProc("WindowsCreateString").Call(uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)-1), uintptr(unsafe.Pointer(&h)))
	runtime.KeepAlive(units)
	if int32(result) < 0 {
		return 0, helloUnavailable
	}
	return h, nil
}
func helloMethod(obj uintptr, slot int, args ...uintptr) bool {
	table := **(**uintptr)(unsafe.Pointer(&obj))
	vt := *(**[11]uintptr)(unsafe.Pointer(&table))
	fn := vt[slot]
	result, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return int32(result) >= 0
}
func helloFactory() (uintptr, error) {
	name, e := helloString("Windows.Security.Credentials.UI.UserConsentVerifier")
	if e != nil {
		return 0, e
	}
	defer helloClass.NewProc("WindowsDeleteString").Call(name)
	interop, _ := windows.GUIDFromString("{39E050C3-4E74-441A-8DC0-B81104DF949C}")
	var factory uintptr
	hr, _, _ := helloClass.NewProc("RoGetActivationFactory").Call(name, uintptr(unsafe.Pointer(&interop)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 || factory == 0 {
		return 0, helloUnavailable
	}
	return factory, nil
}
func vaultHello(ctx context.Context, owner uintptr, message string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if owner == 0 || ctx.Err() != nil {
		return helloRejected
	}
	p := helloClass.NewProc("RoInitialize")
	if p.Find() != nil {
		return helloUnavailable
	}
	hr, _, _ := p.Call(1)
	if int32(hr) < 0 {
		return helloUnavailable
	}
	defer helloClass.NewProc("RoUninitialize").Call()
	factory, e := helloFactory()
	if e != nil {
		return e
	}
	defer helloMethod(factory, 2)
	prompt, e := helloString(message)
	if e != nil {
		return e
	}
	defer helloClass.NewProc("WindowsDeleteString").Call(prompt)
	// IID of IAsyncOperation<UserConsentVerificationResult> per WinRT's
	// parameterized-interface identity algorithm.
	result, _ := windows.GUIDFromString("{FD596FFD-2318-558F-9DBE-D21DF43764A5}")
	infoID, _ := windows.GUIDFromString("{00000036-0000-0000-C000-000000000046}")
	var op, info uintptr
	var status, answer int32
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(&op)
	pin.Pin(&info)
	pin.Pin(&status)
	pin.Pin(&answer)
	pin.Pin(&result)
	pin.Pin(&infoID)
	if !helloMethod(factory, 6, owner, prompt, uintptr(unsafe.Pointer(&result)), uintptr(unsafe.Pointer(&op))) || op == 0 {
		return helloUnavailable
	}
	defer helloMethod(op, 2)
	if !helloMethod(op, 0, uintptr(unsafe.Pointer(&infoID)), uintptr(unsafe.Pointer(&info))) || info == 0 {
		return helloUnavailable
	}
	defer helloMethod(info, 2)
	timer := time.NewTicker(80 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			helloMethod(info, 9)
			return helloRejected
		case <-timer.C:
			if !helloMethod(info, 7, uintptr(unsafe.Pointer(&status))) {
				return helloRejected
			}
			if status == 0 {
				continue
			}
			answer = -1
			if status != 1 || !helloMethod(op, 8, uintptr(unsafe.Pointer(&answer))) {
				return helloRejected
			}
			if answer == 0 && ctx.Err() == nil {
				return nil
			}
			if answer >= 1 && answer <= 3 {
				return helloUnavailable
			}
			return helloRejected
		}
	}
}
