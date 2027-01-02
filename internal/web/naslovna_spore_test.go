package web

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/dhmz"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// sadNaslovne je trenutak u testovima kartica: 2. 11. 2026. u 10 h
var sadNaslovne = time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)

func cmNaslovne(v int) *int { return &v }

// Vodostaji: samo letve iznad praga s aktualnim očitanjem; promjena u 24 h
// računa se samo za retke koji se vide, a staro očitanje je sivo
func TestKarticaVodostaja(t *testing.T) {
	letva := func(ime string, cm int, faza models.DefensePhase, prije time.Duration) models.GaugeSummary {
		return models.GaugeSummary{Name: ime, URL: "/l/" + ime, Phase: faza,
			Latest: &models.Reading{LevelCm: cmNaslovne(cm), MeasuredAt: sadNaslovne.Add(-prije)}}
	}
	letve := []models.GaugeSummary{
		letva("Batina", 312, models.PhasePrep, 3*time.Hour),
		letva("Stara", 250, models.PhasePrep, 40*time.Hour),
		letva("Zaboravljena", 300, models.PhaseRegular, 30*24*time.Hour),
		letva("Mirna", 100, models.PhaseNormal, time.Hour),
		{Name: "Bez očitanja", Phase: models.PhasePrep},
		{Name: "Bez vodostaja", Phase: models.PhasePrep, Latest: &models.Reading{MeasuredAt: sadNaslovne}},
	}
	for i := 0; i < 6; i++ {
		letve = append(letve, letva("Dodatna", 200, models.PhasePrep, time.Hour))
	}
	pitano := 0
	prije := func(g models.GaugeSummary) *int {
		pitano++
		if g.Name == "Batina" {
			return cmNaslovne(301)
		}
		if g.Name == "Stara" {
			return cmNaslovne(260)
		}
		return nil
	}
	k := karticaVodostaja(letve, prije, sadNaslovne)
	if len(k.Redovi) != 8 || pitano != NajviseRedaka {
		t.Fatalf("redaka %d, pitano za promjenu %d", len(k.Redovi), pitano)
	}
	b := k.Redovi[0]
	if b.Glavno != "Batina" || b.Sporedno != "07:00 · +11 cm u 24 h" || b.Vrijednost != "312 cm" || b.Ikona != "trending-up" ||
		b.Oznaka == nil || b.Oznaka.Razred != "prep" || !b.Hitno || b.Staro || b.URL != "/l/Batina" {
		t.Errorf("Batina: %+v", b)
	}
	s := k.Redovi[1]
	if !s.Staro || s.Ikona != "trending-down" || !strings.HasPrefix(s.Sporedno, "31. 10. 18:00 · -10 cm") {
		t.Errorf("staro očitanje: %+v", s)
	}
	if k.Redovi[2].Ikona != "minus" || k.Vise() != "Više: još 3, od toga 3 iznad praga" {
		t.Errorf("bez promjene ili Više: %+v, %q", k.Redovi[2], k.Vise())
	}
	if p := karticaVodostaja(letve[3:6], prije, sadNaslovne); p.Prazno == nil || p.Prazno.Vrsta != PraznoGotovo {
		t.Errorf("nijedna iznad praga: %+v", p)
	}
}

// Jače oborine: međusliv iznad praga s palom i očekivanom kišom, učestalošću
// i najvećim porastom letve; bez podataka kartica to kaže
func TestKarticaJacihOborina(t *testing.T) {
	p := kisaSlivovaPodaci{Upozorenja: []SlivUKisi{
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "vuka", Palo24: 12, Razina: 1}},
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "drava-dm", Palo24: 0, Palo72: 52, Dolazi48: 15, ImaPalo72: true, ImaDolazi48: true, Razina: 2,
			Zasto: "palo u zadnja 72 sata", Ucestalost: "ovoliko kiše padne prosječno jednom godišnje"},
			Naziv: "Drava: Donji Miholjac – Osijek", Letve: []PorastLetve{{Naziv: "Bez", Ima: false}, {Naziv: "Osijek", Cm: 45, Dan: 2, Ima: true, Od: -170,
				Kad: time.Date(2026, 11, 16, 12, 0, 0, 0, models.Zagreb)}}},
	}}
	k := karticaJacihOborina(p, sadNaslovne)
	// jača kiša na vrhu, iako je u podacima druga; pokazana su sva tri
	// razdoblja i razdoblje u kojem je prag prijeđen
	if len(k.Redovi) != 2 || k.Redovi[0].Glavno != "Drava: Donji Miholjac – Osijek" ||
		k.Redovi[0].Sporedno != "52 mm u 3 dana (0 mm u zadnja 24 h) · još 15 mm u 2 dana · "+
			"ovoliko kiše padne prosječno jednom godišnje (u 3 dana) · u prognozi Osijek raste s −170 na −125 cm do pon. 16. 11." ||
		!k.Redovi[0].Hitno || k.Redovi[0].Istaknuto != "kisa" || k.Redovi[1].Glavno != "vuka" || k.Redovi[1].Hitno ||
		k.Redovi[1].Sporedno != "12 mm u zadnja 24 h" {
		t.Errorf("redovi: %+v", k.Redovi)
	}
	if p.Upozorenja[0].Sliv != "vuka" {
		t.Error("kartica ne smije presložiti podatke koje dijeli s ostalima")
	}
	// redak vodi na svoj međusliv, „Više” na tablicu kiše; boje objašnjava
	// legenda u tijelu kartice, pa napomene ispod nema
	if k.Redovi[0].URL != "/slivovi#sliv-drava-dm" || k.URL != "/slivovi#kisa" || k.Napomena != "" {
		t.Errorf("poveznice i napomena: %q %q %q", k.Redovi[0].URL, k.URL, k.Napomena)
	}
	if g := karticaJacihOborina(kisaSlivovaPodaci{Greska: "nema"}, sadNaslovne); g.Prazno == nil || g.Prazno.Vrsta != PraznoNedostupno || g.Prazno.Tekst != "nema" {
		t.Errorf("greška: %+v", g)
	}
	if m := karticaJacihOborina(kisaSlivovaPodaci{}, sadNaslovne); m.Prazno == nil || m.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("bez podataka: %+v", m)
	}
	mirno := kisaSlivovaPodaci{Slivovi: []SlivUKisi{{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true,
		Pragovi: prognoza.PragoviKise{Dan1: [3]float64{30, 50, 80}, Dan3: [3]float64{50, 80, 120}, Godina: 30}}}}}
	if m := karticaJacihOborina(mirno, sadNaslovne); m.Prazno == nil || m.Prazno.Vrsta != PraznoGotovo {
		t.Errorf("mirno: %+v", m)
	}
}

