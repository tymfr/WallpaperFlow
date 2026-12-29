package desktop

import (
	"fmt"
	"math"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ONNX Runtime's versioned OrtApi C ABI. Use only the original slots of
// v12. Loading is lazy and confined to System32, never the working directory.
type clipSession struct {
	api                  *[101]uintptr
	env, session, memory uintptr
}

func clipAPI() (*[101]uintptr, error) {
	proc := windows.NewLazySystemDLL("onnxruntime.dll").NewProc("OrtGetApiBase")
	if err := proc.Find(); err != nil {
		return nil, fmt.Errorf("此系统没有 ONNX Runtime，仍可使用普通图库。")
	}
	ptr, _, _ := proc.Call()
	if ptr == 0 {
		return nil, fmt.Errorf("无法取得 ONNX Runtime。")
	}
	get := *(**uintptr)(unsafe.Pointer(&ptr))
	addr, _, _ := syscall.SyscallN(*get, 12)
	if addr == 0 {
		return nil, fmt.Errorf("系统的 ONNX Runtime 版本过低。")
	}
	return *(**[101]uintptr)(unsafe.Pointer(&addr)), nil
}
func (s *clipSession) call(slot int, args ...uintptr) error {
	status, _, _ := syscall.SyscallN(s.api[slot], args...)
	if status == 0 {
		return nil
	}
	defer syscall.SyscallN(s.api[93], status)
	data, _, _ := syscall.SyscallN(s.api[2], status)
	return fmt.Errorf("ONNX · %s", windows.BytePtrToString(*(**byte)(unsafe.Pointer(&data))))
}
func (s *clipSession) release(slot int, ptr uintptr) {
	if ptr != 0 {
		syscall.SyscallN(s.api[slot], ptr)
	}
}
func (s *clipSession) close() {
	s.release(95, s.session)
	s.release(94, s.memory)
	s.release(92, s.env)
	s.session, s.memory, s.env = 0, 0, 0
}

func newClipSession(path string) (*clipSession, error) {
	return openOrtGraph(path, nil)
}

func openOrtGraph(path string, embedded []byte) (*clipSession, error) {
	return openOrtDevice(path, embedded, -1)
}
func openOrtDevice(path string, embedded []byte, device int) (*clipSession, error) {
	gpu := device >= 0
	api, err := clipAPI()
	if err != nil {
		return nil, err
	}
	s := &clipSession{api: api}
	ok := false
	defer func() {
		if !ok {
			s.close()
		}
	}()
	var pin runtime.Pinner
	defer pin.Unpin()
	pin.Pin(s)
	model := wide(path)
	pin.Pin(model)
	name := []byte("WallpaperFlow\x00")
	pin.Pin(&name[0])
	if err = s.call(3, 3, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&s.env))); err != nil {
		return nil, err
	}
	if err = s.call(6, s.env); err != nil {
		return nil, err
	}
	var opt uintptr
	pin.Pin(&opt)
	if err = s.call(10, uintptr(unsafe.Pointer(&opt))); err != nil {
		return nil, err
	}
	defer s.release(100, opt)
	// Background indexing runs one image at a time. Avoid keeping a CPU
	// arena and its peak allocation alive for the lifetime of a scan.
	if !gpu {
		if err = s.call(19, opt); err != nil {
			return nil, err
		}
	} else {
		if err = s.call(23, opt, 0); err != nil {
			return nil, err
		}
	}
	if err = s.call(24, opt, 1); err != nil {
		return nil, err
	}
	if err = s.call(25, opt, 1); err != nil {
		return nil, err
	}
	if gpu {
		dml := windows.NewLazySystemDLL("onnxruntime.dll").NewProc("OrtSessionOptionsAppendExecutionProvider_DML")
		if err = dml.Find(); err != nil {
			return nil, err
		}
		if err = s.call(17, opt); err != nil {
			return nil, err
		} // DisableMemPattern; sequential execution is the default.
		status, _, _ := dml.Call(opt, uintptr(device))
		if status != 0 {
			syscall.SyscallN(s.api[93], status)
			return nil, fmt.Errorf("DirectML unavailable")
		}
	}
	if len(embedded) > 0 {
		pin.Pin(&embedded[0])
		err = s.call(8, s.env, uintptr(unsafe.Pointer(&embedded[0])), uintptr(len(embedded)), opt, uintptr(unsafe.Pointer(&s.session)))
	} else {
		err = s.call(7, s.env, uintptr(unsafe.Pointer(model)), opt, uintptr(unsafe.Pointer(&s.session)))
	}
	if err != nil {
		return nil, err
	}
	if err = s.call(69, 1, 0, uintptr(unsafe.Pointer(&s.memory))); err != nil {
		return nil, err
	}
	ok = true
	return s, nil
}

type clipInput struct {
	name        string
	ptr         unsafe.Pointer
	bytes, kind uintptr
	shape       []int64
}

