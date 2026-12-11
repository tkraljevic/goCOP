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
	ime              string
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
	upisano, ok := hydro.RijecniKm(st.Stationing)
	switch {
	case !ok:
		p.nijeProvjereno("letva nema stacionažu u rkm", st.Name)
	case !naKm:
		p.nijeProvjereno("letva je izvan km ucrtanih na vodi", st.Name)
	default:
		p.kmLetava[voda] = append(p.kmLetava[voda], kmLetve{d: d, dio: dio.Seq, ime: st.Name, naKarti: naKarti, upisano: upisano})
	}
}

// provjerenaLetva: letva je već provjerena uz drugu poddionicu
func (p *provjeraDionica) provjerenaLetva(id string) bool {
	if p.vidjeneLetve[id] {
		return true
	}
	p.vidjeneLetve[id] = true
	return false
}

// usporediKmLetava: po vodi medijan razlike karta − upis; velik medijan je
// jedan nalaz za vodu, a letva se javlja kad bez medijana odstupa više od
// station_km_m
func (p *provjeraDionica) usporediKmLetava() {
	tol := float64(p.tol.StationKm)
	for _, voda := range slices.Sorted(maps.Keys(p.kmLetava)) {
		letve := p.kmLetava[voda]
		pomak := medijanPomaka(letve)
		if pomakM := math.Abs(pomak) * 1000; pomakM > tol {
			smjer := "uzvodnije"
			if pomak < 0 {
				smjer = "nizvodnije"
			}
			p.nalazi = append(p.nalazi, NalazDioniceJa{Kind: nalazKalibracija, Name: voda, DiffM: int(math.Round(pomakM)),
				Detail: fmt.Sprintf("karta stavlja letve vode %s prosječno %s km %s nego što su upisane (medijan %d letava); "+
					"vjerojatno kalibracija rkm točaka na crti vode, ne greška letava. Km na karti dolazi iz rkm točaka na crti.",
					voda, kmZarezom(math.Abs(pomak)), smjer, len(letve))})
		}
		for _, l := range letve {
			if ostatakM := math.Abs(l.naKarti-l.upisano-pomak) * 1000; ostatakM > tol {
				p.nalaz(nalazLetvaKm, l.d, l.dio, l.ime, ostatakM, "letva je na karti na rkm %s, a upisana je na rkm %s; letve te vode "+
					"pomaknute su prosječno %.0f m, a ova odstupa od njih %.0f m. Km na karti dolazi iz rkm točaka na crti vode.",
					km(l.naKarti), km(l.upisano), pomak*1000, ostatakM)
			}
		}
	}
}

// medijanPomaka je medijan razlike karta − upis u km
func medijanPomaka(letve []kmLetve) float64 {
	r := make([]float64, len(letve))
	for i, l := range letve {
		r[i] = l.naKarti - l.upisano
	}
	slices.Sort(r)
	n := len(r)
	if n%2 == 1 {
		return r[n/2]
	}
	return (r[n/2-1] + r[n/2]) / 2
}

// kmZarezom je km s jednom decimalom i decimalnim zarezom
func kmZarezom(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1)
}