// Vrijeme: upozorenja županije pojedinačno, ostale županije u jednom retku,
// pa trenutno vrijeme i prognoza regije
func TestKarticaVremena(t *testing.T) {
	temp, vjetar, kisa := 12.0, 5.6, 6.2 // DHMZ daje vjetar u m/s
	od := time.Date(2026, 11, 2, 14, 0, 0, 0, models.Zagreb)
	p := PlocaVremena{Mjesto: "Osijek", Regija: "istočna Hrvatska",
		Upozorenja: []dhmz.Upozorenje{{Dogadjaj: "kiša", Razina: 2, Podrucje: "Osječko-baranjska", Od: od, Do: od.Add(6 * time.Hour)}},
		Ostala: []dhmz.Upozorenje{
			{Dogadjaj: "Narančasto upozorenje za vjetar", Razina: 3, Podrucje: "Zadarska"}, {Dogadjaj: "Narančasto upozorenje za vjetar", Razina: 3, Podrucje: "Zadarska"},
			{Dogadjaj: "Žuto upozorenje za kišu", Razina: 2, Podrucje: "Zadarska"}, {Dogadjaj: "Narančasto upozorenje za vjetar", Razina: 3, Podrucje: "Velebitski kanal"}},
		Postaja:   &dhmz.Postaja{Opis: "kiša", Temp: &temp, VjetarSmjer: "S", VjetarBrzina: &vjetar},
		Izmjereno: &IzmjerenaKisa{Naziv: "Osijek", Danas: &kisa},
		Prognoza:  strings.Repeat("Oblačno i kišovito ", 20)}
	k := karticaVremena(p)
	if k.Naslov != "Vrijeme · Osijek" || len(k.Redovi) != 4 {
		t.Fatalf("kartica: %q, %+v", k.Naslov, k.Redovi)
	}
	if u := k.Redovi[0]; u.Glavno != "DHMZ · žuto upozorenje: kiša" || u.Sporedno != "Osječko-baranjska · 2. 11. 14:00–20:00" || u.Istaknuto != "dhmz-2" || u.Hitno {
		t.Errorf("upozorenje županije: %+v", u)
	}
	// isto upozorenje dvaput za isto područje broji se jednom; broj je zbroj po područjima
	if o := k.Redovi[1]; o.Glavno != "DHMZ · 3 upozorenja drugdje" || o.Istaknuto != "dhmz-3" ||
		o.Sporedno != "u 2 područja · najviše narančasto" || o.URL != "/prognoze/vrijeme?drugdje=1" {
		t.Errorf("ostale županije: %+v", o)
	}
	if s := k.Redovi[2]; s.Glavno != "12 °C · kiša" || s.Sporedno != "južni vjetar 20 km/h · kišomjer Osijek: 6,2 mm danas" {
		t.Errorf("sada: %+v", s)
	}
	// prognoza regije nije odrezana (prijava #4, 12. 11. 2026.)
	if pr := k.Redovi[3]; pr.Glavno != "Prognoza · istočna Hrvatska" || pr.Sporedno != p.Prognoza {
		t.Errorf("prognoza: %+v", pr)
	}
	if bez := karticaVremena(PlocaVremena{Postaja: &dhmz.Postaja{Opis: "vedro"}}); bez.Naslov != "Vrijeme" || bez.Redovi[0].Glavno != "vedro" || bez.Redovi[0].Sporedno != "" {
		t.Errorf("bez mjesta i temperature: %+v", bez)
	}
	if n := karticaVremena(PlocaVremena{}); n.Prazno == nil || n.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("bez podataka: %+v", n)
	}
	if skrati("kratko", 10) != "kratko" || skrati("dugackarijecbezrazmaka", 5) != "dugac…" {
		t.Error("skraćivanje teksta")
	}
}

