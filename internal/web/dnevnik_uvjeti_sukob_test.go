package web

import (
	"context"
	"net/url"
	"path"
	"strings"
	"testing"

	"gocop/internal/models"
)

func (p *listProba) ucitajList(t *testing.T) *models.JournalSheet {
	t.Helper()
	sh, err := p.journalRepo.GetSheet(context.Background(), path.Base(p.put))
	if err != nil || sh == nil {
		t.Fatalf("učitavanje lista: %v", err)
	}
	return sh
}

// Dvije osobe otvore isti list; druga promijeni osoblje, strojeve, ocjenu i
// opis, a prva samo ekipu. Spremanje prve osobe ne smije vratiti tuđe
// izmjene na staro.
func TestUvjetiListaDvaKorisnikaRazlicitaPolja(t *testing.T) {
	p := novaListProba(t)
	poc := p.uvjeti(t)
	poc.Set("conditions", "sunčano")
	poc.Set("staff_name", "STROJAR")
	poc.Set("staff_n", "2")
	poc.Set("machine_name", "TRIMER")
	poc.Set("machine_n", "1")
	poc.Set("rating", "4")
	poc.Set("rating_note", "dobro")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", poc), "success"); m == "" {
		t.Fatal("početno spremanje nije uspjelo")
	}

	prva := p.uvjeti(t)
	druga := p.uvjeti(t)

	druga.Set("conditions", "kiša")
	druga.Set("temperature", "14")
	druga.Set("weather_edited", "1")
	druga.Set("rating", "2")
	druga.Set("rating_note", "blato na nasipu")
	druga.Set("staff_name", "STROJAR")
	druga.Set("staff_n", "5")
	druga.Set("machine_name", "BAGER do 70kW")
	druga.Set("machine_n", "2")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", druga), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("druga osoba: %q", m)
	}

	prva.Set("label", "ekipa istok")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", prva), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("prva osoba: %q", m)
	}

	sh := p.ucitajList(t)
	if sh.Label != "ekipa istok" || sh.Conditions != "kiša" || sh.Temperature == nil || *sh.Temperature != 14 ||
		sh.Rating != 2 || sh.RatingNote != "blato na nasipu" || sh.Staff != "STROJAR:5" || sh.Machines != "BAGER do 70kW:2" {
		t.Errorf("neočekivano stanje lista: %+v", sh)
	}
}

// Kad obje osobe promijene isto polje, spremi se ono što je osoba upravo
// upisala, a poruka kaže koje je polje u međuvremenu promijenila druga
// osoba i što je ondje pisalo. Ispražnjeno polje Vodostaji ne smije
// obrisati broj koji je u međuvremenu upisala druga osoba.
func TestUvjetiListaDvaKorisnikaIstoPolje(t *testing.T) {
	p := novaListProba(t)
	poc := p.uvjeti(t)
	poc.Set("label", "ekipa 1")
	poc.Set("conditions", "oblačno")
	poc.Set("staff_name", "STROJAR")
	poc.Set("staff_n", "2")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", poc), "success"); m == "" {
		t.Fatal("početno spremanje nije uspjelo")
	}

	prva := p.uvjeti(t)
	druga := p.uvjeti(t)

	// Druga osoba promijeni osoblje, isprazni ekipu i upiše nove vodostaje
	druga.Set("label", "")
	druga.Set("staff_name", "STROJAR")
	druga.Set("staff_n", "4")
	druga.Set("water_levels", "Primjerovo: 305 cm")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", druga), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("druga osoba: %q", m)
	}

	// Prva osoba promijeni ekipu i osoblje, a vodostaje isprazni
	prva.Set("label", "ekipa 2")
	prva.Set("staff_name", "STROJAR")
	prva.Set("staff_n", "3")
	prva.Set("water_levels", "")
	m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", prva), "success")
	for _, dio := range []string{
		"U međuvremenu je bilo promijenjeno i: Ekipa / gradilište (bilo je prazno)",
		"Struktura osoblja (pisalo je „STROJAR: 4”)",
		"Polje Vodostaji nije ispražnjeno jer je ondje u međuvremenu upisano „Primjerovo: 305 cm”.",
	} {
		if !strings.Contains(m, dio) {
			t.Errorf("poruka ne sadrži %q: %q", dio, m)
		}
	}
	sh := p.ucitajList(t)
	if sh.Label != "ekipa 2" || sh.Staff != "STROJAR:3" {
		t.Errorf("upis prve osobe nije spremljen: label=%q staff=%q", sh.Label, sh.Staff)
	}
	if sh.WaterLevels != "Primjerovo: 305 cm" {
		t.Errorf("ispražnjeno polje obrisalo je tuđe vodostaje: %q", sh.WaterLevels)
	}
}

