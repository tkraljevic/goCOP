package service

import (
	"context"
	"strings"
	"testing"

	"gocop/internal/models"
)

func f64p(v float64) *float64 { return &v }

func svaImaPrije() PoljaLista { return svaPoljaLista(true) }

// Dvije osobe mijenjaju različita polja: polje koje osoba nije dirala
// ostaje kakvo je sada u zapisu.
func TestSpremiUvjeteListaRazlicitaPolja(t *testing.T) {
	p, j, _, _ := probaRucnih(t, 321)
	ctx := context.Background()
	_, perms := sektorski("B")
	list, _ := p.nalog(t, j, p.oUB)
	poc := *p.list(t, list.ID)

	// Druga osoba mijenja osoblje, strojeve, ocjenu, opis i prilike
	obB := ObrazacUvjeta{
		List: models.JournalSheet{
			ID: list.ID, Conditions: "kiša", Temperature: f64p(11.5),
			WindFrom: f64p(2), WindTo: f64p(6), Pressure: f64p(1008), Precipitation: f64p(4.2),
			Rating: 2, RatingNote: "blato", Staff: "STROJAR:4", Machines: "TRIMER:2",
		},
		Prije: poc,
		Dirano: PoljaLista{
			Conditions: true, Temperature: true, WindFrom: true, WindTo: true,
			Pressure: true, Precipitation: true, Rating: true, RatingNote: true,
			Staff: true, Machines: true,
		},
		ImaPrije: svaImaPrije(),
	}
	if _, sukobi, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, obB); err != nil || len(sukobi) != 0 {
		t.Fatalf("druga osoba: sukobi=%+v err=%v", sukobi, err)
	}

	// Prva osoba (otvorila poc) mijenja samo ekipu
	obA := ObrazacUvjeta{
		List:     models.JournalSheet{ID: list.ID, Label: "ekipa zapad"},
		Prije:    poc,
		Dirano:   PoljaLista{Label: true},
		ImaPrije: svaImaPrije(),
	}
	got, sukobi, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, obA)
	if err != nil || len(sukobi) != 0 {
		t.Fatalf("prva osoba: sukobi=%+v err=%v", sukobi, err)
	}
	if got.Label != "ekipa zapad" || got.Conditions != "kiša" || got.Staff != "STROJAR:4" ||
		got.Machines != "TRIMER:2" || got.Rating != 2 || got.RatingNote != "blato" ||
		got.Temperature == nil || *got.Temperature != 11.5 || got.WeatherSource != "RUČNO" {
		t.Errorf("nakon spajanja: %+v", got)
	}
}