// Sustav: razmjena, prognoza i podaci po jedan redak
func TestKarticaSustava(t *testing.T) {
	prije := sadNaslovne.Add(-2 * time.Minute)
	dobar := CvorRazmjene{Dostupnost: "online", Zadnja: &prije}
	r := RazmjenaStanje{UMrezi: true, Cvorovi: []CvorRazmjene{dobar, dobar},
		Prognoza: PrognozaRazmjene{Ima: true, Izdavac: "ured", Izdano: sadNaslovne.Add(-time.Hour), Nastalo: time.Now()}}
	b := &BrojkePodataka{Zapisa: 48_300_000, Letvi: 212, NajstarijiDan: "1. 1. 1900."}
	k := karticaSustava(r, b, sadNaslovne)
	if len(k.Redovi) != 3 || k.Redovi[0].Glavno != "Razmjena: 2 računala usklađena" || k.Redovi[0].Sporedno != "zadnja danas 09:58" ||
		k.Redovi[1].Glavno != "Prognoza izdana danas 09:00" || k.Redovi[1].Sporedno != "izračunalo računalo ured" || k.Redovi[1].Hitno ||
		k.Redovi[2].Sporedno != "48,3 mil. zapisa · 212 letava · vodostaji od 1. 1. 1900." {
		t.Errorf("sve u redu: %+v", k.Redovi)
	}
	r.Cvorovi = append(r.Cvorovi, CvorRazmjene{Dostupnost: "offline"})
	r.Upozorenja = []string{"Ured se ne javlja."}
	r.Prognoza.Nastalo = time.Now().Add(-4 * time.Hour)
	k = karticaSustava(r, &BrojkePodataka{Zapisa: 900, Letvi: 1}, sadNaslovne)
	if k.Redovi[0].Glavno != "Razmjena: 2 od 3 računala usklađeno" || k.Redovi[0].Sporedno != "Ured se ne javlja." || !k.Redovi[0].Hitno ||
		!k.Redovi[1].Hitno || k.Redovi[2].Sporedno != "900 zapisa · 1 letva" {
		t.Errorf("s upozorenjima: %+v", k.Redovi)
	}
	if v := karticaSustava(RazmjenaStanje{}, nil, sadNaslovne); len(v.Redovi) != 1 || v.Redovi[0].Glavno != "Razmjena: računalo nije u mreži" {
		t.Errorf("izvan mreže: %+v", v.Redovi)
	}
}

// Čeka tebe: sektorsko izvješće u obrani, nepredani listovi po sektoru,
// promjene prava i novi djelatnici koji su se prijavili, a nemaju ulogu
func TestKarticaZaRijesiti(t *testing.T) {
	dan := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, models.Zagreb) }
	prijava := sadNaslovne.AddDate(0, 0, -1)
	novi := models.User{ID: uuid.New(), FullName: "Ivo Proba", IsActive: true, LastLoginAt: &prijava}
	s := stavkeZaRijesiti{
		Stanja: []service.StanjeObrane{{Sektor: "B", Stadij: models.PhasePrep}, {Sektor: "C", Stadij: models.PhasePrep, Sektorsko: true}, {Sektor: "D", Stadij: models.PhaseNormal}},
		Nepredani: map[string][]models.VodocuvarskiList{
			"C": {{Datum: dan(30)}},
			"B": {{Datum: dan(30)}, {Datum: dan(28)}, {Datum: dan(29)}},
		},
		PravaCeka: 2, PravaNacin: repository.OdlukaKljucem,
		BezUloge: []models.User{novi},
	}
	k := karticaZaRijesiti(s, sadNaslovne)
	if k.Broj != 5 || len(k.Redovi) != 5 {
		t.Fatalf("stavki %d: %+v", k.Broj, k.Redovi)
	}
	for i, zeli := range []string{"Sektorsko izvješće B još nije sastavljeno", "3 dnevna lista nisu predana", "1 dnevni list nije predan",
		"2 promjene prava čekaju potvrdu", "Novi djelatnik čeka ulogu"} {
		if k.Redovi[i].Glavno != zeli {
			t.Errorf("redak %d: %q, želi %q", i, k.Redovi[i].Glavno, zeli)
		}
	}
	if k.Redovi[1].Sporedno != "Sektor B · najstariji od 28. 10." || k.Redovi[1].URL != "/vodocuvar?sektor=B&ceka=predaja" ||
		k.Redovi[3].Sporedno != "Odluči na računalu s ključem mreže" || k.Redovi[4].Sporedno != "Ivo Proba, zadnja prijava: jučer" {
		t.Errorf("pojedinosti: %+v", k.Redovi)
	}
	if r := redakPrava(1, repository.OdlukaOvdje); r.Glavno != "1 promjena prava čeka potvrdu" || r.Sporedno != "Odluči na stranici Stanje razmjene" {
		t.Errorf("prava ovdje: %+v", r)
	}
	vise, _ := redakBezUloge([]models.User{novi, novi, novi, novi}, sadNaslovne)
	if vise.Glavno != "4 nova djelatnika čekaju ulogu" || vise.Sporedno != "Ivo Proba, Ivo Proba, Ivo Proba" {
		t.Errorf("više novih: %+v", vise)
	}
	if p := karticaZaRijesiti(stavkeZaRijesiti{}, sadNaslovne); p.Broj != 0 || p.Prazno == nil || p.Prazno.Vrsta != PraznoGotovo {
		t.Errorf("ništa za riješiti: %+v", p)
	}
	sDuznoscu := novi
	sDuznoscu.Duties = []models.Duty{{Role: models.RoleWaterGuard, IsActive: true}}
	neaktivan, nikad := novi, novi
	neaktivan.IsActive, nikad.LastLoginAt = false, nil
	if n := noviBezUloge([]models.User{novi, sDuznoscu, neaktivan, nikad}); len(n) != 1 {
		t.Errorf("novi bez uloge: %d", len(n))
	}
	stari := time.Date(2026, 10, 20, 9, 0, 0, 0, models.Zagreb)
	// tko je imao zaduženje, a izgubio ga, nije nov djelatnik
	bivsi := novi
	bivsi.ID, bivsi.FullName = uuid.New(), "Pero Bivši"
	nov, bez := razdvojiBezUloge([]models.User{novi, bivsi}, map[uuid.UUID]bool{bivsi.ID: true})
	if len(nov) != 1 || nov[0].ID != novi.ID || len(bez) != 1 || bez[0].ID != bivsi.ID {
		t.Errorf("razdvajanje: novi %v, bez zaduženja %v", nov, bez)
	}
	if nov, bez := razdvojiBezUloge([]models.User{novi, bivsi}, nil); len(nov) != 2 || len(bez) != 0 {
		t.Error("bez popisa zaduženja svi su novi")
	}
	k = karticaZaRijesiti(stavkeZaRijesiti{BezZaduzenja: []models.User{bivsi}}, sadNaslovne)
	if len(k.Redovi) != 1 || k.Redovi[0].Glavno != "Djelatnik bez zaduženja" || !strings.Contains(k.Redovi[0].Sporedno, "Pero Bivši") ||
		k.Redovi[0].URL != "/users/"+bivsi.ID.String() {
		t.Errorf("redak bez zaduženja: %+v", k.Redovi)
	}
	if r, _ := redakBezZaduzenja([]models.User{bivsi, bivsi, bivsi, bivsi, bivsi}); r.Glavno != "5 djelatnika bez zaduženja" || r.URL != "/users" {
		t.Errorf("više bez zaduženja: %+v", r)
	}
	if _, ima := redakBezZaduzenja(nil); ima {
		t.Error("prazan popis dao je redak")
	}
	if danNaslovne(sadNaslovne, sadNaslovne) != "danas" || danNaslovne(stari, sadNaslovne) != "20. 10." {
		t.Error("dan kratko")
	}
}

