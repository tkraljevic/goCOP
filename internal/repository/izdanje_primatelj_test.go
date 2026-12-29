package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// Brojevi u ovim provjerama su izmišljeni.

// oznakaDrugog je oznaka izdanja koju je ulaganje upisalo na drugom
// računalu, drukčija od oznakaProbe.
const oznakaDrugog = "2026-12-02"

func oznaciUlozenoKao(t *testing.T, baza *sql.DB, id uuid.UUID, oznaka string) {
	t.Helper()
	if _, err := baza.Exec(`UPDATE readings SET izdanje = ? WHERE id = ?`, oznaka, id.String()); err != nil {
		t.Fatal(err)
	}
}

// preuzetoNaOsnovnojLetvi upisuje preuzeto očitanje s ispravkom (sirova
// vrijednost uređaja uz upisanu).
func preuzetoNaOsnovnojLetvi(t *testing.T, c *cvor) uuid.UUID {
	t.Helper()
	cm, sirovo := 270, 300
	rd := models.Reading{ID: uuid.New(), StationID: osnovaLetva.String(), MeasuredAt: time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour),
		LevelCm: &cm, SirovoCm: &sirovo, Source: models.ReadingSourceImport, Origin: "proba"}
	_, err := NewReadingRepository(c.db, c.rec).ImportBatch(ctxRaz, []models.Reading{rd})
	nuzno(t, err)
	return rd.ID
}

// isprazniNa isprazni vodostaj očitanja, kao uklanjanje kvara.
func isprazniNa(t *testing.T, c *cvor, id uuid.UUID) {
	t.Helper()
	tx, err := c.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer func() { _ = tx.Rollback() }() // poslije Commit vraća samo grešku da je gotovo
	rd, err := getReadingTx(ctxRaz, tx, id.String())
	nuzno(t, err)
	rd.LevelCm, rd.SirovoCm = nil, nil
	nuzno(t, NewReadingRepository(c.db, c.rec).isprazniUTx(ctxRaz, tx, *rd, time.Now()))
	nuzno(t, tx.Commit())
}

// sirovoNa ispravi samo sirovu vrijednost, a upisani vodostaj ostane isti.
func sirovoNa(t *testing.T, c *cvor, id uuid.UUID) {
	t.Helper()
	sirovo := 310
	nuzno(t, NewReadingRepository(c.db, c.rec).IspraviTelemetriju(ctxRaz,
		[]models.IspravljenoOcitanje{{ID: id, LevelCm: 270, SirovoCm: &sirovo, PomakCm: -40}}, nil))
}

// protokNa zamijeni samo protok preuzetog očitanja, kao ispravak protoka.
func protokNa(t *testing.T, c *cvor, id uuid.UUID) {
	t.Helper()
	q := 640.5
	nuzno(t, NewReadingRepository(c.db, c.rec).ZamijeniProtoke(ctxRaz,
		[]ZamjenaProtoka{{ID: id.String(), Q: &q, Biljeska: "protok službe"}}, time.Now()))
}

// Oznaku izdanja ulaganje upisuje na svakom računalu za sebe. Kad prvo
// računalo uloženo očitanje isprazni, mu zamijeni protok ili ispravi samo
// sirovu vrijednost, drugo ne preuzima njegovu oznaku: očitanje koje nije
// imalo stiže bez oznake. Sve to ide u arhivu (sirovu vrijednost čita
// svježa arhiva), pa oznaku gube oba računala.
func TestPrimateljNePreuzimaTudjuOznaku(t *testing.T) {
	for _, sl := range []struct {
		ime            string
		promijeni      func(*testing.T, *cvor, uuid.UUID)
		drugoImalo     bool
		prvoZeli, zeli string
	}{
		{"ispražnjeno, drugo ga nema", isprazniNa, false, "", ""},
		{"ispražnjeno, drugo uložilo", isprazniNa, true, "", ""},
		{"samo protok, drugo uložilo", protokNa, true, "", ""},
		{"samo sirovo, drugo ga nema", sirovoNa, false, "", ""},
		{"samo sirovo, drugo uložilo", sirovoNa, true, "", ""},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			a, b := noviCvor(t, "izd-a"), noviCvor(t, "izd-b")
			id := preuzetoNaOsnovnojLetvi(t, a)
			if sl.drugoImalo {
				posalji(t, a, b)
				oznaciUlozenoKao(t, b.db, id, oznakaDrugog)
			}
			oznaciUlozenoProba(t, a.db, id)
			sl.promijeni(t, a, id)
			if s := izdanjeNaPovrsini(t, a.db, id); s != sl.prvoZeli {
				t.Errorf("prvo računalo: oznaka %q, želim %q", s, sl.prvoZeli)
			}
			posalji(t, a, b)
			if s := izdanjeNaPovrsini(t, b.db, id); s != sl.zeli {
				t.Errorf("drugo računalo: oznaka %q, želim %q", s, sl.zeli)
			}
		})
	}
}

