package web

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/hydro"
	"gocop/internal/models"
)

// Što se u tablici jutarnjih vodostaja bira: područje, letve i razdoblje.

// Vrijednosti polja u obrascu na stranici Letve.
const (
	tablicaMjerodavne = "mjerodavne"
	tablicaRijeke     = "rijeke"
	razdobljeGodina   = "godina"
	razdoblje30Dana   = "30"
)

// tokTablice je rijeka u tablici „Mura, Drava i Dunav” sa šiframa letava
// redom niz vodu.
type tokTablice struct {
	Voda  string
	Letve []string
}

// letveRijeka su letve tablice „Mura, Drava i Dunav”, i uzvodne i strane.
// Ista je za svako područje.
var letveRijeka = []tokTablice{
	{"Mura", []string{"gornja-radgona", "mursko-sredisce"}},
	{"Drava", []string{"botovo", "novo-virje", "terezino-polje", "vrbovka", "moslavina", "donji-miholjac", "belisce", "osijek"}},
	{"Dunav", []string{"bratislava", "komarno", "esztergom", "budapest", "dunafoldvar", "baja", "mohacs", "bezdan",
		"batina", "apatin", "tikves", "aljmas", "bogojevo", "dalj", "vukovar", "ilok"}},
}

// podrucjeJutra je odabrani sektor ili branjeno područje.
type podrucjeJutra struct {
	Sektor   string
	Podrucje int // 0 = cijeli sektor
	Naziv    string
	Oznaka   string // za ime datoteke: „sektor-b”, „bp-16”
}

// podrucjeIz čita polje obrasca: broj branjenog područja ili oznaku sektora.
// ok je netočno kad takvog nema u registru.
func podrucjeIz(polje string, sektori []models.Sector, podrucja []models.Area) (p podrucjeJutra, ok bool) {
	if id, err := strconv.Atoi(polje); err == nil {
		i := slices.IndexFunc(podrucja, func(a models.Area) bool { return a.ID == id })
		if i < 0 {
			return p, false
		}
		return podrucjeJutra{Sektor: podrucja[i].SectorID, Podrucje: id, Naziv: nazivPodrucja(id, podrucja), Oznaka: "bp-" + polje}, true
	}
	if !slices.ContainsFunc(sektori, func(s models.Sector) bool { return s.ID == polje }) {
		return p, false
	}
	return podrucjeJutra{Sektor: polje, Naziv: nazivSektora(polje, sektori), Oznaka: "sektor-" + strings.ToLower(polje)}, true
}

// razdobljeJutra su dani tablice, redom od prvog.
type razdobljeJutra struct {
	Dani   []time.Time
	Godina bool   // list za svaki mjesec i godišnji list
	Ukupno string // zadnji redak blokova godišnjeg lista: „Do danas” ili „Cijela godina”
	Naziv  string // naziv lista i podnaslov: „Prosinac 2026.”
	Oznaka string // za ime datoteke
}

var errRazdobljeJutra = errors.New("razdoblje nije odabrano")

// razdobljeIz čita polje obrasca: godina do danas, zadnjih 30 dana, cijela
// završena godina („2025”) ili mjesec („2026-12”). Dani poslije današnjeg ne
// ulaze.
func razdobljeIz(polje string, sada time.Time) (razdobljeJutra, error) {
	danas := naSat(sada.In(models.Zagreb), 0)
	switch polje {
	case razdobljeGodina:
		od := time.Date(danas.Year(), 1, 1, 0, 0, 0, 0, models.Zagreb)
		return razdobljeJutra{Dani: daniOdDo(od, danas), Godina: true, Ukupno: "Do danas",
			Naziv: danas.Format("2006."), Oznaka: danas.Format("2006")}, nil
	case razdoblje30Dana:
		return razdobljeJutra{Dani: daniOdDo(danas.AddDate(0, 0, -29), danas), Naziv: "Zadnjih 30 dana",
			Oznaka: "30-dana-do-" + danas.Format("2006-01-02")}, nil
	}
	if od, err := time.ParseInLocation("2006", polje, models.Zagreb); err == nil && od.Year() < danas.Year() {
		return razdobljeJutra{Dani: daniOdDo(od, od.AddDate(1, 0, -1)), Godina: true, Ukupno: "Cijela godina",
			Naziv: od.Format("2006."), Oznaka: polje}, nil
	}
	od, err := time.ParseInLocation("2006-01", polje, models.Zagreb)
	if err != nil || od.After(danas) {
		return razdobljeJutra{}, errRazdobljeJutra
	}
	do := od.AddDate(0, 1, -1)
	if do.After(danas) {
		do = danas
	}
	return razdobljeJutra{Dani: daniOdDo(od, do), Naziv: nazivMjeseca(od), Oznaka: polje}, nil
}

// daniOdDo su lokalne ponoći od od do do, uključivo.
func daniOdDo(od, do time.Time) []time.Time {
	var out []time.Time
	for d := od; !d.After(do); d = d.AddDate(0, 0, 1) {
		out = append(out, d)
	}
	return out
}