func (s *clipSession) run(output string, inputs ...clipInput) (vec [512]float32, err error) {
	err = s.runInto(vec[:], output, inputs...)
	if err == nil {
		err = normalizeModelVector(vec[:])
	}
	return
}

func (s *clipSession) runInto(vec []float32, output string, inputs ...clipInput) (err error) {
	return s.runOutputs([]string{output}, [][]float32{vec}, inputs...)
}
func (s *clipSession) runOutputs(outputs []string, buffers [][]float32, inputs ...clipInput) (err error) {
	if len(inputs) == 0 || len(outputs) == 0 || len(outputs) != len(buffers) {
		return fmt.Errorf("无效的模型参数。")
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	names := make([]*byte, len(inputs))
	values := make([]uintptr, len(inputs))
	pin.Pin(&names[0])
	pin.Pin(&values[0])
	for i, in := range inputs {
		names[i], err = windows.BytePtrFromString(in.name)
		if err != nil {
			return
		}
		pin.Pin(names[i])
		pin.Pin(in.ptr)
		pin.Pin(&in.shape[0])
		err = s.call(49, s.memory, uintptr(in.ptr), in.bytes, uintptr(unsafe.Pointer(&in.shape[0])), uintptr(len(in.shape)), in.kind, uintptr(unsafe.Pointer(&values[i])))
		if err != nil {
			return
		}
		defer s.release(96, values[i])
	}
	outNames := make([]*byte, len(outputs))
	results := make([]uintptr, len(outputs))
	pin.Pin(&outNames[0])
	pin.Pin(&results[0])
	for i, name := range outputs {
		if len(buffers[i]) == 0 {
			return fmt.Errorf("无效的输出参数。")
		}
		outNames[i], err = windows.BytePtrFromString(name)
		if err != nil {
			return
		}
		pin.Pin(outNames[i])
	}
	err = s.call(9, s.session, 0, uintptr(unsafe.Pointer(&names[0])), uintptr(unsafe.Pointer(&values[0])), uintptr(len(inputs)), uintptr(unsafe.Pointer(&outNames[0])), uintptr(len(outputs)), uintptr(unsafe.Pointer(&results[0])))
	for _, result := range results {
		defer s.release(96, result)
	}
	if err != nil {
		return
	}
	for i, result := range results {
		if err = s.readVector(result, buffers[i]); err != nil {
			return
		}
	}
	return nil
}
func (s *clipSession) readVector(result uintptr, vec []float32) (err error) {
	var pin runtime.Pinner
	defer pin.Unpin()
	var shape, count, addr uintptr
	var kind int32
	pin.Pin(&shape)
	pin.Pin(&count)
	pin.Pin(&addr)
	pin.Pin(&kind)
	err = s.call(65, result, uintptr(unsafe.Pointer(&shape)))
	if err != nil {
		return
	}
	defer s.release(99, shape)
	if err = s.call(64, shape, uintptr(unsafe.Pointer(&count))); err != nil {
		return
	}
	if err = s.call(60, shape, uintptr(unsafe.Pointer(&kind))); err != nil {
		return
	}
	if count != uintptr(len(vec)) || kind != 1 {
		return fmt.Errorf("不支持的模型输出格式。")
	}
	if err = s.call(51, result, uintptr(unsafe.Pointer(&addr))); err != nil {
		return
	}
	if addr == 0 {
		return fmt.Errorf("模型没有返回特征向量。")
	}
	copy(vec, unsafe.Slice(*(**float32)(unsafe.Pointer(&addr)), len(vec)))
	return nil
}

func normalizeModelVector(vec []float32) error {
	var norm float64
	for _, v := range vec {
		norm += float64(v * v)
	}
	if norm <= 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return fmt.Errorf("无有效特征。")
	}
	scale := float32(1 / math.Sqrt(norm))
	for i := range vec {
		vec[i] *= scale
	}
	return nil
}
func (s *clipSession) image(path string) ([512]float32, error) {
	img, err := renderOpen(path, true)
	if err != nil {
		return [512]float32{}, err
	}
	defer img.close()
	sample, err := aiCrop(img)
	if err != nil {
		return [512]float32{}, err
	}
	return s.vector(sample)
}
func aiCrop(img renderBitmap) ([]byte, error) {
	side := min(img.size.w, img.size.h)
	return renderSample(img, renderCenter(img.size, renderSize{side, side}), renderSize{224, 224})
}
func (s *clipSession) vector(sample []byte) ([512]float32, error) {
	mean := [3]float32{.48145466, .4578275, .40821073}
	std := [3]float32{.26862954, .26130258, .27577711}
	data := make([]float32, 224*224*3)
	for i := range 224 * 224 {
		for ch := 0; ch < 3; ch++ {
			data[ch*224*224+i] = (float32(sample[i*4+2-ch])/255 - mean[ch]) / std[ch]
		}
	}
	return s.run("image_embeds", clipInput{"pixel_values", unsafe.Pointer(&data[0]), uintptr(len(data) * 4), 1, []int64{1, 3, 224, 224}})
}