// Svaka izmjena očitanja objekta prepiše i njegove letve. Opažač ide u
// arhivu uz bilješku, pa njegova promjena letvama briše oznaku izdanja na
// oba računala. Zapornica ustave u arhivu letve ne ide, pa uz nju svako
// računalo zadrži svoju oznaku: drugo ne preuzme oznaku prvoga.
func TestIzmjenaObjektaIOznakaIzdanjaNaObaRacunala(t *testing.T) {
	for _, sl := range []struct {
		ime            string
		promijeni      func(*models.Reading)
		prvoZeli, zeli string
	}{
		{"opažač", func(r *models.Reading) { r.Observer = "Marko Marić" }, "", ""},
		{"zapornica", func(r *models.Reading) { r.Gate = models.GateClosed }, oznakaProbe, oznakaDrugog},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			a, b := novaOkolinaPreko(t, "a"), novaOkolinaPreko(t, "b")
			ctx := context.Background()
			rd := ocitanjeObjekta(a.ustava, cmPreko(120), cmPreko(80))
			nuzno(t, a.repo.Create(ctx, rd))
			a.posalji(t, b.cvorZaRazmjenu, "")
			letve := []uuid.UUID{idPrekoObjekta(rd.ID, prvaStrana), idPrekoObjekta(rd.ID, drugaStrana)}
			for _, id := range letve {
				oznaciUlozenoProba(t, a.db, id)
				oznaciUlozenoKao(t, b.db, id, oznakaDrugog)
			}

			sl.promijeni(rd)
			nuzno(t, a.repo.Update(ctx, rd))
			a.posalji(t, b.cvorZaRazmjenu, "")
			for _, id := range letve {
				if s := izdanjeNaPovrsini(t, a.db, id); s != sl.prvoZeli {
					t.Errorf("prvo računalo: oznaka letve %q, želim %q", s, sl.prvoZeli)
				}
				if s := izdanjeNaPovrsini(t, b.db, id); s != sl.zeli {
					t.Errorf("drugo računalo: oznaka letve %q, želim %q", s, sl.zeli)
				}
			}
		})
	}
}

