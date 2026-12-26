package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

func citajJedanRedakCSV(t *testing.T, csv string, postojeca map[uuid.UUID]models.Reading) RedakOcitanja {
	t.Helper()
	redci, err := citajOcitanja([]byte(csv), postojeca)
	if err != nil || len(redci) != 1 {
		t.Fatalf("čitanje retka: %+v (%v)", redci, err)
	}
	return redci[0]
}

func provjeriZadnjaDva(t *testing.T, redci [][]string, ocekivano []string) {
	t.Helper()
	n := len(redci[0])
	for i, zeli := range ocekivano {
		if got := redci[i+1][n-2] + "|" + redci[i+1][n-1]; got != zeli {
			t.Errorf("redak %d led: %q, treba %q", i+1, got, zeli)
		}
	}
}

func provjeriKrugBezIzmjena(t *testing.T, sadrzaj []byte, postojeca map[uuid.UUID]models.Reading) {
	t.Helper()
	ucitano, err := citajOcitanja(sadrzaj, postojeca)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ucitano {
		if r.Greska != "" || r.Mijenja() {
			t.Errorf("krug bez izmjena dirnuo redak %d: greska=%q izmjene=%+v", r.Redak, r.Greska, r.Izmjene)
		}
	}
}

// Izvoz ocitanja.csv stavlja stupce led i led_posto na kraj tablice, a vraćena
// tablica bez izmjena ne mijenja nijedno očitanje (uključujući očitanje samo s
// ledom, bez vodostaja).
func TestOcitanjaCSVLedIzvozIKrug(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	posto := 25
	d1 := time.Date(2026, 1, 10, 7, 0, 0, 0, models.Zagreb)
	r1 := p.upisi(t, "dežurni", d1, 210, func(rd *models.Reading) { rd.Led, rd.LedPosto = models.LedLedohod, &posto })
	r2 := p.upisi(t, "dežurni", d1.Add(time.Hour), 215, func(rd *models.Reading) { rd.Led = models.LedObalni })
	r3 := p.upisi(t, "dežurni", d1.Add(2*time.Hour), 0, func(rd *models.Reading) { rd.LevelCm = nil; rd.Led = models.LedLedostaj })
	r4 := p.upisi(t, "dežurni", d1.Add(3*time.Hour), 220, nil)

	w := p.posalji("dežurni", http.MethodGet, "/readings/station/"+p.letva.ID.String()+"/ocitanja.csv?pogled=sve", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz: %d", w.Code)
	}
	redci := citajCSV(t, w.Body.String())
	if len(redci) != 5 || !strings.HasSuffix(strings.Join(redci[0], ";"), ";led;led_posto") {
		t.Fatalf("zaglavlje nema led;led_posto na kraju: %q", redci[0])
	}
	provjeriZadnjaDva(t, redci, []string{"ledohod|25", "obalni led|", "ledostaj|", "|"})
	provjeriKrugBezIzmjena(t, w.Body.Bytes(), map[uuid.UUID]models.Reading{r1.ID: r1, r2.ID: r2, r3.ID: r3, r4.ID: r4})
}

func testOcitanjaZaLed() (models.Reading, models.Reading, map[uuid.UUID]models.Reading) {
	kad := time.Date(2026, 1, 10, 7, 0, 0, 0, models.Zagreb)
	posto := 30
	rd := ocitanjeZaTest(kad, 210)
	rd.Led, rd.LedPosto = models.LedLedohod, &posto
	bezLeda := ocitanjeZaTest(kad.Add(time.Hour), 220)
	return rd, bezLeda, map[uuid.UUID]models.Reading{rd.ID: rd, bezLeda.ID: bezLeda}
}

// Stara tablica bez stupaca leda čuva upisani led, a prazna ćelija leda ne
// briše led nego javlja da se led briše na stranici očitanja.
func TestOcitanjaCSVLedStaraIPraznaCelija(t *testing.T) {
	rd, _, postojeca := testOcitanjaZaLed()

	stara := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		rd.ID.String() + ";2026-01-10 07:00;210;;vodočuvar;;\n"
	r := citajJedanRedakCSV(t, stara, postojeca)
	if r.Greska != "" || r.Mijenja() || r.Novo.Led != models.LedLedohod || *r.Novo.LedPosto != 30 {
		t.Fatalf("stara tablica: %+v", r)
	}

	prazan := "id;vrijeme;vodostaj_cm;led;led_posto\n" + rd.ID.String() + ";2026-01-10 07:00;210;;\n"
	if r := citajJedanRedakCSV(t, prazan, postojeca); !strings.Contains(r.Greska, "stranici očitanja") {
		t.Fatalf("prazna ćelija leda mora javiti uputu: %+v", r)
	}
}

