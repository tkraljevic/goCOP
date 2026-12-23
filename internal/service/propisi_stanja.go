package service

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/propisi"
)

// Stanja propisa i čitanje pročišćenog teksta (Odluke 25. 11. 2026.,
// izvedba stanja 30. 11. 2026., crtež 15g, 2b i 2c). Program čuva izvorni
// tekst, svaku izmjenu posebno i pročišćeni tekst za svako stanje, složen
// iz potvrda članaka. Čitatelj bira stanje; zadano je zadnje potvrđeno koje
// već vrijedi. Dok nijedno stanje s izmjenama nije potvrđeno, stranica
// pokazuje izvorni tekst s oznakama „mijenjan NN …”, kao u prvoj fazi.

// Ključevi izbora stanja i prikaza promjena (IzborStanja)
const (
	StanjeIzvorni   = "izvorni"
	PromjeneSve     = "sve"    // od izvornog teksta
	PromjeneZadnja  = "zadnja" // samo zadnja izmjena prikazanog stanja
	danUpisaOblik   = "2006-01-02"
	poveznicaStanja = "/stanja"
)

// IzborStanja je ono što je čitatelj izabrao: stanje (ključ izmjene
// „nn-2023-47-808” ili „izvorni”), dan („2022-03-15”) i prikaz promjena
// („sve”, „zadnja” ili prazno). Prazan izbor je zadano stanje bez promjena.
type IzborStanja struct {
	Stanje, Dan, Promjene string
}

// OpcijaStanja je jedno stanje propisa u izboru i na stranici stanja
type OpcijaStanja struct {
	Kljuc        string // „izvorni” ili ključ izmjene
	Natpis       string // „NN 66/19, 84/21”
	Od, Do       string // „31. 7. 2021.”; Do je prazno za zadnje stanje
	Izvorni      bool
	Potvrdeno    bool
	JosNeVrijedi bool
	Zadano       bool
	Odabrano     bool
	Potvrdjeno   int // potvrđeni članci izmjene ovog stanja
	Ukupno       int // članci koje izmjena dira
	Zadnja       *models.PotvrdaClanka
	Poveznica    string // stranica propisa u ovom stanju
	Slaganje     string // stranica slaganja ovog stanja
}

// PrikazStanja je izbor stanja na stranici propisa
type PrikazStanja struct {
	Opcije      []OpcijaStanja
	Odabrano    OpcijaStanja
	Procisceno  bool   // prikazan je pročišćeni tekst, a ne izvorni
	Promjene    string // PromjeneSve, PromjeneZadnja ili prazno
	Legenda     []BojaIzmjene
	NeUnesene   []RedakIzmjene // izmjene koje nisu u prikazanom tekstu
	Dan         string         // upisan dan, „2022-03-15”
	DanPoruka   string         // koje je stanje vrijedilo na taj dan
	Upit        string         // „?stanje=…&promjene=…” za poveznice unutar propisa; prazno za zadano
	ZadnjaNN    string         // „NN 47/23”: zadnja izmjena prikazanog stanja
	ImaStanja   bool           // barem jedno stanje s izmjenama je potvrđeno
	ImaSlaganja bool           // neko stanje čeka potvrdu (gumb za administratora)
}

// stanjaPropisa su sva stanja propisa, od izvornog teksta do zadnje izmjene
func stanjaPropisa(p *models.Propis, red []models.IzmjenaPropisa, potvrde []models.PotvrdaClanka) []propisi.StanjePropisa {
	out := make([]propisi.StanjePropisa, len(red)+1)
	for k := range out {
		out[k] = propisi.SloziStanje(*p, red, potvrde, k)
	}
	return out
}

// opcijeStanja slaže izbor stanja: izvorni tekst i stanje nakon svake
// izmjene, s datumima, potvrdama i zadanim stanjem
func opcijeStanja(p *models.Propis, red []models.IzmjenaPropisa, stanja []propisi.StanjePropisa, danas string) []OpcijaStanja {
	out := make([]OpcijaStanja, len(stanja))
	zadano := 0
	for k, s := range stanja {
		o := OpcijaStanja{Kljuc: StanjeIzvorni, Natpis: natpisStanja(p, red, k), Od: danHR(s.VrijediOd), Izvorni: k == 0,
			Potvrdeno: s.Potvrdeno, JosNeVrijedi: josNeVrijedi(s.VrijediOd, danas), Poveznica: "/propisi/" + p.Adresa}
		if k > 0 {
			iz := red[k-1]
			o.Kljuc = iz.NN.ID()
			si := s.Izmjene[k-1]
			o.Potvrdjeno, o.Ukupno, o.Zadnja = si.Potvrdjeno(), len(si.Clanci), si.Zadnja()
			o.Slaganje = poveznicaSlaganja(p, iz.NN, "")
		}
		if k+1 < len(stanja) {
			o.Do = danHR(danPrije(stanja[k+1].VrijediOd))
		}
		if propisi.MozeBitiZadano(s, danas) {
			zadano = k
		}
		out[k] = o
	}
	out[zadano].Zadano = true
	for k := range out {
		if !out[k].Zadano {
			out[k].Poveznica += "?" + url.Values{"stanje": {out[k].Kljuc}}.Encode()
		}
	}
	return out
}

