package repository

import (
	"context"
	"database/sql"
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

// necitljivoBrisanje: uz tuđe brisanje koje se ne da pročitati spomenik se ne
// piše i nema greške. Nečitljiva verzija napisana ovdje jest greška.
func necitljivoBrisanje(t *testing.T, spomenik peersSpomenik, nasa ledger.Version, krivaPolja ...string) {
	t.Helper()
	for _, tudje := range append([]string{``, `{`, `[]`}, krivaPolja...) {
		if got, err := spomenik(ctxRaz, nil, ledger.Version{Payload: json.RawMessage(tudje)}, nasa); err != nil || got != nil {
			t.Errorf("tuđe brisanje %q: %s %v", tudje, got, err)
		}
	}
	if got, err := spomenik(ctxRaz, nil, nasa, ledger.Version{Payload: json.RawMessage(`{`)}); err == nil || got != nil {
		t.Errorf("nečitljiva vlastita verzija: %s %v", got, err)
	}
}

// peersSpomenik je oblik pravila (peers.SpomenikZapisa)
type peersSpomenik = func(context.Context, *sql.Tx, ledger.Version, ledger.Version) (json.RawMessage, error)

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
		got, err := SpomenikLista(ctxRaz, nil, sadrzajVerzije(t, c.tudje), nasa)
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
	got, err := SpomenikLista(ctxRaz, nil, sadrzajVerzije(t, tudje), v)
	nuzno(t, err)
	var l models.VodocuvarskiList
	nuzno(t, json.Unmarshal(got, &l))
	var polja map[string]json.RawMessage
	nuzno(t, json.Unmarshal(got, &polja))
	if len(l.Upisi) != 1 || l.Upisi[0].Tekst != poznata.Tekst || len(l.Prijave) != 1 || l.Prijave[0].ID != "p-1" ||
		len(l.Parafe) != 1 || l.Parafe[0].UserID != "r-2" || l.Opis != "obilazak" || string(polja["novo_polje"]) != "7" {
		t.Errorf("spomenik bez nepoznatog: %s", got)
	}

	// ista bilješka iz obrasca poznata je i kad su joj vrijeme i tekst drugi;
	// druga bilješka na istom listu nije
	izObrasca, ponovno := poznata, nova
	izObrasca.Oznaka, ponovno.Oznaka = "obrazac-1", "obrazac-1"
	druga := models.UpisRukovoditelja{UserID: "r-2", Ime: "Iva Ivić", Kad: kad, Tekst: "javiti stanje"}
	got, err = SpomenikLista(ctxRaz, nil, sadrzajVerzije(t, nacrt(&kad, izObrasca)), sadrzajVerzije(t, nacrt(&kad, ponovno, druga)))
	nuzno(t, err)
	l = models.VodocuvarskiList{}
	nuzno(t, json.Unmarshal(got, &l))
	if len(l.Upisi) != 1 || l.Upisi[0].Oznaka != "obrazac-1" {
		t.Errorf("bilješka iz istog obrasca: %+v", l.Upisi)
	}

	necitljivoBrisanje(t, SpomenikLista, sadrzajVerzije(t, nacrt(&kad)), `{"upisi":3}`, `{"napisano_at":"jučer"}`)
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
		got, err := SpomenikIzvornikaLista(ctxRaz, nil, sadrzajVerzije(t, models.IzvornikLista{ListID: "l-1", Otisak: "tuđi", PredanoAt: c.tudje}), nasa)
		nuzno(t, err)
		if c.pise && string(got) != string(nasa.Payload) || !c.pise && got != nil {
			t.Errorf("%s: spomenik %s", c.opis, got)
		}
	}
	necitljivoBrisanje(t, SpomenikIzvornikaLista, sadrzajVerzije(t, models.IzvornikLista{ListID: "l-1", Otisak: "naš"}), `{"otisak":3}`, `{"predano_at":"jučer"}`)
}

