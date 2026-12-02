package potrosnja

import (
	"syscall"
	"time"
)

// procesSustava na macOS-u: vrijeme iz getrusage. Trenutnu memoriju
// macOS bez cgo-a ne daje, pa se javlja najviše od pokretanja (Maxrss je
// ovdje u bajtovima, na Linuxu u kB).
func procesSustava() Proces {
	var p Proces
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) == nil {
		p.Procesor = time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
		p.ZnaProcesor = true
		if ru.Maxrss > 0 {
			p.Memorija = uint64(ru.Maxrss)
			p.ZnaMemoriju = true
			p.MemorijaNajvise = true
		}
	}
	return p
}