// danPrije je dan prije „2023-05-04”; drugo ostavlja kako jest
func danPrije(iso string) string {
	t, err := time.Parse(danUpisaOblik, iso)
	if err != nil {
		return iso
	}
	return t.AddDate(0, 0, -1).Format(danUpisaOblik)
}

// odabranoStanje je redni broj izabranog stanja: po ključu ili po danu
// (zadnje potvrđeno stanje koje je tada već vrijedilo), a inače zadano.
// Nepotvrđeno stanje se ne čita. Uz dan je i rečenica što je tada
// vrijedilo, a poDanu kaže je li stanje nađeno po danu.
func odabranoStanje(opcije []OpcijaStanja, stanja []propisi.StanjePropisa, izbor IzborStanja) (k int, poruka string, poDanu bool) {
	zadano := slices.IndexFunc(opcije, func(o OpcijaStanja) bool { return o.Zadano })
	if izbor.Dan != "" {
		return stanjeNaDan(opcije, stanja, izbor.Dan, max(zadano, 0))
	}
	if j := slices.IndexFunc(opcije, func(o OpcijaStanja) bool { return o.Kljuc == izbor.Stanje && o.Potvrdeno }); izbor.Stanje != "" && j >= 0 {
		return j, "", false
	}
	return max(zadano, 0), "", false
}

// stanjeNaDan je zadnje potvrđeno stanje koje je na dan već vrijedilo, s
// rečenicom što je tada vrijedilo; krivi dan i dan prije propisa daju
// zadano stanje i rečenicu zašto
func stanjeNaDan(opcije []OpcijaStanja, stanja []propisi.StanjePropisa, dan string, zadano int) (int, string, bool) {
	if _, err := time.Parse(danUpisaOblik, dan); err != nil {
		return zadano, "Dan nije upisan kao datum. Upiši ga kao dd. mm. gggg.", false
	}
	if dan < stanja[0].VrijediOd {
		return zadano, "Na dan " + danHR(dan) + " propis još nije vrijedio. Prikazano je zadano stanje.", false
	}
	k := 0
	for j, s := range stanja {
		if s.VrijediOd <= dan && opcije[j].Potvrdeno {
			k = j
		}
	}
	poruka := "Na dan " + danHR(dan) + " vrijedilo je stanje " + opcije[k].Natpis + " (od " + opcije[k].Od
	if opcije[k].Do != "" {
		poruka += " do " + opcije[k].Do
	}
	poruka += ")."
	if slices.ContainsFunc(stanja[k+1:], func(s propisi.StanjePropisa) bool { return s.VrijediOd <= dan }) {
		poruka += " Izmjena koja je tada već vrijedila još nije unesena u pročišćeni tekst, pa je prikazano zadnje potvrđeno stanje prije nje."
	}
	return k, poruka, true
}

// PropisUStanju je naslovnica propisa u izabranom stanju, s promjenama kad
// su uključene
func (s *PropisiService) PropisUStanju(ctx context.Context, adresa string, izbor IzborStanja) (*StranicaPropisa, error) {
	p, red, potvrde, err := s.podaciStanja(ctx, adresa)
	if err != nil {
		return nil, err
	}
	danas := s.danas()
	if len(red) == 0 {
		return slaziStranicu(p, nil, danas), nil
	}
	stanja := stanjaPropisa(p, red, potvrde)
	opcije := opcijeStanja(p, red, stanja, danas)
	k, poruka, _ := odabranoStanje(opcije, stanja, izbor)
	opcije[k].Odabrano = true
	ps := &PrikazStanja{Opcije: opcije, Odabrano: opcije[k], Procisceno: k > 0, Dan: izbor.Dan, DanPoruka: poruka}
	for j, o := range opcije {
		ps.ImaStanja = ps.ImaStanja || j > 0 && o.Potvrdeno
		ps.ImaSlaganja = ps.ImaSlaganja || !o.Potvrdeno
	}
	var st *StranicaPropisa
	if k == 0 {
		st = slaziStranicu(p, red, danas)
		st.Stanje = ps
	} else {
		st = procisceniTekst(p, red, stanja, k, danas, ps)
		if izbor.Promjene == PromjeneSve || izbor.Promjene == PromjeneZadnja {
			prikaziPromjene(st, red, stanja, k, izbor.Promjene)
		}
	}
	zadrziIzbor(st, opcije[k])
	return st, nil
}

