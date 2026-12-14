package pomocnik

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/hydro"
	"gocop/internal/models"
)

// Km letava (Odluke (11. 12. 2026.)): km na karti dolazi iz rkm točaka na
// crti vode. Kad su sve letve jedne vode pomaknute za isto, vjerojatno su
// krive rkm točke, a ne letve, pa se javlja jedan nalaz za vodu, a letva
// samo kad odstupa od ostalih.

// kmLetve je rkm letve na karti i upisani rkm
type kmLetve struct {
	d                models.Section
	dio              int
	ime, vrsta       string // vrsta je rkm, pkm, bkm ili kkm
	naKarti, upisano float64
}

// letvaPoddionice (d): letva daleko od crte vode i njezin rkm za
// usporedbu po vodi; letva više poddionica provjerava se jednom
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
	voda := cmp.Or(st.WatercourseCode, dio.WatercourseCode)
	t := p.tok(voda)
	naKarti, odM, naKm := t.rkm([2]float64{*st.Longitude, *st.Latitude})
	if !t.imaCrtu {
		p.nijeProvjereno(t.razlog(), st.Name)
		return
	}
	if odM > float64(p.tol.Station) {
		p.nalaz(nalazLetvaDaleko, d, dio.Seq, st.Name, odM, "letva je %.0f m od crte vode", odM)
	}
	upisano, razlog := kmLetveUzVodu(st.Stationing, t)
	switch {
	case razlog != "":
		p.nijeProvjereno(razlog, st.Name)
	case !naKm:
		p.nijeProvjereno("letva je izvan km ucrtanih na vodi", st.Name)
	default:
		p.kmLetava[voda] = append(p.kmLetava[voda], kmLetve{d: d, dio: dio.Seq, ime: st.Name, vrsta: t.vrstaKm, naKarti: naKarti, upisano: upisano})
	}
}

// kmLetveUzVodu je upisani km letve uz vodu, ili razlog zašto se ne da
// usporediti s km na crti vode: nema stacionaže, stacionaža nije km uz
// vodu, druga vrsta km (pkm na rijeci) ili na vodi nema ucrtanih km. rkm
// vrijedi na svakoj vodi, a pkm, bkm i kkm samo na vodi te vrste.
func kmLetveUzVodu(stacionaza string, t tokVode) (float64, string) {
	km, vrsta, ok := hydro.KmUzVodu(stacionaza)
	switch {
	case strings.TrimSpace(stacionaza) == "":
		return 0, "letva nema stacionažu"
	case !ok:
		return 0, "stacionaža letve nije km uz vodu (rkm, pkm, bkm ili kkm)"
	case vrsta != hydro.StationingRiver && vrsta != t.vrstaKm:
		return 0, fmt.Sprintf("letva je na %s, a km na vodi su %s", vrsta, t.vrstaKm)
	case !t.valjano:
		return 0, t.razlog()
	}
	return km, ""
}

// provjerenaLetva: letva je već provjerena uz drugu poddionicu
func (p *provjeraDionica) provjerenaLetva(id string) bool {
	if p.vidjeneLetve[id] {
		return true
	}
	p.vidjeneLetve[id] = true
	return false
}

// najmanjeLetavaZaPomak: pomak vode računa se tek od toliko letava
const najmanjeLetavaZaPomak = 3

// pomakVode je medijan i raspon razlike karta − upis (km) svih letava
// jedne vode u registru, ne samo u opsegu provjere
type pomakVode struct {
	medijan, od, do float64
	letava          int
}

