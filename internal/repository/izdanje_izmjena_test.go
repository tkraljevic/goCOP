package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Oznaka izdanja kaže da je očitanje uloženo u arhivu ovog računala. Kad se
// očitanje promijeni, u arhivi je stara vrijednost: izmjena oznaku briše, pa
// ga ulaganje uzima iznova, a pospremanje ga ne briše dok ga ponovno ne
// uloži. Oznaku upisuje ulaganje bez verzije, kao ovdje oznaciUlozenoProba.

const oznakaProbe = "2026-12-01"

func oznaciUlozenoProba(t *testing.T, baza *sql.DB, id uuid.UUID) {
	t.Helper()
	if _, err := baza.Exec(`UPDATE readings SET izdanje = ? WHERE id = ?`, oznakaProbe, id.String()); err != nil {
		t.Fatal(err)
	}
}

func izdanjeNaPovrsini(t *testing.T, baza *sql.DB, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := baza.QueryRow(`SELECT izdanje FROM readings WHERE id = ?`, id.String()).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// izdanjeUVerziji čita oznaku iz zadnje verzije očitanja u knjizi
func izdanjeUVerziji(t *testing.T, rec *ledger.Recorder, id uuid.UUID) string {
	t.Helper()
	v, err := rec.Latest(context.Background(), EntityReadings, id.String())
	nuzno(t, err)
	var rd models.Reading
	nuzno(t, json.Unmarshal(v.Payload, &rd))
	return rd.Izdanje
}

func rucnoNaOsnovnojLetvi(t *testing.T, c *cvor, cm int) *models.Reading {
	t.Helper()
	rd := &models.Reading{StationID: osnovaLetva.String(), MeasuredAt: time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour),
		LevelCm: &cm, Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
	nuzno(t, NewReadingRepository(c.db, c.rec).Create(ctxRaz, rd))
	return rd
}

// Oba računala uložila su očitanje, a jedno ga ispravi. Na oba oznaka
// nestane, pa ga oba ponovno ulože s novom vrijednošću.
func TestIzmjenaBriseOznakuIzdanjaNaObaRacunala(t *testing.T) {
	a, b := noviCvor(t, "izd-a"), noviCvor(t, "izd-b")
	rd := rucnoNaOsnovnojLetvi(t, a, 120)
	posalji(t, a, b)
	oznaciUlozenoProba(t, a.db, rd.ID)
	oznaciUlozenoProba(t, b.db, rd.ID)

	rb := NewReadingRepository(b.db, b.rec)
	g, err := rb.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	cm := 118
	g.LevelCm = &cm
	nuzno(t, rb.Update(ctxRaz, g))
	if s := izdanjeNaPovrsini(t, b.db, rd.ID); s != "" {
		t.Errorf("ispravljeno očitanje i dalje ima oznaku %q", s)
	}
	if s := izdanjeUVerziji(t, b.rec, rd.ID); s != "" {
		t.Errorf("verzija izmjene nosi oznaku %q", s)
	}
	posalji(t, b, a)
	if s := izdanjeNaPovrsini(t, a.db, rd.ID); s != "" {
		t.Errorf("drugo računalo zadržalo je oznaku %q uz novu vrijednost", s)
	}
}

// Oznaka jednog računala ne putuje drugome: ondje očitanje nije uloženo,
// pa bi ga ulaganje preskočilo.
func TestIzmjenaNeSaljeTudjuOznaku(t *testing.T) {
	a, b := noviCvor(t, "izd-a"), noviCvor(t, "izd-b")
	rd := rucnoNaOsnovnojLetvi(t, a, 120)
	oznaciUlozenoProba(t, a.db, rd.ID)
	ra := NewReadingRepository(a.db, a.rec)
	g, err := ra.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	g.Note = "letva zamućena"
	nuzno(t, ra.Update(ctxRaz, g))
	posalji(t, a, b)
	if s := izdanjeNaPovrsini(t, b.db, rd.ID); s != "" {
		t.Errorf("drugo računalo dobilo je tuđu oznaku %q", s)
	}
}

// Premještanje na drugu letvu i ispravak telemetrije po ručnom očitanju
// također brišu oznaku. Ispravak koji vodostaj ostavlja istim je ne dira.
func TestPremjestanjeIIspravakBrisuOznaku(t *testing.T) {
	baza, repo := bazaZaPremjestanje(t)
	rd := upisiOcitanje(t, repo, "gornji", 120, "")
	oznaciUlozenoProba(t, baza, rd.ID)
	if _, err := repo.PremjestiNaLetvu(context.Background(), "gornji", "donji"); err != nil {
		t.Fatal(err)
	}
	if s := izdanjeNaPovrsini(t, baza, rd.ID); s != "" {
		t.Errorf("premješteno očitanje zadržalo je oznaku %q", s)
	}

	preuzeto := upisiOcitanje(t, repo, "gornji", 130, "")
	if _, err := baza.Exec(`UPDATE readings SET source = ? WHERE id = ?`, models.ReadingSourceImport, preuzeto.ID.String()); err != nil {
		t.Fatal(err)
	}
	oznaciUlozenoProba(t, baza, preuzeto.ID)
	ispravi := func(cm int) {
		t.Helper()
		nuzno(t, repo.IspraviTelemetriju(context.Background(), []models.IspravljenoOcitanje{{ID: preuzeto.ID, LevelCm: cm}}, nil))
	}
	ispravi(130)
	if s := izdanjeNaPovrsini(t, baza, preuzeto.ID); s != oznakaProbe {
		t.Errorf("ispravak s istim vodostajem promijenio je oznaku u %q", s)
	}
	ispravi(126)
	if s := izdanjeNaPovrsini(t, baza, preuzeto.ID); s != "" {
		t.Errorf("ispravljeno preuzeto očitanje zadržalo je oznaku %q", s)
	}
}

// Očitanje letve upisano preko objekta prepisuje se pri svakoj izmjeni
// objekta. Oznaku gubi samo letva kojoj se vodostaj ili vrijeme promijene.
func TestIzmjenaObjektaBriseOznakuSamoPromijenjeneLetve(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	nuzno(t, o.repo.Create(ctx, rd))
	gore, dolje := idPrekoObjekta(rd.ID, prvaStrana), idPrekoObjekta(rd.ID, drugaStrana)
	oznaciUlozenoProba(t, o.db, gore)
	oznaciUlozenoProba(t, o.db, dolje)

	rd.Gate = models.GateOpen
	nuzno(t, o.repo.Update(ctx, rd))
	for _, id := range []uuid.UUID{gore, dolje} {
		if s := izdanjeNaPovrsini(t, o.db, id); s != oznakaProbe {
			t.Errorf("izmjena zapornice promijenila je oznaku letve u %q", s)
		}
	}

	rd.LevelCm = cmPreko(118)
	nuzno(t, o.repo.Update(ctx, rd))
	if s := izdanjeNaPovrsini(t, o.db, gore); s != "" {
		t.Errorf("letva s novim vodostajem zadržala je oznaku %q", s)
	}
	if s := izdanjeNaPovrsini(t, o.db, dolje); s != oznakaProbe {
		t.Errorf("nepromijenjena letva izgubila je oznaku: %q", s)
	}

	rd.MeasuredAt = kadPreko.Add(10 * time.Minute)
	nuzno(t, o.repo.Update(ctx, rd))
	if s := izdanjeNaPovrsini(t, o.db, dolje); s != "" {
		t.Errorf("letva s novim vremenom zadržala je oznaku %q", s)
	}
}

// Letva preko objekta dobiva vrstu bilješke i napomenu objekta, pa i
// promjena samo jednog od njih mijenja ono što je u arhivi: letva gubi
// oznaku. Napomena uz pouzdanu vrstu na letvu ne ide i oznaku ne dira.
func TestIzmjenaVrsteINapomeneObjektaBriseOznaku(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	nuzno(t, o.repo.Create(ctx, rd))
	letve := []uuid.UUID{idPrekoObjekta(rd.ID, prvaStrana), idPrekoObjekta(rd.ID, drugaStrana)}
	provjeri := func(sto, ocekivano string) {
		t.Helper()
		for _, id := range letve {
			if s := izdanjeNaPovrsini(t, o.db, id); s != ocekivano {
				t.Errorf("%s: oznaka letve %q, želim %q", sto, s, ocekivano)
			}
			oznaciUlozenoProba(t, o.db, id)
		}
	}
	provjeri("početak", "")

	rd.VrstaBiljeske = models.BiljeskaProcjena
	nuzno(t, o.repo.Update(ctx, rd))
	provjeri("procjena bez napomene", "")

	rd.Note = "procjena s obale"
	nuzno(t, o.repo.Update(ctx, rd))
	provjeri("samo napomena uz procjenu", "")

	rd.VrstaBiljeske = models.BiljeskaNepouzdano
	nuzno(t, o.repo.Update(ctx, rd))
	provjeri("samo vrsta", "")

	nuzno(t, o.repo.Update(ctx, rd))
	provjeri("bez promjene", oznakaProbe)

	rd.VrstaBiljeske = ""
	nuzno(t, o.repo.Update(ctx, rd))
	provjeri("pouzdana vrsta", "")

	rd.Note = "voda mirna"
	nuzno(t, o.repo.Update(ctx, rd))
	provjeri("napomena uz pouzdanu vrstu", oznakaProbe)
}
