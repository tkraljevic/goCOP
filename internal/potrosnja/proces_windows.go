package potrosnja

import (
	"syscall"
	"time"
	"unsafe"
)

// K32GetProcessMemoryInfo je u kernel32.dll od Windowsa 7; kernel32 je
// sustavska knjižnica koja se uvijek učitava iz sustava, pa ne treba
// psapi.dll tražiti po stazi
var dohvatMemorije = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// brojaciMemorije je PROCESS_MEMORY_COUNTERS iz psapi.h
type brojaciMemorije struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

// trajanjeFiletime pretvara FILETIME (u koracima od 100 ns) u trajanje
func trajanjeFiletime(f syscall.Filetime) time.Duration {
	return time.Duration((int64(f.HighDateTime)<<32 | int64(f.LowDateTime)) * 100)
}

// procesSustava na Windowsu: vrijeme iz GetProcessTimes, memorija je radni
// skup (WorkingSetSize) iz GetProcessMemoryInfo
func procesSustava() Proces {
	var p Proces
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return p
	}
	var nastao, izasao, jezgra, korisnik syscall.Filetime
	if syscall.GetProcessTimes(h, &nastao, &izasao, &jezgra, &korisnik) == nil {
		p.Procesor = trajanjeFiletime(jezgra) + trajanjeFiletime(korisnik)
		p.ZnaProcesor = true
	}
	if dohvatMemorije.Find() != nil {
		return p
	}
	var b brojaciMemorije
	b.cb = uint32(unsafe.Sizeof(b))
	if r, _, _ := dohvatMemorije.Call(uintptr(h), uintptr(unsafe.Pointer(&b)), uintptr(b.cb)); r != 0 {
		p.Memorija = uint64(b.workingSetSize)
		p.ZnaMemoriju = true
	}
	return p
}
