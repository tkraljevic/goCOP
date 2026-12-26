package web

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Natpis o izdvojenim satima (Odluke (19. 12. 2026.)): ispod popisa oznaka
// na stranici letve stoji koliko je sati u zadnjih 30 dana izdvojeno iz
// arhive jer je mjerni uređaj bio u kvaru, i zašto. Najviše tri razdoblja,
// najnovije prvo. Razlog je ručna oznaka (operater) ili redak popisa
// kvarova programa (susjedna letva, vrijednosti koje čekaju ručno
// očitanje, skok, obrisano očitanje). Računalo koje razlog ne zna, npr. ono koje arhivu samo prima,
// piše da je uređaj bio u kvaru. Razlog se gleda po stvarnom vremenu
// očitanja, a sat je očitanje zaokruženo na najbliži puni sat, tek za
// prikaz. Izdvojeno ručno očitanje (procjena, voda preko letve, nepouzdano,
// preračunato) ne govori o mjernom uređaju, pa ima svoj razlog i na
// računalu koje popis ne zna (nalaz pregleda #1123).

const (
	danaIzdvojenih    = 30
	najviseIzdvojenih = 3
)

// razlogUredjaja piše računalo koje ne zna zašto je sat izdvojen.
const razlogUredjaja = "mjerni uređaj je bio u kvaru"

// razlogRucnog piše se za izdvojeno ručno očitanje (arhiva.RucniIzvor).
const razlogRucnog = "ručno očitanje nije izmjereno ili nije pouzdano"

// razlogObrisanog piše se za očitanje koje je u programu obrisano,
// ispražnjeno ili označeno kao loše. Uz njega ne piše da sat nije obrisan (krajNatpisa).
const razlogObrisanog = "očitanje je u programu obrisano, ostalo bez vodostaja ili označeno kao nepouzdano"

// razloziPopisa su tekstovi razloga iz popisa kvarova programa koji ne
// ovise ni o čemu drugom.
var razloziPopisa = map[string]string{
	arhiva.RazlogSkok:     "vrijednost uređaja naglo je odskočila, previsoka je za ovu letvu ili čeka da je potvrdi iduće očitanje",
	arhiva.RazlogObrisano: razlogObrisanog,
}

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
// ništa nije izdvojeno ili se arhiva ne da pročitati. Kad se oznake nisu
// dale pročitati (procitane je false), nijedan sat se ne skriva
// (skrivanjeZa). ceka je čekanje ručnog očitanja letve sada.
func (h *ReadingsHandler) izdvojeniSati(ctx context.Context, st *models.Station, oznake []models.KvarUredjaja, procitane bool,
	ceka models.CekanjeRucnog, sada time.Time) []string {
	arh := h.arh()
	if arh == nil {
		return nil
	}
	od := sada.AddDate(0, 0, -danaIzdvojenih)
	ocitanja, err := arh.IzdvojenaOcitanja(ctx, st.Code, od, sada)
	if err != nil {
		log.Printf("izdvojeni sati letve %s: %v", st.Code, err)
		return nil
	}
	if len(ocitanja) == 0 {
		return nil
	}
	popis, err := h.popisPrograma()
	popis = retciLetve(popis, st.Code, od)
	razlozi := slices.Concat(razloziOznaka(oznake, sada), h.razloziSusjeda(ctx, popis, sada), razloziCekanja(popis, ceka, sada),
		razloziIzPopisa(popis, sada))
	s := h.skrivanjeZa(st.Code, popis, oznake, ceka, procitane && err == nil, od, sada)
	return natpisiIzdvojenih(razdoblja(ocitanja, razlozi, s))
}

// skrivanjeZa je ono što natpis letve ne pokazuje. Kad se oznake, popis
// programa ili ručni popis kvarova nisu dali pročitati (procitano je false
// ili čitanje vrati grešku), ne skriva se ništa: bez njih se ne zna koji sat
// drži samo obrisana oznaka. Nalaz pregleda #1117. Retke čekanja letve koja
// više ne čeka skriva kao obrisane oznake (vracajuSe).
func (h *ReadingsHandler) skrivanjeZa(letva string, popis []arhiva.KvarPrograma, oznake []models.KvarUredjaja,
	ceka models.CekanjeRucnog, procitano bool, od, sada time.Time) skrivanje {
	if !procitano {
		return skrivanje{}
	}
	rucni, err := h.rucniPopis()
	if err != nil {
		return skrivanje{}
	}
	obrisane, drugi := obrisaneOznake(popis, oznake, sada)
	vracaju, drugi := vracajuSe(drugi, ceka, sada)
	return skrivanje{obrisane: append(obrisane, vracaju...), drugi: append(drugi, retciLetve(rucni, letva, od)...)}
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
// očitanje, s tekstom po stanju, dok letva čeka; redak bez kraja vrijedi do
// sada.
func razloziCekanja(popis []arhiva.KvarPrograma, ceka models.CekanjeRucnog, sada time.Time) []razlogKvara {
	if !ceka.Ceka() {
		return nil
	}
	var out []razlogKvara
	for _, k := range popis {
		if models.JeCekanje(k.Razlog) {
			out = append(out, razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada), tekst: models.StanjeCekanja(k.Razlog).Napomena()})
		}
	}
	return out
}

