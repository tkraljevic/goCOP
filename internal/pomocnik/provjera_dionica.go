package pomocnik

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"gocop/internal/models"
)

// provjeraDionica drži ono što je pročitano jednom za cijelu provjeru i
// skuplja nalaze
type provjeraDionica struct {
	ctx          context.Context
	iz           IzvoriRegistara
	tol          TolerancijeJa
	tokovi       map[string]tokVode
	objekti      map[string]models.Structure
	letve        map[string]models.Station
	nasipi       map[string]crtaNasipa
	rasponi      map[string]*rasponNasipa
	vidjeneLetve map[string]bool
	nalazi       []NalazDioniceJa
	neprovjereno map[string]*NeprovjerenoJa
	prov         ProvjerenoDionicaJa
	greska       error
}

// rasponNasipa je najmanji i najveći km po nasipu upisan u dionicama
type rasponNasipa struct {
	od, do  float64
	dionica string
	dio     int
	naziv   string
}

func (iz IzvoriRegistara) novaProvjera(ctx context.Context, tol TolerancijeJa) (*provjeraDionica, error) {
	p := &provjeraDionica{ctx: ctx, iz: iz, tol: tol, tokovi: map[string]tokVode{}, objekti: map[string]models.Structure{},
		letve: map[string]models.Station{}, nasipi: map[string]crtaNasipa{}, rasponi: map[string]*rasponNasipa{},
		vidjeneLetve: map[string]bool{}, neprovjereno: map[string]*NeprovjerenoJa{}}
	objekti, err := iz.Objekti.List(ctx, "", 0, "", "")
	if err != nil {
		return nil, err
	}
	for _, o := range objekti {
		p.objekti[o.ID.String()] = o
	}
	letve, err := iz.Letve.ListStations(ctx, "", "", "", false)
	for _, st := range letve {
		p.letve[st.ID.String()] = st
	}
	return p, err
}

// nalaz dodaje neslaganje; razlika se zaokružuje na metar
func (p *provjeraDionica) nalaz(vrsta string, d models.Section, dio int, naziv string, razlikaM float64, opis string, a ...any) {
	p.nalazi = append(p.nalazi, NalazDioniceJa{Kind: vrsta, Section: d.Code, Part: dio, Name: naziv,
		Detail: fmt.Sprintf(opis, a...), DiffM: int(math.Round(razlikaM))})
}

// nijeProvjereno bilježi razlog i prvih nekoliko primjera
func (p *provjeraDionica) nijeProvjereno(razlog, primjer string) {
	n := p.neprovjereno[razlog]
	if n == nil {
		n = &NeprovjerenoJa{Reason: razlog, Examples: []string{}}
		p.neprovjereno[razlog] = n
	}
	n.Count++
	if len(n.Examples) < primjeraNeprovjerena && !slices.Contains(n.Examples, primjer) {
		n.Examples = append(n.Examples, primjer)
	}
}

// tok je tok vode, pročitan jednom; kvar registra voda pamti se i javlja
// na kraju, a voda bez crte je tok bez crte
func (p *provjeraDionica) tok(kod string) tokVode {
	t, err := p.iz.tokPoddionice(p.ctx, kod, p.tokovi)
	if err != nil && p.greska == nil {
		p.greska = err
	}
	return t
}

// nasip je crta nasipa po ID-u objekta, pročitana jednom, ili razlog
// zašto je nema
func (p *provjeraDionica) nasip(id string) (crtaNasipa, string) {
	if id == "" {
		return crtaNasipa{}, "nasip nije vezan na registar objekata"
	}
	n, ok := p.nasipi[id]
	if !ok {
		o, uRegistru := p.objekti[id]
		if !uRegistru {
			return crtaNasipa{}, "nasipa nema u registru objekata"
		}
		n = citajNasip(o.Geometry)
		p.nasipi[id] = n
	}
	if n.linija == nil {
		return n, "nasip nije ucrtan na karti"
	}
	return n, ""
}

// provjeri prolazi sve dionice: redoslijed po km, nasipi, objekti, letve
func (p *provjeraDionica) provjeri(dionice []models.Section) {
	p.rupeIPreklopi(dionice)
	p.preklopiNasipa(dionice)
	for _, d := range dionice {
		p.prov.Sections++
		for _, dio := range d.Parts {
			p.prov.Parts++
			p.provjeriPoddionicu(d, dio)
		}
	}
	p.duljineNasipa()
}

// provjeriPoddionicu: nasipi, objekti i letve jedne poddionice
func (p *provjeraDionica) provjeriPoddionicu(d models.Section, dio models.SectionPart) {
	for _, pe := range dio.Embankments {
		p.nasipPoddionice(d, dio, pe)
	}
	for _, po := range dio.Objects {
		p.objektPoddionice(d, dio, po)
	}
	for _, id := range dio.StationIDs {
		p.letvaPoddionice(d, dio, id)
	}
}

