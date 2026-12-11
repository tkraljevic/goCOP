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
	javljeno     map[string]bool
	kmLetava     map[string][]kmLetve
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
		vidjeneLetve: map[string]bool{}, javljeno: map[string]bool{}, kmLetava: map[string][]kmLetve{}, neprovjereno: map[string]*NeprovjerenoJa{}}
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
	p.usporediKmLetava()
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

// odsjecak je raspon km jedne poddionice ili nasipa uz jednu obalu;
// obala je kako je upisana (L, D, LD), a sporedni je nasip koji se smije
// preklapati s glavnim
type odsjecak struct {
	d        models.Section
	dio      int
	naziv    string
	lo, hi   float64
	obala    string
	sporedni bool
}

// skupinaObale su odsječci uz istu vodu, vrstu km i obalu
type skupinaObale struct {
	voda, obala string
	o           []odsjecak
}

// dodajUSkupinu stavlja odsječak u skupinu svoje vode, vrste km i obale
func dodajUSkupinu(skupine map[string]*skupinaObale, voda, vrsta, obala string, o odsjecak) {
	v := voda + " " + cmp.Or(strings.ToLower(vrsta), "rkm")
	k := v + ", obala " + obala
	s := skupine[k]
	if s == nil {
		s = &skupinaObale{voda: v, obala: obala}
		skupine[k] = s
	}
	s.o = append(s.o, o)
}

// obalaPoddionice je obala kako je upisana: L, D, LD ili prazno kad se ne zna
func obalaPoddionice(b string) string {
	if b = strings.ToUpper(strings.TrimSpace(b)); b == "DL" {
		return "LD"
	}
	return b
}

// obale su obale poddionice: LD je uz obje
func obale(b string) []string {
	switch b = obalaPoddionice(b); b {
	case "LD":
		return []string{"L", "D"}
	case "":
		return []string{"?"}
	}
	return []string{b}
}

// raspon su km od i do, manji prvi
func raspon(a, b float64) (float64, float64) { return math.Min(a, b), math.Max(a, b) }

// rupeIPreklopi (a): susjedne poddionice uz istu vodu i obalu; poddionica
// uz obje obale je u obje skupine, a isti par se javlja jednom
func (p *provjeraDionica) rupeIPreklopi(dionice []models.Section) {
	skupine := map[string]*skupinaObale{}
	for _, d := range dionice {
		for _, dio := range d.Parts {
			if dio.WatercourseCode == "" || dio.KmFrom == nil || dio.KmTo == nil {
				p.nijeProvjereno("poddionica bez vode ili km od–do", imePoddionice(d, dio.Seq))
				continue
			}
			lo, hi := raspon(*dio.KmFrom, *dio.KmTo)
			o := odsjecak{d: d, dio: dio.Seq, naziv: imePoddionice(d, dio.Seq), lo: lo, hi: hi, obala: obalaPoddionice(dio.Bank)}
			for _, ob := range obale(dio.Bank) {
				dodajUSkupinu(skupine, dio.WatercourseCode, dio.StationingKind, ob, o)
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(skupine)) {
		p.slijed(skupine[k], skupine[k].o, nalazRupa, nalazPreklop)
	}
}

// slijed redom km traži rupe i preklapanja; prazna vrsta se ne javlja
func (p *provjeraDionica) slijed(s *skupinaObale, o []odsjecak, rupa, preklop string) {
	if len(o) < 2 {
		return
	}
	slices.SortStableFunc(o, func(a, b odsjecak) int { return cmp.Compare(a.lo, b.lo) })
	prethodni := o[0]
	for _, sljedeci := range o[1:] {
		razmakM := (sljedeci.lo - prethodni.hi) * 1000
		switch {
		case rupa != "" && razmakM > float64(p.tol.Gap):
			p.javiPar(rupa, s, prethodni, sljedeci, razmakM, "između %s (do km %s) i %s (od km %s) nije upisano %.0f m",
				prethodni.naziv, km(prethodni.hi), sljedeci.naziv, km(sljedeci.lo), razmakM)
		case -razmakM > float64(p.tol.Gap):
			zajednoM := (math.Min(prethodni.hi, sljedeci.hi) - sljedeci.lo) * 1000
			p.javiPar(preklop, s, prethodni, sljedeci, zajednoM, "%s (km %s–%s) i %s (km %s–%s) preklapaju se %.0f m",
				prethodni.naziv, km(prethodni.lo), km(prethodni.hi), sljedeci.naziv, km(sljedeci.lo), km(sljedeci.hi), zajednoM)
		}
		if sljedeci.hi > prethodni.hi {
			prethodni = sljedeci
		}
	}
}

// javiPar javlja rupu ili preklapanje para jednom, i kad je par uz obje
// obale; obala u opisu je obala obaju, a inače obala skupine
func (p *provjeraDionica) javiPar(vrsta string, s *skupinaObale, a, b odsjecak, razlikaM float64, opis string, arg ...any) {
	kljuc := fmt.Sprint(vrsta, "|", a.d.Code, a.dio, a.naziv, "|", b.d.Code, b.dio, b.naziv)
	if p.javljeno[kljuc] {
		return
	}
	p.javljeno[kljuc] = true
	obala := s.obala
	if a.obala == b.obala && a.obala != "" {
		obala = a.obala
	}
	p.nalaz(vrsta, b.d, b.dio, a.naziv, razlikaM, "%s, obala %s: "+opis, append([]any{s.voda, obala}, arg...)...)
}
