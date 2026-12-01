package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// sprancaPrijeLeda je špranča kako je zapisuje program bez obrane od leda
type sprancaPrijeLeda struct {
	Sektor    string                         `json:"sektor"`
	Osnova    string                         `json:"osnova"`
	Clanci    map[models.DefensePhase]string `json:"clanci"`
	Zavrsno   string                         `json:"zavrsno"`
	Poveznice string                         `json:"poveznice"`
	Uredio    string                         `json:"uredio,omitempty"`
	UpdatedAt time.Time                      `json:"updated_at"`
}

// aktPrijeLeda je dio akta koji mijenja program bez obrane od leda; ostala
// polja koja ne zna dopunjuje knjiga iz prethodne verzije
type aktPrijeLeda struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Napomena  string    `json:"napomena"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Obrana od leda na aktu i tekst i primatelji za led u špranči putuju na
// drugi čvor, a čvor sa starijim programom ih ne briše kad akt ili šprancu
// spremi
func TestObranaOdLedaRazmjenomIStarijiCvor(t *testing.T) {
	ctx := context.Background()
	a, b := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
	ra, rb := NewAktiRepository(a.db, a.rec), NewAktiRepository(b.db, b.rec)

	sp := models.ZadanaSpranca("B")
	sp.OkidaciLeda[models.PhaseRegular] = "ledostaj od Primjerova do ušća"
	sp.ZavrsnoLed = "Postupiti prema planu za led."
	sp.PrimateljiLed = []models.AktPrimatelj{{Naziv: "Lučka kapetanija Primjerovo", Email: "kapetanija@primjer.test", Skupina: models.SkupinaSluzbe}}
	nuzno(t, ra.SaveSpranca(ctx, &sp))
	akt := &models.Akt{ID: "akt-led", Sektor: "B", AreaID: 16, Godina: 2026, Radnja: models.AktUspostava, Stupanj: models.PhaseRegular,
		Watercourse: "r. Primjerica", Status: models.AktNacrt, Led: true, Vrijedi: time.Date(2026, 1, 12, 7, 0, 0, 0, models.Zagreb),
		Dionice: []models.AktDionica{{Code: "B.16.1"}}}
	nuzno(t, ra.SaveAkt(ctx, akt))
	a.posalji(t, b, "")

	isto := func(r *AktiRepository, gdje string) {
		t.Helper()
		got, err := r.GetSpranca(ctx, "B")
		if err != nil || got.OkidacLeda(models.PhaseRegular) != "ledostaj od Primjerova do ušća" || got.ZavrsnoLeda() != "Postupiti prema planu za led." ||
			len(got.PrimateljiLed) != 1 || got.PrimateljiLed[0] != sp.PrimateljiLed[0] {
			t.Errorf("%s: špranča %+v, %v", gdje, got, err)
		}
		x, err := r.GetAkt(ctx, akt.ID)
		if err != nil || x == nil || !x.Led || x.Naslov() != "RJEŠENJE o uspostavi redovne obrane od leda na r. Primjerica" {
			t.Errorf("%s: akt %+v, %v", gdje, x, err)
		}
	}
	isto(rb, "drugi čvor")

	// stariji program na drugom čvoru sprema šprancu i nacrt
	kanal := func(entitet, id string) string {
		var k string
		nuzno(t, b.db.QueryRow(`SELECT channel FROM record_versions WHERE entity = ? AND entity_id = ? LIMIT 1`, entitet, id).Scan(&k))
		return k
	}
	stara := sprancaPrijeLeda{Sektor: "B", Osnova: sp.Osnova, Clanci: sp.Clanci, Zavrsno: "Postupiti prema planu.", Poveznice: sp.Poveznice, UpdatedAt: time.Now().UTC()}
	if _, err := b.rec.RecordIn(ctx, b.db, kanal(EntitySprance, "B"), EntitySprance, "B", stara); err != nil {
		t.Fatal(err)
	}
	if _, err := b.rec.RecordIn(ctx, b.db, kanal(EntityAkti, akt.ID), EntityAkti, akt.ID,
		aktPrijeLeda{ID: akt.ID, Status: models.AktNacrt, Napomena: "dopuna sa starijeg čvora", UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	b.posalji(t, a, "")
	isto(ra, "nakon izmjene starijeg čvora")
	if got, err := ra.GetSpranca(ctx, "B"); err != nil || got.Zavrsno != "Postupiti prema planu." {
		t.Errorf("izmjena starijeg čvora nije stigla: %v %q", err, got.Zavrsno)
	}
	if x, err := ra.GetAkt(ctx, akt.ID); err != nil || x == nil || x.Napomena != "dopuna sa starijeg čvora" {
		t.Errorf("napomena starijeg čvora nije stigla: %v %+v", err, x)
	}
}
