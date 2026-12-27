package web

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gocop/internal/models"
)

func cmP(v int) *int { return &v }

func ocitanjeZaTest(kad time.Time, cm int) models.Reading {
	return models.Reading{ID: uuid.New(), MeasuredAt: kad.UTC(), LevelCm: cmP(cm),
		Source: models.ReadingSourceManual, Observer: "vodočuvar"}
}

// Datoteka koja ništa ne mijenja ne smije ispasti kao izmjena svih očitanja —
// inače bi svako vraćanje izvezene datoteke prepisalo cijelu letvu.
func TestVracenaDatotekaBezIzmjenaNistaNeMijenja(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	rd := ocitanjeZaTest(kad, -118)
	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-09-07 08:00;-118;;vodočuvar;;\n"

	redci, err := citajOcitanja([]byte(csv), map[uuid.UUID]models.Reading{rd.ID: rd})
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 {
		t.Fatalf("redaka %d", len(redci))
	}
	if redci[0].Mijenja() {
		t.Errorf("nepromijenjen redak proglašen izmjenom: %v", redci[0].Izmjene)
	}
}

// Izvoz piše vrijeme bez sekundi. Vraćena datoteka s istom minutom ne smije
// biti izmjena vremena, niti očitanju obrisati sekunde.
func TestVrijemeBezSekundiNijeIzmjena(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 37, 0, models.Zagreb)
	rd := ocitanjeZaTest(kad, -118)
	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-09-07 08:00;-118;;vodočuvar;;\n"

	redci, err := citajOcitanja([]byte(csv), map[uuid.UUID]models.Reading{rd.ID: rd})
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 {
		t.Fatalf("redaka %d", len(redci))
	}
	if redci[0].Mijenja() {
		t.Errorf("ista minuta proglašena izmjenom: %v", redci[0].Izmjene)
	}
	if !redci[0].Novo.MeasuredAt.Equal(rd.MeasuredAt) {
		t.Errorf("očitanje je izgubilo sekunde: %v → %v", rd.MeasuredAt, redci[0].Novo.MeasuredAt)
	}
}

// Noć povratka na zimsko vrijeme ima sat dvaput. Ista minuta u datoteci ne
// smije očitanje premjestiti za cijeli sat.
func TestVrijemeNocPovratkaNaZimsko(t *testing.T) {
	// prva 02:30 u noći 25. 10. 2026. (CEST, UTC+2)
	kad := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)
	rd := ocitanjeZaTest(kad, -118)
	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-10-25 02:30;-118;;vodočuvar;;\n"

	redci, err := citajOcitanja([]byte(csv), map[uuid.UUID]models.Reading{rd.ID: rd})
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || redci[0].Mijenja() {
		t.Fatalf("minuta ista, a proglašena izmjena: %+v", redci)
	}
	if !redci[0].Novo.MeasuredAt.Equal(rd.MeasuredAt) {
		t.Errorf("vrijeme se pomaklo za sat: %v → %v", rd.MeasuredAt, redci[0].Novo.MeasuredAt)
	}
}

