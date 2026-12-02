package potrosnja

import "time"

// Proces je ono što sustav zna o ovom procesu: procesorsko vrijeme od
// pokretanja i memorija koju proces drži na računalu. Sustav koji nešto
// od toga ne javlja ostavlja Zna… na false; stranica tada piše „—”.
type Proces struct {
	Procesor    time.Duration // korisničko + sustavno vrijeme od pokretanja
	ZnaProcesor bool
	Memorija    uint64 // bajtovi
	ZnaMemoriju bool
	// MemorijaNajvise kaže da je Memorija najviše od pokretanja, a ne
	// trenutna (macOS javlja samo to)
	MemorijaNajvise bool
}

// ProcesSada pita sustav za procesorsko vrijeme i memoriju ovog procesa.
func ProcesSada() Proces { return procesSustava() }