// Kartica s jakom kišom ima posebno tijelo: lanac sa svim međuslivovima
// (i Murom kao pritokom), a retci samo za one iznad praga, s trakom, kišom po
// danima i imenima skrivenih u retku „Više”
func TestKarticaJacihOborinaLanacITraka(t *testing.T) {
	izdano := time.Date(2026, 11, 14, 14, 0, 0, 0, models.Zagreb) // subota
	prag := prognoza.PragoviKise{Dan3: [3]float64{42, 51, 66}}
	sliv := func(o string, razina int, dani [5]float64) SlivUKisi {
		st := prognoza.StanjeSliva{Sliv: o, Ima: true, ImaPalo72: true, ImaDolazi48: true, Razina: razina, Pragovi: prag, Dani: dani,
			ImaDan: [5]bool{true, true, true, true, true}, Palo24: dani[2], Palo72: dani[0] + dani[1] + dani[2], Dolazi48: dani[3] + dani[4]}
		if razina > 0 {
			st.Ucestalost = ucestalostIme[razina]
		}
		return SlivUKisi{StanjeSliva: st, Naziv: "međusliv " + o, Klasa: razineKise[razina][0]}
	}
	d := sliv("D", 2, [5]float64{18, 33, 1, 0, 15})
	d.Zasto = "palo u zadnja 72 sata"
	d.Letve = []PorastLetve{{Naziv: "Terezino Polje", Cm: 35, Dan: 3, Ima: true, Od: -340}}
	p := kisaSlivovaPodaci{Izdano: izdano, Slivovi: []SlivUKisi{sliv("A", 0, [5]float64{10, 13, 0, 0, 4}), sliv("B", 0, [5]float64{}), d}}
	for _, o := range []string{"E", "F", "I", "J", "H"} {
		p.Upozorenja = append(p.Upozorenja, sliv(o, 1, [5]float64{20, 20, 1, 0, 5}))
	}
	// Aljmaš je žut tek s očekivanom kišom: polje pokazuje i nju
	p.Upozorenja[3].Dani, p.Upozorenja[3].Palo72, p.Upozorenja[3].Palo24 = [5]float64{0, 0, 3, 16, 20}, 3, 3
	p.Upozorenja[3].Dolazi48, p.Upozorenja[3].Zasto = 36, zastoOcekivano
	p.Upozorenja = append(p.Upozorenja, d)
	p.Slivovi = append(p.Slivovi, p.Upozorenja...)
	k := karticaJacihOborina(p, izdano)
	tijelo, ok := k.Podaci.(KisaNaslovne)
	if k.Tijelo != "kisa" || !ok {
		t.Fatalf("tijelo %q, podaci %T", k.Tijelo, k.Podaci)
	}
	if len(tijelo.Lanac) != 3 || tijelo.Lanac[1].Rijeka != "Mura" || tijelo.Lanac[1].Pritok == "" {
		t.Fatalf("lanac %+v", tijelo.Lanac)
	}
	drava := tijelo.Lanac[0].Polja
	if drava[0].Mm != "23" || drava[0].Klasa != "" || drava[2].Mm != "52" || drava[2].Klasa != "kisa-narancasto" ||
		drava[2].URL != "/slivovi#sliv-D" || drava[5].Mm != "—" {
		t.Errorf("Drava %+v", drava)
	}
	if dunav := tijelo.Lanac[2].Polja; dunav[0].Ime != "uzvodno" || dunav[0].Mm != "—" || dunav[0].URL != "/slivovi#kisa" {
		t.Errorf("uzvodni Dunav %+v", dunav[0])
	}
	if a := tijelo.Lanac[2].Polja[3]; a.Mm != "3" || a.Ocekivano != "+36" || a.Klasa != "kisa-zuto" ||
		a.Naslov != "međusliv J: 3 mm u 72 h, očekivano 36 mm u 48 h" || !tijelo.ImaOcekivano() {
		t.Errorf("Aljmaš s očekivanom kišom %+v", a)
	}
	if drava[2].Ocekivano != "" {
		t.Errorf("polje obojeno palom kišom ne pokazuje očekivanu: %+v", drava[2])
	}
	r := tijelo.Retci[0]
	if r.Naziv != "međusliv D" || r.Rijetko != "jednom godišnje u 72 h" ||
		r.Palo != "palo 52 mm u 72 h: čet 18 mm · pet 33 mm · zadnja 24 h 1 mm" ||
		r.Ocekivano != "očekivano 15 mm u 48 h: do ned 14 h 0 mm · do pon 14 h 15 mm" ||
		r.Porast != "u prognozi Terezino Polje raste s −340 na −305 cm do 3. dana" {
		t.Errorf("redak %+v", r)
	}
	// mjerilo je najviši prag uz 12 % zraka: 66 · 1,12 = 73,92 mm
	if len(r.Dijelovi) != 4 || r.Dijelovi[0].Lijevo != 0 || r.Dijelovi[3].Ocekivano != true || len(r.Crtice) != 3 ||
		r.Crtice[1].Lijevo != 69 || r.Crtice[1].Klasa != "kisa-narancasto" {
		t.Errorf("traka %+v %+v", r.Dijelovi, r.Crtice)
	}
	if tijelo.ViseMobitel != "Više: još 3 · međusliv I, međusliv J, međusliv H" || tijelo.Vise != "Više: još 1 · međusliv H" {
		t.Errorf("više %q / %q", tijelo.Vise, tijelo.ViseMobitel)
	}
}

