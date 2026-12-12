package repository

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// potpisan zadaje čvoru potpisnika, kao pokrenuti program. Prekodiranje pri
// pokretanju potpisane verzije ne dira, i baš to je ovdje važno.
func potpisan(n *cvor) *cvor {
	n.rec.PostaviPotpisnika(func(ledger.Version) (string, string, error) {
		return "potpis-" + n.ime, "kljuc-" + n.ime, nil
	})
	return n
}

// pokreniPonovno radi s bazom što i pokretanje programa: shema s
// prekodiranjem oznaka, pa obnova površine iz knjige
func pokreniPonovno(t *testing.T, n *cvor) {
	t.Helper()
	if err := db.InitSchema(n.db); err != nil {
		t.Fatalf("%s: shema pri pokretanju: %v", n.ime, err)
	}
	if _, err := ReplaySurface(ctxRaz, n.db, n.rec); err != nil {
		t.Fatalf("%s: obnova površine pri pokretanju: %v", n.ime, err)
	}
	if _, err := ObnoviPovrsinu(ctxRaz, n.db, n.rec); err != nil {
		t.Fatalf("%s: obnova očitanja pri pokretanju: %v", n.ime, err)
	}
}

// letvaPoSifri čita oznaku i naziv letve sa zadanom šifrom; prazno kad je
// nema. Test pada ako letva sa šifrom ima više redaka.
func letvaPoSifri(t *testing.T, n *cvor, sifra string) (id, naziv string) {
	t.Helper()
	rows, err := n.db.Query(`SELECT id, name FROM stations WHERE code = ?`, sifra)
	nuzno(t, err)
	defer rows.Close()
	for rows.Next() {
		if id != "" {
			t.Fatalf("%s: dvije letve sa šifrom %s", n.ime, sifra)
		}
		nuzno(t, rows.Scan(&id, &naziv))
	}
	nuzno(t, rows.Err())
	return id, naziv
}

// novoOcitanje upisuje izmišljeno očitanje letve s danom oznakom
func novoOcitanje(t *testing.T, n *cvor, letva string, sat int) {
	t.Helper()
	cm := 100 + sat
	nuzno(t, NewReadingRepository(n.db, n.rec).Create(ctxRaz, &models.Reading{
		StationID:  letva,
		MeasuredAt: time.Date(2026, 12, 10, sat, 0, 0, 0, time.UTC),
		LevelCm:    &cm,
		Source:     models.ReadingSourceManual,
	}))
}