// Spomenik dežurstva piše se samo kad vrijede i tuđe brisanje i spomenik koji
// bi ovdje nastao. Odgovor je isti i kad je brisanje kanala prije dežurstva
// upisalo vlastiti spomenik dnevnika.
func TestSpomenikDezurstva(t *testing.T) {
	d := ovjerenSDjecom(t, time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC))
	sat := func(n int) time.Time { return d.kad.Add(time.Duration(n) * time.Hour) }
	razlog := func(n int, tekst string) string { return models.TragIspravkaNakonOvjere("Ana Anić", sat(n), tekst) }
	verzija := func(uzor ledger.Version, kad time.Time, n int, cvor, napomena string, brisanje bool) ledger.Version {
		v := uzor
		if uzor.Entity == EntityDezurstva {
			var x models.Dezurstvo
			nuzno(t, json.Unmarshal(uzor.Payload, &x))
			x.Napomena = napomena
			v.Payload = sadrzajVerzije(t, x).Payload
		}
		v.VersionID, v.NodeID, v.Archived = oznakaU(kad, n), cvor, brisanje
		return v
	}
	dnevnik, dez, ovjera := d.pocetak[0], d.pocetak[3], d.ovjera[0]
	otvoren := verzija(dnevnik, sat(-30), 50, "laptop", "", false)
	nase := verzija(dez, sat(-20), 51, "laptop", "", false)
	for _, c := range []struct {
		opis        string
		nase, tudje ledger.Version
		dnevnik     []ledger.Version
		pise        bool
	}{
		{"dnevnika nema u knjizi", nase, verzija(dez, sat(-10), 60, "ured", "", true), nil, true},
		{"neovjeren", nase, verzija(dez, sat(-10), 60, "ured", "", true), []ledger.Version{otvoren}, true},
		{"maknuto prije ovjere", nase, verzija(dez, sat(-10), 60, "ured", "", true), []ledger.Version{otvoren, ovjera}, true},
		{"bez razloga poslije ovjere", nase, verzija(dez, sat(2), 60, "ured", "", true), []ledger.Version{otvoren, ovjera}, false},
		{"bez razloga, a iznad brisanja je verzija s krivim satom", nase, verzija(dez, sat(2), 60, "ured", "", true),
			[]ledger.Version{otvoren, ovjera, verzija(dez, sat(3), 62, "treci", "", false)}, false},
		{"obična napomena nije razlog", nase, verzija(dez, sat(2), 60, "ured", "zamjena", true), []ledger.Version{otvoren, ovjera}, false},
		{"uz razlog", nase, verzija(dez, sat(2), 60, "ured", razlog(2, "krivo upisano"), true), []ledger.Version{otvoren, ovjera}, true},
		{"uz novi razlog, a kod nas je već ispravljeno", verzija(dez, sat(1), 51, "laptop", razlog(1, "krivi sati"), false),
			verzija(dez, sat(2), 60, "ured", razlog(1, "krivi sati")+"\n"+razlog(2, "krivo upisano"), true), []ledger.Version{otvoren, ovjera}, false},
		{"s cijelim dnevnikom, prije ovjere", nase, verzija(dez, sat(-10), 60, "ured", "", true),
			[]ledger.Version{otvoren, verzija(dnevnik, sat(-10), 61, "ured", "", true), ovjera}, false},
	} {
		// vlastiti spomenik dnevnika stoji odmah iza naše verzije dežurstva
		vlastiti := verzija(dnevnik, sat(-20), 70, "laptop", "", true)
		for _, uz := range [][]ledger.Version{nil, {vlastiti}} {
			c0 := noviCvor(t, "laptop")
			if _, err := c0.rec.Apply(ctxRaz, spoji([]ledger.Version{c.nase, c.tudje}, c.dnevnik, uz)); err != nil {
				t.Fatal(err)
			}
			tx, err := c0.db.BeginTx(ctxRaz, nil)
			nuzno(t, err)
			got, err := SpomenikDezurstva(ctxRaz, tx, c.tudje, c.nase)
			nuzno(t, err)
			nuzno(t, tx.Rollback())
			if c.pise && string(got) != string(c.nase.Payload) || !c.pise && got != nil {
				t.Errorf("%s, vlastitih spomenika dnevnika %d: spomenik %s", c.opis, len(uz), got)
			}
			if got, err := SpomenikDezurstva(ctxRaz, tx, c.tudje, c.nase); err == nil || got != nil {
				t.Errorf("%s: čitanje u završenoj transakciji: %s, %v", c.opis, got, err)
			}
		}
	}

	tx, err := noviCvor(t, "laptop").db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	if got, err := SpomenikDezurstva(ctxRaz, tx, verzija(dez, sat(2), 60, "ured", "", true), nase); err != nil || got != nil {
		t.Errorf("brisanja nema u knjizi: %s, %v", got, err)
	}
	nuzno(t, tx.Rollback())
	if _, err := brisanjeDezurstvaVrijedi(ctxRaz, tx, []ledger.Version{nase}, "laptop"); err == nil {
		t.Error("nečitljiva povijest dnevnika nije javljena")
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
		got, err := SpomenikDnevnika(ctxRaz, nil, c.tudje, c.nasa)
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