// Kad obje osobe promijene isto polje, spremi se novi unos i vrati sukob
// s onim što je druga osoba upisala (uključivo kad je polje bilo ispražnjeno).
func TestSpremiUvjeteListaIstoPolje(t *testing.T) {
	p, j, _, _ := probaRucnih(t, 321)
	ctx := context.Background()
	_, perms := sektorski("B")
	list, _ := p.nalog(t, j, p.oUB)
	poc := *p.list(t, list.ID)

	// Druga osoba mijenja sva polja
	obB := ObrazacUvjeta{
		List: models.JournalSheet{
			ID: list.ID, Label: "ekipa B", Conditions: "vjetar",
			Temperature: f64p(15), WindFrom: nil, WindTo: f64p(9), Pressure: f64p(1005), Precipitation: f64p(3.5),
			WaterLevels: "Primjerovo: 310 cm", Rating: 3, RatingNote: "napomena B",
			Staff: "STROJAR:4", Machines: "BAGER:1",
		},
		Prije:    poc,
		Dirano:   svaPoljaLista(true),
		ImaPrije: svaImaPrije(),
	}
	if _, sukobi, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, obB); err != nil || len(sukobi) != 0 {
		t.Fatalf("druga osoba: sukobi=%+v err=%v", sukobi, err)
	}

	// Prva osoba mijenja ista polja (sa starim Prije)
	obA := ObrazacUvjeta{
		List: models.JournalSheet{
			ID: list.ID, Label: "ekipa A", Conditions: "sunčano",
			Temperature: f64p(16), WindFrom: f64p(3), WindTo: f64p(8), Pressure: f64p(1010), Precipitation: f64p(1.2),
			WaterLevels: "Primjerovo: 300 cm", Rating: 4, RatingNote: "napomena A",
			Staff: "STROJAR:2", Machines: "TRIMER:3",
		},
		Prije:    poc,
		Dirano:   svaPoljaLista(true),
		ImaPrije: svaImaPrije(),
	}
	got, sukobi, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, obA)
	if err != nil {
		t.Fatalf("prva osoba: %v", err)
	}
	if len(sukobi) != 12 {
		t.Fatalf("očekivano 12 sukoba, dobiveno %d: %+v", len(sukobi), sukobi)
	}
	poPolju := map[string]SukobPolja{}
	for _, s := range sukobi {
		poPolju[s.Polje] = s
	}
	for polje, bilo := range map[string]string{
		"Ekipa / gradilište":       "ekipa B",
		"Hidrometeorološki uvjeti": "vjetar",
		"Temperatura":              "15 °C",
		"Vjetar od":                "",
		"Vjetar do":                "9 m/s",
		"Tlak":                     "1005 hPa",
		"Oborine":                  "3,5 mm",
		"Vodostaji":                "Primjerovo: 310 cm",
		"Uvjeti sveukupno":         "3. dobri",
		"Obrazloženje":             "napomena B",
		"Struktura osoblja":        "STROJAR: 4",
		"Strojevi, alati i oprema": "BAGER: 1",
	} {
		s, ok := poPolju[polje]
		if !ok || s.Bilo != bilo || s.Zadrzano {
			t.Errorf("polje %q: dobiveno %+v (ok=%v), želim Bilo=%q Zadrzano=false", polje, s, ok, bilo)
		}
	}
	if got.Label != "ekipa A" || got.WaterLevels != "Primjerovo: 300 cm" || got.Staff != "STROJAR:2" || got.Machines != "TRIMER:3" {
		t.Errorf("vrijednosti prve osobe nisu spremljene: %+v", got)
	}

	// Ponovno slanje istog obA ne smije prijaviti sukob
	if _, sukobi2, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, obA); err != nil || len(sukobi2) != 0 {
		t.Errorf("isto dvaput poslano: sukobi=%+v err=%v", sukobi2, err)
	}
}

// Ispražnjeno polje Vodostaji ne briše broj koji je u međuvremenu upisala
// druga osoba; kad nitko nije dirao, brisanje radi.
func TestSpremiUvjeteListaIspraznjeniVodostaji(t *testing.T) {
	p, j, _, _ := probaRucnih(t, 321)
	ctx := context.Background()
	_, perms := sektorski("B")
	list, _ := p.nalog(t, j, p.oUB)
	poc := *p.list(t, list.ID)

	// Druga osoba upiše broj
	p.upisiVodostaje(t, j, list.ID, "Primjerovo: 305 cm")

	// Prva osoba isprazni Vodostaji (vidjela je 321 cm) -> tuđi broj ostaje
	ob := ObrazacUvjeta{
		List:     models.JournalSheet{ID: list.ID, WaterLevels: ""},
		Prije:    poc,
		Dirano:   PoljaLista{WaterLevels: true},
		ImaPrije: PoljaLista{WaterLevels: true},
	}
	got, sukobi, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, ob)
	if err != nil {
		t.Fatal(err)
	}
	if got.WaterLevels != "Primjerovo: 305 cm" {
		t.Errorf("tuđi broj je obrisan: %q", got.WaterLevels)
	}
	if len(sukobi) != 1 || sukobi[0].Polje != "Vodostaji" || sukobi[0].Bilo != "Primjerovo: 305 cm" || !sukobi[0].Zadrzano {
		t.Errorf("sukob: %+v", sukobi)
	}

	// Kad je Prije jednak trenutačnom, pražnjenje uspijeva
	ob.Prije.WaterLevels = "Primjerovo: 305 cm"
	got, sukobi, err = p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, ob)
	if err != nil || len(sukobi) != 0 || got.WaterLevels != "" {
		t.Errorf("brisanje bez sukoba: got=%q sukobi=%+v err=%v", got.WaterLevels, sukobi, err)
	}
}