// nazivMjeseca je „Prosinac 2026.”
func nazivMjeseca(t time.Time) string {
	return velikoSlovo(mjeseciLeda[t.Month()-1]) + t.Format(" 2006.")
}

// letvaJutra je letva u tablici: pod kojom vodom stoji i, kod mjerodavnih,
// na kojim je dionicama odabranog područja.
type letvaJutra struct {
	Letva     models.Station
	Voda      string
	SifraVode string // prazno u tablici rijeka, gdje je Voda ime iz popisa
	Dionice   []string
}

// letveNaRijekama su letve tablice „Mura, Drava i Dunav” i šifre onih kojih
// nema u registru.
func letveNaRijekama(postaje []models.Station) (letve []letvaJutra, nema []string) {
	poSifri := make(map[string]models.Station, len(postaje))
	for _, st := range postaje {
		poSifri[st.Code] = st
	}
	for _, tok := range letveRijeka {
		for _, sifra := range tok.Letve {
			st, ima := poSifri[sifra]
			if !ima {
				nema = append(nema, sifra)
				continue
			}
			letve = append(letve, letvaJutra{Letva: st, Voda: tok.Voda})
		}
	}
	return letve, nema
}

// mjerodavneLetve su letve vezane uz zadane dionice, voda po voda i redom
// niz vodu.
func mjerodavneLetve(postaje []models.Station, dionice []models.Section, vode []models.Watercourse) []letvaJutra {
	trazene := make(map[string]bool, len(dionice))
	for _, d := range dionice {
		trazene[d.Code] = true
	}
	var out []letvaJutra
	for _, st := range postaje {
		var sifre []string
		for _, s := range st.SectionCodes {
			if trazene[s] {
				sifre = append(sifre, s)
			}
		}
		if len(sifre) > 0 {
			models.SloziSifreDionica(sifre)
			out = append(out, letvaJutra{Letva: st, Voda: st.Watercourse, SifraVode: st.WatercourseCode, Dionice: sifre})
		}
	}
	red := redNizVodu(vode)
	slices.SortStableFunc(out, func(a, b letvaJutra) int { return usporediNizVodu(a, b, red) })
	return out
}

// usporediNizVodu slaže letve po vodama (red), a na istoj vodi od uzvodne
// prema nizvodnoj. Voda koje nema u registru ide iza onih kojih ima, a letva
// bez km uz vodu na kraj svoje vode.
func usporediNizVodu(a, b letvaJutra, red map[string]int) int {
	mjesto := func(st models.Station) int {
		if r, ima := red[st.WatercourseCode]; ima {
			return r
		}
		return len(red)
	}
	km := func(st models.Station) float64 {
		if v, _, ima := hydro.KmUzVodu(st.Stationing); ima {
			return v
		}
		return -1
	}
	return cmp.Or(
		cmp.Compare(mjesto(a.Letva), mjesto(b.Letva)),
		cmp.Compare(a.Voda, b.Voda),
		cmp.Compare(km(b.Letva), km(a.Letva)))
}

// redNizVodu je mjesto svake vode u tablici: pritoke dolaze prije vode u koju
// se ulijevaju, pa Mura stoji ispred Drave, a Drava ispred Dunava. Vode za
// koje registar ne kaže kamo teku idu prve, redom iz registra.
func redNizVodu(vode []models.Watercourse) map[string]int {
	pritoke := map[string][]string{}
	for _, w := range vode {
		utok := sifraUtoka(w.FlowsInto, vode)
		pritoke[utok] = append(pritoke[utok], w.Code)
	}
	red := map[string]int{}
	vidjena := map[string]bool{}
	var obidi func(sifra string)
	obidi = func(sifra string) {
		if vidjena[sifra] {
			return
		}
		vidjena[sifra] = true
		for _, p := range pritoke[sifra] {
			obidi(p)
		}
		red[sifra] = len(red)
	}
	// prvo vode bez ijedne pritoke, pa one s pritokama; tek na kraju krug
	// koji je u registru upisan greškom
	for _, sliv := range []bool{false, true} {
		for _, sifra := range pritoke[""] {
			if (len(pritoke[sifra]) > 0) == sliv {
				obidi(sifra)
			}
		}
	}
	for _, w := range vode {
		obidi(w.Code)
	}
	return red
}

// sifraUtoka je šifra vode iz polja „Ulijeva se u”, u kojem stoji šifra ili
// ime. Prazno kad vode nema u registru ili ih istog imena ima više.
func sifraUtoka(utok string, vode []models.Watercourse) string {
	poImenu, koliko := "", 0
	for _, w := range vode {
		if w.Code == utok {
			return w.Code
		}
		if w.Name == utok {
			poImenu = w.Code
			koliko++
		}
	}
	if koliko != 1 {
		return ""
	}
	return poImenu
}

// OpcijaJutra je jedan izbor u padajućem popisu obrasca.
type OpcijaJutra struct {
	Vrijednost string
	Naziv      string
}

