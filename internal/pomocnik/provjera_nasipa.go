package pomocnik

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"

	geom "gocop/internal/geometrija"
	"gocop/internal/hydro"
	"gocop/internal/models"
)

// rkm je kalibrirani km vode za točku i njezina udaljenost od crte vode u
// metrima; false izvan km ucrtanih na vodi
func (t tokVode) rkm(x [2]float64) (float64, float64, bool) {
	if !t.imaCrtu {
		return 0, 0, false
	}
	p, err := geom.Projektiraj(t.linija, x)
	if err != nil || !t.valjano {
		return 0, p.UdaljenostKM * 1000, false
	}
	r, ok := t.k.RKM(p.UzduzKM)
	return r, p.UdaljenostKM * 1000, ok
}

// nasipPoddionice: nasip unutar km poddionice (a), krajevi nasipa prema
// upisanim km uz vodu (b) i raspon km po nasipu za duljinu (c)
func (p *provjeraDionica) nasipPoddionice(d models.Section, dio models.SectionPart, pe models.PartEmbankment) {
	ime := imePoddionice(d, dio.Seq) + ", " + pe.Name
	if pe.WaterFrom == nil || pe.WaterTo == nil {
		p.nijeProvjereno("nasip bez km uz vodu", ime)
		return
	}
	p.prov.Embankments++
	p.nasipUnutarPoddionice(d, dio, pe)
	p.zapamtiRaspon(d, dio.Seq, pe)
	n, razlog := p.nasip(pe.StructureID)
	if razlog != "" {
		p.nijeProvjereno(razlog, ime)
		return
	}
	t := p.tok(dio.WatercourseCode)
	if !t.valjano {
		p.nijeProvjereno(t.razlog(), ime)
		return
	}
	a, b, razlog := n.krajevi(pe.EmbFrom, pe.EmbTo)
	if razlog != "" {
		p.nijeProvjereno(razlog, ime)
		return
	}
	p.krajeviNasipa(d, dio.Seq, pe, t, a, b)
}

// nasipUnutarPoddionice (a): km nasipa uz vodu izlaze iz km poddionice
func (p *provjeraDionica) nasipUnutarPoddionice(d models.Section, dio models.SectionPart, pe models.PartEmbankment) {
	if dio.KmFrom == nil || dio.KmTo == nil {
		return
	}
	plo, phi := raspon(*dio.KmFrom, *dio.KmTo)
	lo, hi := raspon(*pe.WaterFrom, *pe.WaterTo)
	izvanM := math.Max(plo-lo, hi-phi) * 1000
	if izvanM > float64(p.tol.Gap) {
		p.nalaz(nalazNasipIzvan, d, dio.Seq, pe.Name, izvanM, "nasip je upisan uz vodu od km %s do %s, a poddionica od km %s do %s",
			km(lo), km(hi), km(plo), km(phi))
	}
}

// krajeviNasipa (b): krajevi nasipa preneseni na crtu vode prema upisanim
// km uz vodu
func (p *provjeraDionica) krajeviNasipa(d models.Section, dio int, pe models.PartEmbankment, t tokVode, a, b [2]float64) {
	ra, _, oka := t.rkm(a)
	rb, _, okb := t.rkm(b)
	if !oka || !okb {
		p.nijeProvjereno("kraj nasipa pada izvan km ucrtanih na vodi", imePoddionice(d, dio)+", "+pe.Name)
		return
	}
	nlo, nhi := raspon(ra, rb)
	ulo, uhi := raspon(*pe.WaterFrom, *pe.WaterTo)
	razlikaM := math.Max(math.Abs(nlo-ulo), math.Abs(nhi-uhi)) * 1000
	if razlikaM > float64(p.tol.End) {
		p.nalaz(nalazKrajNasipa, d, dio, pe.Name, razlikaM, "krajevi nasipa na karti padaju uz vodu na km %s–%s, a upisano je km %s–%s",
			km(nlo), km(nhi), km(ulo), km(uhi))
	}
}

