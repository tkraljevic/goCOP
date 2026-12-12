package repository

import (
	"context"
	"database/sql"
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

// Starija izmjena ili brisanje pod starom oznakom koje stigne kasno ne vraća
// prekodiranu letvu unatrag, kao ni pod istom oznakom: vrijedi novija
// izmjena. Oba računala završe s istom letvom.
func TestStarijaVerzijaPodStaromOznakomNeVracaLetvuUnatrag(t *testing.T) {
	for _, slucaj := range []struct {
		ime      string
		promjena func(*StationRepository, *models.Station) error
	}{
		{"izmjena", func(r *StationRepository, st *models.Station) error {
			st.Name = "Proba s prvog računala"
			return r.UpdateStation(ctxRaz, st)
		}},
		{"brisanje", func(r *StationRepository, st *models.Station) error { return r.DeleteStation(ctxRaz, st.ID) }},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			sNedovrsenima(t)
			a, b := potpisan(noviCvor(t, "racunalo-a")), potpisan(noviCvor(t, "racunalo-b"))
			const sifra = "proba-kasna-letva"
			stalna := db.StableID("station", sifra)
			letveA := NewStationRepository(a.db, a.rec)
			st := &models.Station{ID: uuid.Must(uuid.NewV7()), Code: sifra, Name: "Proba"}
			nuzno(t, letveA.CreateStation(ctxRaz, st))
			posalji(t, a, b)
			pokreniPonovno(t, b)

			nuzno(t, slucaj.promjena(letveA, st))
			kasnija := &models.Station{ID: stalna, Code: sifra, Name: "Proba s drugog računala"}
			nuzno(t, NewStationRepository(b.db, b.rec).UpdateStation(ctxRaz, kasnija))
			posalji(t, a, b)
			posalji(t, b, a)
			for _, n := range []*cvor{a, b} {
				if _, naziv := letvaPoSifri(t, n, sifra); naziv != "Proba s drugog računala" {
					t.Errorf("%s: letva %q, očekivana novija izmjena s drugog računala", n.ime, naziv)
				}
			}
			pokreniPonovno(t, b)
			if _, naziv := letvaPoSifri(t, b, sifra); naziv != "Proba s drugog računala" {
				t.Errorf("b poslije pokretanja: letva %q, očekivana novija izmjena", naziv)
			}
		})
	}
}

// Jedno računalo letvu briše pod starom oznakom, a drugo je poslije mijenja
// pod stalnom. Na računalu koje ju je obrisalo letva se vrati pod stalnom
// oznakom, a njegova očitanja ostanu pod starom, bez letve. Pokretanje
// programa ih prebaci na letvu iste šifre.
func TestOcitanjaObrisaneLetveIduZaLetvomKojaSeVratila(t *testing.T) {
	sNedovrsenima(t)
	a, b := potpisan(noviCvor(t, "racunalo-a")), potpisan(noviCvor(t, "racunalo-b"))
	const sifra = "proba-vracena-letva"
	stalna := db.StableID("station", sifra)
	letveA := NewStationRepository(a.db, a.rec)
	st := &models.Station{ID: uuid.Must(uuid.NewV7()), Code: sifra, Name: "Proba"}
	nuzno(t, letveA.CreateStation(ctxRaz, st))
	novoOcitanje(t, a, st.ID.String(), 6)
	posalji(t, a, b)
	pokreniPonovno(t, b)

	nuzno(t, letveA.DeleteStation(ctxRaz, st.ID))
	kasnija := &models.Station{ID: stalna, Code: sifra, Name: "Proba s drugog računala"}
	nuzno(t, NewStationRepository(b.db, b.rec).UpdateStation(ctxRaz, kasnija))
	posalji(t, a, b)
	posalji(t, b, a)
	pokreniPonovno(t, a)

	for _, n := range []*cvor{a, b} {
		if id, _ := letvaPoSifri(t, n, sifra); id != stalna.String() {
			t.Fatalf("%s: letva ima oznaku %q, očekivano %s", n.ime, id, stalna)
		}
		var uz, bez int
		nuzno(t, n.db.QueryRow(`SELECT COUNT(*) FILTER (WHERE station_id = ?),
			COUNT(*) FILTER (WHERE station_id NOT IN (SELECT id FROM stations)) FROM readings`, stalna.String()).Scan(&uz, &bez))
		if uz != 1 || bez != 0 {
			t.Errorf("%s: uz letvu %d očitanja, %d bez letve; očekivano 1 i 0", n.ime, uz, bez)
		}
	}
}