// imePoddionice je dionica i redni broj poddionice
func imePoddionice(d models.Section, dio int) string { return fmt.Sprintf("%s/%d", d.Code, dio) }

// km piše km kao stacionažu
func km(v float64) string { return models.FormatStationing(v) }

// odsjecak je raspon km jedne poddionice ili nasipa uz jednu obalu
type odsjecak struct {
	d      models.Section
	dio    int
	naziv  string
	lo, hi float64
}

// kljucObale je voda, vrsta stacionaže i obala
func kljucObale(voda, vrsta, obala string) string {
	return voda + " " + cmp.Or(strings.ToLower(vrsta), "rkm") + ", obala " + obala
}

// obale su obale poddionice: LD je uz obje
func obale(b string) []string {
	switch b = strings.ToUpper(strings.TrimSpace(b)); b {
	case "LD", "DL":
		return []string{"L", "D"}
	case "":
		return []string{"?"}
	}
	return []string{b}
}

// raspon su km od i do, manji prvi
func raspon(a, b float64) (float64, float64) { return math.Min(a, b), math.Max(a, b) }

// rupeIPreklopi (a): susjedne poddionice uz istu vodu i obalu
func (p *provjeraDionica) rupeIPreklopi(dionice []models.Section) {
	skupine := map[string][]odsjecak{}
	for _, d := range dionice {
		for _, dio := range d.Parts {
			if dio.WatercourseCode == "" || dio.KmFrom == nil || dio.KmTo == nil {
				p.nijeProvjereno("poddionica bez vode ili km od–do", imePoddionice(d, dio.Seq))
				continue
			}
			lo, hi := raspon(*dio.KmFrom, *dio.KmTo)
			for _, ob := range obale(dio.Bank) {
				k := kljucObale(dio.WatercourseCode, dio.StationingKind, ob)
				skupine[k] = append(skupine[k], odsjecak{d: d, dio: dio.Seq, naziv: imePoddionice(d, dio.Seq), lo: lo, hi: hi})
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(skupine)) {
		p.slijed(k, skupine[k], nalazRupa, nalazPreklop)
	}
}

// preklopiNasipa (a): nasipi uz istu vodu i obalu ne smiju pokrivati iste
// km; rupe među nasipima su obične (visoka obala), pa se ne javljaju
func (p *provjeraDionica) preklopiNasipa(dionice []models.Section) {
	skupine := map[string][]odsjecak{}
	for _, d := range dionice {
		for _, dio := range d.Parts {
			for _, pe := range dio.Embankments {
				if pe.WaterFrom == nil || pe.WaterTo == nil || dio.WatercourseCode == "" {
					continue // javlja nasipPoddionice
				}
				lo, hi := raspon(*pe.WaterFrom, *pe.WaterTo)
				for _, ob := range obale(dio.Bank) {
					k := kljucObale(dio.WatercourseCode, cmp.Or(pe.WaterKind, dio.StationingKind), ob)
					skupine[k] = append(skupine[k], odsjecak{d: d, dio: dio.Seq, naziv: pe.Name, lo: lo, hi: hi})
				}
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(skupine)) {
		p.slijed(k, skupine[k], "", nalazNasipiPreklop)
	}
}

// slijed redom km traži rupe i preklapanja; prazna vrsta se ne javlja
func (p *provjeraDionica) slijed(kljuc string, o []odsjecak, rupa, preklop string) {
	slices.SortStableFunc(o, func(a, b odsjecak) int { return cmp.Compare(a.lo, b.lo) })
	prethodni := o[0]
	for _, sljedeci := range o[1:] {
		razmakM := (sljedeci.lo - prethodni.hi) * 1000
		switch {
		case rupa != "" && razmakM > float64(p.tol.Gap):
			p.nalaz(rupa, sljedeci.d, sljedeci.dio, prethodni.naziv, razmakM, "%s: između %s (do km %s) i %s (od km %s) nije upisano %.0f m",
				kljuc, prethodni.naziv, km(prethodni.hi), sljedeci.naziv, km(sljedeci.lo), razmakM)
		case -razmakM > float64(p.tol.Gap):
			zajednoM := (math.Min(prethodni.hi, sljedeci.hi) - sljedeci.lo) * 1000
			p.nalaz(preklop, sljedeci.d, sljedeci.dio, prethodni.naziv, zajednoM, "%s: %s (km %s–%s) i %s (km %s–%s) preklapaju se %.0f m",
				kljuc, prethodni.naziv, km(prethodni.lo), km(prethodni.hi), sljedeci.naziv, km(sljedeci.lo), km(sljedeci.hi), zajednoM)
		}
		if sljedeci.hi > prethodni.hi {
			prethodni = sljedeci
		}
	}
}
