package potrosnja

import (
	"context"
	"runtime"
	"sync"
	"time"
)

// Uzorkivač procesora: svakih 15 s pita sustav koliko je procesorskog
// vremena proces potrošio i drži zadnjih 40 stupaca (10 minuta) u
// memoriji. Jedan je po programu i ne radi ništa drugo.
const (
	RazmakStupca = 15 * time.Second
	BrojStupaca  = 40
	// PosaoUzorkivaca je oznaka samog uzorkivača u snimci
	PosaoUzorkivaca = "mjerenje potrošnje"
)

// Stupac je udio procesora u jednom razmaku od 15 s.
type Stupac struct {
	Kraj      time.Time
	Udio      float64 // 0–1, udio svih jezgri
	SatniKrug bool    // satni krug je radio u tom razmaku
}

// uzorak je zbroj procesorskog vremena u jednom trenutku
type uzorak struct {
	sat      time.Time
	procesor time.Duration
}

// Uzorkivac drži stupce procesora i uzorke iz kojih se računa prosjek.
type Uzorkivac struct {
	mu           sync.Mutex
	uzorci       []uzorak // najviše BrojStupaca+1, najstariji prvi
	stupci       []Stupac // najviše BrojStupaca, najstariji prvi
	krugovaPrije int      // pokretanja satnog kruga pri zadnjem uzorku
}

// Udio je udio procesora između dva zbroja procesorskog vremena: potrošeno
// / (proteklo × jezgri), između 0 i 1.
func Udio(prije, poslije, proteklo time.Duration, jezgri int) float64 {
	if proteklo <= 0 || jezgri < 1 || poslije < prije {
		return 0
	}
	u := float64(poslije-prije) / (float64(proteklo) * float64(jezgri))
	return min(u, 1)
}

// Zabiljezi dodaje uzorak; od drugog uzorka nadalje i stupac.
func (u *Uzorkivac) Zabiljezi(sad time.Time, procesor time.Duration, jezgri int, satniKrug bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if n := len(u.uzorci); n > 0 {
		zadnji := u.uzorci[n-1]
		u.stupci = append(u.stupci, Stupac{
			Kraj: sad, Udio: Udio(zadnji.procesor, procesor, sad.Sub(zadnji.sat), jezgri), SatniKrug: satniKrug,
		})
		if len(u.stupci) > BrojStupaca {
			u.stupci = u.stupci[len(u.stupci)-BrojStupaca:]
		}
	}
	u.uzorci = append(u.uzorci, uzorak{sat: sad, procesor: procesor})
	if len(u.uzorci) > BrojStupaca+1 {
		u.uzorci = u.uzorci[len(u.uzorci)-BrojStupaca-1:]
	}
}

// Stupci vraća kopiju stupaca, najstariji prvi.
func (u *Uzorkivac) Stupci() []Stupac {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]Stupac(nil), u.stupci...)
}

// ProsjekZadnjeMinute je udio procesora od uzorka starog barem minutu (ili
// najstarijeg, ako program radi kraće) do sada; ok je false dok nema uzorka
// starijeg od sekunde.
func (u *Uzorkivac) ProsjekZadnjeMinute(sad time.Time, procesor time.Duration, jezgri int) (float64, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.uzorci) == 0 {
		return 0, false
	}
	od := u.uzorci[0]
	for _, uz := range u.uzorci {
		if sad.Sub(uz.sat) < time.Minute {
			break
		}
		od = uz
	}
	if sad.Sub(od.sat) < time.Second {
		return 0, false
	}
	return Udio(od.procesor, procesor, sad.Sub(od.sat), jezgri), true
}

// satniKrugRadio kaže je li satni krug (sat ili ručni) radio od prošlog
// uzorka: radi sada ili se u međuvremenu pokrenuo
func (u *Uzorkivac) satniKrugRadio(e *evidencija) bool {
	radi, krugova := false, 0
	for _, s := range e.stanje() {
		if s.Ime == SatniKrug || s.Ime == SatniKrugRucno {
			radi = radi || s.RadiSada > 0
			krugova += s.Pokretanja
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	pokrenut := krugova != u.krugovaPrije
	u.krugovaPrije = krugova
	return radi || pokrenut
}

// zadaniUzorkivac je uzorkivač programa
var zadaniUzorkivac = &Uzorkivac{}

// pokrenut je trenutak kad je program pokrenut (učitan paket)
var pokrenut = time.Now()

// Pokrenut vraća kad je program pokrenut.
func Pokrenut() time.Time { return pokrenut }

// Jezgri je broj jezgri koje program smije koristiti (GOMAXPROCS poštuje i
// ograničenje kontejnera).
func Jezgri() int { return runtime.GOMAXPROCS(0) }

// StupciProcesora vraća stupce procesora zadnjih 10 minuta.
func StupciProcesora() []Stupac { return zadaniUzorkivac.Stupci() }

// ProcesorZadnjeMinute je prosjek procesora zadnje minute do sada.
func ProcesorZadnjeMinute(p Proces, sad time.Time) (float64, bool) {
	if !p.ZnaProcesor {
		return 0, false
	}
	return zadaniUzorkivac.ProsjekZadnjeMinute(sad, p.Procesor, Jezgri())
}

// Uzorkuj bilježi uzorak odmah i zatim svakih 15 s, dok ctx traje.
func Uzorkuj(ctx context.Context) {
	Stalno(ctx, PosaoUzorkivaca, func(ctx context.Context) {
		t := time.NewTicker(RazmakStupca)
		defer t.Stop()
		for {
			if p := ProcesSada(); p.ZnaProcesor {
				krug := zadaniUzorkivac.satniKrugRadio(zadana)
				zadaniUzorkivac.Zabiljezi(time.Now(), p.Procesor, Jezgri(), krug)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
}