// razloziIzPopisa su retci popisa programa sa stalnim tekstom razloga
// (razloziPopisa).
func razloziIzPopisa(popis []arhiva.KvarPrograma, sada time.Time) []razlogKvara {
	var out []razlogKvara
	for _, k := range popis {
		if tekst := razloziPopisa[k.Razlog]; tekst != "" {
			out = append(out, razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada), tekst: tekst})
		}
	}
	return out
}

// vracajuSe odvaja od drugih redaka popisa retke čekanja ručnog očitanja
// kad letva više ne čeka: ručno je stiglo, a popis i arhiva to doznaju tek
// iduće noći, kad se sati vrate u arhivu. Takvi retci skrivaju se kao
// obrisane oznake.
func vracajuSe(drugi []arhiva.KvarPrograma, ceka models.CekanjeRucnog, sada time.Time) (vracaju []razlogKvara, ostali []arhiva.KvarPrograma) {
	if ceka.Ceka() {
		return nil, drugi
	}
	for _, k := range drugi {
		if models.JeCekanje(k.Razlog) {
			vracaju = append(vracaju, razlogKvara{od: k.Od, do: krajIliSada(k.Do, sada)})
		} else {
			ostali = append(ostali, k)
		}
	}
	return vracaju, ostali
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
// doznaju tek iduće noći, kad se sati vrate u arhivu. Redak pripada oznaci
// koja ga drži cijelog (drziRedak), pa i redak prenesen na drugi niz koji
// počne kasnije od oznake. Ostali retci popisa su drugi.
func obrisaneOznake(popis []arhiva.KvarPrograma, oznake []models.KvarUredjaja, sada time.Time) (obrisane []razlogKvara, drugi []arhiva.KvarPrograma) {
	for _, k := range popis {
		do := krajIliSada(k.Do, sada)
		postoji := slices.ContainsFunc(oznake, func(o models.KvarUredjaja) bool { return drziRedak(o, k, do, sada) })
		if k.Razlog == arhiva.RazlogOznaka && !postoji {
			obrisane = append(obrisane, razlogKvara{od: k.Od, do: do})
		} else {
			drugi = append(drugi, k)
		}
	}
	return obrisane, drugi
}

// drziRedak javlja drži li oznaka cijeli redak popisa koji traje do do:
// redak počne kad i oznaka ili kasnije i završi najkasnije minutu nakon nje.
// Oznaka se prvo svede na redak kakav stoji u popisu (KaoUPopisu): na
// minutu, a sat koji se pri prelasku na zimsko vrijeme ponavlja onako kako
// ga gradnja čita. Samo preklapanje nije dosta: obrisana oznaka koja se
// preklapa sa živom inače ne bi bila obrisana (nalaz pregleda #1117).
func drziRedak(o models.KvarUredjaja, k arhiva.KvarPrograma, do, sada time.Time) bool {
	p := arhiva.KvarPrograma{Letva: k.Letva, Izvor: k.Izvor, Velicina: k.Velicina, Od: o.Od, Do: o.Do}.KaoUPopisu()
	return !k.Od.Before(p.Od) && !do.After(krajIliSada(p.Do, sada).Add(time.Minute))
}

// skrivanje odlučuje koje se izdvojeno očitanje ne pokazuje: ono koje drži
// samo redak obrisane oznake. Svaki drugi redak popisa programa ili ručnog
// popisa koji ga odvaja ostavlja ga u natpisu.
type skrivanje struct {
	obrisane []razlogKvara
	drugi    []arhiva.KvarPrograma
}

// skriva javlja drži li očitanje samo redak obrisane oznake.
func (s skrivanje) skriva(o repository.IzdvojenoOcitanje) bool {
	_, pod := razlogSata(o.Vrijeme, s.obrisane)
	return pod && !slices.ContainsFunc(s.drugi, func(k arhiva.KvarPrograma) bool { return k.Pogada(o.Izvor, o.Vrijeme, o.Vrijednost) })
}

// popisPrograma je popis kvarova programa iz stabla; prazno bez stabla.
// Greška znači da se popis ne da pročitati.
func (h *ReadingsHandler) popisPrograma() ([]arhiva.KvarPrograma, error) {
	return h.popisIzStabla(arhiva.CitajKvarovePrograma, "popis kvarova programa")
}

// rucniPopis je ručni popis kvarova iz stabla; prazno bez stabla. Greška
// znači da se popis ne da pročitati.
func (h *ReadingsHandler) rucniPopis() ([]arhiva.KvarPrograma, error) {
	return h.popisIzStabla(arhiva.CitajRucneKvarove, "ručni popis kvarova")
}

// popisIzStabla čita jedan popis kvarova iz stabla arhive. Računalo bez
// stabla nema popisa i to nije greška; popis koji se ne da pročitati vraća
// grešku i bilježi je u dnevnik.
func (h *ReadingsHandler) popisIzStabla(citaj func(string) ([]arhiva.KvarPrograma, error), ime string) ([]arhiva.KvarPrograma, error) {
	if h.stablo == nil || h.stablo() == "" {
		return nil, nil
	}
	popis, err := citaj(h.stablo())
	if err != nil {
		log.Printf("%s: %v", ime, err)
		return nil, err
	}
	return popis, nil
}

// imeLetve je ime letve po šifri; prazno kad se letva ne nađe.
func (h *ReadingsHandler) imeLetve(ctx context.Context, sifra string) string {
	if h.stationService == nil {
		return ""
	}
	st, err := h.stationService.GetStationByCode(ctx, sifra)
	if err != nil {
		log.Printf("izdvojeni sati: naziv letve %s se ne da pročitati: %v", sifra, err)
		return ""
	}
	if st == nil {
		return ""
	}
	return st.Name
}

// razdoblja slaže izdvojena očitanja, poredana od najstarijeg, u razdoblja
// punih sati istog razloga koji idu jedan za drugim. Razlog se traži po
// stvarnom vremenu očitanja. Očitanje koje drži samo redak obrisane oznake
// se preskače, jer se iste noći vraća u arhivu.
func razdoblja(ocitanja []repository.IzdvojenoOcitanje, razlozi []razlogKvara, s skrivanje) []razdobljeKvara {
	var out []razdobljeKvara
	for _, o := range ocitanja {
		r, ima := razlogOcitanja(o, razlozi)
		if !ima && s.skriva(o) {
			continue
		}
		out = dodajSat(out, punSat(o.Vrijeme), r.tekst)
	}
	return out
}

// dodajSat dodaje puni sat razdoblju istog razloga koje završava sat prije
// ili u istom satu, a inače otvori novo razdoblje.
func dodajSat(out []razdobljeKvara, sat time.Time, tekst string) []razdobljeKvara {
	n := len(out)
	if n == 0 || out[n-1].tekst != tekst || sat.Sub(out[n-1].do) > time.Hour {
		return append(out, razdobljeKvara{od: sat, do: sat, sati: 1, tekst: tekst})
	}
	if sat.After(out[n-1].do) {
		out[n-1].do, out[n-1].sati = sat, out[n-1].sati+1
	}
	return out
}

// punSat je vrijeme zaokruženo na najbliži puni sat.
func punSat(t time.Time) time.Time {
	return time.Unix((t.Unix()+1800)/3600*3600, 0).UTC()
}

// razlogOcitanja je razlog izdvojenog očitanja. Ručno očitanje ima svoj
// razlog, jer ga ne odvaja kvar uređaja nego bilješka ili kvaliteta;
// ostala očitanja razlog traže po vremenu (razlogSata).
func razlogOcitanja(o repository.IzdvojenoOcitanje, razlozi []razlogKvara) (razlogKvara, bool) {
	if arhiva.RucniIzvor(o.Izvor) {
		return razlogKvara{tekst: razlogRucnog}, true
	}
	return razlogSata(o.Vrijeme, razlozi)
}

// razlogSata je prvi razlog čije razdoblje drži vrijeme očitanja, kao u
// gradnji arhive (od i do uključeni); bez njega razlog je samo da je uređaj
// bio u kvaru.
func razlogSata(kad time.Time, razlozi []razlogKvara) (razlogKvara, bool) {
	for _, r := range razlozi {
		if !kad.Before(r.od) && !kad.After(r.do) {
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
		kad := satOznake(r.od)
		if r.sati > 1 {
			kad = "od " + kad + " do " + satOznake(r.do)
		}
		out = append(out, "Iz arhive "+izdvojenoSati(r.sati)+", "+kad+": "+r.tekst+". "+krajNatpisa(r))
	}
	return out
}

// krajNatpisa kaže što izdvajanje znači. Uz obrisano očitanje ne piše da
// sat nije obrisan, jer bi si dvije rečenice proturječile.
func krajNatpisa(r razdobljeKvara) string {
	switch obrisano := r.tekst == razlogObrisanog; {
	case obrisano && r.sati == 1:
		return "Prognoza iz njega ne uči."
	case obrisano:
		return "Prognoza iz njih ne uči."
	case r.sati == 1:
		return "Sat nije obrisan, ali prognoza iz njega ne uči."
	default:
		return "Sati nisu obrisani, ali prognoza iz njih ne uči."
	}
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
