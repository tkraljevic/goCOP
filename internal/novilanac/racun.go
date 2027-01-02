package novilanac

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"gocop/internal/models"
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
	kisa, u, err := r.ulaz(ctx, p, sada, oborine)
	if err != nil {
		return nil, err
	}
	ishodi, err := p.Lanac.Racunaj(u)
	if err != nil {
		return nil, err
	}
	napomene := p.napomenaGodine(sada)
	if len(kisa.bezT) > 0 {
		napomene = append(napomene, "nema temperature za sliv "+strings.Join(kisa.bezT, ", ")+": snijeg je uzet kao kiša, a vlaga tla kao prosječna")
	}
	return &Izdanje{Sat: sada, Parametri: p, Ishodi: ishodi, Kisa: kisa.dani, Napomena: strings.Join(napomene, "; "), Trajanje: time.Since(pocetak)}, nil
}

// napomenaGodine upozori kad parametri nisu učeni točno do kraja prošle godine.
// Računa se i s takvima: stari griješe nešto više, ali prognoza postoji.
func (p *Parametri) napomenaGodine(sada int64) []string {
	treba := fmt.Sprintf("%d-12-31", time.Unix(sada*3600, 0).In(models.Zagreb).Year()-1)
	lanac, zamjene := p.Lanac.UcenoDo(), p.Zamjena.UcenoDo()
	if lanac == treba && zamjene == treba {
		return nil
	}
	return []string{fmt.Sprintf("parametri nisu za ovu godinu: lanac je učen do %s, zamjene do %s, a treba do %s", nasDan(lanac), nasDan(zamjene), nasDan(treba))}
}

// nasDan je dan iz zapisa godina-mjesec-dan; što nije tako zapisano ostaje kakvo jest.
func nasDan(dan string) string {
	d, err := time.Parse(time.DateOnly, dan)
	if err != nil {
		return fmt.Sprintf("%q", dan)
	}
	return d.Format("2. 1. 2006.")
}

// ulaz skupi mjerenja i kišu do sata sada i popuni letve koje šute.
func (r *Racun) ulaz(ctx context.Context, p *Parametri, sada int64, oborine *prognoza.OborinskiIzvor) (*kisaRacuna, odziv.Ulaz, error) {
	r.arhiva.provjeri(pocetakPovijesti(sada, p))
	nizovi, err := r.arhiva.nizovi(ctx, r.citac, p, sada)
	if err != nil {
		return nil, odziv.Ulaz{}, err
	}
	kisa, err := r.arhiva.kisa(oborine, p, sada)
	if err = errors.Join(err, ctx.Err()); err != nil {
		return nil, odziv.Ulaz{}, err
	}
	zamjene, err := popuni(p.Zamjena, zamjena.Ulaz{Sat: int(sada), Nizovi: nizovi})
	if err != nil {
		return nil, odziv.Ulaz{}, fmt.Errorf("zamjene: %w", err)
	}
	maps.Copy(nizovi, kisa.nizovi)
	return kisa, odziv.Ulaz{Sat: int(sada), Nizovi: nizovi, Kisa: kisa.prognoza, ProsjecnoTlo: len(kisa.bezT) > 0, Zamjene: zamjene, Krivulje: r.arhiva.krivulje()}, nil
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