// zapamtiRaspon pamti najmanji i najveći km po nasipu iz svih dionica
func (p *provjeraDionica) zapamtiRaspon(d models.Section, dio int, pe models.PartEmbankment) {
	if pe.StructureID == "" || pe.EmbFrom == nil || pe.EmbTo == nil {
		return
	}
	lo, hi := raspon(*pe.EmbFrom, *pe.EmbTo)
	r := p.rasponi[pe.StructureID]
	if r == nil {
		p.rasponi[pe.StructureID] = &rasponNasipa{od: lo, do: hi, dionica: d.Code, dio: dio, naziv: pe.Name}
		return
	}
	r.od, r.do = math.Min(r.od, lo), math.Max(r.do, hi)
}

// duljineNasipa (c): upisani km po nasipu ne smiju biti dulji od crte
func (p *provjeraDionica) duljineNasipa() {
	for _, id := range slices.Sorted(maps.Keys(p.rasponi)) {
		r := p.rasponi[id]
		n, razlog := p.nasip(id)
		if razlog != "" {
			continue // već javljeno uz nasip
		}
		visakM := (r.do - r.od - n.duljina) * 1000
		if visakM > float64(p.tol.End) {
			p.nalaz(nalazDuljinaNasipa, models.Section{Code: r.dionica}, r.dio, r.naziv, visakM,
				"po nasipu je upisano km %s–%s (%.2f km), a na karti je nasip dug %.2f km", km(r.od), km(r.do), r.do-r.od, n.duljina)
		}
	}
}

// objektPoddionice (d): objekt daleko od crte vode i nasipa poddionice, i
// njegov km prema upisanom
func (p *provjeraDionica) objektPoddionice(d models.Section, dio models.SectionPart, po models.PartObject) {
	ime := imePoddionice(d, dio.Seq) + ", " + po.Name
	o, ok := p.objekti[po.StructureID]
	if !ok {
		p.nijeProvjereno("objekt nije vezan na registar objekata", ime)
		return
	}
	tocka, ok := tockaObjekta(o)
	if !ok {
		p.nijeProvjereno("objekt nije ucrtan na karti", ime)
		return
	}
	p.prov.Structures++
	t := p.tok(cmp.Or(po.WatercourseCode, dio.WatercourseCode))
	if odM := p.odCrta(tocka, t, dio); math.IsInf(odM, 1) {
		p.nijeProvjereno("uz objekt nema ucrtane vode ni nasipa", ime)
	} else if odM > float64(p.tol.OffLine) {
		p.nalaz(nalazObjektDaleko, d, dio.Seq, po.Name, odM, "objekt je %.0f m od crte vode i nasipa poddionice", odM)
	}
	if po.Stationing != nil {
		p.kmObjekta(d, dio, po, tocka, t)
	}
}

// tockaObjekta je prva točka objekta na karti, a bez nje koordinate
func tockaObjekta(o models.Structure) ([2]float64, bool) {
	oblici, err := citajOblike([]byte(o.Geometry))
	if err != nil {
		oblici = nil // pokvarena geometrija: vrijede koordinate
	}
	for _, ob := range oblici {
		if ob.vrsta == "Point" && !ob.jeKm() {
			return ob.tocka, true
		}
	}
	if o.Latitude != nil && o.Longitude != nil {
		return [2]float64{*o.Longitude, *o.Latitude}, true
	}
	return [2]float64{}, false
}

// odCrta je udaljenost točke od crte vode i nasipa poddionice u metrima;
// beskonačno kad crta nema
func (p *provjeraDionica) odCrta(x [2]float64, t tokVode, dio models.SectionPart) float64 {
	najbliza := math.Inf(1)
	if _, odM, _ := t.rkm(x); t.imaCrtu {
		najbliza = odM
	}
	for _, pe := range dio.Embankments {
		if n, razlog := p.nasip(pe.StructureID); razlog == "" {
			najbliza = math.Min(najbliza, n.udaljenostM(x))
		}
	}
	return najbliza
}

