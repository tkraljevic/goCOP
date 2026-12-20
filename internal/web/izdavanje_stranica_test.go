package web

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/config"
	"gocop/internal/models"
	"gocop/internal/ulaganje"
)

func vrataZaTest() UvozPageData {
	return UvozPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		PodaciDir:   "vodostaji",
	}
}

// Dok posao traje, stranica mora nositi njegov broj — bez toga preglednik ne
// zna koga pitati i traka stoji prazna.
func TestVrataCrtajuTrakuDokPosaoTraje(t *testing.T) {
	d := vrataZaTest()
	d.PosaoID, d.PosaoNaziv = "abc-1", "Izgradnja letve vukovar"
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{`data-posao="abc-1"`, "posao-traka-crta", "posao-dnevnik",
		"Izgradnja letve vukovar"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	// Dok posao traje ne nudi se novo izdavanje: arhiva se upravo mijenja.
	if strings.Contains(html, "/administracija/izdavanje") {
		t.Error("gumb za izdavanje se nudi dok gradnja još traje")
	}
}

// Prijedlog izdanja mora reći i staro i novo izdanje i otisak — inače čovjek
// ne vidi zašto bi broj uopće skočio.
func TestPrijedlogIzdanjaPokazujeSkokIOtisak(t *testing.T) {
	d := vrataZaTest()
	d.IzdavanjeRadi = true
	d.IzdanjeLetva = "vukovar"
	d.Izdanja = &arhiva.IzvjestajIzdanja{
		Probno: true, Mapa: "pakete", Promijenjenih: 1,
		Redci: []arhiva.RedIzdanja{{Letva: "vukovar", Prije: 2, Izdanje: 3, Novo: true,
			Otisak: "b2ed34cc", Zapisa: 808495, Od: "1900-01-01", Do: "2026-09-11"}},
	}
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{"v2 → v3", "b2ed34cc", "808.495", "Izdaj vukovar",
		`action="/administracija/izdavanje"`} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
}

// Kad se ništa nije promijenilo, gumb za izdavanje te letve se ne nudi: izdanje
// bez promjene sadržaja je isti paket pod novim brojem.
func TestBezPromjeneNemaGumbaZaIzdavanje(t *testing.T) {
	d := vrataZaTest()
	d.IzdavanjeRadi = true
	d.IzdanjeLetva = "vukovar"
	d.Izdanja = &arhiva.IzvjestajIzdanja{
		Probno: true, Mapa: "pakete", Istih: 1,
		Redci: []arhiva.RedIzdanja{{Letva: "vukovar", Prije: 2, Izdanje: 2, Otisak: "a7036846"}},
	}
	html := iscrtaj(t, "uvoz_niza.html", d)
	if !strings.Contains(html, "v2 nepromijenjeno") {
		t.Error("stranica ne kaže da je nepromijenjeno")
	}
	if strings.Contains(html, `action="/administracija/izdavanje"`) {
		t.Error("nudi se izdavanje iako se ništa nije promijenilo")
	}
}

// Čvor bez mape za izdavanje ne smije nuditi izdavanje; on arhivu prima, ne daje.
func TestCvorKojiNeIzdajeNemaOdjeljak(t *testing.T) {
	d := vrataZaTest()
	html := iscrtaj(t, "uvoz_niza.html", d)
	if strings.Contains(html, "Izdanja arhive") {
		t.Error("čvor koji ne izdaje ipak nudi izdavanje")
	}
}

// Bez prijedloga se pokazuje što katalog već ima, da se vidi stanje prije klika.
func TestKatalogSeVidiIBezProvjere(t *testing.T) {
	d := vrataZaTest()
	d.IzdavanjeRadi = true
	d.Katalog = arhiva.Katalog{Inacica: 2, Izdao: "cop-osijek-node",
		Nastalo: time.Date(2026, 9, 11, 9, 30, 0, 0, time.UTC),
		Paketi:  []arhiva.UPaketu{{Letva: "vukovar", Izdanje: 2}, {Letva: "batina", Izdanje: 2}}}
	d.KatalogNastalo = "11.09.2026. 11:30"
	// stranica pokazuje punu putanju mape, onu koju čvor stvarno koristi
	d.Paketi = MapaArhive{config.Mapa{Kljuc: "pakete", Zadano: "pakete", Puna: "/arhiva/pakete", Postoji: true}}
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{"Izdanja arhive", "cop-osijek-node", "11.09.2026. 11:30", "/arhiva/pakete"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
}

// Kad je mapa paketa drugdje, stranica to kaže i ne nudi ni provjeru ni
// izdavanje. Pregled s praznim katalogom, npr. iz stare kartice, ne pokazuje
// „novo · v1” za letve koje čvor odavno izdaje.
func TestMapaPaketaDrugdjeNeNudiIzdavanje(t *testing.T) {
	d := vrataZaTest()
	d.IzdavanjeRadi = true
	d.Izdanja = &arhiva.IzvjestajIzdanja{Probno: true, Mapa: "pakete", Promijenjenih: 1,
		Redci: []arhiva.RedIzdanja{{Letva: "vukovar", Izdanje: 1, Novo: true, Otisak: "b2ed34cc"}}}
	d.Paketi = MapaArhive{config.Mapa{Kljuc: "pakete", Zadano: "pakete", Puna: "/projekt/data/pakete",
		Prijedlog: "/projekt/pakete", Postavke: "/projekt/data/gocop.toml"}}
	html := htmlUTekst(iscrtaj(t, "uvoz_niza.html", d))
	for _, want := range []string{"Mapa paketa nije pronađena.", "/projekt/data/pakete",
		"Dok se to ne riješi, paketi se ne izdaju.",
		"Ako je to mapa paketa ovog računala, upiši pakete = '/projekt/pakete' u /projekt/data/gocop.toml"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	for _, ne := range []string{"novo · v1", "/administracija/izdavanje", "Provjeri sve letve"} {
		if strings.Contains(html, ne) {
			t.Errorf("stranica ipak ima %q", ne)
		}
	}
}

// Datoteka koja pokriva uže razdoblje od zatečenog niza pri zamjeni odnese
// ostatak, jer upis briše stariju datoteku istog niza. Na Dalju je to bilo
// 36.477 satnih vrijednosti iz 1986.–2004. Stranica to mora reći prije klika.
func TestUzaDatotekaUpozoravaStoBiOdnijela(t *testing.T) {
	d := vrataZaTest()
	d.Ime = "satni.csv"
	d.Pogodak = &Pogodak{Razdjelnik: ";", Zaglavlje: []string{"stupac 1", "stupac 2"},
		Uzorak: [][]string{{"1. 1.2005 0", "291"}}}
	d.Prijedlg = UvozNiza{Letva: "dalj", Sliv: "dunav", Izvor: "his2000",
		Velicina: "vodostaj", Vrsta: "satni", Zona: "Europe/Zagreb", Nacin: "dopuni"}
	d.Redaka, d.Od, d.Do = 189146, "01.01.2005.", "31.07.2026."
	d.Zatecen = &ZatecenNiz{Redaka: 211776, Od: "31.12.1985.", Do: "31.12.2024.",
		IzvanNov: 36477, OdIzvan: "31.12.1985.", DoIzvan: "31.12.2004."}

	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{"Niz već postoji", "211.776", "36.477",
		"31.12.1985. – 31.12.2004.", `value="dopuni"`, `value="zamijeni"`} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	// Dopuna mora biti unaprijed odabrana: ona ne može ništa odnijeti.
	i := strings.Index(html, `value="dopuni"`)
	j := strings.Index(html[i:], ">")
	if !strings.Contains(html[i:i+j], "checked") {
		t.Error("dopuna nije unaprijed odabrana")
	}
}

// Niz kojeg u stablu još nema ne treba izbor: nema se što izgubiti.
func TestNoviNizNemaIzboraNacina(t *testing.T) {
	d := vrataZaTest()
	d.Ime = "satni.csv"
	d.Pogodak = &Pogodak{Razdjelnik: ";", Zaglavlje: []string{"a", "b"}}
	d.Prijedlg = UvozNiza{Letva: "nova", Sliv: "dunav", Izvor: "his2000",
		Velicina: "vodostaj", Vrsta: "satni"}
	html := iscrtaj(t, "uvoz_niza.html", d)
	if strings.Contains(html, "Niz već postoji") {
		t.Error("novi niz nudi izbor dopune i zamjene")
	}
}

// zateceno mora prebrojati baš one vrijednosti koje nova datoteka ne pokriva,
// jer se po tom broju odlučuje hoće li se zamijeniti ili dopuniti.
func TestZatecenoBrojiSamoOnoStoNovaDatotekaNema(t *testing.T) {
	koren := t.TempDir()
	u := UvozNiza{Sliv: "dunav", Letva: "dalj", Izvor: "his2000",
		Velicina: "vodostaj", Vrsta: "satni"}

	// U stablu: 1.1.2004. i 1.1.2005., po jedan sat.
	staro := []arhiva.Redak{
		{Vrijeme: time.Date(2004, 1, 1, 0, 0, 0, 0, models.Zagreb), Vrijednost: 100},
		{Vrijeme: time.Date(2005, 1, 1, 0, 0, 0, 0, models.Zagreb), Vrijednost: 200},
	}
	if _, err := arhiva.Upisi(koren, u.Sliv, u.Letva, u.Izvor, u.Velicina, u.Vrsta, staro); err != nil {
		t.Fatal(err)
	}

	// Nova datoteka počinje tek 2005. — 2004. bi zamjena odnijela.
	novi := []arhiva.Redak{
		{Vrijeme: time.Date(2005, 1, 1, 0, 0, 0, 0, models.Zagreb), Vrijednost: 201},
		{Vrijeme: time.Date(2006, 1, 1, 0, 0, 0, 0, models.Zagreb), Vrijednost: 300},
	}
	z := zateceno(koren, u, novi)
	if z == nil {
		t.Fatal("zatečeni niz nije pronađen")
	}
	if z.Redaka != 2 {
		t.Errorf("zatečeno %d vrijednosti", z.Redaka)
	}
	if z.IzvanNov != 1 {
		t.Errorf("izvan nove datoteke %d, a mora biti 1", z.IzvanNov)
	}
	if z.OdIzvan != "01.01.2004." || z.DoIzvan != "01.01.2004." {
		t.Errorf("razdoblje koje bi se izgubilo: %s – %s", z.OdIzvan, z.DoIzvan)
	}

	// Datoteka koja pokriva sve zatečeno ne prijeti ničim.
	sve := append([]arhiva.Redak{staro[0]}, novi...)
	if z2 := zateceno(koren, u, sve); z2 == nil || z2.IzvanNov != 0 {
		t.Errorf("datoteka koja sve pokriva javlja gubitak: %+v", z2)
	}

	// Niz kojeg u stablu nema uopće nema što javiti.
	if z3 := zateceno(koren, UvozNiza{Sliv: "dunav", Letva: "nova", Izvor: "his2000",
		Velicina: "vodostaj", Vrsta: "satni"}, novi); z3 != nil {
		t.Errorf("nepostojeći niz javio %+v", z3)
	}
}

// Druga vrata: očitanja iz programa. Pregled mora razdvojiti dojavu od onoga
// što je čovjek očitao na letvi — pri maloj vodi je ručno očitanje jedina
// neovisna provjera onoga što telemetrija javlja.
func TestUlaganjeRazdvajaDojavuOdRucnog(t *testing.T) {
	d := vrataZaTest()
	d.UlaganjeRadi = true
	d.UlLetva, d.UlOd, d.UlDo = "batina", "2026-09-01", "2026-09-11"
	d.Ulaganje = &ulaganje.Pregled{
		Postaja: models.Station{Name: "Batina", Code: "batina"},
		Ukupno:  87, Mjereno: 78, Rucno: 9, Sumnjivo: 2, NepouzdanoRucno: 3, BezVrijednosti: 1, SBiljeskom: 5,
		Izvor: "cop", IzvorRucnog: "cop-rucno", Vrsta: "satni", VrstaRucnog: "satni",
	}
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{"Očitanja iz programa", "Batina", "cop-rucno",
		"Dojavljeno", "Ručno s letve", "Sumnjivo", "S bilješkom"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	// Sumnjivo se ne ulaže i to mora pisati, inače bi u arhivi izgledalo kao
	// mjerenje.
	if !strings.Contains(html, "ne ulaže se") {
		t.Error("ne piše da se sumnjivo ne ulaže")
	}
	// ručno koje svježa arhiva ne bi uložila broji se odvojeno od sumnjivog
	// (nalaz pregleda #1113)
	if !strings.Contains(html, "Ručno bez pouzdane vrijednosti") || !strings.Contains(html, "3 — ostaje u programu. Ne ulaže se vodostaj uz procjenu,") ||
		!strings.Contains(html, "preračunato ručno očitanje ne ulaže se uopće") {
		t.Error("ne piše koliko se ručnih ne ulaže i zašto")
	}
}

// Pospremanje briše, pa mora tražiti potvrdu i stajati odvojeno od ulaganja.
func TestPospremanjeTraziPotvrdu(t *testing.T) {
	d := vrataZaTest()
	d.UlaganjeRadi = true
	d.Pospremivo = []ulaganje.ZaPospremanje{
		{StationID: "abc", Letva: "vukovar", Naziv: "Vukovar", Broj: 128, Oznake: "2026-09-10"},
	}
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{"Uloženo, čeka pospremanje", "vukovar", "128",
		"onsubmit=\"return confirm(", "/administracija/ulaganje/pospremi"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
}

// Čvor koji ne može ulagati ne smije nuditi ta vrata.
func TestCvorBezStablaNemaUlaganja(t *testing.T) {
	d := vrataZaTest()
	html := iscrtaj(t, "uvoz_niza.html", d)
	if strings.Contains(html, "Očitanja iz programa") {
		t.Error("čvor koji ne ulaže ipak nudi ulaganje")
	}
}

// Niz koji je ostao u arhivi bez datoteke mora se vidjeti, s brojem vrijednosti
// koje su ušle u spojeni niz — po tome se vidi šteti li ili samo leži.
func TestSirotanSeVidiSaSvojimUcinkom(t *testing.T) {
	d := vrataZaTest()
	d.Sirotani = []arhiva.Sirotan{
		{Letva: "batina", Izvor: "cop-rucno", Velicina: "vodostaj", Vrsta: "jutarnji",
			Zapisa: 1, USpoju: 11},
	}
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, want := range []string{"Nizovi bez datoteke u stablu", "cop-rucno", "jutarnji",
		"u spojenom nizu", "/administracija/uvoz-niza/makni-niz", "return confirm("} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
}

// Dionice se unose u nizu, pa obrazac nudi upis i odmah sljedeću, a šifru
// predlaže unaprijed. Bez toga je svaka od 63 dionice sektora B dva klika i
// jedan izbor područja dalje nego što treba.
func TestObrazacDioniceNudiSljedecu(t *testing.T) {
	d := SectionPageData{
		CurrentUser:     &models.User{FullName: "P"},
		Permissions:     &models.UserPermissions{IsGlobalAdmin: true},
		Section:         models.Section{AreaID: 34, SectorID: "B", Parts: []models.SectionPart{{Seq: 1}}},
		PredlozenaSifra: "B.34.3",
	}
	html := iscrtaj(t, "section_form.html", d)
	for _, want := range []string{`name="dalje"`, "Upiši i sljedeću", `value="B.34.3"`,
		"prvi slobodan broj"} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac nema %q", want)
		}
	}

	// Pri uređivanju postojeće dionice nema smisla nuditi sljedeću.
	d.IsEdit = true
	d.Section.Code = "B.34.2"
	html = iscrtaj(t, "section_form.html", d)
	if strings.Contains(html, `name="dalje"`) {
		t.Error("uređivanje nudi „i sljedeću“")
	}
}

// Dnevnici se ne miješaju: dežurni zapisnik COP-a i dnevnik usluge održavanja
// nemaju isti sadržaj ni istog voditelja. Razdjelnica ih dijeli u skupine
// Obrana, Teren, Usluge, Kronologija i Propisi (Odluke (25. 11. 2026.), O3),
// a naslov piše u gornjoj traci.
func TestRazdjelnicaDnevnikaDijeliTriVrste(t *testing.T) {
	html := iscrtaj(t, "dnevnici_izbor.html", JournalPageData{
		CurrentUser: &models.User{FullName: "P", IsGlobalAdmin: true},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		BrojCOP:     13, BrojA02: 2, BrojIzvjesca: 4, CitaCOP: true,
	})
	for _, want := range []string{
		`data-naziv-stranice="Dokumenti"`, "Dnevnik COP-a", "Plan dežurstava", "Dnevna izvješća", "Dnevnik usluga A.02", "Dnevnik usluga A.03",
		"/dnevnici/popis?vrsta=OBRANA", "/dnevnici/popis?vrsta=DEZURSTVA", "/izvjesca", "/dnevnici/popis?vrsta=ODRZAVANJE_A02", "/dnevnici/popis?vrsta=ODRZAVANJE_A03",
		"zapisnik centra", ">13<", ">4<", "Rješenja i obavijesti", "/akti", "Vodočuvarski dnevnik", "/vodocuvar", "/prijave", "/dogadjanja",
		">Obrana</h3>", ">Teren</h3>", ">Usluge</h3>", ">Kronologija</h3>", ">Propisi</h3>", `href="/propisi"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("razdjelnica nema %q", want)
		}
	}
	for _, nesmije := range []string{"Dnevnici usluga", "page-title", "Čeka tebe"} {
		if strings.Contains(html, nesmije) {
			t.Errorf("razdjelnica ima %q", nesmije)
		}
	}
	// Svaki od deset redaka ima ikonu: akti, COP, dežurstva, izvješća,
	// vodočuvarski dnevnik, prijave, A.02, A.03, događanja i propisi.
	if n := len(regexp.MustCompile(`<a class="redak"[^>]*>\s*<svg`).FindAllString(html, -1)); n != 10 {
		t.Errorf("ikona na %d redaka, a ima ih deset", n)
	}
	// Broj stoji samo uz COP, dežurstva, izvješća, A.02 i A.03, kao dosad.
	if n := strings.Count(html, `class="redak-vrijednost"`); n != 5 {
		t.Errorf("brojeva na razdjelnici: %d, a ima ih pet", n)
	}
	// Tko ne čita dnevnike COP-a, ne vidi ni njih ni plan dežurstava, a
	// skupina Obrana ostaje zbog akata i izvješća.
	bezCOP := iscrtaj(t, "dnevnici_izbor.html", JournalPageData{
		CurrentUser: &models.User{FullName: "P", Duties: []models.Duty{{Role: models.RoleServiceLeaderForeman, IsActive: true}}},
		Permissions: &models.UserPermissions{},
	})
	for _, nesmije := range []string{"vrsta=OBRANA", "vrsta=DEZURSTVA"} {
		if strings.Contains(bezCOP, nesmije) {
			t.Errorf("osoba bez dnevnika COP-a vidi %q", nesmije)
		}
	}
	if !strings.Contains(bezCOP, ">Obrana</h3>") || !strings.Contains(bezCOP, "/izvjesca") {
		t.Error("osoba bez dnevnika COP-a nema skupinu Obrana")
	}
	// Strojar i skladištar vodočuvarski dnevnik ne vide uopće, pa nestaje
	// i skupina Teren
	for _, uloga := range []models.Role{models.RoleMachinist, models.RoleWarehouseKeeper} {
		html := iscrtaj(t, "dnevnici_izbor.html", JournalPageData{
			CurrentUser: &models.User{FullName: "P", Duties: []models.Duty{{Role: uloga, IsActive: true}}},
			Permissions: &models.UserPermissions{},
		})
		if strings.Contains(html, "/vodocuvar") || strings.Contains(html, "/prijave") {
			t.Errorf("%s vidi redak vodočuvarskog dnevnika ili prijava", uloga)
		}
		if strings.Contains(html, ">Teren</h3>") {
			t.Errorf("%s vidi praznu skupinu Teren", uloga)
		}
	}
}

// Popis zna koju vrstu pokazuje: naslov, povratak i gumb za novi dnevnik
// moraju je nositi, inače se s razdjelnice padne natrag u pomiješan popis.
// Dnevnik COP-a se otvara svojim obrascem, ne naslovnicom usluge — i samo
// onome tko vodi neki centar.
func TestPopisDnevnikaNosiSvojuVrstu(t *testing.T) {
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Vrsta:       "OBRANA",
		Area:        &models.Area{ID: 34, Name: "Međudržavne rijeke"},
		CanManage:   true,
	}
	sektori := []models.Sector{{ID: "B", Name: "Sektor B — Dunav i donja Drava"}, {ID: "C", Name: "Sektor C — Gornja Sava"}}
	sad := time.Date(2026, 10, 26, 10, 0, 0, 0, models.Zagreb)
	d.StranicaCOP = slozenaStranicaCOP(sektori, "", nil, nil, sad)
	html := iscrtaj(t, "dnevnici.html", d)
	for _, want := range []string{"Dnevnik COP-a</h1>", `href="/dnevnici"`, "operateri", "Svi sektori: preventivna obrana"} {
		if !strings.Contains(html, want) {
			t.Errorf("popis nema %q", want)
		}
	}
	for _, nesmije := range []string{"kind=OBRANA", "novi-cop"} {
		if strings.Contains(html, nesmije) {
			t.Errorf("popis bez centra za otvaranje nudi %q", nesmije)
		}
	}
	// Voditelj centra B otvara dnevnik u svom sektoru, a u tuđem ne.
	centri := []models.Centar{{Sektor: "B", Naziv: "COP Osijek"}}
	d.CentriZaOtvaranje = centri
	d.StranicaCOP = slozenaStranicaCOP(sektori, "B", nil, centri, sad)
	html = iscrtaj(t, "dnevnici.html", d)
	if !strings.Contains(html, `href="/dnevnici/novi-cop?centar=B">Otvori dnevnik COP-a`) {
		t.Error("voditelj centra nema gumb za novi dnevnik COP-a")
	}
	if !strings.Contains(html, "Sektor B: preventivna obrana") {
		t.Error("sektor bez otvorenog dnevnika nije u preventivnoj obrani")
	}
	d.StranicaCOP = slozenaStranicaCOP(sektori, "C", nil, centri, sad)
	if html = iscrtaj(t, "dnevnici.html", d); strings.Contains(html, "novi-cop") {
		t.Error("voditelj centra B otvara dnevnik u sektoru C")
	}
}

// Stranica sektora: otvoren dnevnik je traka aktivne obrane s gumbom, a
// zaključeni, ovjereni i prijepisi idu u tablicu ranijih s kalendarskim
// brojem dana i stanjem.
func TestStranicaSektoraCOP(t *testing.T) {
	dan := func(g, m, d int) *time.Time {
		t := time.Date(g, time.Month(m), d, 9, 0, 0, 0, models.Zagreb)
		return &t
	}
	sad := time.Date(2026, 10, 26, 10, 0, 0, 0, models.Zagreb)
	js := []models.Journal{
		{ID: "otv", CentarSektor: "B", Title: "Dnevnik COP-a, 2026.", StartedAt: dan(2026, 10, 12), DezurniID: "u1", DezurniIme: "Marko Primjer", DezurniOd: dan(2026, 10, 26)},
		{ID: "ovj", CentarSektor: "B", Title: "Dnevnik COP-a, ožujak 2026.", StartedAt: dan(2026, 3, 14), EndedAt: dan(2026, 5, 3), ZakljucenoAt: dan(2026, 5, 4)},
		{ID: "zak", CentarSektor: "B", Title: "Dnevnik COP-a, 2025.", StartedAt: dan(2025, 4, 9), EndedAt: dan(2025, 4, 21)},
		{ID: "pri", CentarSektor: "B", Title: "Dnevnik COP-a, 2010.", StartedAt: dan(2010, 5, 17), EndedAt: dan(2010, 5, 31), Reconstruction: true},
	}
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Vrsta:       models.JournalKindDefense,
		StranicaCOP: slozenaStranicaCOP([]models.Sector{{ID: "B", Name: "Sektor B — Dunav i donja Drava"}}, "B", js, nil, sad),
	}
	html := iscrtaj(t, "dnevnici.html", d)
	for _, want := range []string{
		"Sektor B: aktivna obrana", "Dnevnik COP-a, 2026. · od 12. 10. 2026. · 15 dana · dežura Marko Primjer", `href="/dnevnici/otv">Otvori dnevnik`,
		"Raniji dnevnici · Sektor B",
		"14. 3. 2026. – 3. 5. 2026.", `data-stupac="Dani">51<`, ">ovjeren<",
		">zaključen, čeka ovjeru<", `class="oznaka-stanja pozor">prijepis iz uveza<`,
		`aria-pressed="true">B · Dunav i donja Drava<`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica sektora nema %q", want)
		}
	}
	if strings.Contains(html, "preventivna obrana") {
		t.Error("sektor s otvorenim dnevnikom je u preventivnoj obrani")
	}
	if strings.Contains(html, `href="/dnevnici/ovj">Otvori dnevnik`) {
		t.Error("ovjeren dnevnik stoji u traci aktivne obrane")
	}
}

// Obrazac dnevnika COP-a: centar i početak, bez izvođača i nadzora. Pri
// izmjeni se centar ne mijenja — dnevnik je njegov.
func TestObrazacDnevnikaCOPa(t *testing.T) {
	pocetak := time.Date(2026, 9, 11, 0, 0, 0, 0, models.Zagreb)
	d := JournalPageData{
		CurrentUser:       &models.User{FullName: "P"},
		Permissions:       &models.UserPermissions{IsGlobalAdmin: true},
		CentriZaOtvaranje: []models.Centar{{Sektor: "B", Naziv: "COP Osijek"}, {Sektor: "D", Naziv: "COP Slavonski Brod"}},
		Journal:           &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "B", Year: 2026, StartedAt: &pocetak},
	}
	html := iscrtaj(t, "dnevnik_cop_form.html", d)
	for _, want := range []string{`action="/dnevnici/novi-cop"`, `<option value="B" selected>COP Osijek`, `value="2026-09-11"`, "Otvori dnevnik"} {
		if !strings.Contains(html, want) {
			t.Errorf("obrazac nema %q", want)
		}
	}
	for _, nesmije := range []string{"Izvođač", "Nadzor", "contractor"} {
		if strings.Contains(html, nesmije) {
			t.Errorf("obrazac dnevnika COP-a nudi %q", nesmije)
		}
	}

	d.IsEdit = true
	d.Journal.ID, d.Journal.CentarNaziv = "dn-1", "COP Osijek"
	html = iscrtaj(t, "dnevnik_cop_form.html", d)
	if !strings.Contains(html, `action="/dnevnici/dn-1"`) || !strings.Contains(html, "Spremi zaglavlje") {
		t.Error("izmjena ne ide na dnevnik")
	}
	if strings.Contains(html, `name="centar"`) {
		t.Error("izmjena nudi promjenu centra")
	}
}

// Dnevnik COP-a nema listova ni naloga: dežurstvo teče danima, a zapis nosi
// vrijeme, onoga tko je javio i tekst.
func TestDnevnikCOPPokazujeZapisePoDanima(t *testing.T) {
	kad := time.Date(2009, 6, 29, 7, 15, 0, 0, models.Zagreb)
	dan := time.Date(2009, 6, 29, 0, 0, 0, 0, models.Zagreb)
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Journal: &models.Journal{ID: "dn-1", Kind: models.JournalKindDefense,
			CentarSektor: "B", Title: "Dnevnik COP-a, lipanj 2009.", Year: 2009,
			Reconstruction: true, Notes: "Prijepis iz digitaliziranog uveza."},
		Dani: []DanZapisa{{Dan: dan, Zapisi: []models.JournalEntry{
			{Kind: models.EntryKindDuty, Text: "Dežurstvo 07:00 – 15:00",
				HappenedAt: &dan, ReportedBy: "Ana Anić"},
			{Kind: models.EntryKindNote, Text: "vodostaj Batina u 07:00 +551",
				HappenedAt: &kad, ReportedBy: "Marko Marić"},
		}}},
	}
	html := iscrtaj(t, "dnevnik_cop.html", d)
	for _, want := range []string{
		"pon 29. 6. 2009.", "07:15", "Marko Marić", "vodostaj Batina",
		"Ana Anić", "zapis-smjena", "Prijepis iz uveza",
		"ispraviti na mjestu",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	// Građevinskog ovdje nema: ni listova, ni izvođača, ni naloga.
	for _, nesmije := range []string{"Novi list", "Izvođač", "Otvoreni nalozi"} {
		if strings.Contains(html, nesmije) {
			t.Errorf("zapisnik dežurstva nudi %q", nesmije)
		}
	}
}

// Živi dnevnik ne nudi ispravak na mjestu: ondje je zapis sam dokument.
func TestZiviDnevnikNeNudiPrepravak(t *testing.T) {
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Journal: &models.Journal{ID: "dn-2", Kind: models.JournalKindDefense,
			CentarSektor: "B", Title: "Dnevnik COP-a"},
	}
	html := iscrtaj(t, "dnevnik_cop.html", d)
	if strings.Contains(html, "ispraviti na mjestu") {
		t.Error("živi dnevnik nudi prepravak zapisa")
	}
	if !strings.Contains(html, "još nema zapisa") {
		t.Error("prazan dnevnik to ne kaže")
	}
}

// Obrazac za zapis stoji na kraju dnevnika, samo onome tko smije pisati, s
// vrstama dežurstva. Zaključen dnevnik ga nema i kaže zašto.
func TestDnevnikCOPNudiObrazacZaZapis(t *testing.T) {
	dan := time.Date(2026, 9, 11, 0, 0, 0, 0, models.Zagreb)
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "Dežurni Operater"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Journal: &models.Journal{ID: "dn-3", Kind: models.JournalKindDefense,
			CentarSektor: "B", Title: "Dnevnik COP-a, 2026.", StartedAt: &dan},
		Today: "2026-09-11", Sada: "07:15",
		CanWrite: true, CanManage: true, CanSupervise: true, AllowedKinds: models.EntryKindsCOP,
		Dani: []DanZapisa{{Dan: dan, Zapisi: []models.JournalEntry{
			{ID: "z1", Number: 1, Kind: models.EntryKindReport, Text: "vodostaj", HappenedAt: &dan}}}},
	}
	html := iscrtaj(t, "dnevnik_cop.html", d)
	for _, want := range []string{
		`action="/dnevnici/dn-3/zapisi"`, `id="novi-zapis"`, `value="2026-09-11"`, `value="07:15"`,
		`<option value="DOJAVA">Dojava`, `<option value="DEZURSTVO">Dežurstvo`,
		"Upisuje Dežurni Operater", `/dnevnici/dn-3/upisi/z1/storno`, `/dnevnici/dn-3/edit`, "otvoren",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("dnevnik nema %q", want)
		}
	}
	if strings.Contains(html, `value="RAD"`) || strings.Contains(html, `value="NALOG"`) {
		t.Error("zapisnik dežurstva nudi građevinske vrste")
	}

	// Bez prava: ni obrasca ni storna, zapisi se vide.
	d.CanWrite, d.CanManage, d.AllowedKinds = false, false, nil
	html = iscrtaj(t, "dnevnik_cop.html", d)
	for _, nesmije := range []string{`id="novi-zapis"`, "/storno", "/edit"} {
		if strings.Contains(html, nesmije) {
			t.Errorf("čitatelj dobiva %q", nesmije)
		}
	}
	if !strings.Contains(html, "vodostaj") {
		t.Error("čitatelj ne vidi zapise")
	}

	// Zaključen: umjesto obrasca stoji zašto ga nema.
	d.CanWrite, d.AllowedKinds = true, models.EntryKindsCOP
	d.Journal.EndedAt = &dan
	html = iscrtaj(t, "dnevnik_cop.html", d)
	if !strings.Contains(html, "zaključen") {
		t.Error("zaključen dnevnik to ne kaže")
	}
}

// Dnevnici COP-a ne idu preko branjenog područja: vezani su na centar i
// područje im je prazno, pa ih popis po području nikad nije našao — stranica
// je izgledala prazno iako je u bazi trinaest dnevnika.
func TestPopisCOPNeTraziPodrucje(t *testing.T) {
	pocetak := time.Date(2009, 6, 28, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2009, 6, 30, 0, 0, 0, 0, models.Zagreb)
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Vrsta:       models.JournalKindDefense,
		Areas:       []models.Area{{ID: 15}, {ID: 34}},
		Journals: []models.Journal{{
			ID: "dn-1", Kind: models.JournalKindDefense, CentarSektor: "B",
			Title: "Dnevnik COP-a, lipanj 2009.", Year: 2009,
			Reconstruction: true, SheetCount: 3, LastSheetOn: "2009-06-30",
			StartedAt: &pocetak, EndedAt: &kraj,
		}},
	}
	d.Journals[0].CentarNaziv = "COP Osijek"
	d.StranicaCOP = slozenaStranicaCOP([]models.Sector{{ID: "B", Name: "Sektor B — Dunav i donja Drava"}}, "", d.Journals, nil, kraj)

	html := iscrtaj(t, "dnevnici.html", d)
	for _, want := range []string{"Dnevnik COP-a, lipanj 2009.", "28. 6. 2009. – 30. 6. 2009.", "prijepis iz uveza",
		"COP Osijek", `href="/dnevnici/popis?centar=B&amp;vrsta=OBRANA"`} {
		if !strings.Contains(html, want) {
			t.Errorf("popis nema %q", want)
		}
	}
	// Bira se po centru, ne po području: dnevnik COP-a nije ničijeg područja.
	if strings.Contains(html, `id="area"`) {
		t.Error("popis dnevnika COP-a nudi birač područja")
	}
	// Centar se zove svojim imenom; "sektor B" traži da netko zna koji je to.
	if strings.Contains(html, "sektor B") {
		t.Error("centar se predstavlja oznakom sektora umjesto imenom")
	}
	// Ni pojam lista, jer dežurstvo teče danima.
	if strings.Contains(html, "listova") {
		t.Error("dnevnik COP-a broji listove")
	}
}

// Zaglavlje dnevnika COP-a je isto na Zapisima, Planu i Obračunu: povratak
// na sektor, stanje, kalendarski dani i kartice samo po pravu. Tko vidi samo
// zapise, nema trake kartica.
func TestZaglavljeDnevnikaCOP(t *testing.T) {
	pocetak := time.Date(2026, 10, 12, 8, 0, 0, 0, models.Zagreb)
	d := JournalPageData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{},
		Journal:     &models.Journal{ID: "dn-1", Kind: models.JournalKindDefense, CentarSektor: "B", CentarNaziv: "COP Osijek", Title: "Dnevnik COP-a, 2026.", StartedAt: &pocetak},
		KarticaCOP:  "zapisi",
		DanaCOP:     15,
	}
	html := iscrtaj(t, "dnevnik_cop.html", d)
	for _, want := range []string{
		`href="/dnevnici/popis?vrsta=OBRANA&amp;centar=B" class="povratna-poveznica">← Dnevnik COP-a`,
		`class="oznaka-stanja obrub">otvoren<`, "Dežurstvo centra: COP Osijek, Sektor B · od 12. 10. 2026. · 15 dana",
		"Nitko ne dežura.", "Sektor B: aktivna obrana",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("zaglavlje nema %q", want)
		}
	}
	if strings.Contains(html, "cop-kartice") {
		t.Error("tko vidi samo zapise, dobiva traku kartica")
	}
	d.VidiPlan, d.KarticaCOP = true, "plan"
	html = iscrtaj(t, "dnevnik_dezurstva.html", d)
	for _, want := range []string{`aria-current="page">Plan dežurstava<`, `href="/dnevnici/dn-1">Zapisi<`, `data-naziv-stranice="Plan dežurstava"`} {
		if !strings.Contains(html, want) {
			t.Errorf("plan nema %q", want)
		}
	}
	if strings.Contains(html, "/obracun") {
		t.Error("kartica Obračun bez prava na obračun")
	}
}
