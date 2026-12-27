package web

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"gocop/internal/models"
)

// Popis Očitanja po dizajnu (goCOP-m3, „12 · Očitanja”): letve grupirane po
// vodi, u retku trend, naziv, kad i kako je očitano, faza obrane, poruka o
// kvaru i vodostaj desno. Filtri su čipovi; njihove poveznice zadržavaju
// ostale filtre.

// RedakLetve je jedan redak popisa Očitanja
type RedakLetve struct {
	G        models.GaugeSummary
	Ocitanje *models.Reading // očitanje iz kojeg su vodostaj, vrijeme i stadij u retku
	Staro    bool            // Ocitanje kasni (starije od ZadnjeKasniNakon)
	Trend    string          // gore, dolje, ravno ili prazno kad nema prethodnog očitanja
	Kad      string          // „07:00”, „jučer 19:05” ili „3. 11. 2026. 07:00”
	Opis     string          // „ručno · Marko Primjer · nizvodno 105 cm · 1.250 m³/s”
	Vrijed   string          // „312 cm”, „—” ili „nije očitan”
	Kvar     string          // rečenica za korisnika kad mjerni uređaj vjerojatno ne radi
	KvarZa   string          // dulji opis kvara (title)
	Skokova  int
	Teren    string // koliko mjerni uređaj odstupa, kad ga treba ispraviti na terenu
	// CekaRucno je rečenica zašto vrijednosti uređaja čekaju ručno očitanje
	CekaRucno string
	Odabran   bool
	// IzvanStadija je siva značka kad najnovije očitanje ima vodostaj izvan
	// stadija (naziv vrste bilješke ili kvalitete), a IzvanStadijaZa kad je
	// očitano i koliko; vodostaj i stadij u retku su iz zadnjeg pouzdanog.
	IzvanStadija, IzvanStadijaZa string
	// Stadij je značka stadija; nil kad letva nije iznad praga. Uz kvar
	// mjernog uređaja u A je iz zadnjeg dobrog očitanja, a u B i C s
	// dodatkom (znackaPopisa).
	Stadij *ZnackaStadija
	// Neprovjereno: uz redak piše „nije provjereno” (slučaj C), pa ispod
	// piše i zašto: kvar mjernog uređaja nije provjeren
	Neprovjereno bool
	// BezDobrog je siva značka u A kad dobrog očitanja nema (ili se ne da
	// provjeriti); vodostaj u retku je tada „—”, jer je zadnji broj s
	// uređaja u kvaru
	BezDobrog string
}

// SkupinaLetava su letve iste vode; objekti s letvom imaju svoju skupinu
type SkupinaLetava struct {
	Voda  string
	Letve []RedakLetve
}

// IzborFiltra je stavka izbornika čipa (Očitanja i Djelatnici)
type IzborFiltra struct {
	Naziv   string
	URL     string
	Odabran bool
}

const skupinaObjekata = "Objekti s letvom"

// kadOcitano piše vrijeme očitanja kako ga vodočuvar govori: danas samo sat,
// jučer s riječju, starije s datumom
func kadOcitano(t, sad time.Time) string {
	t, sad = t.In(models.Zagreb), sad.In(models.Zagreb)
	dan := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, models.Zagreb) }
	switch {
	case dan(t).Equal(dan(sad)):
		return t.Format("15:04")
	case dan(t).AddDate(0, 0, 1).Equal(dan(sad)):
		return "jučer " + t.Format("15:04")
	}
	return fmt.Sprintf("%d. %d. %d. %s", t.Day(), int(t.Month()), t.Year(), t.Format("15:04"))
}

func smjerTrenda(g models.GaugeSummary) string {
	d := g.Trend()
	switch {
	case d == nil:
		return ""
	case *d > 0:
		return "gore"
	case *d < 0:
		return "dolje"
	}
	return "ravno"
}

// kvarUPopisu je kratka rečenica o kvaru uz letvu u popisu; kvar koji je
// označio operater nije „vjerojatno”.
func kvarUPopisu(znak ZnakLetve) string {
	if znak.Kvar == "" {
		return ""
	}
	return models.NatpisKvara(znak.Oznacen, znak.NaDnu)
}