// Nitko ništa: otvoren obrazac poslan bez izmjena ostavlja zapis identičan,
// uključivo nezaokružene brojeve prilika i izvor prilika, te ne dira tuđe
// izmjene napravljene u međuvremenu.
func TestUvjetiListaNitkoNista(t *testing.T) {
	p := novaListProba(t)
	// Postavimo točne decimalne brojeve i tekstove
	sh := p.ucitajList(t)
	temp, wind, prec := 17.46, 3.3, 1.24
	sh.Label, sh.Conditions, sh.Rating, sh.RatingNote = "ekipa A", "toplo", 4, "u redu"
	sh.Temperature, sh.WindFrom, sh.Precipitation = &temp, &wind, &prec
	sh.WeatherSource, sh.Staff, sh.Machines = "OPEN_METEO", "STROJAR:2", "TRIMER:1"
	if err := p.journalRepo.SaveSheet(context.Background(), sh); err != nil {
		t.Fatal(err)
	}

	prije := *p.ucitajList(t)
	f := p.uvjeti(t)
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("nitko ništa: %q", m)
	}
	poslije := *p.ucitajList(t)
	if poslije.Label != prije.Label || poslije.Conditions != prije.Conditions ||
		poslije.Rating != prije.Rating || poslije.RatingNote != prije.RatingNote ||
		poslije.Staff != prije.Staff || poslije.Machines != prije.Machines ||
		poslije.WeatherSource != "OPEN_METEO" ||
		*poslije.Temperature != temp || *poslije.WindFrom != wind || *poslije.Precipitation != prec {
		t.Errorf("zapis promijenjen bez izmjena:\nprije:   %+v\nposlije: %+v", prije, poslije)
	}

	// Druga osoba promijeni ekipu i osoblje, a prva pošalje neizmijenjeni obrazac f
	druga := p.uvjeti(t)
	druga.Set("label", "ekipa B")
	druga.Set("staff_name", "VOZAČ")
	druga.Set("staff_n", "3")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", druga), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("druga osoba: %q", m)
	}
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("prva osoba bez izmjena: %q", m)
	}
	zadnji := p.ucitajList(t)
	if zadnji.Label != "ekipa B" || zadnji.Staff != "VOZAČ:3" {
		t.Errorf("neizmijenjen obrazac pregazio je tuđe izmjene: label=%q staff=%q", zadnji.Label, zadnji.Staff)
	}
}

// Stari obrazac bez novih skrivenih polja radi kao dosad: sprema poslana
// polja, čuva točne neizmijenjene prilike i ne prijavljuje sukobe.
func TestUvjetiListaStariObrazac(t *testing.T) {
	p := novaListProba(t)
	sh := p.ucitajList(t)
	temp := 12.4
	sh.Temperature, sh.WeatherSource = &temp, "OPEN_METEO"
	sh.Staff = "STROJAR:4"
	if err := p.journalRepo.SaveSheet(context.Background(), sh); err != nil {
		t.Fatal(err)
	}

	stari := url.Values{
		"label":           {"stara ekipa"},
		"conditions":      {"oblačno"},
		"temperature":     {"12"},
		"water_levels":    {"Primjerovo: 321 cm"},
		"vodostaji_prije": {"Primjerovo: 321 cm"},
		"rating":          {"3"},
		"rating_note":     {"napomena"},
		"staff_name":      {"STROJAR"},
		"staff_n":         {"2"},
		"machine_name":    {"TRIMER"},
		"machine_n":       {"1"},
	}
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", stari), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("stari obrazac: %q", m)
	}
	got := p.ucitajList(t)
	if got.Label != "stara ekipa" || got.Conditions != "oblačno" || got.Rating != 3 ||
		got.RatingNote != "napomena" || got.Staff != "STROJAR:2" || got.Machines != "TRIMER:1" ||
		got.Temperature == nil || *got.Temperature != 12.4 || got.WeatherSource != "OPEN_METEO" {
		t.Errorf("stari obrazac: %+v", got)
	}
}