var ucestalostIme = map[int]string{1: "ovoliko kiše padne prosječno tri puta godišnje", 2: "ovoliko kiše padne prosječno jednom godišnje"}

// Zbirna krivulja na Slivovima: počinje od nule, palo do „sad”, očekivano
// dalje; pragovi su vodoravne crte, a jača kiša je prvi graf
func TestGrafoviKise(t *testing.T) {
	izdano := time.Date(2026, 11, 14, 14, 0, 0, 0, models.Zagreb)
	st := func(o string, r int, d [5]float64) SlivUKisi {
		return SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: o, Razina: r, Dani: d, ImaDan: [5]bool{true, true, true, true, true},
			Pragovi: prognoza.PragoviKise{Dan3: [3]float64{42, 51, 66}}, Ucestalost: ucestalostIme[r]}, Klasa: razineKise[r][0]}
	}
	g := grafoviKise(&kisaSlivovaPodaci{Izdano: izdano, Upozorenja: []SlivUKisi{st("E", 1, [5]float64{19, 21, 1, 0, 8}), st("D", 2, [5]float64{18, 33, 1, 0, 15})}}, izdano)
	if len(g) != 2 || g[0].Naziv != "D" || g[0].Rijetko != "jednom godišnje" || g[0].URL != "#sliv-D" {
		t.Fatalf("grafovi %+v", g)
	}
	d := g[0]
	if !strings.HasPrefix(d.Palo, "8,146 ") || len(strings.Fields(d.Palo)) != 4 || len(strings.Fields(d.Ocekivano)) != 3 ||
		len(d.Pragovi) != 3 || d.Pragovi[1].Natpis != "1× god. 51" || d.Dani[2].Tekst != "danas" || !d.Dani[2].Danas ||
		d.Zbroj != "palo 52 mm, s očekivanim 67 mm" {
		t.Errorf("graf D %+v", d)
	}
	// krivulja koja prijeđe prag je iznad njegove crte (manji y)
	if d.Tocke[2].Y >= d.Pragovi[1].Y || d.Tocke[0].Y <= d.Pragovi[0].Y {
		t.Errorf("točke %+v prema pragovima %+v", d.Tocke, d.Pragovi)
	}
	if grafoviKise(nil, izdano) != nil {
		t.Error("bez podataka nema grafova")
	}
}

