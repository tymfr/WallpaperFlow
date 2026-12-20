package desktop

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Keep all Media Foundation calls on one MTA worker. The UI receives copied
// RGB frames, never a COM interface or a pointer into a locked sample.
const firstVideoStream = 0xfffffffc

type mfObject struct {
	methods *[50]uintptr
}
type mediaFrame struct {
	w, h  int
	data  []byte
	stamp time.Duration
}
type mediaDecoder struct {
	reader       *mfObject
	w, h, stride int
}

var (
	mfPlatform   = windows.NewLazySystemDLL("mfplat.dll")
	mfReadWrite  = windows.NewLazySystemDLL("mfreadwrite.dll")
	mfStart      = mfPlatform.NewProc("MFStartup")
	mfEnd        = mfPlatform.NewProc("MFShutdown")
	mfAttributes = mfPlatform.NewProc("MFCreateAttributes")
	mfType       = mfPlatform.NewProc("MFCreateMediaType")
	mfOpen       = mfReadWrite.NewProc("MFCreateSourceReaderFromURL")
	mfProcessing = mediaGUID("{fb394f3d-ccf1-42ee-bbb3-f9b845d5681d}")
	mfMajor      = mediaGUID("{48eba18e-f8c9-4687-bf11-0a74c9f96a8f}")
	mfSubtype    = mediaGUID("{f7e34c9a-42e8-4714-b74b-cb29d72c35e5}")
	mfVideo      = mediaGUID("{73646976-0000-0010-8000-00aa00389b71}")
	mfRGB32      = mediaGUID("{00000016-0000-0010-8000-00aa00389b71}")
	mfFrameSize  = mediaGUID("{1652c33d-d6b2-4012-b834-72030849a37d}")
	mfStride     = mediaGUID("{644b4e48-1e02-4516-b0eb-c01ca9d49ac6}")
)

