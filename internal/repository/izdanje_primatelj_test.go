package repository

import (
	"context"
	"database/sql"
	"encoding/json"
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

// Oznaku izdanja ulaganje upisuje na svakom računalu za sebe. Kad prvo
// računalo uloženo očitanje isprazni ili mu ispravi samo sirovu vrijednost,
// drugo ne preuzima njegovu oznaku: očitanje koje nije imalo stiže bez
// oznake, a ono koje je samo uložilo zadrži svoju oznaku dok mu se vodostaj
// ne promijeni. Prvo računalo pri pražnjenju gubi oznaku, a uz ispravak
// samo sirove vrijednosti je zadrži.
func TestPrimateljNePreuzimaTudjuOznaku(t *testing.T) {
	for _, sl := range []struct {
		ime            string
		promijeni      func(*testing.T, *cvor, uuid.UUID)
		drugoImalo     bool
		prvoZeli, zeli string
	}{
		{"ispražnjeno, drugo ga nema", isprazniNa, false, "", ""},
		{"ispražnjeno, drugo uložilo", isprazniNa, true, "", ""},
		{"samo sirovo, drugo ga nema", sirovoNa, false, oznakaProbe, ""},
		{"samo sirovo, drugo uložilo", sirovoNa, true, oznakaProbe, oznakaDrugog},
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

// Kad se na objektu promijeni samo opažač, letve objekta dobiju novu
// verziju, a vodostaj im ostane isti. Oba računala zadrže svoju oznaku
// izdanja letava: drugo ne preuzme oznaku prvoga.
func TestIzmjenaOpazacaNaObjektuCuvaOznakuDrugog(t *testing.T) {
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

	rd.Observer = "Marko Marić"
	nuzno(t, a.repo.Update(ctx, rd))
	a.posalji(t, b.cvorZaRazmjenu, "")
	for _, id := range letve {
		if l := b.naPovrsini(t, id); l == nil || l.Observer != "Marko Marić" {
			t.Fatalf("izmjena nije stigla na letvu drugog računala: %+v", l)
		}
		if s := izdanjeNaPovrsini(t, a.db, id); s != oznakaProbe {
			t.Errorf("prvo računalo: oznaka letve %q, želim %q", s, oznakaProbe)
		}
		if s := izdanjeNaPovrsini(t, b.db, id); s != oznakaDrugog {
			t.Errorf("drugo računalo: oznaka letve %q, želim svoju %q", s, oznakaDrugog)
		}
	}
}

// Primljena izmjena očitanja zadrži oznaku izdanja ovog računala samo dok
// su letva, vrijeme, vodostaj, kvaliteta, vrsta bilješke i napomena isti,
// jer arhiva tada drži isto; promjena bilo kojeg od njih oznaku briše.
// Tuđa oznaka iz verzije nikad ne dolazi na površinu.
func TestPrimljenaIzmjenaIOznakaIzdanja(t *testing.T) {
	druga := uuid.MustParse("01900000-0000-7000-8000-00000000a0f1")
	for _, sl := range []struct {
		ime       string
		promijeni func(*models.Reading)
		zeli      string
	}{
		{"bez promjene", func(*models.Reading) {}, oznakaDrugog},
		{"opažač", func(r *models.Reading) { r.Observer = "Marko Marić" }, oznakaDrugog},
		{"letva", func(r *models.Reading) { r.StationID = druga.String() }, ""},
		{"vrijeme", func(r *models.Reading) { r.MeasuredAt = r.MeasuredAt.Add(10 * time.Minute) }, ""},
		{"vodostaj", func(r *models.Reading) { cm := 118; r.LevelCm = &cm }, ""},
		{"kvaliteta", func(r *models.Reading) { r.Quality = models.QualityUncertain }, ""},
		{"vrsta bilješke", func(r *models.Reading) { r.VrstaBiljeske = models.BiljeskaProcjena }, ""},
		{"napomena", func(r *models.Reading) { r.Note = "letva zamućena" }, ""},
	} {
		t.Run(sl.ime, func(t *testing.T) {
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
}