// Primljena izmjena očitanja zadrži oznaku izdanja ovog računala samo dok je
// sve što ide u arhivu isto (stupciArhive); promjena bilo kojeg od tih
// stupaca oznaku briše, a promjena ostalih je ostavlja. Tuđa oznaka iz
// verzije nikad ne dolazi na površinu.
func TestPrimljenaIzmjenaIOznakaIzdanja(t *testing.T) {
	druga := uuid.MustParse("01900000-0000-7000-8000-00000000a0f1")
	slucajevi := []struct {
		stupac    string
		promijeni func(*models.Reading)
		zeli      string
	}{
		{"", func(*models.Reading) {}, oznakaDrugog},
		{"level2_cm", func(r *models.Reading) { cm := 95; r.Level2Cm = &cm }, oznakaDrugog},
		{"station_id", func(r *models.Reading) { r.StationID = druga.String() }, ""},
		{"measured_at", func(r *models.Reading) { r.MeasuredAt = r.MeasuredAt.Add(10 * time.Minute) }, ""},
		{"level_cm", func(r *models.Reading) { cm := 118; r.LevelCm = &cm }, ""},
		{"temp_c", func(r *models.Reading) { c := 6.5; r.TempC = &c }, ""},
		{"flow_m3s", func(r *models.Reading) { q := 410.0; r.FlowM3s = &q }, ""},
		{"temp_note", func(r *models.Reading) { r.TempNote = "uz obalu" }, ""},
		{"flow_method", func(r *models.Reading) { r.FlowMethod = models.FlowMethodKrivulja }, ""},
		{"flow_note", func(r *models.Reading) { r.FlowNote = "procjena" }, ""},
		{"quality", func(r *models.Reading) { r.Quality = models.QualityUncertain }, ""},
		{"source", func(r *models.Reading) { r.Source = models.ReadingSourceImport }, ""},
		{"observer", func(r *models.Reading) { r.Observer = "Marko Marić" }, ""},
		{"note", func(r *models.Reading) { r.Note = "letva zamućena" }, ""},
		{"vrsta_biljeske", func(r *models.Reading) { r.VrstaBiljeske = models.BiljeskaProcjena }, ""},
		{"sirovo_cm", func(r *models.Reading) { cm := 150; r.SirovoCm = &cm }, ""},
		{"origin", func(r *models.Reading) { r.Origin = "vodostaji.voda.hr" }, ""},
		{"kota_cm", func(r *models.Reading) { cm := 21638; r.LevelCm, r.Jedinica = &cm, models.JedinicaM }, ""},
	}
	pokriveni := map[string]bool{}
	for _, sl := range slucajevi {
		pokriveni[sl.stupac] = true
		t.Run("promijenjen "+sl.stupac, func(t *testing.T) {
			b := noviCvor(t, "izd-b")
			_, err := b.db.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
				VALUES (?, 'druga', 'Druga', datetime('now'), datetime('now'))`, druga.String())
			nuzno(t, err)
			rd := rucnoNaOsnovnojLetvi(t, b, 120)
			oznaciUlozenoKao(t, b.db, rd.ID, oznakaDrugog)
			v, err := b.rec.Latest(ctxRaz, EntityReadings, rd.ID.String())
			nuzno(t, err)
			var primljeno models.Reading
			nuzno(t, json.Unmarshal(v.Payload, &primljeno))
			primljeno.Izdanje = oznakaProbe
			sl.promijeni(&primljeno)
			v.Payload, err = json.Marshal(primljeno)
			nuzno(t, err)
			tx, err := b.db.BeginTx(ctxRaz, nil)
			nuzno(t, err)
			defer func() { _ = tx.Rollback() }() // poslije Commit vraća samo grešku da je gotovo
			nuzno(t, primijeniOcitanje(ctxRaz, tx, *v))
			nuzno(t, tx.Commit())
			if s := izdanjeNaPovrsini(t, b.db, rd.ID); s != sl.zeli {
				t.Errorf("oznaka %q, želim %q", s, sl.zeli)
			}
		})
	}
	for _, s := range stupciArhive {
		if !pokriveni[s] {
			t.Errorf("stupac arhive %s nema slučaj u ovoj provjeri", s)
		}
	}
}

// StupciArhive daje kopiju popisa, pa ga pozivatelj ne može promijeniti.
func TestStupciArhiveKopija(t *testing.T) {
	s := StupciArhive()
	if len(s) != len(stupciArhive) {
		t.Fatalf("%d stupaca, želim %d", len(s), len(stupciArhive))
	}
	s[0] = "promijenjeno"
	if stupciArhive[0] == "promijenjeno" {
		t.Error("izmjena kopije promijenila je popis")
	}
}

// Otisak kojim ulaganje provjerava je li se očitanje promijenilo spaja sve
// stupce arhive, pa ga mijenja promjena bilo kojeg od njih.
func TestOtisakArhiveSpajaSveStupce(t *testing.T) {
	o := OtisakArhive()
	if !strings.HasPrefix(o, "json_array(") {
		t.Fatalf("otisak %q", o)
	}
	for _, s := range stupciArhive {
		if !strings.Contains(o, s) {
			t.Errorf("otisak nema stupac %s", s)
		}
	}
}

// Greška čitanja, izmjene ili brisanja oznake vraća se pozivatelju.
func TestPazeciNaArhivuGreske(t *testing.T) {
	c := noviCvor(t, "izd-greske")
	rd := rucnoNaOsnovnojLetvi(t, c, 120)
	izmjena := errors.New("izmjena nije uspjela")
	for _, sl := range []struct {
		ime       string
		zatvori   bool
		izmijeni  func(*sql.Tx) error
		izmjenina bool
	}{
		{"greška izmjene", false, func(*sql.Tx) error { return izmjena }, true},
		{"greška čitanja", true, func(*sql.Tx) error { return nil }, false},
		{"greška brisanja oznake", false, func(tx *sql.Tx) error {
			_, err := tx.Exec(`ALTER TABLE readings RENAME TO readings_drugdje`)
			return err
		}, false},
	} {
		t.Run(sl.ime, func(t *testing.T) {
			tx, err := c.db.BeginTx(ctxRaz, nil)
			nuzno(t, err)
			defer func() { _ = tx.Rollback() }() // izmjena se ne sprema
			if sl.zatvori {
				nuzno(t, tx.Rollback())
			}
			err = pazeciNaArhivu(ctxRaz, tx, rd.ID.String(), func() error { return sl.izmijeni(tx) })
			if err == nil {
				t.Fatal("greška se nije vratila")
			}
			if errors.Is(err, izmjena) != sl.izmjenina {
				t.Errorf("greška %v", err)
			}
		})
	}
}