// procisceniTekst je stranica propisa sa dijelovima stanja k: brisani
// dijelovi su retci „brisan NN …”, a oznake „mijenjan NN …” stoje samo za
// izmjene koje još nisu u tekstu. Stranica čita dijelove pročišćenog
// teksta, pa i stalna adresa članka koji je izmjena dodala vodi na njega.
func procisceniTekst(p *models.Propis, red []models.IzmjenaPropisa, stanja []propisi.StanjePropisa, k int, danas string, ps *PrikazStanja) *StranicaPropisa {
	pv := *p
	pv.Dijelovi = nil
	brisani := map[string]string{}
	for _, d := range stanja[k].Dijelovi {
		pv.Dijelovi = append(pv.Dijelovi, d.Dio)
		if d.Brisan {
			brisani[d.Dio.Oznaka] = d.Natpis()
		}
	}
	st := slaziStranicuZa(&pv, red, red[k:], danas)
	st.Stanje = ps
	for i := range st.Dijelovi {
		st.Dijelovi[i].BrisanU = brisani[st.Dijelovi[i].Oznaka]
	}
	ps.ZadnjaNN = red[k-1].NN.Kratko()
	for _, iz := range red[k:] {
		ps.NeUnesene = append(ps.NeUnesene, RedakIzmjene{NN: iz.NN, Naziv: iz.Naziv, Stupila: danHR(iz.StupaNaSnagu),
			JosNeVrijedi: josNeVrijedi(iz.StupaNaSnagu, danas), Poveznica: poveznicaIzmjene(p, iz.NN)})
	}
	return st
}

// prikaziPromjene dodaje dijelovima stanja k promjene od izvornog teksta
// (PromjeneSve) ili samo zadnje izmjene (PromjeneZadnja), s legendom boja
func prikaziPromjene(st *StranicaPropisa, red []models.IzmjenaPropisa, stanja []propisi.StanjePropisa, k int, promjene string) {
	ps := st.Stanje
	ps.Promjene = promjene
	od := 0
	if promjene == PromjeneZadnja {
		od = k - 1
	}
	boje := bojeIzmjena(red)
	for _, iz := range red[od:k] {
		ps.Legenda = append(ps.Legenda, BojaIzmjene{NN: iz.NN, Boja: boje[iz.NN]})
	}
	dodajPromjene(st, stanja[od:k+1], red, od, boje)
}

// zadrziIzbor dodaje izbor stanja i prikaza promjena poveznicama na
// dijelove propisa, da čitatelj ostane u stanju koje je izabrao; zadano
// stanje bez promjena ne treba upit. Sadržaj sa strane slaže se iznova iz
// dijelova s novim poveznicama.
func zadrziIzbor(st *StranicaPropisa, odabrano OpcijaStanja) {
	ps := st.Stanje
	v := url.Values{}
	if !odabrano.Zadano {
		v.Set("stanje", odabrano.Kljuc)
	}
	if ps.Promjene != "" {
		v.Set("promjene", ps.Promjene)
	}
	if len(v) == 0 {
		return
	}
	ps.Upit = "?" + v.Encode()
	for i := range st.Dijelovi {
		st.Dijelovi[i].Poveznica += ps.Upit
	}
	st.Sadrzaj = st.Sadrzaj[:0]
	for _, d := range st.Dijelovi {
		if d.Roditelj == "" {
			st.Sadrzaj = append(st.Sadrzaj, d)
		}
	}
}

// dodajPromjene uspoređuje svaki dio kroz stanja (prvo je stanje od kojeg
// se gledaju promjene, a izmjena stanja j je red[od+j-1]) i dijelovima koji
// su se promijenili stavlja retke s promjenama. Cjeline (glave, dijelovi
// Plana) se ne uspoređuju, osim priloga, koji ima tekst kao članak.
func dodajPromjene(st *StranicaPropisa, stanja []propisi.StanjePropisa, red []models.IzmjenaPropisa, od int, boje map[models.IzdanjeNN]int) {
	poStanju := make([]map[string]*models.DioPropisa, len(stanja))
	for j, s := range stanja {
		poStanju[j] = map[string]*models.DioPropisa{}
		for i := range s.Dijelovi {
			if !s.Dijelovi[i].Brisan {
				poStanju[j][s.Dijelovi[i].Dio.Oznaka] = &s.Dijelovi[i].Dio
			}
		}
	}
	for i := range st.Dijelovi {
		d := &st.Dijelovi[i]
		if d.Cjelina() && d.Vrsta != models.DioPrilog {
			continue
		}
		niz := make([]propisi.StanjeDijela, len(stanja))
		for j := range stanja {
			niz[j].Dio = poStanju[j][d.Oznaka]
			if j > 0 {
				niz[j].Izmjena = red[od+j-1].NN
			}
		}
		if pd := promjeneDijela(niz, boje); pd.Ima {
			d.Promjene = &pd
		}
	}
}