// Letva čija oznaka na površini nije UUID ne prima verziju pod drugom
// oznakom: verzija čeka, a letva ostaje kakva je
func TestLetvaSOznakomKojaNijeUUID(t *testing.T) {
	n := noviCvor(t, "racunalo-a")
	_, err := n.db.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('nije-oznaka', 'proba-cudna', 'Proba', '2026-12-10 08:00:00', '2026-12-10 08:00:00')`)
	nuzno(t, err)
	v := verzijaZa(t, EntityStations, db.StableID("station", "proba-cudna").String(), vid(1),
		models.Station{ID: db.StableID("station", "proba-cudna"), Code: "proba-cudna", Name: "Izmijenjena"})
	if err := uTransakciji(t, n, func(tx *sql.Tx) error { return primijeniLetvu(ctxRaz, tx, v) }); err == nil {
		t.Error("verzija je upisana preko letve s oznakom koja nije UUID")
	}
	if _, naziv := letvaPoSifri(t, n, "proba-cudna"); naziv != "Proba" {
		t.Errorf("letva je izmijenjena: %q", naziv)
	}
}

// uTransakciji izvrši radnju u transakciji koju na kraju poništi
func uTransakciji(t *testing.T, n *cvor, radnja func(*sql.Tx) error) error {
	t.Helper()
	tx, err := n.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx.Rollback()
	return radnja(tx)
}

// Kad se letve ne daju pročitati, primjena svakog zapisa koji pokazuje na
// letvu javlja grešku, pa verzija čeka i ponavlja se, a ne upisuje se pod
// krivom oznakom
func TestPreslikavanjeLetveJavljaGreskuBaze(t *testing.T) {
	n := noviCvor(t, "racunalo-a")
	letva := uuid.Must(uuid.NewV7())
	id := letva.String()
	verzije := []struct {
		ime     string
		radnja  radnjaNaPovrsini
		verzija ledger.Version
	}{
		{"letva", primijeniLetvu, verzijaZa(t, EntityStations, id, vid(1), models.Station{ID: letva, Code: "proba"})},
		{"brisanje letve", makniLetvu, verzijaZa(t, EntityStations, id, vid(2), models.Station{ID: letva, Code: "proba"})},
		{"očitanje", primijeniOcitanje, verzijaZa(t, EntityReadings, "ocitanje", vid(3), models.Reading{StationID: id})},
		{"objekt", primijeniObjekt, verzijaZa(t, "structures", "objekt", vid(4), models.Structure{StationID: id})},
		{"dionica", primijeniDionicu, verzijaZa(t, "sections", osnovaDionica, vid(5),
			models.Section{Code: osnovaDionica, Parts: []models.SectionPart{{StationIDs: []string{id}}}})},
		{"vodotok", primijeniVodotok, verzijaZa(t, "watercourses", "proba", vid(6), models.Watercourse{Code: "proba", ExtraStationIDs: []string{id}})},
		{"epizoda", primijeniEpizodu, verzijaZa(t, EntityEpisodes, "epizoda", vid(7), models.DefenseEpisode{SectionCode: osnovaDionica, StationID: id})},
		{"veza dionice i letve", makniVezuDioniceILetve, verzijaZa(t, EntitySectionStations, osnovaDionica+"|"+id, vid(8), nil)},
	}
	for _, v := range verzije {
		t.Run(v.ime, func(t *testing.T) {
			err := uTransakciji(t, n, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctxRaz, `ALTER TABLE stations RENAME TO letve_negdje`)
				nuzno(t, err)
				return v.radnja(ctxRaz, tx, v.verzija)
			})
			if err == nil {
				t.Error("greška baze je progutana")
			}
		})
	}
	t.Run("nova letva", func(t *testing.T) {
		_, err := n.db.Exec(`ALTER TABLE stations RENAME TO letve_negdje`)
		nuzno(t, err)
		defer func() {
			_, err := n.db.Exec(`ALTER TABLE letve_negdje RENAME TO stations`)
			nuzno(t, err)
		}()
		if err := NewStationRepository(n.db, n.rec).CreateStation(ctxRaz, &models.Station{Code: "proba"}); err == nil {
			t.Error("greška baze je progutana")
		}
	})
}

// Svaki način traženja letve javlja grešku baze, i kad prvi dio upita prođe
func TestTragoviLetveJavljajuGreskuBaze(t *testing.T) {
	n := noviCvor(t, "racunalo-a")
	stalna := db.StableID("station", "proba-trag").String()
	_, err := n.rec.Record(ctxRaz, n.db, EntityStations, stalna, models.Station{Code: "proba-trag"})
	nuzno(t, err)
	for _, slucaj := range []struct {
		ime, kvar string
		trazi     func(context.Context, *sql.Tx, string, string) (string, error)
	}{
		{"po šifri", `ALTER TABLE stations RENAME TO letve_negdje`, letvaPoSifriVerzije},
		{"po stalnoj oznaci", `ALTER TABLE stations RENAME TO letve_negdje`, letvaPoStalnojOznaci},
		{"po povijesti, letve", `ALTER TABLE stations RENAME TO letve_negdje`, letvaPoPovijestiSifara},
		{"po povijesti, knjiga", `ALTER TABLE record_versions RENAME TO knjiga_negdje`, letvaPoPovijestiSifara},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			err := uTransakciji(t, n, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctxRaz, slucaj.kvar)
				nuzno(t, err)
				_, err = slucaj.trazi(ctxRaz, tx, stalna, "proba-trag")
				return err
			})
			if err == nil {
				t.Error("greška baze je progutana")
			}
		})
	}
}