// neprovjerenoURetku javlja treba li uz redak stajati znak da kvar mjernog
// uređaja nije provjeren: kad provjera u popisu nije stigla u roku ili je
// pala, ili kad stadij iz kvara nosi oznaku neprovjerenog.
func neprovjerenoURetku(g models.GaugeSummary, znak ZnakLetve, stadij *ZnackaStadija, bezDobrog string) bool {
	return znak.Neprovjereno || g.Kvar != nil && g.Kvar.Neprovjereno && (stadij != nil || bezDobrog != "")
}

// redakOcitanja slaže redak za letvu iz zadnjeg očitanja, protoka i znakova
// mjernog uređaja
func redakOcitanja(g models.GaugeSummary, protok ProtokLetve, znak ZnakLetve, sad time.Time) RedakLetve {
	r := RedakLetve{G: g, Trend: smjerTrenda(g), Skokova: znak.Skokova, KvarZa: znak.Kvar, Teren: znak.Teren, CekaRucno: znak.CekaRucno,
		Kvar: kvarUPopisu(znak)}
	r.IzvanStadija, r.IzvanStadijaZa = izvanStadijaURetku(izvanStadijaLetve(g), sad)
	r.Stadij, r.BezDobrog = znackaPopisa(g, sad), bezDobrogURetku(g.Kvar)
	r.Neprovjereno = neprovjerenoURetku(g, znak, r.Stadij, r.BezDobrog)
	l, protok := ocitanjeRetka(g, protok)
	if l == nil {
		return r
	}
	if l != g.OcitanjeVodostaja() {
		r.Trend = "" // trend je iz vrijednosti uređaja u kvaru
	}
	r.Ocitanje = l
	r.Staro = sad.Sub(l.MeasuredAt) > models.ZadnjeKasniNakon
	r.Kad = kadOcitano(l.MeasuredAt, sad)
	r.Opis = opisOcitanja(*l, protok)
	if n := novijiUpis(g.BezVodostaja, sad); n != "" {
		r.Opis += " · " + n
	}
	r.Vrijed = vrijednostRetka(*l)
	if r.BezDobrog != "" {
		r.Vrijed = "—"
	}
	return r
}

// izvanStadijaLetve je najnovije očitanje čiji vodostaj ne diže stadij, za
// sivu značku u retku; nil kad takvog nema
func izvanStadijaLetve(g models.GaugeSummary) *models.Reading {
	if g.IzvanStadija != nil {
		return g.IzvanStadija
	}
	if g.StructureID != "" && g.Latest != nil && g.Latest.VodostajIzvanStadija() {
		return g.Latest
	}
	return nil
}

// vrijednostRetka je vodostaj desno u retku popisa
func vrijednostRetka(l models.Reading) string {
	switch {
	case l.LevelCm != nil:
		return fmt.Sprintf("%d cm", *l.LevelCm)
	case l.Level2Cm != nil:
		return "—"
	case l.ImaLed():
		return models.NazivLeda(l.Led) // letva pod ledom: samo ledena pojava
	}
	return "nije očitan"
}

// ocitanjeRetka je očitanje koje redak popisa pokazuje, s protokom. Kad je
// uređaj pod ručnom oznakom kvara (A), to je zadnje dobro očitanje, bez
// protoka: broj i protok uređaja u kvaru ne stoje kao vodostaj. Bez dobrog
// redak ima crticu (bezDobrogURetku), pa ni tada nema protoka.
func ocitanjeRetka(g models.GaugeSummary, protok ProtokLetve) (*models.Reading, ProtokLetve) {
	if g.Kvar == nil || !g.Kvar.Oznacen {
		return g.OcitanjeVodostaja(), protok
	}
	if g.Kvar.Dobro != nil {
		return g.Kvar.Dobro, ProtokLetve{}
	}
	return g.OcitanjeVodostaja(), ProtokLetve{}
}

// bezDobrogURetku je siva značka letve u A bez dobrog očitanja; prazno
// inače. Kad se zadnje dobro nije dalo pročitati, ne zna se da ga nema.
func bezDobrogURetku(k *models.StadijUzKvar) string {
	switch {
	case k == nil || !k.Oznacen || k.Dobro != nil:
		return ""
	case k.Neprovjereno:
		return znackaNeprovjereno().Tekst
	}
	return nemaDobrogUProzoru
}

