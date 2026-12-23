package repository

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

func sadrzajVerzije(t *testing.T, sadrzaj any) ledger.Version {
	t.Helper()
	b, err := json.Marshal(sadrzaj)
	nuzno(t, err)
	return ledger.Version{Payload: b}
}

// Brisanje dnevnog lista: što piše u vlastitom spomeniku ovisi o tome za
// što je tuđe brisanje znalo. Osobe su izmišljene.
func TestSpomenikLista(t *testing.T) {
	kad := time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)
	uZagrebu := kad.In(models.Zagreb)
	ranije := kad.Add(-time.Hour)
	poznata := models.UpisRukovoditelja{UserID: "r-1", Ime: "Ana Anić", Kad: kad, Tekst: "obići nasip"}
	nova := models.UpisRukovoditelja{UserID: "r-1", Ime: "Ana Anić", Kad: kad.Add(time.Hour), Tekst: "provjeriti čep"}
	nacrt := func(napisano *time.Time, upisi ...models.UpisRukovoditelja) models.VodocuvarskiList {
		return models.VodocuvarskiList{ID: "l-1", UserID: "u-1", Opis: "obilazak", NapisanoAt: napisano, Upisi: upisi}
	}
	predan := func(p time.Time) models.VodocuvarskiList {
		l := nacrt(&kad)
		l.PredanoAt = &p
		return l
	}
	sve, nista := "sve", ""
	for _, c := range []struct {
		opis        string
		tudje, nasa models.VodocuvarskiList
		treba       string
	}{
		{"isti nacrt", nacrt(&kad, poznata), nacrt(&kad, poznata), sve},
		{"isti nacrt, vrijeme u drugoj zoni", nacrt(&uZagrebu, poznata), nacrt(&kad, poznata), sve},
		{"naš je nacrt stariji od obrisanog", nacrt(&kad), nacrt(&ranije), sve},
		{"naš je nacrt noviji od obrisanog", nacrt(&ranije), nacrt(&kad), nista},
		{"brisanje nacrta, a naš je list predan", nacrt(&kad), predan(kad), nista},
		{"brisanje lista drugog potpisa", predan(ranije), predan(kad), nista},
		{"brisanje istog predanog lista", predan(kad), predan(kad), sve},
	} {
		nasa := sadrzajVerzije(t, c.nasa)
		got, err := SpomenikLista(sadrzajVerzije(t, c.tudje), nasa)
		nuzno(t, err)
		if c.treba == sve && string(got) != string(nasa.Payload) || c.treba == nista && got != nil {
			t.Errorf("%s: spomenik %s", c.opis, got)
		}
	}

	// brisanje je vidjelo tekst, a ne i noviju bilješku, prijavu i parafu:
	// u spomeniku ih nema, a ostalo je isto, i polje koje program ne zna
	nas := nacrt(&kad, poznata, nova)
	nas.Prijave = []models.PrijavaNaListu{{ID: "p-1"}, {ID: "p-2"}}
	nas.Parafe = []models.Parafa{{UserID: "r-1"}, {UserID: "r-2"}}
	tudje := nacrt(&kad, poznata)
	tudje.Prijave, tudje.Parafe = nas.Prijave[:1], nas.Parafe[1:]
	v := sadrzajVerzije(t, nas)
	v.Payload = append(v.Payload[:len(v.Payload)-1:len(v.Payload)-1], []byte(`,"novo_polje":7}`)...)
	got, err := SpomenikLista(sadrzajVerzije(t, tudje), v)
	nuzno(t, err)
	var l models.VodocuvarskiList
	nuzno(t, json.Unmarshal(got, &l))
	var polja map[string]json.RawMessage
	nuzno(t, json.Unmarshal(got, &polja))
	if len(l.Upisi) != 1 || l.Upisi[0].Tekst != poznata.Tekst || len(l.Prijave) != 1 || l.Prijave[0].ID != "p-1" ||
		len(l.Parafe) != 1 || l.Parafe[0].UserID != "r-2" || l.Opis != "obilazak" || string(polja["novo_polje"]) != "7" {
		t.Errorf("spomenik bez nepoznatog: %s", got)
	}

	for _, p := range [][2]string{{`{`, `{}`}, {`{}`, `{`}} {
		if got, err := SpomenikLista(ledger.Version{Payload: json.RawMessage(p[0])}, ledger.Version{Payload: json.RawMessage(p[1])}); err == nil || got != nil {
			t.Errorf("nečitljiv sadržaj %v: %s %v", p, got, err)
		}
	}
	if got, err := listZaKojiSeZnalo(json.RawMessage(`[]`), models.VodocuvarskiList{}, models.VodocuvarskiList{}); err == nil || got != nil {
		t.Errorf("sadržaj koji nije zapis: %s %v", got, err)
	}
}

