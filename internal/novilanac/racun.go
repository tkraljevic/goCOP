package novilanac

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gocop/internal/odziv"
	"gocop/internal/prognoza"
	"gocop/internal/zamjena"
)

// Racun računa izdanja novog lanca. Istodobno smije raditi samo jedan poziv.
type Racun struct {
	datoteke Datoteke
	citac    Citac
	arhiva   arhiva
}

// Izdanje je prognoza novog lanca za jedan sat i ono iz čega je nastala.
type Izdanje struct {
	Sat       int64 // sat izdanja od 1. 1. 1970.
	Parametri *Parametri
	Ishodi    []odziv.Ishod
	Kisa      []KisaDana
	Napomena  string
	Trajanje  time.Duration
}

// Novi priprema račun koji parametre traži u zadanoj mapi.
func Novi(mapa string, citac Citac, arh *sql.DB) *Racun {
	return &Racun{datoteke: Datoteke{Mapa: mapa}, citac: citac, arhiva: arhiva{db: arh}}
}

// Ukljucen javlja ima li datoteka parametara, dakle treba li računati.
func (r *Racun) Ukljucen() bool { return r.datoteke.ima() }

// Izracunaj daje izdanje za sat sada, a nil kad parametara nema.
func (r *Racun) Izracunaj(ctx context.Context, sada int64, oborine *prognoza.OborinskiIzvor) (*Izdanje, error) {
	pocetak := time.Now()
	p, err := r.datoteke.Ucitaj()
	if err != nil || p == nil {
		return nil, err
	}
	r.arhiva.provjeri(pocetakPovijesti(sada, p))
	nizovi, err := r.arhiva.nizovi(ctx, r.citac, p, sada)
	if err != nil {
		return nil, err
	}
	kisa, err := r.arhiva.kisa(oborine, p, sada)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	zamjene, err := popuni(p.Zamjena, zamjena.Ulaz{Sat: int(sada), Nizovi: nizovi})
	if err != nil {
		return nil, fmt.Errorf("zamjene: %w", err)
	}
	u := odziv.Ulaz{Sat: int(sada), Nizovi: nizovi, Kisa: kisa.prognoza, ProsjecnoTlo: len(kisa.bezT) > 0, Zamjene: zamjene, Krivulje: r.arhiva.krivulje()}
	for ime, y := range kisa.nizovi {
		u.Nizovi[ime] = y
	}
	ishodi, err := p.Lanac.Racunaj(u)
	if err != nil {
		return nil, err
	}
	o := &Izdanje{Sat: sada, Parametri: p, Ishodi: ishodi, Kisa: kisa.dani, Trajanje: time.Since(pocetak)}
	if len(kisa.bezT) > 0 {
		o.Napomena = "nema temperature za sliv " + strings.Join(kisa.bezT, ", ") + ": snijeg je uzet kao kiša, a vlaga tla kao prosječna"
	}
	return o, nil
}

// krivulje su krivulje svih pročitanih letava.
func (a *arhiva) krivulje() krivuljePo {
	k := krivuljePo{}
	for ime, l := range a.letve {
		k[ime] = l.krivulje
	}
	return k
}

// popuni računa zamjene za letve koje šute.
func popuni(a *zamjena.Adapter, u zamjena.Ulaz) (map[string]odziv.Zamjena, error) {
	popunjeno, err := a.Popuni(u)
	if err != nil {
		return nil, err
	}
	o := make(map[string]odziv.Zamjena, len(popunjeno))
	for letva, p := range popunjeno {
		o[letva] = odziv.Zamjena{Vrijednosti: p.Vrijednosti, Pogreska: p.Pogreska, Izvor: p.Izvor}
	}
	return o, nil
}