// Porast se broji od vodostaja u satu izdanja, a ne od prosjeka zadnja 24
// sata: Batina je 16. 11. 2026. bila −53 cm, prosjek dana −67, a prognoza za
// 22. 11. +11, pa je porast 64 cm, ne 78. Bez vodostaja ostaje dan 0.
func TestPorastOdVodostajaUSatuIzdanja(t *testing.T) {
	d := []prognoza.DnevnaIzdana{{Dan: 0, Vrijednost: -67}, {Dan: 1, Vrijednost: -45}, {Dan: 6, Vrijednost: 11}}
	if cm, dan, ok := najveciPorast(d, -53, true); cm != 64 || dan != 6 || !ok {
		t.Errorf("od vodostaja u satu izdanja: %v cm, %d. dan, %v", cm, dan, ok)
	}
	if od := polazistePorasta(d, -53, true); od != -53 {
		t.Errorf("polazište u satu izdanja: %v", od)
	}
	if od := polazistePorasta(d, 0, false); od != -67 {
		t.Errorf("polazište bez vodostaja je dan 0: %v", od)
	}
	if od := polazistePorasta(d[1:], 0, false); od != 0 {
		t.Errorf("bez dana 0 nema polazišta: %v", od)
	}
	if cm, _, _ := najveciPorast(d, 0, false); cm != 78 {
		t.Errorf("bez vodostaja od dana 0: %v cm", cm)
	}
	if cm, dan, _ := najveciPorast(d, 20, true); cm != 0 || dan != 0 {
		t.Errorf("voda iznad cijele prognoze nema porasta: %v cm, %d. dan", cm, dan)
	}
}

// Kad razinu da kiša zadnja 24 h, oznaka to kaže, a traka pokazuje samo tu
// kišu i pragove za 24 h: 20. 11. 2026. „jednom godišnje” stajalo je uz traku
// za 72 h koja nije dosegla nijednu crticu. Kiša iza 48 h ne smije nestati
// iza „0 mm u 48 h”.
func TestKarticaKisaU24hIIza48h(t *testing.T) {
	izdano := time.Date(2026, 11, 20, 13, 0, 0, 0, models.Zagreb) // petak
	s := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "I", Ima: true, ImaPalo72: true, ImaDolazi48: true, Razina: 2, Zasto: zasto24,
		Ucestalost: ucestalostIme[2], Palo24: 24, Palo72: 26, Dani: [5]float64{2, 0, 24, 0, 0},
		ImaDan: [5]bool{true, true, true, true, true}, Poslije48: 15, ImaPoslije48: true,
		Pragovi: prognoza.PragoviKise{Dan1: [3]float64{14, 20, 30}, Dan3: [3]float64{42, 51, 66}}},
		Naziv: "Budimpešta → Mohács", Klasa: razineKise[2][0],
		Letve: []PorastLetve{{Letva: "batina", Naziv: "Batina", Cm: 91, Dan: 6, Ima: true, Od: -55,
			Kad: time.Date(2026, 11, 26, 13, 0, 0, 0, models.Zagreb)}}}
	r := redakKise(s, izdano)
	if r.Rijetko != "jednom godišnje u 24 h" {
		t.Errorf("oznaka %q", r.Rijetko)
	}
	// samo zadnja 24 h, mjerilo 30 · 1,12 = 33,6 mm: 24 mm je iza crtice od 20 mm
	if len(r.Dijelovi) != 1 || r.Dijelovi[0].Naslov != "zadnja 24 h 24 mm" || len(r.Crtice) != 3 ||
		r.Crtice[1].Naslov != "prag za 24 h: jednom godišnje, 20 mm" ||
		r.Dijelovi[0].Lijevo+r.Dijelovi[0].Sirina <= r.Crtice[1].Lijevo {
		t.Errorf("traka %+v %+v", r.Dijelovi, r.Crtice)
	}
	if r.Ocekivano != "očekivano 0 mm u 48 h: do sub 13 h 0 mm · do ned 13 h 0 mm, zatim do pon 13 h 15 mm" {
		t.Errorf("očekivano %q", r.Ocekivano)
	}
	if r.Porast != "u prognozi Batina raste s −55 na 36 cm do čet. 26. 11." {
		t.Errorf("porast %q", r.Porast)
	}
	if r.Traka != "na traci 24 mm u zadnja 24 h" || !strings.HasPrefix(r.Opis, r.Traka+"; palo 26 mm u 72 h") {
		t.Errorf("natpis trake %q, opis %q", r.Traka, r.Opis)
	}
	if (KisaNaslovne{Retci: []RedakJaceKise{r}}).ImaOcekivanoNaTraci() {
		t.Error("traka zadnja 24 h nema očekivane kiše")
	}
	// očekivana kiša tek u retku koji kartica ne crta ne ide u ključ
	skriven := append(slices.Repeat([]RedakJaceKise{r}, NajviseRedaka), RedakJaceKise{Dijelovi: []DioTrake{{Ocekivano: true}}})
	if (KisaNaslovne{Retci: skriven}).ImaOcekivanoNaTraci() {
		t.Error("ključ gleda i retke koji se ne crtaju")
	}
	// bez kiše prijašnjih dana i redak govori o 24 h, pa natpis ne treba
	samo24 := s
	samo24.ImaDan[0], samo24.ImaPalo72 = false, false
	if r := redakKise(samo24, izdano); r.Traka != "" || !strings.HasSuffix(r.Palo, "mm u 24 h") {
		t.Errorf("traka i redak govore isto: %q / %q", r.Traka, r.Palo)
	}
	// razina od kiše u 72 h: traka i redak pokazuju isto, pa natpisa nema
	tri := s
	tri.Zasto, tri.Dani[3] = "palo u zadnja 72 sata", 5
	if r := redakKise(tri, izdano); r.Traka != "" || !(KisaNaslovne{Retci: []RedakJaceKise{r}}).ImaOcekivanoNaTraci() {
		t.Errorf("traka za 72 h: %q %+v", r.Traka, r.Dijelovi)
	}
	if !strings.HasSuffix(r.Opis, "prag za 24 h 14 mm") {
		t.Errorf("opis %q", r.Opis)
	}
	// bez kiše iza 48 h nema „zatim”, a ni „−0”
	s.Poslije48 = 0.4
	if r := redakKise(s, izdano); strings.Contains(r.Ocekivano, "zatim") {
		t.Errorf("kiša ispod 1 mm iza 48 h: %q", r.Ocekivano)
	}
	if r.Zadrzano != "" {
		t.Errorf("razina nije zadržana, a piše %q", r.Zadrzano)
	}
	// razina koja se drži iako je kiša sad ispod praga to kaže
	s.Zadrzano = true
	if r := redakKise(s, izdano); r.Zadrzano != prognoza.TekstZadrzano || !strings.HasSuffix(r.Opis, prognoza.TekstZadrzano) {
		t.Errorf("zadržana razina: %q, opis %q", r.Zadrzano, r.Opis)
	}
	if cmSPredznakom(-0.4) != "0" || cmSPredznakom(-55.2) != "−55" {
		t.Errorf("predznak: %q %q", cmSPredznakom(-0.4), cmSPredznakom(-55.2))
	}
}

