// Package vision provides the local model advisor and search vocabulary.
package vision

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Inspect does not run external tools, enumerate user applications or persist identifiers.
func Inspect() Device {
	d := Device{CPU: runtime.GOARCH, Threads: runtime.NumCPU()}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, "HARDWARE\\DESCRIPTION\\System\\CentralProcessor\\0", registry.QUERY_VALUE); err == nil {
		if name, _, e := k.GetStringValue("ProcessorNameString"); e == nil {
			d.CPU = strings.TrimSpace(name)
		}
		k.Close()
	}
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	var mem struct {
		Size, Load       uint32
		Total, Available uint64
		Other            [5]uint64
	}
	mem.Size = uint32(unsafe.Sizeof(mem))
	if ok, _, _ := kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&mem))); ok != 0 {
		d.Total, d.Available = mem.Total, mem.Available
	}
	var pm struct {
		Size, Faults   uint32
		Peak, Resident uintptr
		Other          [6]uintptr
	}
	pm.Size = uint32(unsafe.Sizeof(pm))
	process := kernel.NewProc("K32GetProcessMemoryInfo")
	if process.Find() == nil {
		if ok, _, _ := process.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&pm)), uintptr(pm.Size)); ok != 0 {
			d.WorkingSet = uint64(pm.Resident)
		}
	}
	d.GPUs = adapters()
	return d
}

// DXGI 1.1 provides native-size dedicated adapter memory. Shared system RAM
// is intentionally excluded. Ignore software adapters and unavailable DXGI.
func adapters() []Adapter {
	create := windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	if create.Find() != nil {
		return nil
	}
	iid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory *struct{ methods *[13]uintptr }
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if hr != 0 || factory == nil {
		return nil
	}
	defer syscall.SyscallN(factory.methods[2], uintptr(unsafe.Pointer(factory)))
	var out []Adapter
	for i := uintptr(0); i < 32; i++ {
		var gpu *struct{ methods *[11]uintptr }
		hr, _, _ = syscall.SyscallN(factory.methods[12], uintptr(unsafe.Pointer(factory)), i, uintptr(unsafe.Pointer(&gpu)))
		if hr != 0 || gpu == nil {
			break
		}
		var desc struct {
			Name                      [128]uint16
			IDs                       [4]uint32
			Dedicated, System, Shared uintptr
			LUID                      [2]uint32
			Flags                     uint32
		}
		hr, _, _ = syscall.SyscallN(gpu.methods[10], uintptr(unsafe.Pointer(gpu)), uintptr(unsafe.Pointer(&desc)))
		if hr == 0 && desc.Flags&2 == 0 {
			a := Adapter{Name: windows.UTF16ToString(desc.Name[:]), Dedicated: uint64(desc.Dedicated)}
			// IDXGIAdapter3::QueryVideoMemoryInfo, node 0, local segment, this process.
			iid3 := windows.GUID{Data1: 0x645967a4, Data2: 0x1392, Data3: 0x4310, Data4: [8]byte{0xa7, 0x98, 0x80, 0x53, 0xce, 0x3e, 0x93, 0xfd}}
			var v *struct{ methods *[15]uintptr }
			if rc, _, _ := syscall.SyscallN(gpu.methods[0], uintptr(unsafe.Pointer(gpu)), uintptr(unsafe.Pointer(&iid3)), uintptr(unsafe.Pointer(&v))); rc == 0 && v != nil {
				var info struct{ Budget, Usage, Available, Reserved uint64 }
				if rc, _, _ := syscall.SyscallN(v.methods[14], uintptr(unsafe.Pointer(v)), 0, 0, uintptr(unsafe.Pointer(&info))); rc == 0 {
					a.LocalUsage, a.UsageKnown = info.Usage, true
				}
				syscall.SyscallN(v.methods[2], uintptr(unsafe.Pointer(v)))
			}
			out = append(out, a)
		}
		syscall.SyscallN(gpu.methods[2], uintptr(unsafe.Pointer(gpu)))
	}
	return out
}
