package web

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Natpis o izdvojenim satima (Odluke (19. 12. 2026.)): ispod popisa oznaka
// na stranici letve stoji koliko je sati u zadnjih 30 dana izdvojeno iz
// arhive jer je mjerni uređaj bio u kvaru, i zašto. Najviše tri razdoblja,
// najnovije prvo. Razlog je ručna oznaka (operater) ili redak popisa
// kvarova programa (susjedna letva, vrijednosti koje čekaju ručno
// očitanje). Računalo koje razlog ne zna, npr. ono koje arhivu samo prima,
// piše da je uređaj bio u kvaru. Sat je izdvojeno očitanje zaokruženo na
// najbliži puni sat.

const (
	danaIzdvojenih    = 30
	najviseIzdvojenih = 3
)

// razlogUredjaja piše računalo koje ne zna zašto je sat izdvojen.
const razlogUredjaja = "mjerni uređaj je bio u kvaru"

// SetStabloArhive daje rukovatelju stablo s izvornim datotekama arhive, u
// kojem stoji popis kvarova programa; prazno na računalu koje samo prima
// pakete.
func (h *ReadingsHandler) SetStabloArhive(f func() string) { h.stablo = f }

// razlogKvara je razdoblje s poznatim razlogom kvara; sati u njemu s istim
// tekstom koji idu jedan za drugim su jedan redak natpisa.
type razlogKvara struct {
	od, do time.Time
	tekst  string
}

// razdobljeKvara su izdvojeni sati s istim razlogom koji idu jedan za
// drugim: prvi i zadnji sat i koliko ih je.
type razdobljeKvara struct {
	od, do time.Time
	sati   int
	tekst  string
}

// izdvojeniSati su retci natpisa za letvu; prazno kad u zadnjih 30 dana
// ništa nije izdvojeno ili se arhiva ne da pročitati. ceka je čekanje
// ručnog očitanja letve sada.
func (h *ReadingsHandler) izdvojeniSati(ctx context.Context, st *models.Station, oznake []models.KvarUredjaja,
	ceka models.CekanjeRucnog, sada time.Time) []string {
	arh := h.arh()
	if arh == nil {
		return nil
	}
	od := sada.AddDate(0, 0, -danaIzdvojenih)
	sati, err := arh.SatiIzdvojeni(ctx, st.Code, od, sada)
	if err != nil {
		log.Printf("izdvojeni sati letve %s: %v", st.Code, err)
		return nil
	}
	if len(sati) == 0 {
		return nil
	}
	popis := retciLetve(h.popisPrograma(), st.Code, od)
	cekanja, vracaju := razloziCekanja(popis, ceka, sada)
	razlozi := slices.Concat(razloziOznaka(oznake, sada), h.razloziSusjeda(ctx, popis, sada), cekanja)
	return natpisiIzdvojenih(razdoblja(sati, razlozi, append(obrisaneOznake(popis, oznake, sada), vracaju...)))
}

// razloziOznaka su ručne oznake kvara letve kao razlozi; oznaka koja traje
// vrijedi do sada.
func razloziOznaka(oznake []models.KvarUredjaja, sada time.Time) []razlogKvara {
	out := make([]razlogKvara, 0, len(oznake))
	for _, o := range oznake {
		out = append(out, razlogKvara{od: o.Od, do: krajIliSada(o.Do, sada), tekst: "kvar je označio operater"})
	}
	return out
}

// razloziCekanja su retci popisa programa za vrijednosti koje čekaju ručno
// očitanje, s tekstom po stanju; redak bez kraja vrijedi do sada. Kad letva
// više ne čeka, ručno je stiglo, a popis i arhiva to doznaju tek iduće
// noći, kad se sati vrate u arhivu: tada su retci među onima koji se
// vraćaju, kao obrisane oznake.
func razloziCekanja(popis []arhiva.KvarPrograma, ceka models.CekanjeRucnog, sada time.Time) (razlozi, vracaju []razlogKvara) {
	for _, k := range popis {
		if !models.JeCekanje(k.Razlog) {
			continue
		}
		r := razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada), tekst: models.StanjeCekanja(k.Razlog).Napomena()}
		if ceka.Ceka() {
			razlozi = append(razlozi, r)
		} else {
			vracaju = append(vracaju, r)
		}
	}
	return razlozi, vracaju
}

// krajIliSada je kraj, a bez kraja sada.
func krajIliSada(do *time.Time, sada time.Time) time.Time {
	if do == nil {
		return sada
	}
	return *do
}

// retciLetve su retci popisa kvarova programa za vodostaj letve koji
// sežu u razdoblje od trenutka od.
func retciLetve(popis []arhiva.KvarPrograma, letva string, od time.Time) []arhiva.KvarPrograma {
	var out []arhiva.KvarPrograma
	for _, k := range popis {
		if k.Letva == letva && k.Velicina == "vodostaj" && (k.Do == nil || !k.Do.Before(od)) {
			out = append(out, k)
		}
	}
	return out
}