// Boja međusliva je od kiše u 48 h, a kad bi kiša sljedeća 72 h prešla
// viši prag, kartica to kaže retkom (Odluke (22. 12. 2026.)). Međusliv bez
// boje tada dobije svoj redak, pa kartica nije prazna. Brojke su izmišljene.
func TestKarticaKisaDolazi72(t *testing.T) {
	sliv := func(razina int, poslije float64) SlivUKisi {
		return SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "K", Ima: true, Razina: razina, Palo24: 2, Palo72: 2,
			Dani: [5]float64{0, 0, 2, 10, 12}, ImaDan: [5]bool{true, true, true, true, true}, Dolazi48: 22,
			Poslije48: poslije, ImaPoslije48: true, Pragovi: prognoza.PragoviKise{Dan3: [3]float64{40, 60, 90}}},
			Naziv: "Inn", Klasa: razineKise[razina][0]}
	}
	const recenica = "U sljedeća 72 h dolazi 67 mm, više nego što ondje prosječno padne jednom godišnje."
	k := karticaJacihOborina(kisaSlivovaPodaci{Izdano: sadNaslovne, Slivovi: []SlivUKisi{sliv(0, 45)}}, sadNaslovne)
	tijelo, ok := k.Podaci.(KisaNaslovne)
	if k.Prazno != nil || k.Tijelo != "kisa" || !ok || len(k.Redovi) != 1 || k.Redovi[0].Glavno != "Inn" ||
		k.Redovi[0].Sporedno != recenica || k.Redovi[0].Hitno || k.Redovi[0].URL != "/slivovi#sliv-K" {
		t.Fatalf("međusliv bez boje: %+v", k)
	}
	if r := tijelo.Retci; len(r) != 1 || r[0].Dolazi != recenica || r[0].Klasa != "kisa-narancasto kisa-dolazi" ||
		r[0].Palo != "" || r[0].Naziv != "Inn" {
		t.Errorf("redak bez boje: %+v", r)
	}
	// traka: 10, 12 i 45 mm jedan za drugim na mjerilu 100,8 mm (najviši prag
	// 90 mm i 12 % zraka), sve očekivano, s tri praga
	if d := tijelo.Retci[0].Dijelovi; len(d) != 3 || d[0].Lijevo != 0 || d[0].Sirina != 9.9 || d[1].Lijevo != 9.9 || d[2].Lijevo != 21.8 ||
		d[2].Sirina != 44.6 || !d[0].Ocekivano || !strings.HasSuffix(d[2].Naslov, " 45 mm") {
		t.Errorf("traka kiše koja dolazi: %+v", d)
	}
	if c := tijelo.Retci[0].Crtice; len(c) != 3 || c[0].Lijevo != 39.7 || c[0].Naslov != "prag za 72 h: tri puta godišnje, 40 mm" {
		t.Errorf("pragovi na traci: %+v", c)
	}
	if o := tijelo.Retci[0].Ocekivano; !strings.HasPrefix(o, "očekivano: do ") || strings.Count(o, " · ") != 2 || !strings.HasSuffix(o, " 45\u00a0mm") ||
		tijelo.Retci[0].Opis != o+"; prag za 72 h 40 mm" {
		t.Errorf("dani uz traku: %q, opis %q", o, tijelo.Retci[0].Opis)
	}
	if tijelo.ImaPaloNaTraci() || tijelo.ImaPaloNaTraciMobitel() || !tijelo.ImaOcekivanoNaTraci() {
		t.Error("ključ uz kišu koja tek dolazi objašnjava palu")
	}
	var html bytes.Buffer
	if err := novaOkolinaNaslovne(t).h.tmpl.ExecuteTemplate(&html, "karticaNaslovne", k); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.String(), `<li class="kisa-redak kisa-narancasto kisa-dolazi">`) ||
		!strings.Contains(html.String(), `<span class="kisa-redak-dolazi">`+recenica+`</span>`) ||
		!strings.Contains(html.String(), "Palo u zadnja 72 h po međuslivovima") || strings.Contains(html.String(), "pala oborina") ||
		!strings.Contains(html.String(), "očekivana oborina") || strings.Contains(html.String(), `<span class="kisa-redak-palo"></span>`) {
		t.Errorf("kartica bez retka za 72 h: %s", html.String())
	}
	// prag 0 mm znači da praga nema, pa nema ni crtice na traci
	bez := sliv(0, 45)
	bez.Pragovi.Dan3[2] = 0
	if c := redakDolazi(bez, sadNaslovne).Crtice; len(c) != 2 {
		t.Errorf("crtice bez trećeg praga: %+v", c)
	}
	// žuti međusliv kojem 72 h daje narančasto: rečenica je u njegovom retku
	zut := sliv(1, 45)
	k = karticaJacihOborina(kisaSlivovaPodaci{Izdano: sadNaslovne, Slivovi: []SlivUKisi{zut}, Upozorenja: []SlivUKisi{zut}}, sadNaslovne)
	if r := k.Podaci.(KisaNaslovne).Retci; len(r) != 1 || r[0].Dolazi != recenica || r[0].Klasa != "kisa-zuto" || len(k.Redovi) != 1 {
		t.Errorf("žuti međusliv: %+v", r)
	}
	if z := k.Podaci.(KisaNaslovne); !z.ImaPaloNaTraci() || !z.ImaPaloNaTraciMobitel() {
		t.Error("ključ uz palu kišu je ne objašnjava")
	}
	// narančasti ostaje bez rečenice, a kad ni 72 h ne prelaze prag, nema ni
	// retka
	nar := sliv(2, 45)
	k = karticaJacihOborina(kisaSlivovaPodaci{Izdano: sadNaslovne, Slivovi: []SlivUKisi{nar}, Upozorenja: []SlivUKisi{nar}}, sadNaslovne)
	if r := k.Podaci.(KisaNaslovne).Retci; len(r) != 1 || r[0].Dolazi != "" {
		t.Errorf("ista razina: %+v", r)
	}
	if m := karticaJacihOborina(kisaSlivovaPodaci{Izdano: sadNaslovne, Slivovi: []SlivUKisi{sliv(0, 5)}}, sadNaslovne); m.Prazno == nil {
		t.Errorf("72 h ispod praga: %+v", m)
	}
}

