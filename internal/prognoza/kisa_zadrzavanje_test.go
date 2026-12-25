package prognoza

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// Izmišljeni pragovi i kiša: palo 18 mm, a sljedeća dva dana 25 + 8 mm daju
// 51 mm (iznad žutog praga od 50 mm); 23 + 8 mm daju 49 mm (ispod).
var (
	pragoviZadrzavanja = map[string]PragoviKise{"A": {Dan1: [3]float64{25, 32, 46}, Dan3: [3]float64{50, 69, 105}}}
	kisaIznad          = map[string]DnevniNiz{OborinaKljuc("A"): {-2: 0, -1: 1, 0: 18, 1: 25, 2: 8}}
	kisaIspod          = map[string]DnevniNiz{OborinaKljuc("A"): {-2: 0, -1: 1, 0: 18, 1: 23, 2: 8}}
)

// slivA je stanje međusliva A iz popisa
func slivA(t *testing.T, stanja []StanjeSliva) StanjeSliva {
	t.Helper()
	for _, st := range stanja {
		if st.Sliv == "A" {
			return st
		}
	}
	t.Fatal("nema međusliva A")
	return StanjeSliva{}
}

// Upaljena razina drži se dok kiša nije šest izdanja zaredom ispod praga, a
// onda se spusti.
func TestZadrzavanjeRazineKise(t *testing.T) {
	db, err := Otvori(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	izdaj := func(sat int64, kisa map[string]DnevniNiz) {
		t.Helper()
		if _, err := SpremiZapisIzdanja(db, ZapisIzdanja{Izdano: sat, Cvor: "cvor-a", Kisa: kisa}); err != nil {
			t.Fatal(err)
		}
	}
	izdaj(100, kisaIznad)
	for sat := int64(101); sat <= 106; sat++ {
		izdaj(sat, kisaIspod)
	}
	if st := slivA(t, StanjeSlivova(kisaIspod, pragoviZadrzavanja)); st.Razina != 0 {
		t.Fatalf("bez zadržavanja 49 mm mora biti ispod praga: razina %d", st.Razina)
	}

	st := slivA(t, mustStanje(t, db, 105))
	if st.Razina != 1 || !st.Zadrzano || st.Zasto != "palo i očekuje se u 72 sata" || st.Ucestalost == "" {
		t.Errorf("pet izdanja ispod praga: razina se drži, a dobio sam %+v", st)
	}
	if st := slivA(t, mustStanje(t, db, 106)); st.Razina != 0 || st.Zadrzano {
		t.Errorf("šest izdanja ispod praga: razina se spušta, a dobio sam %+v", st)
	}
	if st := slivA(t, StanjeSlivovaSZadrzavanjem(db, 100, kisaIznad, pragoviZadrzavanja)); st.Razina != 1 || st.Zadrzano {
		t.Errorf("izdanje iznad praga nije zadržano: %+v", st)
	}

	// bez ranijih izdanja razina je samo od sada
	db.Close()
	if st := slivA(t, StanjeSlivovaSZadrzavanjem(db, 105, kisaIspod, pragoviZadrzavanja)); st.Razina != 0 || st.Zadrzano {
		t.Errorf("zatvorena baza: %+v", st)
	}
}

// mustStanje je stanje uz kišu ispod praga i razine izdanja do sata sat
func mustStanje(t *testing.T, db *sql.DB, sat int64) []StanjeSliva {
	t.Helper()
	return StanjeSlivovaSZadrzavanjem(db, sat, kisaIspod, pragoviZadrzavanja)
}

// Međusliv bez podataka uživo ne dobiva razinu iz ranijih izdanja, a niža
// ranija razina ne spušta višu.
func TestZadrziRazine(t *testing.T) {
	stanja := []StanjeSliva{{Sliv: "A", Ima: true, Razina: 2, Zasto: "sad"}, {Sliv: "B"}}
	ranija := []StanjeSliva{{Sliv: "A", Razina: 1, Zasto: "prije"}, {Sliv: "B", Razina: 3}}
	ZadrziRazine(stanja, ranija)
	if stanja[0].Razina != 2 || stanja[0].Zasto != "sad" || stanja[0].Zadrzano {
		t.Errorf("viša razina sada ostaje: %+v", stanja[0])
	}
	if stanja[1].Razina != 0 || stanja[1].Zadrzano {
		t.Errorf("bez podataka nema zadržane razine: %+v", stanja[1])
	}
}

// Kad su dva ranija izdanja dala istu razinu iz različitog razloga, razlog je
// uvijek iz novijeg: o njemu ovisi što kartica pokazuje na traci.
func TestRazlogZadrzaneRazineJeIzNovijegIzdanja(t *testing.T) {
	db, err := Otvori(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	izdaj := func(sat int64, k DnevniNiz) {
		if _, err := SpremiZapisIzdanja(db, ZapisIzdanja{Izdano: sat, Cvor: "a", Kisa: map[string]DnevniNiz{OborinaKljuc("A"): k}}); err != nil {
			t.Fatal(err)
		}
	}
	prag := map[string]PragoviKise{"A": {Dan1: [3]float64{25, 32, 46}, Dan3: [3]float64{50, 69, 105}}}
	izdaj(100, DnevniNiz{-2: 0, -1: 0, 0: 33})
	izdaj(101, DnevniNiz{-2: 10, -1: 32, 0: 28})
	sada := map[string]DnevniNiz{OborinaKljuc("A"): {-2: 0, -1: 0, 0: 2}}
	for range 40 {
		if st := slivA(t, StanjeSlivovaSZadrzavanjem(db, 102, sada, prag)); st.Razina != 2 || !st.Zadrzano || st.Zasto != "palo u zadnja 72 sata" {
			t.Fatalf("zadržana razina: %d %v %q", st.Razina, st.Zadrzano, st.Zasto)
		}
	}
}
