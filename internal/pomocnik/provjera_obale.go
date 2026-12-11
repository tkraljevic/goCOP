package pomocnik

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"gocop/internal/models"
)

// Obala nasipa i sporedni nasipi (nalaz PROVJERE na #982, Odluke
// (11. 12. 2026.)): u poddionici uz obje obale nasip stoji samo uz jednu,
// a sekundarni, obuhvatni nasip i obaloutvrda smiju se preklapati s
// glavnim nasipom.

// Razlozi koji idu u unchecked
const (
	razlogObaleNasipa   = "obala nasipa nije poznata (poddionica nije uz jednu obalu, a u nazivu nema l.o. ni d.o.)"
	razlogSporednogPara = "glavni i sekundarni/obuhvatni nasip smiju se preklapati"
)

// Obala u nazivu nasipa: „l.o.”, „lijeva obala”, „Lijevi savski nasip”,
// „lijevoobalni” i isto za desnu. Iza „lijev…” mora (uz najviše jednu
// riječ) doći nasip ili obala, da naselja kao Lijevi Dubrovčak ili Desno
// Trebarjevo ne daju obalu.
var (
	lijevaObala = regexp.MustCompile(`(?i)(^|[^\p{L}])(l\.\s*o\.|lijevo\s*obal|lijev\p{L}*\s+(\p{L}+\s+)?(nasip|obal))`)
	desnaObala  = regexp.MustCompile(`(?i)(^|[^\p{L}])(d\.\s*o\.|desno\s*obal|desn\p{L}*\s+(\p{L}+\s+)?(nasip|obal))`)
)

// sporedniNasipi su dijelovi naziva po kojima se prepozna nasip koji se
// smije preklapati s glavnim; registar objekata nema vrstu nasipa
var sporedniNasipi = []string{"sekundar", "obuhvat", "obaloutvrd"}

// obalaIzNaziva je L ili D kad naziv jasno kaže obalu, inače prazno
func obalaIzNaziva(imena ...string) string {
	for _, ime := range imena {
		l, d := lijevaObala.MatchString(ime), desnaObala.MatchString(ime)
		switch {
		case l && !d:
			return "L"
		case d && !l:
			return "D"
		}
	}
	return ""
}

// imenaNasipa su naziv iz dionice i naziv u registru objekata
func (p *provjeraDionica) imenaNasipa(pe models.PartEmbankment) []string {
	imena := []string{pe.Name}
	if o, ok := p.objekti[pe.StructureID]; ok {
		imena = append(imena, o.Name)
	}
	return imena
}

// obalaNasipa je obala iz naziva, a bez nje obala poddionice kad je uz
// jednu obalu; false kad se ne zna
func (p *provjeraDionica) obalaNasipa(dio models.SectionPart, pe models.PartEmbankment) (string, bool) {
	if ob := obalaIzNaziva(p.imenaNasipa(pe)...); ob != "" {
		return ob, true
	}
	switch ob := obalaPoddionice(dio.Bank); ob {
	case "L", "D":
		return ob, true
	}
	return "", false
}

// sporedniNasip: sekundarni, obuhvatni nasip ili obaloutvrda
func (p *provjeraDionica) sporedniNasip(pe models.PartEmbankment) bool {
	for _, ime := range p.imenaNasipa(pe) {
		ime = strings.ToLower(ime)
		if slices.ContainsFunc(sporedniNasipi, func(s string) bool { return strings.Contains(ime, s) }) {
			return true
		}
	}
	return false
}

// preklopiNasipa (a): glavni nasipi uz istu vodu i obalu ne smiju
// pokrivati iste km; rupe među nasipima su obične (visoka obala), pa se ne
// javljaju, a preklapanja sa sporednim nasipom samo se broje
func (p *provjeraDionica) preklopiNasipa(dionice []models.Section) {
	skupine := map[string]*skupinaObale{}
	for _, d := range dionice {
		for _, dio := range d.Parts {
			for _, pe := range dio.Embankments {
				if pe.WaterFrom == nil || pe.WaterTo == nil || dio.WatercourseCode == "" {
					continue // javlja nasipPoddionice
				}
				ob, poznata := p.obalaNasipa(dio, pe)
				if !poznata {
					p.nijeProvjereno(razlogObaleNasipa, imePoddionice(d, dio.Seq)+", "+pe.Name)
					continue
				}
				lo, hi := raspon(*pe.WaterFrom, *pe.WaterTo)
				dodajUSkupinu(skupine, dio.WatercourseCode, cmp.Or(pe.WaterKind, dio.StationingKind), ob,
					odsjecak{d: d, dio: dio.Seq, naziv: pe.Name, lo: lo, hi: hi, obala: ob, sporedni: p.sporedniNasip(pe)})
			}
		}
	}
	for _, k := range slices.Sorted(maps.Keys(skupine)) {
		s := skupine[k]
		glavni := slices.DeleteFunc(slices.Clone(s.o), func(o odsjecak) bool { return o.sporedni })
		p.slijed(s, glavni, "", nalazNasipiPreklop)
		p.paroviSporednih(s.o)
	}
}

// paroviSporednih broji parove u kojima je barem jedan nasip sporedni i
// koji se preklapaju više od tolerancije
func (p *provjeraDionica) paroviSporednih(o []odsjecak) {
	for i, a := range o {
		for _, b := range o[i+1:] {
			if !a.sporedni && !b.sporedni {
				continue
			}
			if zajednoM := (math.Min(a.hi, b.hi) - math.Max(a.lo, b.lo)) * 1000; zajednoM > float64(p.tol.Gap) {
				p.nijeProvjereno(razlogSporednogPara, a.naziv+" i "+b.naziv)
			}
		}
	}
}