// AktUStanjima je izvorni tekst ili izmjena na stranici stanja, kako je
// objavljena u Narodnim novinama
type AktUStanjima struct {
	NN          models.IzdanjeNN
	Izdanje     string // „NN 66/2019” ili gdje je objavljen akt izvan NN
	Naziv       string
	Objava, Od  string // „10. 7. 2019.”
	Opis        string // „254 članka, 16 glava” ili „6 članaka; u propisu 13 izmijenjenih i 2 nova”
	Izvorni     bool
	JosNe       bool // izmjena još nije stupila na snagu
	Poveznica   string
	PoveznicaNN string
}

// StranicaStanja je „Stanja i izmjene” (crtež 15g, 2c): sve što program
// čuva o jednom propisu
type StranicaStanja struct {
	Propis    *models.Propis
	Akti      []AktUStanjima
	Stanja    []OpcijaStanja
	Dan       string
	DanStanje *OpcijaStanja
	DanPoruka string
}

// Stanja je stranica stanja i izmjena propisa; uz dan kaže koje je stanje
// tada vrijedilo
func (s *PropisiService) Stanja(ctx context.Context, adresa, dan string) (*StranicaStanja, error) {
	p, red, potvrde, err := s.podaciStanja(ctx, adresa)
	if err != nil {
		return nil, err
	}
	danas := s.danas()
	stanja := stanjaPropisa(p, red, potvrde)
	st := &StranicaStanja{Propis: p, Stanja: opcijeStanja(p, red, stanja, danas), Dan: dan}
	st.Akti = append(st.Akti, AktUStanjima{NN: p.NN, Izdanje: p.Izdanje(), Naziv: p.Naziv, Objava: danHR(p.DatumObjave), Od: danHR(cmp.Or(p.StupaNaSnagu, p.DatumObjave)),
		Opis: propisi.OpsegIz(p.Dijelovi).Opis(), Izvorni: true, Poveznica: "/propisi/" + p.Adresa + "?stanje=" + StanjeIzvorni,
		PoveznicaNN: adresaNN(p.NN)})
	for k, iz := range red {
		a := AktUStanjima{NN: iz.NN, Izdanje: iz.NN.Puno(), Naziv: iz.Naziv, Objava: danHR(iz.DatumObjave), Od: danHR(iz.StupaNaSnagu),
			JosNe: josNeVrijedi(iz.StupaNaSnagu, danas), Poveznica: poveznicaIzmjene(p, iz.NN), PoveznicaNN: adresaNN(iz.NN),
			Opis: propisi.OpsegIz(iz.Dijelovi).Opis()}
		brojac := map[string]int{}
		for _, c := range stanja[len(red)].Izmjene[k].Clanci {
			brojac[vrstaClanka(c)]++
		}
		if o := opisIzmjene(brojac); o != "" && a.Opis != "" {
			a.Opis += "; " + o
		} else if o != "" {
			a.Opis = o
		}
		st.Akti = append(st.Akti, a)
	}
	if dan != "" {
		k, poruka, nadjeno := odabranoStanje(st.Stanja, stanja, IzborStanja{Dan: dan})
		st.DanPoruka = poruka
		if nadjeno {
			st.DanStanje = &st.Stanja[k]
		}
	}
	return st, nil
}

// opisIzmjene kaže što izmjena radi u propisu: „mijenja 13 članaka, dodaje
// 6, briše 2”
func opisIzmjene(n map[string]int) string {
	var dijelovi []string
	if v := n[ClanakIzmijenjen]; v > 0 {
		dijelovi = append(dijelovi, "mijenja "+brojRijecju(v, "članak", "članka", "članaka"))
	}
	if v := n[ClanakNov]; v > 0 {
		dijelovi = append(dijelovi, "dodaje "+strconv.Itoa(v))
	}
	if v := n[ClanakBrisan]; v > 0 {
		dijelovi = append(dijelovi, "briše "+strconv.Itoa(v))
	}
	return strings.Join(dijelovi, ", ")
}