// izvanStadijaURetku je siva značka uz letvu kojoj najnovije očitanje ima
// vodostaj izvan stadija: naziv vrste bilješke, a kad je razlog kvaliteta,
// njezin naziv; za nemoguću brojku bez vrste stoji da je izvan mogućeg raspona.
// Uz nju ide kad je očitano i koliko.
func izvanStadijaURetku(rd *models.Reading, sad time.Time) (znacka, kad string) {
	if rd == nil || rd.LevelCm == nil {
		return "", ""
	}
	znacka = rd.VrstaIzvanRacuna()
	if znacka == "" && !models.KvalitetaRucnogPouzdana(rd.Quality) {
		znacka = models.QualityLabel(rd.Quality)
	}
	if znacka == "" && !models.MoguciVodostaj(float64(*rd.LevelCm)) {
		znacka = "izvan mogućeg raspona"
	}
	return znacka, fmt.Sprintf("%s · %d cm", kadOcitano(rd.MeasuredAt, sad), *rd.LevelCm)
}

// novijiUpis opisuje upis bez vodostaja noviji od onoga koji redak ili vrh
// stranice letve pokazuje: „noviji upis 12:00 bez vodostaja: temperatura
// vode 4,5 °C, ledostaj”; prazno kad ga nema.
func novijiUpis(rd *models.Reading, sad time.Time) string {
	if rd == nil {
		return ""
	}
	var ima []string
	if rd.TempC != nil {
		ima = append(ima, "temperatura vode "+brojHRf(*rd.TempC, 1)+" °C")
	}
	if rd.FlowM3s != nil {
		ima = append(ima, "protok "+brojProtoka(*rd.FlowM3s)+" m³/s")
	}
	if led := rd.OpisLeda(); led != "" {
		ima = append(ima, led)
	}
	s := "noviji upis " + kadOcitano(rd.MeasuredAt, sad) + " bez vodostaja"
	if len(ima) > 0 {
		s += ": " + strings.Join(ima, ", ")
	}
	return s
}

// protokJeIzmjeren javlja je li protok očitanja stvarno mjerenje: protok iz
// naše ili tuđe krivulje, procjena ili uz neispravljeni uređaj nisu mjerenja.
func protokJeIzmjeren(rd models.Reading) bool {
	if models.ProtokIzNaseKrivulje(rd.FlowMethod, rd.FlowNote) {
		return false
	}
	if strings.HasSuffix(rd.FlowNote, models.BiljeskaNeispravljenogUredjaja) {
		return false
	}
	return rd.FlowMethod != models.FlowMethodKrivulja && rd.FlowMethod != models.FlowMethodProcjena
}

func protokOpisRetka(l models.Reading, protok ProtokLetve) string {
	q := protok.Q + " m³/s"
	if !protok.Izmjeren || !protokJeIzmjeren(l) {
		return "≈ " + q
	}
	return q
}

// opisOcitanja: kako je očitano i tko, uz nizvodnu stranu, protok,
// temperaturu i kišu kad ih ima
func opisOcitanja(l models.Reading, protok ProtokLetve) string {
	dijelovi := []string{l.SourceLabel()}
	if l.Observer != "" {
		dijelovi = append(dijelovi, l.Observer)
	}
	if l.Level2Cm != nil {
		dijelovi = append(dijelovi, fmt.Sprintf("nizvodno %d cm", *l.Level2Cm))
	}
	if protok.Q != "" {
		dijelovi = append(dijelovi, protokOpisRetka(l, protok))
	}
	if l.TempC != nil {
		dijelovi = append(dijelovi, brojHRf(*l.TempC, 1)+" °C")
	}
	if l.RainMm != nil {
		dijelovi = append(dijelovi, "kiša "+brojHRf(*l.RainMm, 1)+" mm")
	}
	if led := l.OpisLeda(); led != "" {
		dijelovi = append(dijelovi, "led: "+led)
	}
	return strings.Join(dijelovi, " · ")
}