// Izvornik istog potpisa ostaje obrisan, a izvornik drugog potpisa ne
func TestSpomenikIzvornikaLista(t *testing.T) {
	kad := time.Date(2026, 10, 14, 16, 0, 0, 0, time.UTC)
	uZagrebu, kasnije := kad.In(models.Zagreb), kad.Add(time.Minute)
	for _, c := range []struct {
		opis        string
		tudje, nasa *time.Time
		pise        bool
	}{
		{"isti potpis", &uZagrebu, &kad, true},
		{"nijedan nema potpis", nil, nil, true},
		{"drugi potpis", &kasnije, &kad, false},
		{"brisanje bez potpisa", nil, &kad, false},
		{"naš bez potpisa", &kad, nil, false},
	} {
		nasa := sadrzajVerzije(t, models.IzvornikLista{ListID: "l-1", Otisak: "naš", PredanoAt: c.nasa})
		got, err := SpomenikIzvornikaLista(sadrzajVerzije(t, models.IzvornikLista{ListID: "l-1", Otisak: "tuđi", PredanoAt: c.tudje}), nasa)
		nuzno(t, err)
		if c.pise && string(got) != string(nasa.Payload) || !c.pise && got != nil {
			t.Errorf("%s: spomenik %s", c.opis, got)
		}
	}
	if got, err := SpomenikIzvornikaLista(ledger.Version{Payload: json.RawMessage(`{`)}, ledger.Version{Payload: json.RawMessage(`{}`)}); err == nil || got != nil {
		t.Errorf("nečitljiv izvornik: %s %v", got, err)
	}
}

// Spomenik s našom ovjerom piše se samo kad ovjeru nosi i tuđe brisanje
func TestSpomenikDnevnika(t *testing.T) {
	kad := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	otvoren := sadrzajVerzije(t, models.Journal{ID: "d-1"})
	ovjeren := sadrzajVerzije(t, models.Journal{ID: "d-1", ZakljucenoAt: &kad})
	for _, c := range []struct {
		opis        string
		tudje, nasa ledger.Version
		pise        bool
	}{
		{"otvoren", otvoren, otvoren, true},
		{"naš otvoren, obrisan ovjeren", ovjeren, otvoren, true},
		{"oba ovjerena", ovjeren, ovjeren, true},
		{"naš ovjeren, brisanje ne zna za ovjeru", otvoren, ovjeren, false},
	} {
		got, err := SpomenikDnevnika(c.tudje, c.nasa)
		nuzno(t, err)
		if c.pise && string(got) != string(c.nasa.Payload) || !c.pise && got != nil {
			t.Errorf("%s: spomenik %s", c.opis, got)
		}
	}
}

// Primjena javlja ErrBezRoditelja samo kad svim zapisima koji nisu prošli
// nedostaje zapis na koji se oslanjaju
func TestPrimjenaJavljaZapisBezRoditelja(t *testing.T) {
	sNedovrsenima(t)
	c := noviCvor(t, "novi-ured")
	dionica := func(kod string, n int) ledger.Version {
		return verzijaZa(t, EntitySections, kod, vid(n), models.Section{Code: kod, AreaID: 34, SectorID: "B"})
	}
	if err := primiPaket(t, c, dionica("B.34.2", 1), dionica("B.34.3", 2)); !errors.Is(err, ErrBezRoditelja) {
		t.Errorf("dionice bez područja: %v", err)
	}
	zabraniUpis(t, c, "INSERT", "sectors")
	sektor := verzijaZa(t, EntitySectors, "C", vid(3), models.Sector{ID: "C", Name: "Sektor C"})
	if err := primiPaket(t, c, sektor); err == nil || errors.Is(err, ErrBezRoditelja) {
		t.Errorf("uz drugu grešku: %v", err)
	}
}