// SkupinaJutra je sektor s branjenim područjima u izborniku područja.
type SkupinaJutra struct {
	Naziv  string
	Izbori []OpcijaJutra
}

// ObrazacJutra puni obrazac „Jutarnji vodostaji” na stranici Letve.
type ObrazacJutra struct {
	Podrucja []SkupinaJutra
	Odabrano string // područje prema dužnosti prijavljene osobe
	Godina   int
	Prosla   OpcijaJutra // cijela prošla godina
	Mjeseci  []OpcijaJutra
}

// obrazacJutra slaže izbore obrasca. Sektor bez branjenih područja nema
// dionica, pa ga nema ni u izboru.
func obrazacJutra(perms *models.UserPermissions, sektori []models.Sector, podrucja []models.Area, sada time.Time) ObrazacJutra {
	godina := sada.In(models.Zagreb).Year()
	prosla := strconv.Itoa(godina - 1)
	o := ObrazacJutra{Godina: godina, Prosla: OpcijaJutra{prosla, "Cijela " + prosla + "."}, Mjeseci: mjeseciZaIzbor(sada)}
	ponudeno := map[string]bool{}
	for _, sp := range izborPracenja(sektori, podrucja) {
		if len(sp.Podrucja) == 0 {
			continue
		}
		s := SkupinaJutra{Naziv: nazivSektora(sp.Sektor.ID, sektori)}
		s.Izbori = append(s.Izbori, OpcijaJutra{sp.Sektor.ID, "Cijeli " + models.Terms().Lower("sektor") + " " + sp.Sektor.ID})
		for _, a := range sp.Podrucja {
			s.Izbori = append(s.Izbori, OpcijaJutra{strconv.Itoa(a.ID), nazivPodrucja(a.ID, podrucja)})
		}
		for _, i := range s.Izbori {
			ponudeno[i.Vrijednost] = true
		}
		o.Podrucja = append(o.Podrucja, s)
	}
	o.Odabrano = zadanoPodrucje(perms, ponudeno, sada)
	return o
}

// mjeseciZaIzbor su mjeseci od ovoga unatrag do siječnja prošle godine.
func mjeseciZaIzbor(sada time.Time) []OpcijaJutra {
	sada = sada.In(models.Zagreb)
	prvi := time.Date(sada.Year()-1, 1, 1, 0, 0, 0, 0, models.Zagreb)
	var out []OpcijaJutra
	for m := time.Date(sada.Year(), sada.Month(), 1, 0, 0, 0, 0, models.Zagreb); !m.Before(prvi); m = m.AddDate(0, -1, 0) {
		out = append(out, OpcijaJutra{m.Format("2006-01"), nazivMjeseca(m)})
	}
	return out
}

// zadanoPodrucje je područje ili sektor dužnosti prijavljene osobe, prvo
// primarne. Prazno kad nijedna nije među ponuđenima; tada izbornik stoji na
// prvom.
func zadanoPodrucje(perms *models.UserPermissions, ponudeno map[string]bool, sada time.Time) string {
	if perms == nil {
		return ""
	}
	duznosti := models.VazecaZaduzenja(perms.User.Duties, sada)
	slices.SortStableFunc(duznosti, func(a, b models.Duty) int {
		return cmp.Compare(redDuznosti(a), redDuznosti(b))
	})
	for _, d := range duznosti {
		if p := poljeDuznosti(d); ponudeno[p] {
			return p
		}
	}
	return ""
}

func redDuznosti(d models.Duty) int {
	if d.IsPrimary {
		return 0
	}
	return 1
}

// poljeDuznosti je branjeno područje dužnosti, a kad vrijedi za cijeli
// sektor ili područja nema, sektor.
func poljeDuznosti(d models.Duty) string {
	if d.AreaID != nil && *d.AreaID > 0 && d.Doseg() != models.ScopeSector {
		return strconv.Itoa(*d.AreaID)
	}
	if d.SectorID != nil {
		return *d.SectorID
	}
	return ""
}

// sazmiDionice skraćuje niz uzastopnih dionica istog područja: B.7.1,
// B.7.2 i B.7.3 postaju „B.7.1–3”. Šifre moraju biti poredane.
func sazmiDionice(sifre []string) []string {
	var out []string
	for i := 0; i < len(sifre); {
		osnova, prvi, broj := rastaviSifru(sifre[i])
		j := i + 1
		for broj && j < len(sifre) {
			o, n, ok := rastaviSifru(sifre[j])
			if !ok || o != osnova || n != prvi+j-i {
				break
			}
			j++
		}
		if j-i > 1 {
			out = append(out, fmt.Sprintf("%s–%d", sifre[i], prvi+j-i-1))
		} else {
			out = append(out, sifre[i])
		}
		i = j
	}
	return out
}

// rastaviSifru dijeli šifru dionice na osnovu i zadnji broj: „B.7.” i 3.
func rastaviSifru(s string) (string, int, bool) {
	i := strings.LastIndexByte(s, '.')
	n, err := strconv.Atoi(s[i+1:])
	return s[:i+1], n, err == nil
}