// skupineLetava grupira retke po vodi redom kojim se vode prvi put pojave;
// objekti s letvom idu na kraj
func skupineLetava(redovi []RedakLetve) []SkupinaLetava {
	var out []SkupinaLetava
	mjesto := map[string]int{}
	var objekti []RedakLetve
	for _, r := range redovi {
		if r.G.StructureID != "" || r.G.Voda == "" {
			objekti = append(objekti, r)
			continue
		}
		i, ok := mjesto[r.G.Voda]
		if !ok {
			i = len(out)
			mjesto[r.G.Voda] = i
			out = append(out, SkupinaLetava{Voda: r.G.Voda})
		}
		out[i].Letve = append(out[i].Letve, r)
	}
	if len(objekti) > 0 {
		out = append(out, SkupinaLetava{Voda: skupinaObjekata, Letve: objekti})
	}
	return out
}

// adresaPopisa vraća /readings s trenutnim filtrima uz zadanu promjenu;
// prazna vrijednost miče filtar, a stranica popisa uvijek kreće od prve
func adresaPopisa(q url.Values, promjene map[string]string) string {
	n := url.Values{}
	for _, k := range []string{"q", "sector", "area", "all", "moje"} {
		if v := q.Get(k); v != "" {
			n.Set(k, v)
		}
	}
	for k, v := range promjene {
		if v == "" {
			n.Del(k)
		} else {
			n.Set(k, v)
		}
	}
	if len(n) == 0 {
		return "/readings"
	}
	return "/readings?" + n.Encode()
}

// izborSektora i izborPodrucja su stavke izbornika čipova
func izborSektora(q url.Values, sektori []models.Sector, odabran string) []IzborFiltra {
	out := []IzborFiltra{{Naziv: "Svi sektori", URL: adresaPopisa(q, map[string]string{"sector": "", "area": ""}), Odabran: odabran == ""}}
	for _, s := range sektori {
		out = append(out, IzborFiltra{Naziv: s.Name, URL: adresaPopisa(q, map[string]string{"sector": s.ID, "area": ""}), Odabran: s.ID == odabran})
	}
	return out
}

func izborPodrucja(q url.Values, podrucja []models.Area, odabrano int, imaSektor bool) []IzborFiltra {
	sva := "Sva područja"
	if imaSektor {
		sva = "Sva područja sektora"
	}
	out := []IzborFiltra{{Naziv: sva, URL: adresaPopisa(q, map[string]string{"area": ""}), Odabran: odabrano == 0}}
	for _, a := range podrucja {
		out = append(out, IzborFiltra{Naziv: fmt.Sprintf("%d: %s", a.ID, a.Name), URL: adresaPopisa(q, map[string]string{"area": fmt.Sprint(a.ID)}), Odabran: a.ID == odabrano})
	}
	return out
}

// adresaKarteLetava otvara glavnu Kartu zumiranu na letve s popisa
// (Odluke (4. 11. 2026.): svaka karta u programu je glavna Karta)
func adresaKarteLetava(letve []models.GaugeSummary) string {
	var id []string
	for _, g := range letve {
		if g.StationID != "" {
			id = append(id, g.StationID)
		}
	}
	if len(id) == 0 {
		return "/karta"
	}
	return "/karta#letve=" + strings.Join(id, ",")
}

// nazivCipaSektora je kratko ime sektora za čip („Sektor B”)
func nazivCipaSektora(s models.Sector) string {
	if len(s.ID) <= 2 {
		return "Sektor " + s.ID
	}
	return s.Name
}

// naziviCipova su natpisi čipova sektora i područja kad su odabrani
func naziviCipova(sektori []models.Sector, podrucja []models.Area, sektor string, podrucje int) (string, string) {
	var ns, np string
	for _, s := range sektori {
		if s.ID == sektor {
			ns = nazivCipaSektora(s)
		}
	}
	for _, a := range podrucja {
		if a.ID == podrucje {
			np = fmt.Sprintf("BP %d", a.ID)
		}
	}
	return ns, np
}

// prekidac je vrijednost filtra nakon klika: uključen se gasi, ugašen pali
func prekidac(ukljucen bool) string {
	if ukljucen {
		return ""
	}
	return "1"
}

// poStraniciPopisa: popis uz otvorenu letvu nema stranica, jer bi listanje
// odvelo s letve
func poStraniciPopisa(okno bool) int {
	if okno {
		return 2000
	}
	return registryPerPage
}