// vezeLetve broji očitanja i veze s dionicama koje pokazuju na letvu, i one
// koje pokazuju na letvu koje na površini nema
func vezeLetve(t *testing.T, n *cvor, letva string) (ocitanja, dionice, sirotana int) {
	t.Helper()
	nuzno(t, n.db.QueryRow(`SELECT COUNT(*) FROM readings WHERE station_id = ?`, letva).Scan(&ocitanja))
	nuzno(t, n.db.QueryRow(`SELECT COUNT(*) FROM section_stations WHERE station_id = ?`, letva).Scan(&dionice))
	nuzno(t, n.db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM readings WHERE station_id <> '' AND station_id NOT IN (SELECT id FROM stations)) +
		(SELECT COUNT(*) FROM section_stations WHERE station_id NOT IN (SELECT id FROM stations)) +
		(SELECT COUNT(*) FROM sections WHERE code = ? AND parts NOT LIKE '%' || ? || '%')`,
		osnovaDionica, letva).Scan(&sirotana))
	return ocitanja, dionice, sirotana
}

// dionicaSLetvom spremi probnu dionicu s letvom na prvoj poddionici
func dionicaSLetvom(t *testing.T, n *cvor, letva string) {
	t.Helper()
	nuzno(t, NewSectionRepository(n.db, n.rec).SaveSection(ctxRaz, &models.Section{
		Code: osnovaDionica, AreaID: 16, SectorID: "B", Description: "probna",
		Parts: []models.SectionPart{{StationIDs: []string{letva}}},
	}))
}

// Letvu je stari program otvorio s nasumičnom oznakom. Drugo računalo je pri
// pokretanju prekodira na stalnu oznaku iz šifre, ali potpisane verzije ostaju
// pod starom. Prije popravka svaka razmjena javljala je „UNIQUE constraint
// failed: stations.code”, a izmjene letve, očitanja i dionica nisu stizale.
func TestLetvaPrekodiranaNaDrugomRacunaluPrimaIzmjene(t *testing.T) {
	sNedovrsenima(t)
	a, b := potpisan(noviCvor(t, "racunalo-a")), potpisan(noviCvor(t, "racunalo-b"))
	const sifra = "proba-nova-letva"
	stara := uuid.Must(uuid.NewV7())
	stalna := db.StableID("station", sifra).String()

	letve := NewStationRepository(a.db, a.rec)
	st := &models.Station{ID: stara, Code: sifra, Name: "Proba"}
	nuzno(t, letve.CreateStation(ctxRaz, st))
	dionicaSLetvom(t, a, stara.String())
	novoOcitanje(t, a, stara.String(), 6)
	posalji(t, a, b)

	// b pri pokretanju prekodira letvu, a potpisane verzije ostaju pod starom
	// oznakom i obnova površine ih mora proći
	pokreniPonovno(t, b)
	if id, _ := letvaPoSifri(t, b, sifra); id != stalna {
		t.Fatalf("b: letva poslije pokretanja ima oznaku %s, očekivano %s", id, stalna)
	}

	// a još radi sa starom oznakom: izmjena letve i novo očitanje
	st.Name = "Proba izmijenjena"
	nuzno(t, letve.UpdateStation(ctxRaz, st))
	novoOcitanje(t, a, stara.String(), 7)
	posalji(t, a, b)

	if id, naziv := letvaPoSifri(t, b, sifra); id != stalna || naziv != "Proba izmijenjena" {
		t.Fatalf("b: letva %s %q, očekivano %s s izmjenom", id, naziv, stalna)
	}
	if o, d, s := vezeLetve(t, b, stalna); o != 2 || d != 1 || s != 0 {
		t.Errorf("b: uz letvu %d očitanja i %d dionica, %d bez letve; očekivano 2, 1, 0", o, d, s)
	}

	// drugo pokretanje i pokretanje prvog računala ne smiju ništa slomiti
	pokreniPonovno(t, b)
	pokreniPonovno(t, a)
	if id, _ := letvaPoSifri(t, a, sifra); id != stalna {
		t.Fatalf("a: letva poslije pokretanja ima oznaku %s, očekivano %s", id, stalna)
	}
	st.ID, st.Name = uuid.MustParse(stalna), "Proba nakon pokretanja"
	nuzno(t, letve.UpdateStation(ctxRaz, st))
	novoOcitanje(t, a, stalna, 8)
	posalji(t, a, b)
	if _, naziv := letvaPoSifri(t, b, sifra); naziv != "Proba nakon pokretanja" {
		t.Errorf("b: izmjena pod stalnom oznakom nije stigla: %q", naziv)
	}
	if o, d, s := vezeLetve(t, b, stalna); o != 3 || d != 1 || s != 0 {
		t.Errorf("b: uz letvu %d očitanja i %d dionica, %d bez letve; očekivano 3, 1, 0", o, d, s)
	}
	if nedovrsen(EntityStations + "|" + stara.String()) {
		t.Error("b: verzija letve pod starom oznakom čeka među nedovršenima")
	}
}

// Računalo koje nije ponovno pokrenuto letvu briše pod starom oznakom; ono
// koje ju je prekodiralo mora je obrisati pod stalnom
func TestBrisanjeLetvePodStaromOznakomStizeNaPrekodiranu(t *testing.T) {
	sNedovrsenima(t)
	a, b := potpisan(noviCvor(t, "racunalo-a")), potpisan(noviCvor(t, "racunalo-b"))
	const sifra = "proba-brisana-letva"
	stara := uuid.Must(uuid.NewV7())
	letve := NewStationRepository(a.db, a.rec)
	nuzno(t, letve.CreateStation(ctxRaz, &models.Station{ID: stara, Code: sifra, Name: "Proba"}))
	dionicaSLetvom(t, a, stara.String())
	posalji(t, a, b)
	pokreniPonovno(t, b)

	nuzno(t, letve.DeleteStation(ctxRaz, stara))
	posalji(t, a, b)
	if id, _ := letvaPoSifri(t, b, sifra); id != "" {
		t.Fatalf("b: obrisana letva ostala je pod oznakom %s", id)
	}
	pokreniPonovno(t, b)
	if id, _ := letvaPoSifri(t, b, sifra); id != "" {
		t.Fatalf("b: obrisana letva vratila se pri pokretanju pod oznakom %s", id)
	}
}

// Nova letva odmah dobiva stalnu oznaku iz šifre, pa je pokretanje više ne
// prekodira
func TestNovaLetvaDobivaStalnuOznaku(t *testing.T) {
	n := noviCvor(t, "racunalo-a")
	st := &models.Station{Code: "proba-stalna", Name: "Proba"}
	nuzno(t, NewStationRepository(n.db, n.rec).CreateStation(ctxRaz, st))
	if want := db.StableID("station", "proba-stalna"); st.ID != want {
		t.Fatalf("nova letva ima oznaku %s, očekivano stalnu %s", st.ID, want)
	}
}

// Promjena šifre: pokretanje letvu prekodira na oznaku iz nove šifre, a
// izmjene pod starom i novom oznakom moraju stizati na oba računala, i
// prije i poslije njihova pokretanja
func TestPromjenaSifreLetveNeLomiRazmjenu(t *testing.T) {
	sNedovrsenima(t)
	a, b := potpisan(noviCvor(t, "racunalo-a")), potpisan(noviCvor(t, "racunalo-b"))
	prva := db.StableID("station", "proba-stara-sifra")
	druga := db.StableID("station", "proba-nova-sifra").String()

	letveA, letveB := NewStationRepository(a.db, a.rec), NewStationRepository(b.db, b.rec)
	st := &models.Station{ID: prva, Code: "proba-stara-sifra", Name: "Proba"}
	nuzno(t, letveA.CreateStation(ctxRaz, st))
	dionicaSLetvom(t, a, prva.String())
	novoOcitanje(t, a, prva.String(), 6)
	posalji(t, a, b)

	st.Code = "proba-nova-sifra"
	nuzno(t, letveA.UpdateStation(ctxRaz, st))
	novoOcitanje(t, a, prva.String(), 7)
	posalji(t, a, b)

	// a prekodira letvu na oznaku iz nove šifre i nastavlja pod njom; b još radi
	// sa starom oznakom
	pokreniPonovno(t, a)
	if id, _ := letvaPoSifri(t, a, "proba-nova-sifra"); id != druga {
		t.Fatalf("a: letva poslije pokretanja ima oznaku %s, očekivano %s", id, druga)
	}
	st.ID, st.Name = uuid.MustParse(druga), "Proba pod novom šifrom"
	nuzno(t, letveA.UpdateStation(ctxRaz, st))
	novoOcitanje(t, a, druga, 8)
	posalji(t, a, b)
	if id, naziv := letvaPoSifri(t, b, "proba-nova-sifra"); id != prva.String() || naziv != "Proba pod novom šifrom" {
		t.Fatalf("b: letva %s %q, očekivano %s s izmjenom", id, naziv, prva)
	}
	if o, _, s := vezeLetve(t, b, prva.String()); o != 3 || s != 0 {
		t.Errorf("b prije pokretanja: uz letvu %d očitanja, %d bez letve; očekivano 3, 0", o, s)
	}

	// b se pokrene, mijenja letvu i šalje natrag
	pokreniPonovno(t, b)
	st.Name = "Proba s drugog računala"
	nuzno(t, letveB.UpdateStation(ctxRaz, st))
	posalji(t, b, a)
	for _, n := range []*cvor{a, b} {
		if id, naziv := letvaPoSifri(t, n, "proba-nova-sifra"); id != druga || naziv != "Proba s drugog računala" {
			t.Errorf("%s: letva %s %q, očekivano %s s izmjenom s b", n.ime, id, naziv, druga)
		}
		if o, d, s := vezeLetve(t, n, druga); o != 3 || d != 1 || s != 0 {
			t.Errorf("%s: uz letvu %d očitanja i %d dionica, %d bez letve; očekivano 3, 1, 0", n.ime, o, d, s)
		}
		if id, _ := letvaPoSifri(t, n, "proba-stara-sifra"); id != "" {
			t.Errorf("%s: stara šifra se vratila pod oznakom %s", n.ime, id)
		}
	}
	pokreniPonovno(t, a)
	pokreniPonovno(t, b)
}