// Ispravak vrijednosti, vremena i brisanje — sve troje zajedno.
func TestIspravakOcitanjaIzDatoteke(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	kriv := ocitanjeZaTest(kad, -18)                    // promašen predznak
	sat := ocitanjeZaTest(kad.Add(time.Hour), -119)     // upisan krivi sat
	visak := ocitanjeZaTest(kad.Add(2*time.Hour), -120) // uopće nije trebao postojati
	postojeca := map[uuid.UUID]models.Reading{kriv.ID: kriv, sat.ID: sat, visak.ID: visak}

	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		kriv.ID.String() + ";2026-09-07 08:00;-118;;vodočuvar;;\n" +
		sat.ID.String() + ";2026-09-07 13:00;-119;;vodočuvar;;\n" +
		visak.ID.String() + ";2026-09-07 10:00;-120;;vodočuvar;;da\n"

	redci, err := citajOcitanja([]byte(csv), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	po := map[uuid.UUID]RedakOcitanja{}
	for _, r := range redci {
		po[r.ID] = r
	}
	if v := po[kriv.ID]; len(v.Izmjene) != 1 || v.Izmjene[0].Polje != "vodostaj" ||
		*v.Novo.LevelCm != -118 {
		t.Errorf("predznak nije ispravljen: %+v", v.Izmjene)
	}
	if v := po[sat.ID]; len(v.Izmjene) != 1 || v.Izmjene[0].Polje != "vrijeme" ||
		v.Novo.LocalTime().Hour() != 13 {
		t.Errorf("sat nije ispravljen: %+v", v.Izmjene)
	}
	if v := po[visak.ID]; !v.Brisati {
		t.Error("redak označen za brisanje nije prepoznat")
	}
	// Vrijednost se ne smije promijeniti na retku koji se briše
	if v := po[visak.ID]; len(v.Izmjene) != 0 {
		t.Error("redak za brisanje ne bi trebao nositi i izmjene")
	}
}

// Datoteka s druge letve, izmišljen identifikator ili isti redak dvaput —
// sve to mora stati kao greška, a ne tiho promijeniti krivo očitanje.
func TestDatotekaKojaNePripadaLetvi(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	rd := ocitanjeZaTest(kad, -118)
	tudji := uuid.New()
	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		tudji.String() + ";2026-09-07 08:00;-118;;;;\n" +
		"nije-uuid;2026-09-07 09:00;-119;;;;\n" +
		rd.ID.String() + ";2026-09-07 08:00;-100;;;;\n" +
		rd.ID.String() + ";2026-09-07 08:00;-90;;;;\n"

	redci, err := citajOcitanja([]byte(csv), map[uuid.UUID]models.Reading{rd.ID: rd})
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 4 {
		t.Fatalf("redaka %d", len(redci))
	}
	if !strings.Contains(redci[0].Greska, "nema na ovoj letvi") {
		t.Errorf("tuđe očitanje: %q", redci[0].Greska)
	}
	if redci[1].Greska == "" {
		t.Error("neispravan identifikator prošao bez greške")
	}
	if redci[2].Greska != "" {
		t.Errorf("ispravan redak odbijen: %q", redci[2].Greska)
	}
	if !strings.Contains(redci[3].Greska, "dvaput") {
		t.Errorf("ponovljeni redak: %q", redci[3].Greska)
	}
}

// Excel voli sam prepraviti stupce. Ono što od njega izađe mora se i dalje
// čitati, a ono što ne razumijemo mora stati, ne pogoditi.
func TestExcelOblici(t *testing.T) {
	for _, p := range []struct {
		ulaz string
		sat  int
	}{
		{"2026-09-07 08:00", 8},
		{"07.09.2026 08:00", 8},
		{"7.9.2026. 08:00", 8},
		{"2026-09-07 08:00:00", 8},
	} {
		got, err := vrijemeOcitanja(p.ulaz)
		if err != nil {
			t.Errorf("%q: %v", p.ulaz, err)
			continue
		}
		if got.In(models.Zagreb).Hour() != p.sat {
			t.Errorf("%q dalo sat %d", p.ulaz, got.In(models.Zagreb).Hour())
		}
	}
	if _, err := vrijemeOcitanja("prošli utorak"); err == nil {
		t.Error("neprepoznato vrijeme prošlo bez greške")
	}

	for _, p := range []struct {
		ulaz string
		zeli int
	}{{"-118", -118}, {"-118,00", -118}, {"118 cm", 118}, {" 45 ", 45}} {
		v, err := neobavezanCm(p.ulaz)
		if err != nil || v == nil || *v != p.zeli {
			t.Errorf("%q: %v, %v", p.ulaz, v, err)
		}
	}
	if v, err := neobavezanCm(""); err != nil || v != nil {
		t.Error("prazan vodostaj mora ostati prazan")
	}
	// pola centimetra nije vodostaj koji ova letva vodi — bolje stati nego zaokružiti
	if _, err := neobavezanCm("-118,5"); err == nil {
		t.Error("decimalni vodostaj prošao bez greške")
	}
}

// Pregled prije upisa mora pokazati staru i novu vrijednost, i ne smije
// ponuditi upis retka koji ništa ne mijenja.
func TestPregledIspravakaOcitanja(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	kriv := ocitanjeZaTest(kad, -18)
	miran := ocitanjeZaTest(kad.Add(time.Hour), -119)
	novo := kriv
	novo.LevelCm = cmP(-118)

	html := iscrtajPregledIspravaka(t, &models.Station{ID: uuid.New(), Name: "Batina", Code: "batina"}, PregledOcitanja{
		GaugeName: "Batina", BackURL: "/readings/station/x/uvoz-izvoz", Datoteka: "batina_ocitanja.csv",
		PotvrdaURL: "/readings/station/x/ocitanja/potvrdi",
		Redci: []RedakOcitanja{
			{Redak: 2, ID: kriv.ID, Staro: kriv, Novo: novo,
				Izmjene: []Izmjena{{"vodostaj", "-18 cm", "-118 cm"}}},
			{Redak: 3, ID: miran.ID, Staro: miran, Novo: miran},
		},
		Izmjena: 1, Netaknuto: 1,
	})
	for _, want := range []string{"-18 cm", "-118 cm", "batina_ocitanja.csv", "nepromijenjeno"} {
		if !strings.Contains(html, want) {
			t.Errorf("u pregledu nema %q", want)
		}
	}
	if strings.Count(html, `name="id"`) != 1 {
		t.Errorf("na upis se nudi %d redaka, a mijenja se jedan",
			strings.Count(html, `name="id"`))
	}
	if !strings.Contains(html, `action="/readings/station/x/ocitanja/potvrdi"`) {
		t.Error("obrazac ne vodi na potvrdu")
	}
	if !strings.Contains(html, `aria-current="page">Uvoz i izvoz`) || strings.Contains(html, "Pogledaj što bi se upisalo") {
		t.Error("pregled nije u kartici Uvoz i izvoz, na mjestu obrazaca")
	}
}

// iscrtajPregledIspravaka iscrtava stranicu letve s pregledom ispravaka
func iscrtajPregledIspravaka(t *testing.T, st *models.Station, p PregledOcitanja) string {
	t.Helper()
	return iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Station:     st, GaugeName: p.GaugeName, LetvaStranica: "uvoz", CanRecord: true, PregledIspravaka: &p,
	})
}