// kmObjekta (d): km objekta s karte prema upisanom; po nasipu kad je
// stacioniran po nasipu, inače uz vodu
func (p *provjeraDionica) kmObjekta(d models.Section, dio models.SectionPart, po models.PartObject, x [2]float64, t tokVode) {
	ime := imePoddionice(d, dio.Seq) + ", " + po.Name
	var naKarti float64
	var ok bool
	if po.OnEmbankment != "" {
		naKarti, ok = p.kmPoNasipu(dio, po.OnEmbankment, x)
	} else {
		naKarti, _, ok = t.rkm(x)
	}
	if !ok {
		p.nijeProvjereno("km objekta se ne da izmjeriti na karti (nema ucrtanih km)", ime)
		return
	}
	if razlikaM := math.Abs(naKarti-*po.Stationing) * 1000; razlikaM > float64(p.tol.OffLine) {
		p.nalaz(nalazObjektKm, d, dio.Seq, po.Name, razlikaM, "objekt je na karti na km %s, a upisan je na km %s", km(naKarti), km(*po.Stationing))
	}
}

// kmPoNasipu je km po nasipu poddionice tog naziva za točku
func (p *provjeraDionica) kmPoNasipu(dio models.SectionPart, naziv string, x [2]float64) (float64, bool) {
	for _, pe := range dio.Embankments {
		if strings.EqualFold(strings.TrimSpace(pe.Name), strings.TrimSpace(naziv)) {
			n, _ := p.nasip(pe.StructureID)
			return n.km(x)
		}
	}
	return 0, false
}

// letvaPoddionice (d): letva daleko od crte vode i njezin rkm prema
// upisanoj stacionaži; letva više poddionica provjerava se jednom
func (p *provjeraDionica) letvaPoddionice(d models.Section, dio models.SectionPart, id string) {
	st, ok := p.letve[id]
	if !ok || p.provjerenaLetva(id) {
		return
	}
	if st.Latitude == nil || st.Longitude == nil {
		p.nijeProvjereno("letva nema koordinate", st.Name)
		return
	}
	p.prov.Stations++
	t := p.tok(cmp.Or(st.WatercourseCode, dio.WatercourseCode))
	naKarti, odM, naKm := t.rkm([2]float64{*st.Longitude, *st.Latitude})
	if !t.imaCrtu {
		p.nijeProvjereno(t.razlog(), st.Name)
		return
	}
	if odM > float64(p.tol.OffLine) {
		p.nalaz(nalazLetvaDaleko, d, dio.Seq, st.Name, odM, "letva je %.0f m od crte vode", odM)
	}
	p.kmLetve(d, dio.Seq, st, naKarti, naKm)
}

// provjerenaLetva: letva je već provjerena uz drugu poddionicu
func (p *provjeraDionica) provjerenaLetva(id string) bool {
	if p.vidjeneLetve[id] {
		return true
	}
	p.vidjeneLetve[id] = true
	return false
}

// kmLetve (d): rkm letve na karti prema upisanoj stacionaži
func (p *provjeraDionica) kmLetve(d models.Section, dio int, st models.Station, naKarti float64, naKm bool) {
	upisano, ok := hydro.RijecniKm(st.Stationing)
	switch {
	case !ok:
		p.nijeProvjereno("letva nema stacionažu u rkm", st.Name)
	case !naKm:
		p.nijeProvjereno("letva je izvan km ucrtanih na vodi", st.Name)
	default:
		if razlikaM := math.Abs(naKarti-upisano) * 1000; razlikaM > float64(p.tol.OffLine) {
			p.nalaz(nalazLetvaKm, d, dio, st.Name, razlikaM, "letva je na karti na rkm %s, a upisana je na rkm %s", km(naKarti), km(upisano))
		}
	}
}
