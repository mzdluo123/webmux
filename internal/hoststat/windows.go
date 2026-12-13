//go:build windows

package hoststat

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")

	winCPU = newWindowsCPUSampler(readWindowsSystemTimes, time.Now, time.Sleep)
)

// memoryStatusEx mirrors Win32 MEMORYSTATUSEX.
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func readLoad() *Load { return nil }

func readCPU() *CPU {
	return winCPU.Read()
}

func readMemoryAndSwap() (*Memory, *Swap) {
	if err := procGlobalMemoryStatusEx.Find(); err != nil {
		return nil, nil
	}
	ms := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 {
		return nil, nil
	}
	return parseWindowsMemoryStatus(ms.TotalPhys, ms.AvailPhys, ms.TotalPageFile, ms.AvailPageFile)
}

func readWindowsSystemTimes() (windowsSystemTimes, bool) {
	if err := procGetSystemTimes.Find(); err != nil {
		return windowsSystemTimes{}, false
	}
	var idle, kernel, user windows.Filetime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r1 == 0 {
		return windowsSystemTimes{}, false
	}
	return windowsSystemTimes{
		idle:   filetimeToUint64(idle),
		kernel: filetimeToUint64(kernel),
		user:   filetimeToUint64(user),
	}, true
}

func filetimeToUint64(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}
