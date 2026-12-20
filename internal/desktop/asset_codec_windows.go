package desktop

import (
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// WIC owns its decoders for one call. Only the GDI+ bitmap is passed to the
// viewer, indexer or renderer. The original and its metadata are read-only.
type wicObject struct{ vt *[14]uintptr }

func (v *wicObject) release() { syscall.SyscallN(v.vt[2], uintptr(unsafe.Pointer(v))) }

var (
	wicOle            = windows.NewLazySystemDLL("ole32.dll")
	wicFactoryID, _   = windows.GUIDFromString("{CACAF262-9370-4615-A13B-9F5539DA4C0A}")
	wicInterfaceID, _ = windows.GUIDFromString("{EC5EC8A9-C395-4314-9C77-54D7A935FF70}")
	wicBGRA, _        = windows.GUIDFromString("{6FDDC324-4E03-4BFE-B185-3D77768DC90F}")
	wicConvert        = windows.NewLazySystemDLL("WindowsCodecs.dll").NewProc("WICConvertBitmapSource")
)

func (v *wicObject) orientation() uint16 {
	var q *wicObject
	hr, _, _ := syscall.SyscallN(v.vt[8], uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(&q)))
	if int32(hr) < 0 || q == nil {
		return 1
	}
	defer q.release()
	for _, name := range []string{"/ifd/{ushort=274}", "/app1/ifd/{ushort=274}", "/eXIf/ifd/{ushort=274}"} {
		var value [3]uint64 // PROPVARIANT, including its 8-byte prefix
		hr, _, _ = syscall.SyscallN(q.vt[5], uintptr(unsafe.Pointer(q)), uintptr(unsafe.Pointer(wide(name))), uintptr(unsafe.Pointer(&value)))
		kind, n := uint16(value[0]), uint16(value[1])
		wicOle.NewProc("PropVariantClear").Call(uintptr(unsafe.Pointer(&value)))
		if int32(hr) >= 0 && kind == 18 && n >= 1 && n <= 8 {
			return n
		}
	}
	return 1
}

func wicOpen(path string, orient bool) (renderBitmap, error) {
	var zero renderBitmap
	if privateInput(path) != nil || vaultHidden(path) {
		return zero, errLocalOnly
	}
	if st, err := os.Stat(path); err != nil {
		return zero, err
	} else if !st.Mode().IsRegular() || st.Size() == 0 {
		return zero, os.ErrInvalid
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := wicOle.NewProc("CoInitializeEx").Call(0, 0)
	if int32(hr) >= 0 {
		defer wicOle.NewProc("CoUninitialize").Call()
	} else if uint32(hr) != 0x80010106 {
		return zero, hresult("COM", hr)
	}
	var factory, decoder, frame, source *wicObject
	hr, _, _ = wicOle.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&wicFactoryID)), 0, 1, uintptr(unsafe.Pointer(&wicInterfaceID)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 || factory == nil {
		return zero, fmt.Errorf("WIC 0x%08X", uint32(hr))
	}
	defer factory.release()
	fail := func(code uintptr) error {
		return fmt.Errorf("%s (WIC 0x%08X)", tr("无法读取，请检查文件及 Windows RAW、HEIF、WebP 或 AV1 解码扩展"), uint32(code))
	}
	hr, _, _ = syscall.SyscallN(factory.vt[3], uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(wide(path))), 0, 0x80000000, 0, uintptr(unsafe.Pointer(&decoder)))
	if int32(hr) < 0 || decoder == nil {
		return zero, fail(hr)
	}
	defer decoder.release()
	hr, _, _ = syscall.SyscallN(decoder.vt[13], uintptr(unsafe.Pointer(decoder)), 0, uintptr(unsafe.Pointer(&frame)))
	if int32(hr) < 0 || frame == nil {
		return zero, fail(hr)
	}
	defer frame.release()
	var w, h uint32
	hr, _, _ = syscall.SyscallN(frame.vt[3], uintptr(unsafe.Pointer(frame)), uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 || w == 0 || h == 0 || w > 32768 || h > 32768 || uint64(w)*uint64(h) > 120000000 {
		return zero, fmt.Errorf("%s (%d × %d)", tr("图片尺寸无效或过大"), w, h)
	}
	hr, _, _ = wicConvert.Call(uintptr(unsafe.Pointer(&wicBGRA)), uintptr(unsafe.Pointer(frame)), uintptr(unsafe.Pointer(&source)))
	if int32(hr) < 0 || source == nil {
		return zero, fail(hr)
	}
	defer source.release()
	// Decode directly into a locked native surface, avoiding a second full
	// pixel allocation in the Go heap for high-resolution camera originals.
	b := renderBitmap{size: renderSize{int(w), int(h)}}
	hr, _, _ = catBitmap.Call(uintptr(w), uintptr(h), 0, renderARGB, 0, uintptr(unsafe.Pointer(&b.h)))
	if hr != 0 {
		return zero, renderGDIError("WIC", hr)
	}
	var lock struct {
		width, height uint32
		stride        int32
		format        uint32
		scan          unsafe.Pointer
		reserved      uintptr
	}
	region := [4]int32{0, 0, int32(w), int32(h)}
	hr, _, _ = gdip.NewProc("GdipBitmapLockBits").Call(b.h, uintptr(unsafe.Pointer(&region)), 2, renderARGB, uintptr(unsafe.Pointer(&lock)))
	if hr != 0 {
		b.close()
		return zero, renderGDIError("WIC", hr)
	}
	var err error
	if lock.stride != int32(4*w) || lock.scan == nil {
		err = os.ErrInvalid
	} else {
		hr, _, _ = syscall.SyscallN(source.vt[7], uintptr(unsafe.Pointer(source)), 0, uintptr(lock.stride), uintptr(w*h*4), uintptr(lock.scan))
		if int32(hr) < 0 {
			err = fail(hr)
		}
	}
	hr, _, _ = gdip.NewProc("GdipBitmapUnlockBits").Call(b.h, uintptr(unsafe.Pointer(&lock)))
	if err != nil {
		b.close()
		return zero, err
	}
	if hr != 0 {
		b.close()
		return zero, renderGDIError("WIC", hr)
	}
	o := frame.orientation()
	if o >= 5 {
		b.size = renderSize{int(h), int(w)}
	}
	if orient && o >= 2 {
		hr, _, _ = gdip.NewProc("GdipImageRotateFlip").Call(b.h, [9]uintptr{0, 0, 4, 2, 6, 5, 1, 7, 3}[o])
		if hr != 0 {
			b.close()
			return zero, renderGDIError("WIC", hr)
		}
	}
	return b, nil
}