func mediaGUID(s string) windows.GUID {
	g, e := windows.GUIDFromString(s)
	if e != nil {
		panic(e)
	}
	return g
}
func mediaCodecStart() error {
	for _, p := range []*windows.LazyProc{mfStart, mfEnd, mfOpen, mfAttributes, mfType} {
		if err := p.Find(); err != nil {
			return fmt.Errorf("系统媒体组件不可用：%w", err)
		}
	}
	runtime.LockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	hr, _, _ := mfStart.Call(0x20070, 0)
	if err := hresult("初始化媒体组件", hr); err != nil {
		windows.CoUninitialize()
		runtime.UnlockOSThread()
		return err
	}
	return nil
}
func mediaCodecStop() { mfEnd.Call(); windows.CoUninitialize(); runtime.UnlockOSThread() }
func (o *mfObject) release() {
	if o != nil {
		syscall.SyscallN(o.methods[2], uintptr(unsafe.Pointer(o)))
	}
}
func (o *mfObject) setGUID(k, v *windows.GUID) error {
	hr, _, _ := syscall.SyscallN(o.methods[24], uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(v)))
	return hresult("设置视频格式", hr)
}
func validateVideoPath(path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) || (ext != ".mp4" && ext != ".webm") {
		return errors.New("请选择本机 MP4 或 WebM 文件。")
	}
	if f, err := os.Stat(path); err != nil || !f.Mode().IsRegular() {
		return errors.New("视频文件不可用。")
	}
	return nil
}
func decodeVideo(path string) (*mediaDecoder, error) {
	if err := validateVideoPath(path); err != nil {
		return nil, err
	}
	var attr, format, reader *mfObject
	hr, _, _ := mfAttributes.Call(uintptr(unsafe.Pointer(&attr)), 1)
	if err := hresult("创建视频属性", hr); err != nil {
		return nil, err
	}
	defer attr.release()
	hr, _, _ = syscall.SyscallN(attr.methods[21], uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(&mfProcessing)), 1)
	if err := hresult("开启颜色转换", hr); err != nil {
		return nil, err
	}
	hr, _, _ = mfOpen.Call(uintptr(unsafe.Pointer(wide(path))), uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(&reader)))
	if err := hresult("系统无法打开此视频", hr); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			reader.release()
		}
	}()
	hr, _, _ = mfType.Call(uintptr(unsafe.Pointer(&format)))
	if err := hresult("创建视频格式", hr); err != nil {
		return nil, err
	}
	defer format.release()
	if err := format.setGUID(&mfMajor, &mfVideo); err != nil {
		return nil, err
	}
	if err := format.setGUID(&mfSubtype, &mfRGB32); err != nil {
		return nil, err
	}
	for _, v := range [][2]uintptr{{0xfffffffe, 0}, {firstVideoStream, 1}} {
		hr, _, _ = syscall.SyscallN(reader.methods[4], uintptr(unsafe.Pointer(reader)), v[0], v[1])
		if err := hresult("选择视频轨道", hr); err != nil {
			return nil, err
		}
	}
	hr, _, _ = syscall.SyscallN(reader.methods[7], uintptr(unsafe.Pointer(reader)), firstVideoStream, 0, uintptr(unsafe.Pointer(format)))
	if err := hresult("系统缺少此视频的解码能力", hr); err != nil {
		return nil, err
	}
	d := &mediaDecoder{reader: reader}
	if err := d.readFormat(); err != nil {
		return nil, err
	}
	ok = true
	return d, nil
}
func (d *mediaDecoder) readFormat() error {
	var f *mfObject
	hr, _, _ := syscall.SyscallN(d.reader.methods[6], uintptr(unsafe.Pointer(d.reader)), firstVideoStream, uintptr(unsafe.Pointer(&f)))
	if err := hresult("读取视频格式", hr); err != nil {
		return err
	}
	defer f.release()
	var dimensions uint64
	hr, _, _ = syscall.SyscallN(f.methods[8], uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(&mfFrameSize)), uintptr(unsafe.Pointer(&dimensions)))
	if err := hresult("读取视频尺寸", hr); err != nil {
		return err
	}
	w, h := int(dimensions>>32), int(uint32(dimensions))
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 || w*h > 16777216 {
		return errors.New("视频尺寸过大，请选用不超过 4K 级别的视频。")
	}
	var stride int32
	hr, _, _ = syscall.SyscallN(f.methods[7], uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(&mfStride)), uintptr(unsafe.Pointer(&stride)))
	if int32(hr) < 0 || stride == 0 {
		stride = int32(w * 4)
	}
	if stride > 1<<20 || stride < -1<<20 || int(stride) > -w*4 && int(stride) < w*4 {
		return errors.New("视频像素布局无效。")
	}
	d.w, d.h, d.stride = w, h, int(stride)
	return nil
}
func (d *mediaDecoder) read(cache []byte) (mediaFrame, error) {
	for i := 0; i < 256; i++ {
		var flags uint32
		var stamp int64
		var sample *mfObject
		hr, _, _ := syscall.SyscallN(d.reader.methods[9], uintptr(unsafe.Pointer(d.reader)), firstVideoStream, 0, 0, uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&stamp)), uintptr(unsafe.Pointer(&sample)))
		if err := hresult("解码视频", hr); err != nil {
			return mediaFrame{}, err
		}
		if flags&2 != 0 {
			sample.release()
			return mediaFrame{}, io.EOF
		}
		if flags&32 != 0 {
			if err := d.readFormat(); err != nil {
				sample.release()
				return mediaFrame{}, err
			}
		}
		if sample == nil {
			continue
		}
		defer sample.release()
		var buffer *mfObject
		hr, _, _ = syscall.SyscallN(sample.methods[41], uintptr(unsafe.Pointer(sample)), uintptr(unsafe.Pointer(&buffer)))
		if err := hresult("获取视频帧", hr); err != nil {
			return mediaFrame{}, err
		}
		defer buffer.release()
		var data unsafe.Pointer
		var length uint32
		hr, _, _ = syscall.SyscallN(buffer.methods[3], uintptr(unsafe.Pointer(buffer)), uintptr(unsafe.Pointer(&data)), 0, uintptr(unsafe.Pointer(&length)))
		if err := hresult("读取视频帧", hr); err != nil {
			return mediaFrame{}, err
		}
		defer syscall.SyscallN(buffer.methods[4], uintptr(unsafe.Pointer(buffer)))
		stride := max(-d.stride, d.stride)
		row := d.w * 4
		if data == nil || uint64(d.h-1)*uint64(stride)+uint64(row) > uint64(length) {
			return mediaFrame{}, errors.New("视频帧长度不足。")
		}
		if cap(cache) < row*d.h {
			cache = make([]byte, row*d.h)
		}
		cache = cache[:row*d.h]
		for y := 0; y < d.h; y++ {
			sy := y
			if d.stride < 0 {
				sy = d.h - 1 - y
			}
			copy(cache[y*row:(y+1)*row], unsafe.Slice((*byte)(unsafe.Add(data, sy*stride)), row))
		}
		return mediaFrame{d.w, d.h, cache, time.Duration(stamp) * 100}, nil
	}
	return mediaFrame{}, errors.New("未读到可播放的视频帧。")
}