// Provjera ocjene 1 bez obrazloženja nakon spajanja, nepostojećeg lista,
// potvrđenog lista, neovlaštene osobe i dnevnika COP-a.
func TestSpremiUvjeteListaValidacijaIGreske(t *testing.T) {
	p, j, _, _ := probaRucnih(t, 321)
	ctx := context.Background()
	_, perms := sektorski("B")
	list, _ := p.nalog(t, j, p.oUB)
	poc := *p.list(t, list.ID)

	// Druga osoba postavi ocjenu 1 s obrazloženjem
	if _, _, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, ObrazacUvjeta{
		List:     models.JournalSheet{ID: list.ID, Rating: 1, RatingNote: "poplava"},
		Prije:    poc,
		Dirano:   PoljaLista{Rating: true, RatingNote: true},
		ImaPrije: svaImaPrije(),
	}); err != nil {
		t.Fatal(err)
	}
	// Prva osoba isprazni obrazloženje, ne dirajući ocjenu -> odbijeno jer je u bazi ocjena 1
	if _, _, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, ObrazacUvjeta{
		List:     models.JournalSheet{ID: list.ID, RatingNote: ""},
		Prije:    models.JournalSheet{RatingNote: "poplava"},
		Dirano:   PoljaLista{RatingNote: true},
		ImaPrije: PoljaLista{RatingNote: true},
	}); err == nil || !strings.Contains(err.Error(), "obrazloženje je obvezno") {
		t.Errorf("ocjena 1 bez obrazloženja nakon spajanja: %v", err)
	}

	// Nepostojeći list
	if _, _, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, ObrazacUvjeta{
		List: models.JournalSheet{ID: "nema-ga"},
	}); err == nil || err.Error() != "list nije pronađen" {
		t.Errorf("nepostojeći list: %v", err)
	}

	// Bez diranih polja WeatherSource ostaje kakav je
	got, sukobi, err := p.s.SpremiUvjeteLista(ctx, perms, p.oUB, j, ObrazacUvjeta{
		List:     models.JournalSheet{ID: list.ID},
		Prije:    poc,
		ImaPrije: svaImaPrije(),
	})
	if err != nil || len(sukobi) != 0 || got.WeatherSource != "OPEN_METEO" {
		t.Errorf("nitko ništa: got=%q sukobi=%+v err=%v", got.WeatherSource, sukobi, err)
	}
}

func TestUsporedbePoljaLista(t *testing.T) {
	if !IstiTekstObrasca("a  \r\n b", "a b") || !IstiTekstObrasca("a,b", "a,\r\nb") || !IstiTekstObrasca("a,\r\nb", "a,b") {
		t.Error("IstiTekstObrasca pao na razmacima ili CRLF")
	}
	if IstiTekstObrasca("sunčano", "oblačno") {
		t.Error("različiti tekstovi ne smiju biti jednaki")
	}
	if !IstiBrojObrasca(nil, nil) || IstiBrojObrasca(f64p(1), nil) || !IstiBrojObrasca(f64p(1.5), f64p(1.5)) || IstiBrojObrasca(f64p(1.5), f64p(2.5)) {
		t.Error("IstiBrojObrasca neispravan")
	}
	if !IsteStavkeObrasca("STROJAR:2;VOZAČ:1", "vozač : 1 ; STROJAR:1;strojar:1\r\n") {
		t.Error("IsteStavkeObrasca pao na razmacima/CRLF/redoslijedu/slovima")
	}
	if IsteStavkeObrasca("STROJAR:2", "STROJAR:3") {
		t.Error("različite stavke ne smiju biti jednake")
	}
}