// Izvoz sužava popis na isti pogled koji je na zaslonu bio odabran.
func TestIzvozPrateOdabranoRazdoblje(t *testing.T) {
	sad := time.Now()
	sve := []models.Reading{
		ocitanjeZaTest(sad, -118),
		ocitanjeZaTest(sad.AddDate(0, 0, -40), -120),
		ocitanjeZaTest(time.Date(2024, 5, 5, 8, 0, 0, 0, models.Zagreb), -130),
	}
	if n := len(uRazdoblju(sve, "30")); n != 1 {
		t.Errorf("zadnjih 30 dana: %d očitanja", n)
	}
	if n := len(uRazdoblju(sve, "90")); n != 2 {
		t.Errorf("zadnjih 90 dana: %d očitanja", n)
	}
	if n := len(uRazdoblju(sve, "2024")); n != 1 {
		t.Errorf("godina 2024.: %d očitanja", n)
	}
	if n := len(uRazdoblju(sve, "sve")); n != 3 {
		t.Errorf("sve: %d očitanja", n)
	}
}

// Temperatura vode i izmjereni protok idu u datoteku i vraćaju se iz nje;
// starija datoteka bez tih stupaca ih ne dira.
func TestTemperaturaIProtokUDatoteci(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	temp, q := 12.5, 1250.0
	oc := ocitanjeZaTest(kad, -118)
	oc.TempC, oc.FlowM3s = &temp, &q
	postojeca := map[uuid.UUID]models.Reading{oc.ID: oc}

	if s := decimalaUDatoteku(&q); s != "1250" {
		t.Errorf("protok u datoteci: %q, bez razdjelnika tisućica", s)
	}
	if s := decimalaUDatoteku(&temp); s != "12,5" {
		t.Errorf("temperatura u datoteci: %q", s)
	}

	// ispravak temperature, protok isti
	csv := strings.Join(stupciOcitanja, ";") + "\n" +
		oc.ID.String() + ";2026-09-07 08:00;-118;;13,1;1250;vodočuvar;;;;\n"
	redci, err := citajOcitanja([]byte(csv), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || len(redci[0].Izmjene) != 1 || redci[0].Izmjene[0].Polje != "temperatura" || *redci[0].Novo.TempC != 13.1 || *redci[0].Novo.FlowM3s != 1250 {
		t.Errorf("izmjena temperature nije prepoznata: %+v", redci)
	}

	// stara datoteka bez stupaca: temperatura i protok ostaju
	stari := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		oc.ID.String() + ";2026-09-07 08:00;-118;;vodočuvar;;\n"
	redci, err = citajOcitanja([]byte(stari), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || len(redci[0].Izmjene) != 0 || redci[0].Novo.TempC == nil || *redci[0].Novo.TempC != 12.5 {
		t.Errorf("stara datoteka je dirnula temperaturu: %+v", redci)
	}

	// samo temperatura, bez vodostaja, je valjan redak
	samo := strings.Join(stupciOcitanja, ";") + "\n" +
		oc.ID.String() + ";2026-09-07 08:00;;;13,1;;vodočuvar;;;;\n"
	redci, _ = citajOcitanja([]byte(samo), postojeca)
	if len(redci) != 1 || redci[0].Greska != "" {
		t.Errorf("redak samo s temperaturom odbijen: %+v", redci)
	}
}

// Pregled ispravaka pita za pravo samo kod retka koji se stvarno mijenja, a
// redak koji već ima grešku zadržava je (Odluke (8. 10. 2026.), pitanje 9).
func TestRetciBezPravaUPregledu(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	miran, kriv := ocitanjeZaTest(kad, -118), ocitanjeZaTest(kad, -18)
	redci := []RedakOcitanja{
		{Redak: 2, ID: miran.ID, Staro: miran, Novo: miran},
		{Redak: 3, Greska: "isto očitanje dolazi dvaput u datoteci", Brisati: true},
		{Redak: 4, ID: kriv.ID, Staro: kriv, Izmjene: []Izmjena{{"vodostaj", "-18 cm", "-118 cm"}}},
		{Redak: 5, ID: kriv.ID, Staro: kriv, Brisati: true},
	}
	pitano := 0
	smije := func(odgovor bool) func(*models.Reading) bool {
		return func(rd *models.Reading) bool {
			pitano++
			if rd.ID != kriv.ID {
				t.Errorf("pitano za krivo očitanje %s", rd.ID)
			}
			return odgovor
		}
	}
	oznaciRetkeBezPrava(redci, smije(true), smije(true))
	if pitano != 2 || redci[0].Greska != "" || redci[2].Greska != "" || redci[3].Greska != "" ||
		redci[1].Greska != "isto očitanje dolazi dvaput u datoteci" {
		t.Errorf("uz pravo: pitano %d, %+v", pitano, redci)
	}
	oznaciRetkeBezPrava(redci, smije(false), smije(false))
	if redci[2].Greska != "nemaš pravo ispraviti ovo očitanje" || redci[3].Greska != "nemaš pravo brisati ovo očitanje" ||
		redci[0].Greska != "" || redci[2].Mijenja() || redci[3].Mijenja() {
		t.Errorf("bez prava: %+v", redci)
	}
}

// Vodostaj koji je na letvu upisan s objekta ne ispravlja se iz datoteke
// letve, nego na objektu, i poruka to kaže (Odluke (15. 11. 2026.)).
func TestIspravakOdrazaUPregledu(t *testing.T) {
	odraz := RedakOcitanja{Staro: models.Reading{SourceRef: models.IzvorOdrazaObjekta + "x"}, Izmjene: []Izmjena{{Polje: "vodostaj"}}}
	redci := []RedakOcitanja{odraz}
	oznaciRetkeBezPrava(redci, func(*models.Reading) bool { return true }, func(*models.Reading) bool { return true })
	if redci[0].Greska != "upisano na objektu, pa se ondje i ispravlja" {
		t.Errorf("odraz: %q", redci[0].Greska)
	}
}

// Očitanje bez izmjerenih vrijednosti (samo napomena ili samo stanje objekta /
// zapornice) prolazi neizmijenjeno izvoz→uvoz bez greške i smije mu se
// ispraviti napomena; greška je samo kad ispravak makne zadnju vrijednost ili
// zadnji sadržaj.
func TestOcitanjeSamoNapomenaIliStanjeObjektaUDatoteci(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	sVodostajem := ocitanjeZaTest(kad, 120)
	sVodostajem.Note = "visoka voda"
	samoNapomena := models.Reading{ID: uuid.New(), MeasuredAt: kad.Add(time.Hour).UTC(), Source: models.ReadingSourceManual, Observer: "Ivo Proba", Note: "letva pod ledom"}
	samoStanje := models.Reading{ID: uuid.New(), MeasuredAt: kad.Add(2 * time.Hour).UTC(), Source: models.ReadingSourceManual, Observer: "Ana Proba", StructureState: models.StructureStateStarting, Note: "radi jedna crpka"}
	samoZapornica := models.Reading{ID: uuid.New(), MeasuredAt: kad.Add(3 * time.Hour).UTC(), Source: models.ReadingSourceManual, Observer: "Ana Proba", Gate: models.GateOpen}
	prazno := models.Reading{ID: uuid.New(), MeasuredAt: kad.Add(4 * time.Hour).UTC(), Source: models.ReadingSourceManual}

	sva := []models.Reading{sVodostajem, samoNapomena, samoStanje, samoZapornica, prazno}
	postojeca := map[uuid.UUID]models.Reading{}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	cw.Comma = ';'
	if err := cw.Write(stupciOcitanja); err != nil {
		t.Fatal(err)
	}
	for _, rd := range sva {
		postojeca[rd.ID] = rd
		if err := cw.Write(redakIzvoza(rd, nil)); err != nil {
			t.Fatal(err)
		}
	}
	cw.Flush()

	// Izvezena tablica vraćena bez izmjena ne mijenja ništa i ne javlja nijednu grešku
	redci, err := citajOcitanja(buf.Bytes(), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != len(sva) {
		t.Fatalf("redaka %d, očekivano %d", len(redci), len(sva))
	}
	for _, r := range redci {
		if r.Greska != "" || r.Mijenja() {
			t.Errorf("neizmijenjen redak %s javio grešku ili izmjenu: greska=%q izmjene=%+v", r.ID, r.Greska, r.Izmjene)
		}
	}

	// Ispravak napomene na retku sa samo napomenom i brisanje napomene na retku sa stanjem objekta
	izmjeneCSV := strings.Join(stupciOcitanja, ";") + "\n" +
		samoNapomena.ID.String() + ";2026-09-07 09:00;;;;;Ivo Proba;letva oštećena;;;;;;;;;;\n" +
		samoStanje.ID.String() + ";2026-09-07 10:00;;;;;Ana Proba;;;;;;;;;;;\n"
	redci, err = citajOcitanja([]byte(izmjeneCSV), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 2 || redci[0].Greska != "" || len(redci[0].Izmjene) != 1 || redci[0].Novo.Note != "letva oštećena" {
		t.Errorf("ispravak napomene na retku bez vrijednosti: %+v", redci[0])
	}
	if redci[1].Greska != "" || len(redci[1].Izmjene) != 1 || redci[1].Novo.Note != "" {
		t.Errorf("brisanje napomene na retku sa stanjem objekta: %+v", redci[1])
	}

	// Uklanjanje zadnje mjerene vrijednosti i uklanjanje jedine napomene mora biti greška
	brisanjeCSV := strings.Join(stupciOcitanja, ";") + "\n" +
		sVodostajem.ID.String() + ";2026-09-07 08:00;;;;;vodočuvar;visoka voda;;;;;;;;;;\n" +
		samoNapomena.ID.String() + ";2026-09-07 09:00;;;;;Ivo Proba;;;;;;;;;;;\n"
	redci, err = citajOcitanja([]byte(brisanjeCSV), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 2 || !strings.Contains(redci[0].Greska, "za brisanje upiši") {
		t.Errorf("uklonjen zadnji vodostaj mora biti greška: %+v", redci[0])
	}
	if !strings.Contains(redci[1].Greska, "za brisanje upiši") {
		t.Errorf("uklonjena jedina napomena mora biti greška: %+v", redci[1])
	}
}