// Neispravne vrijednosti leda i postotka javljaju grešku na retku.
func TestOcitanjaCSVLedGreske(t *testing.T) {
	_, bezLeda, postojeca := testOcitanjaZaLed()
	glava := "id;vrijeme;vodostaj_cm;led;led_posto\n"
	for _, s := range []struct{ opis, id, led, p, dio string }{
		{"nepoznata pojava", bezLeda.ID.String(), "snijeg", "", "nepoznata"},
		{"postotak nije cijeli broj", bezLeda.ID.String(), "ledohod", "25,5", "cijeli broj"},
		{"postotak bez ledohoda", bezLeda.ID.String(), "obalni led", "10", "samo uz ledohod"},
		{"postotak preko 100", bezLeda.ID.String(), "ledohod", "105", "0 do 100"},
	} {
		r := citajJedanRedakCSV(t, glava+s.id+";2026-01-10 08:00;220;"+s.led+";"+s.p+"\n", postojeca)
		if !strings.Contains(r.Greska, s.dio) {
			t.Errorf("%s: dobiveno %+v", s.opis, r)
		}
	}
}

// Djelomični stupci (samo led ili samo led_posto) ispravljaju pripadna polja.
func TestOcitanjaCSVLedDjelomicniStupci(t *testing.T) {
	rd, _, postojeca := testOcitanjaZaLed()
	samoLed := "id;vrijeme;vodostaj_cm;led\n" + rd.ID.String() + ";2026-01-10 07:00;210;obalni led\n"
	if r := citajJedanRedakCSV(t, samoLed, postojeca); r.Greska != "" || r.Novo.Led != models.LedObalni || r.Novo.LedPosto != nil {
		t.Errorf("samo stupac led: %+v", r)
	}
	samoPosto := "id;vrijeme;vodostaj_cm;led_posto\n" + rd.ID.String() + ";2026-01-10 07:00;210;45,00\n"
	if r := citajJedanRedakCSV(t, samoPosto, postojeca); r.Greska != "" || r.Novo.Led != models.LedLedohod || *r.Novo.LedPosto != 45 {
		t.Errorf("samo stupac led_posto: %+v", r)
	}
}

// Ispravak leda i postotka kroz uvoz i potvrdu upisuje novu vrijednost u bazu,
// a neispravan izravan zahtjev potvrde se odbija.
func TestOcitanjaCSVLedUvozIPotvrda(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	r1 := p.upisi(t, "dežurni", time.Date(2026, 1, 10, 7, 0, 0, 0, models.Zagreb), 210, nil)
	put := "/readings/station/" + p.letva.ID.String()

	csv := "id;vrijeme;vodostaj_cm;led;led_posto\n" + r1.ID.String() + ";2026-01-10 07:00;210;ledohod;40%\n"
	w := p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "led.csv", csv, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pregled ispravka leda: %d", w.Code)
	}
	provjeriSadrzi(t, "pregled leda", w.Body.String(), "ledohod, 40 % površine", `name="led" value="ledohod"`, `name="led_posto" value="40"`)

	forma := url.Values{"id": {r1.ID.String()}, "stanje": {stanjeOcitanja(r1)}, "polja": {"led"}, "led": {"ledohod"}, "led_posto": {"40"}}
	wPotvrda := p.posalji("dežurni", http.MethodPost, put+"/ocitanja/potvrdi", strings.NewReader(forma.Encode()), "application/x-www-form-urlencoded")
	if wPotvrda.Code != http.StatusSeeOther {
		t.Fatalf("potvrda leda: %d", wPotvrda.Code)
	}
	got, err := p.ocitanja.Get(context.Background(), r1.ID)
	if err != nil || got.Led != models.LedLedohod || *got.LedPosto != 40 {
		t.Fatalf("očitanje poslije potvrde: %+v (%v)", got, err)
	}
	provjeriOdbijenuPotvrduLeda(t, got)
}

func provjeriOdbijenuPotvrduLeda(t *testing.T, rd *models.Reading) {
	t.Helper()
	if err := primijeniLedPotvrde(rd, url.Values{"led": {""}}, 0); err == nil || !strings.Contains(err.Error(), "stranici očitanja") {
		t.Errorf("potvrda brisanja leda: %v", err)
	}
	if err := primijeniLedPotvrde(rd, url.Values{"led": {"ledohod"}, "led_posto": {"abc"}}, 0); err == nil {
		t.Error("potvrda neispravnog postotka leda mora pasti")
	}
}