// razloziSusjeda su retci popisa kvarova programa koje je potvrdila
// susjedna letva. Susjed kojeg nema u registru ne daje razlog, pa ti sati
// pišu samo da je uređaj bio u kvaru.
func (h *ReadingsHandler) razloziSusjeda(ctx context.Context, popis []arhiva.KvarPrograma, sada time.Time) []razlogKvara {
	var out []razlogKvara
	imena := map[string]string{}
	for _, k := range popis {
		susjed := k.Susjed()
		if susjed == "" {
			continue
		}
		ime, ima := imena[susjed]
		if !ima {
			ime = h.imeLetve(ctx, susjed)
			imena[susjed] = ime
		}
		if ime != "" {
			out = append(out, razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada), tekst: "kvar je potvrdila susjedna letva " + ime})
		}
	}
	return out
}

// obrisaneOznake su retci ručnih oznaka iz popisa programa kojih oznake
// više nema: operater je oznaku obrisao kao pogrešnu, a popis i arhiva to
// doznaju tek iduće noći, kad se sati vrate u arhivu. Redak se uz oznaku
// veže po početku, koji popis drži na minutu.
func obrisaneOznake(popis []arhiva.KvarPrograma, oznake []models.KvarUredjaja, sada time.Time) []razlogKvara {
	var out []razlogKvara
	for _, k := range popis {
		postoji := slices.ContainsFunc(oznake, func(o models.KvarUredjaja) bool { return o.Od.Truncate(time.Minute).Equal(k.Od) })
		if k.Razlog == arhiva.RazlogOznaka && !postoji {
			out = append(out, razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada)})
		}
	}
	return out
}

// popisPrograma je popis kvarova programa iz stabla; prazno bez stabla ili
// kad se popis ne da pročitati.
func (h *ReadingsHandler) popisPrograma() []arhiva.KvarPrograma {
	if h.stablo == nil || h.stablo() == "" {
		return nil
	}
	popis, err := arhiva.CitajKvarovePrograma(h.stablo())
	if err != nil {
		log.Printf("popis kvarova programa: %v", err)
		return nil
	}
	return popis
}

// imeLetve je ime letve po šifri; prazno kad se letva ne nađe.
func (h *ReadingsHandler) imeLetve(ctx context.Context, sifra string) string {
	if h.stationService != nil {
		if st, err := h.stationService.GetStationByCode(ctx, sifra); err == nil && st != nil {
			return st.Name
		}
	}
	return ""
}

// razdoblja slaže izdvojene sate, poredane od najstarijeg, u razdoblja
// sati istog razloga koji idu jedan za drugim. Sat obrisane oznake bez
// drugog razloga se preskače, jer se iste noći vraća u arhivu.
func razdoblja(sati []time.Time, razlozi, obrisane []razlogKvara) []razdobljeKvara {
	var out []razdobljeKvara
	for _, s := range sati {
		r, ima := razlogSata(s, razlozi)
		if _, vraca := razlogSata(s, obrisane); !ima && vraca {
			continue
		}
		if n := len(out); n > 0 && out[n-1].tekst == r.tekst && s.Sub(out[n-1].do) <= time.Hour {
			out[n-1].do, out[n-1].sati = s, out[n-1].sati+1
			continue
		}
		out = append(out, razdobljeKvara{od: s, do: s, sati: 1, tekst: r.tekst})
	}
	return out
}

// razlogSata je prvi razlog čije razdoblje drži puni sat, kao u gradnji
// arhive (od i do uključeni); bez njega razlog je samo da je uređaj bio u
// kvaru.
func razlogSata(sat time.Time, razlozi []razlogKvara) (razlogKvara, bool) {
	for _, r := range razlozi {
		if !sat.Before(r.od) && !sat.After(r.do) {
			return r, true
		}
	}
	return razlogKvara{tekst: razlogUredjaja}, false
}

// natpisiIzdvojenih su retci natpisa, najnovije razdoblje prvo, najviše
// tri.
func natpisiIzdvojenih(razdoblja []razdobljeKvara) []string {
	slices.Reverse(razdoblja)
	razdoblja = razdoblja[:min(len(razdoblja), najviseIzdvojenih)]
	out := make([]string, 0, len(razdoblja))
	for _, r := range razdoblja {
		kad, kraj := satOznake(r.od), " Sat nije obrisan, ali prognoza iz njega ne uči."
		if r.sati > 1 {
			kad, kraj = "od "+kad+" do "+satOznake(r.do), " Sati nisu obrisani, ali prognoza iz njih ne uči."
		}
		out = append(out, "Iz arhive "+izdvojenoSati(r.sati)+", "+kad+": "+r.tekst+"."+kraj)
	}
	return out
}

// izdvojenoSati je broj sati s glagolom koji se s njim slaže: „je izdvojen
// 1 sat”, „su izdvojena 2 sata”, „je izdvojeno 5 sati”.
func izdvojenoSati(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("je izdvojen %d sat", n)
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return fmt.Sprintf("su izdvojena %d sata", n)
	default:
		return fmt.Sprintf("je izdvojeno %d sati", n)
	}
}
