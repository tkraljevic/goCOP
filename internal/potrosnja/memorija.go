package potrosnja

import "runtime/metrics"

// MemorijaPrograma je ono što Go zna o svojoj memoriji (runtime/metrics).
// SQLite (modernc) uzima memoriju od sustava mimo Go-a, pa se ovdje ne
// vidi; vidi se samo kao razlika do memorije procesa na računalu.
type MemorijaPrograma struct {
	Podaci   uint64 // živi objekti na gomili
	Rezerva  uint64 // slobodno na gomili, još nije vraćeno sustavu
	Zadaci   uint64 // stogovi gorutina i sustavskih dretvi
	OstaloGo uint64 // ostatak onoga što Go drži (metapodaci, međuspremnici …)
	UkupnoGo uint64 // sve što Go drži, bez onoga što je vratio sustavu

	CiljCiscenja uint64  // kod koliko podataka počinje sljedeće čišćenje
	Gorutina     uint64  // zadataka u radu
	UdioCiscenja float64 // udio procesora za čišćenje memorije od pokretanja, 0–1
}

// imena brojki iz runtime/metrics
const (
	mjObjekti      = "/memory/classes/heap/objects:bytes"
	mjSlobodno     = "/memory/classes/heap/free:bytes"
	mjNeiskoristo  = "/memory/classes/heap/unused:bytes"
	mjStogovi      = "/memory/classes/heap/stacks:bytes"
	mjStogoviOS    = "/memory/classes/os-stacks:bytes"
	mjUkupno       = "/memory/classes/total:bytes"
	mjVraceno      = "/memory/classes/heap/released:bytes"
	mjCilj         = "/gc/heap/goal:bytes"
	mjGorutine     = "/sched/goroutines:goroutines"
	mjProcCiscenje = "/cpu/classes/gc/total:cpu-seconds"
	mjProcUkupno   = "/cpu/classes/total:cpu-seconds"
)

// Memorija čita memoriju i rad programa iz runtime/metrics.
func Memorija() MemorijaPrograma {
	uzorci := []metrics.Sample{
		{Name: mjObjekti}, {Name: mjSlobodno}, {Name: mjNeiskoristo}, {Name: mjStogovi}, {Name: mjStogoviOS},
		{Name: mjUkupno}, {Name: mjVraceno}, {Name: mjCilj}, {Name: mjGorutine},
		{Name: mjProcCiscenje}, {Name: mjProcUkupno},
	}
	metrics.Read(uzorci)
	b := make(map[string]uint64, len(uzorci))
	f := make(map[string]float64, 2)
	for _, u := range uzorci {
		switch u.Value.Kind() {
		case metrics.KindUint64:
			b[u.Name] = u.Value.Uint64()
		case metrics.KindFloat64:
			f[u.Name] = u.Value.Float64()
		}
	}
	return slozMemoriju(b, f)
}

// slozMemoriju raspoređuje brojke runtimea u dijelove sa stranice
func slozMemoriju(b map[string]uint64, f map[string]float64) MemorijaPrograma {
	m := MemorijaPrograma{
		Podaci:       b[mjObjekti],
		Rezerva:      b[mjSlobodno] + b[mjNeiskoristo],
		Zadaci:       b[mjStogovi] + b[mjStogoviOS],
		CiljCiscenja: b[mjCilj],
		Gorutina:     b[mjGorutine],
	}
	if b[mjUkupno] > b[mjVraceno] {
		m.UkupnoGo = b[mjUkupno] - b[mjVraceno]
	}
	if poznato := m.Podaci + m.Rezerva + m.Zadaci; m.UkupnoGo > poznato {
		m.OstaloGo = m.UkupnoGo - poznato
	}
	if ukupno := f[mjProcUkupno]; ukupno > 0 {
		m.UdioCiscenja = f[mjProcCiscenje] / ukupno
	}
	return m
}