// usporediKmLetava (d): uz barem tri letve na vodi velik medijan razlike
// karta − upis je jedan nalaz za vodu, a letva se javlja kad i njezina
// razlika i razlika bez medijana prelaze station_km_m; bez medijana
// letva se javlja po svojoj razlici
func (p *provjeraDionica) usporediKmLetava() {
	tol := float64(p.tol.StationKm)
	for _, voda := range slices.Sorted(maps.Keys(p.kmLetava)) {
		ime := cmp.Or(p.tok(voda).ime, voda)
		pv, imaPomak := p.pomakVode(voda)
		if imaPomak && math.Abs(pv.medijan)*1000 > tol {
			p.nalazi = append(p.nalazi, NalazDioniceJa{Kind: nalazKalibracija, Name: ime, DiffM: int(math.Round(math.Abs(pv.medijan) * 1000)),
				Detail: fmt.Sprintf("karta stavlja letve vode %s za medijan %s (%d letava, razlike karta − upis od %s do %s km); "+
					"vjerojatno kalibracija rkm točaka na crti vode, ne greška letava. Km na karti dolazi iz rkm točaka na crti.",
					ime, smjerPomaka(pv.medijan), pv.letava, kmZarezom(pv.od), kmZarezom(pv.do))})
		}
		for _, l := range p.kmLetava[voda] {
			p.kmJedneLetve(l, pv, imaPomak, tol)
		}
	}
}

// kmJedneLetve javlja letvu čija razlika prelazi toleranciju, uz pomak
// vode i bez njega
func (p *provjeraDionica) kmJedneLetve(l kmLetve, pv pomakVode, imaPomak bool, tol float64) {
	razlikaM := math.Abs(l.naKarti-l.upisano) * 1000
	if razlikaM <= tol {
		return
	}
	opis := fmt.Sprintf("letva je na karti na %s %s, a upisana je na %s %s (razlika %.0f m)", l.vrsta, km(l.naKarti), l.vrsta,
		km(l.upisano), razlikaM)
	if imaPomak {
		ostatakM := math.Abs(l.naKarti-l.upisano-pv.medijan) * 1000
		if ostatakM <= tol {
			return
		}
		razlikaM = ostatakM
		opis += fmt.Sprintf("; letve te vode imaju medijan %s, a ova od njega odstupa %.0f m", smjerPomaka(pv.medijan), ostatakM)
	}
	p.nalaz(nalazLetvaKm, l.d, l.dio, l.ime, razlikaM, "%s. Km na karti dolazi iz km točaka na crti vode.", opis)
}

// pomakVode računa medijan i raspon za sve letve vode u registru koje
// nisu od crte dalje od station_m; false kad ih je manje od tri
func (p *provjeraDionica) pomakVode(voda string) (pomakVode, bool) {
	t := p.tok(voda)
	var r []float64
	for _, st := range p.letve {
		if st.WatercourseCode != voda || st.Latitude == nil || st.Longitude == nil {
			continue
		}
		upisano, razlog := kmLetveUzVodu(st.Stationing, t)
		naKarti, odM, naKm := t.rkm([2]float64{*st.Longitude, *st.Latitude})
		if razlog == "" && naKm && odM <= float64(p.tol.Station) {
			r = append(r, naKarti-upisano)
		}
	}
	if len(r) < najmanjeLetavaZaPomak {
		return pomakVode{}, false
	}
	slices.Sort(r)
	return pomakVode{medijan: medijan(r), od: r[0], do: r[len(r)-1], letava: len(r)}, true
}

// medijan poredanih brojeva
func medijan(r []float64) float64 {
	n := len(r)
	if n%2 == 1 {
		return r[n/2]
	}
	return (r[n/2-1] + r[n/2]) / 2
}

// smjerPomaka je pomak karte prema upisu riječima, npr. „1,2 km nizvodnije”
func smjerPomaka(pomak float64) string {
	if pomak < 0 {
		return kmZarezom(-pomak) + " km nizvodnije"
	}
	return kmZarezom(pomak) + " km uzvodnije"
}

// kmZarezom je km s jednom decimalom i decimalnim zarezom
func kmZarezom(v float64) string {
	t := strconv.FormatFloat(v, 'f', 1, 64)
	if t == "-0.0" {
		t = "0.0" // npr. -0,03 km
	}
	return strings.Replace(t, ".", ",", 1)
}
