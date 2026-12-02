package potrosnja

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// procesSustava na Linuxu: vrijeme iz getrusage, memorija iz
// /proc/self/statm (rezidentne stranice × veličina stranice)
func procesSustava() Proces {
	var p Proces
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) == nil {
		p.Procesor = time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
		p.ZnaProcesor = true
	}
	if b, err := os.ReadFile("/proc/self/statm"); err == nil {
		if stranica, ok := rezidentneStranice(string(b)); ok {
			p.Memorija = stranica * uint64(os.Getpagesize())
			p.ZnaMemoriju = true
		}
	}
	return p
}

// rezidentneStranice čita drugi broj iz /proc/self/statm
func rezidentneStranice(statm string) (uint64, bool) {
	polja := strings.Fields(statm)
	if len(polja) < 2 {
		return 0, false
	}
	n, err := strconv.ParseUint(polja[1], 10, 64)
	return n, err == nil
}