// Malo mjesta na disku stoji prvo na kartici Sustav, istim riječima kao u
// e-pošti, s poveznicom na Prostor na disku; vidi se i izvan mreže
func TestKarticaSustavaMaloMjestaNaDisku(t *testing.T) {
	d := DiskRazmjene{Poruka: "Na disku računala Ured s bazom ostalo je 8,2 GB (6 % diska).",
		Savjet: "Oslobodi mjesto na tom disku. Ako ne znaš kako, javi administratoru."}
	k := karticaSustava(RazmjenaStanje{Disk: []DiskRazmjene{d}}, nil, sadNaslovne)
	if len(k.Redovi) != 2 {
		t.Fatalf("redovi: %+v", k.Redovi)
	}
	r := k.Redovi[0]
	if r.Glavno != d.Poruka || r.Sporedno != d.Savjet || !r.Hitno || r.URL != "/administracija/potrosnja#pot-disk" {
		t.Errorf("disk: %+v", r)
	}
	if k.Redovi[1].Glavno != "Razmjena: računalo nije u mreži" {
		t.Errorf("razmjena nije ispod diska: %+v", k.Redovi[1])
	}
}

// Vodostaj upisan preko objekta stoji na letvi objekta, a objekt ga za prikaz
// posudi. Kartica Vodostaji pokazuje samo redak letve, ne i isti vodostaj
// još jednom kao redak objekta (prijava „Dva puta upozorenje za CS Draž”).
func TestKarticaVodostajaBezObjekata(t *testing.T) {
	ocitanje := &models.Reading{LevelCm: cmNaslovne(185), MeasuredAt: sadNaslovne.Add(-time.Hour)}
	letve := []models.GaugeSummary{
		{Name: "CS Proba", StationID: "s1", SectorID: "B", Kind: "POSTAJA", URL: "/readings/station/s1", Phase: models.PhasePrep, Latest: ocitanje},
		{Name: "CS Proba", StructureID: "o1", SectorID: "B", Kind: "crpna stanica", URL: "/readings/structure/o1", Phase: models.PhasePrep, Latest: ocitanje},
	}
	bez := func(models.GaugeSummary) *int { return nil }
	for opis, popis := range map[string][]models.GaugeSummary{"država": letve, "dežurni sektora B": letveSektora(letve, "B")} {
		k := karticaVodostaja(popis, bez, sadNaslovne)
		if len(k.Redovi) != 1 || k.Redovi[0].URL != "/readings/station/s1" || k.Vise() != "" {
			t.Errorf("%s: redaka %d, %+v, više %q", opis, len(k.Redovi), k.Redovi, k.Vise())
		}
	}
}