// Isto dvaput poslano (npr. ponovljeni zahtjev) ne prijavljuje lažni sukob.
func TestUvjetiListaIstoDvaputPoslano(t *testing.T) {
	p := novaListProba(t)
	f := p.uvjeti(t)
	f.Set("label", "ekipa jug")
	f.Set("staff_name", "STROJAR")
	f.Set("staff_n", "3")
	f.Set("rating", "4")
	f.Set("temperature", "19")

	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("prvo slanje: %q", m)
	}
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("drugo slanje: %q", m)
	}
	sh := p.ucitajList(t)
	if sh.Label != "ekipa jug" || sh.Staff != "STROJAR:3" || sh.Rating != 4 || sh.Temperature == nil || *sh.Temperature != 19 {
		t.Errorf("nakon dvostrukog slanja: %+v", sh)
	}
}

// Razmaci i prijelomi retka (CRLF) u skrivenim i tekstnim poljima te
// redoslijed/razmaci stavki ne smiju lažno označiti polje kao promijenjeno.
func TestUvjetiListaRazmaciICRLF(t *testing.T) {
	p := novaListProba(t)
	sh := p.ucitajList(t)
	sh.Label = "ekipa 1"
	sh.Conditions = "sunčano,\ntoplo"
	sh.Staff = "STROJAR:2;VOZAČ:1"
	if err := p.journalRepo.SaveSheet(context.Background(), sh); err != nil {
		t.Fatal(err)
	}
	f := p.uvjeti(t)
	// Simulacija preglednika: hidden nosi CRLF, text je izbacio prijelom retka
	f.Set("conditions_prije", "sunčano,\r\ntoplo")
	f.Set("conditions", "sunčano,toplo")
	f.Set("label_prije", "ekipa 1\r\n")
	f.Set("label", "  ekipa   1 ")
	f.Set("staff_prije", "STROJAR:2;VOZAČ:1\r\n")
	f["staff_name"] = []string{"vozač", "  STROJAR "}
	f["staff_n"] = []string{"1", "2"}

	// Druga osoba promijeni ekipu, uvjete i osoblje
	druga := p.uvjeti(t)
	druga.Set("label", "ekipa 2")
	druga.Set("conditions", "kiša")
	druga.Set("staff_name", "STROJAR")
	druga.Set("staff_n", "5")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", druga), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("druga osoba: %q", m)
	}

	// Prva pošalje f (samo razmaci/CRLF razlika -> ništa nije dirano)
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m != "Uvjeti na listu su spremljeni." {
		t.Fatalf("prva osoba: %q", m)
	}
	got := p.ucitajList(t)
	if got.Label != "ekipa 2" || got.Conditions != "kiša" || got.Staff != "STROJAR:5" {
		t.Errorf("razmaci/CRLF pregazili su tuđe izmjene: label=%q cond=%q staff=%q", got.Label, got.Conditions, got.Staff)
	}

	// Ocjena 1 bez obrazloženja odbija se s porukom greške
	nem := p.uvjeti(t)
	nem.Set("rating", "1")
	nem.Set("rating_note", "")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", nem), "error"); !strings.Contains(m, "obrazloženje je obvezno") {
		t.Errorf("ocjena 1 bez obrazloženja: %q", m)
	}
}
