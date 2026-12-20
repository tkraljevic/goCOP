package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// staraLetva glumi očitanje letve koje je preko objekta upisao program prije
// 0.0.92: bez vrste bilješke, kvalitete i napomene, s verzijom u knjizi
func (o *okolinaPreko) staraLetva(t *testing.T, id uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE readings SET vrsta_biljeske = '', quality = '', note = '' WHERE id = ?`, id.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.repo.zabiljeziUTx(ctx, tx, id.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// staroOcitanjeObjekta upiše očitanje objekta, a njegova očitanja letava
// ostavi kakva je pisao program prije 0.0.92
func (o *okolinaPreko) staroOcitanjeObjekta(t *testing.T, sat int, vrsta, kvaliteta string) *models.Reading {
	t.Helper()
	rd := ocitanjeObjekta(o.ustava, cmPreko(140+sat), cmPreko(90+sat))
	rd.MeasuredAt = kadPreko.Add(time.Duration(sat) * time.Hour)
	rd.VrstaBiljeske, rd.Quality, rd.Note = vrsta, kvaliteta, "s mosta"
	if err := o.repo.Create(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
	for _, strana := range []int{prvaStrana, drugaStrana} {
		o.staraLetva(t, idPrekoObjekta(rd.ID, strana))
	}
	return rd
}

// letveObjekta su vrsta, kvaliteta i napomena obiju letava očitanja objekta
// i broj verzija svake
func (o *okolinaPreko) letveObjekta(t *testing.T, rd *models.Reading) [2]struct {
	vrsta, kvaliteta, napomena string
	verzija                    int
} {
	t.Helper()
	var out [2]struct {
		vrsta, kvaliteta, napomena string
		verzija                    int
	}
	for i, strana := range []int{prvaStrana, drugaStrana} {
		id := idPrekoObjekta(rd.ID, strana)
		l := o.naPovrsini(t, id)
		out[i].vrsta, out[i].kvaliteta, out[i].napomena = l.VrstaBiljeske, l.Quality, l.Note
		out[i].verzija = len(o.kanali(t, id))
	}
	return out
}

// Jednokratni prijepis (Odluke (19. 12. 2026.)): stara očitanja letava
// upisana preko objekta dobiju nepouzdanu vrstu, kvalitetu i napomenu
// objekta, kao da je objekt izmijenjen. Pouzdana vrsta letve ne mijenja,
// tuđe očitanje objekta se ne dira, drugo računalo dobije isto razmjenom,
// a prijepis se ne ponavlja.
func TestPrijepisLetavaObjekta(t *testing.T) {
	ctx := context.Background()
	a, b := novaOkolinaPreko(t, "a"), novaOkolinaPreko(t, "b")
	procjena := a.staroOcitanjeObjekta(t, 0, models.BiljeskaProcjena, "")
	sumnjivo := a.staroOcitanjeObjekta(t, 1, models.BiljeskaVrh, models.QualityUncertain)
	vrh := a.staroOcitanjeObjekta(t, 2, models.BiljeskaVrh, models.QualityMeasured)
	tude := b.staroOcitanjeObjekta(t, 3, models.BiljeskaNepouzdano, "")
	a.posalji(t, b.cvorZaRazmjenu, "")
	b.posalji(t, a.cvorZaRazmjenu, "")
	prijeVrh, prijeTude := a.letveObjekta(t, vrh), a.letveObjekta(t, tude)

	if err := RunFixups(ctx, a.db, a.rec); err != nil {
		t.Fatal(err)
	}
	for ime, k := range map[string]struct {
		rd                         *models.Reading
		vrsta, kvaliteta, napomena string
	}{
		"procjena": {procjena, models.BiljeskaProcjena, "", "s mosta"},
		"sumnjivo": {sumnjivo, "", models.QualityUncertain, ""},
	} {
		for i, l := range a.letveObjekta(t, k.rd) {
			if l.vrsta != k.vrsta || l.kvaliteta != k.kvaliteta || l.napomena != k.napomena || l.verzija != 3 {
				t.Errorf("%s, letva %d nakon prijepisa: %+v", ime, i+1, l)
			}
		}
	}
	if a.letveObjekta(t, vrh) != prijeVrh {
		t.Errorf("pouzdana vrsta promijenila je letve: %+v → %+v", prijeVrh, a.letveObjekta(t, vrh))
	}
	if a.letveObjekta(t, tude) != prijeTude {
		t.Errorf("tuđe očitanje objekta: %+v → %+v", prijeTude, a.letveObjekta(t, tude))
	}
	if n := brojRedaka(t, a.db, `SELECT changed FROM data_fixups WHERE name = ?`, prijepisLetavaObjekta.name); n != 4 {
		t.Errorf("zapisano %d prepisanih, a prepisane su 4 letve", n)
	}

	// drugo računalo svoje prepiše samo, a tuđe dobije razmjenom
	if err := RunFixups(ctx, b.db, b.rec); err != nil {
		t.Fatal(err)
	}
	if l := b.letveObjekta(t, procjena); l[0].vrsta != "" || l[0].verzija != 2 {
		t.Errorf("drugo računalo prepisalo je tuđe očitanje objekta: %+v", l)
	}
	if l := b.letveObjekta(t, tude); l[0].vrsta != models.BiljeskaNepouzdano || l[1].vrsta != models.BiljeskaNepouzdano {
		t.Errorf("drugo računalo nije prepisalo svoje očitanje objekta: %+v", l)
	}
	a.posalji(t, b.cvorZaRazmjenu, "")
	for _, rd := range []*models.Reading{procjena, sumnjivo, vrh} {
		if a.letveObjekta(t, rd) != b.letveObjekta(t, rd) {
			t.Errorf("drugo računalo nije dobilo isto: %+v, a ovdje %+v", b.letveObjekta(t, rd), a.letveObjekta(t, rd))
		}
	}

	// drugi put se ne prepisuje ništa, ni staro očitanje letve
	a.staraLetva(t, idPrekoObjekta(procjena.ID, prvaStrana))
	prije := a.letveObjekta(t, procjena)
	if err := RunFixups(ctx, a.db, a.rec); err != nil {
		t.Fatal(err)
	}
	if a.letveObjekta(t, procjena) != prije {
		t.Errorf("prijepis se ponovio: %+v → %+v", prije, a.letveObjekta(t, procjena))
	}
}

// Prijepis mijenja vrstu i kvalitetu, a obje idu u arhivu, pa prepisana
// letva gubi oznaku izdanja na računalu koje prepisuje i na računalu koje
// prijepis dobije razmjenom: obje je moraju ponovno uložiti. Letva koju
// prijepis ne mijenja zadrži oznaku na svakom računalu, a drugo ne preuzme
// oznaku prvoga.
func TestPrijepisBriseOznakuIzdanjaNaObaRacunala(t *testing.T) {
	ctx := context.Background()
	a, b := novaOkolinaPreko(t, "a"), novaOkolinaPreko(t, "b")
	procjena := a.staroOcitanjeObjekta(t, 0, models.BiljeskaProcjena, "")
	vrh := a.staroOcitanjeObjekta(t, 1, models.BiljeskaVrh, models.QualityMeasured)
	a.posalji(t, b.cvorZaRazmjenu, "")
	for _, rd := range []*models.Reading{procjena, vrh} {
		for _, strana := range []int{prvaStrana, drugaStrana} {
			oznaciUlozenoProba(t, a.db, idPrekoObjekta(rd.ID, strana))
			oznaciUlozenoKao(t, b.db, idPrekoObjekta(rd.ID, strana), oznakaDrugog)
		}
	}

	nuzno(t, RunFixups(ctx, a.db, a.rec))
	a.posalji(t, b.cvorZaRazmjenu, "")
	for _, sl := range []struct {
		ime            string
		rd             *models.Reading
		prvoZeli, zeli string
	}{
		{"prepisana", procjena, "", ""},
		{"nepromijenjena", vrh, oznakaProbe, oznakaDrugog},
	} {
		for _, strana := range []int{prvaStrana, drugaStrana} {
			id := idPrekoObjekta(sl.rd.ID, strana)
			if s := izdanjeNaPovrsini(t, a.db, id); s != sl.prvoZeli {
				t.Errorf("%s, strana %d, prvo računalo: oznaka %q, želim %q", sl.ime, strana, s, sl.prvoZeli)
			}
			if s := izdanjeNaPovrsini(t, b.db, id); s != sl.zeli {
				t.Errorf("%s, strana %d, drugo računalo: oznaka %q, želim %q", sl.ime, strana, s, sl.zeli)
			}
		}
	}
}

// Očitanje objekta s vodostajem samo za jednu stranu prepisuje samo tu
// letvu, a očitanje koje je upisao novi program ne mijenja. Greška baze
// vraća se.
func TestPrijepisLetavaObjektaGreske(t *testing.T) {
	ctx := context.Background()
	o := novaOkolinaPreko(t, "a")
	rd := ocitanjeObjekta(o.cs, cmPreko(120), nil)
	rd.VrstaBiljeske = models.BiljeskaIspod
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	o.staraLetva(t, idPrekoObjekta(rd.ID, prvaStrana))
	// ustava s vodostajem samo na nizvodnoj letvi
	dolje := ocitanjeObjekta(o.ustava, nil, cmPreko(85))
	dolje.VrstaBiljeske = models.BiljeskaProcjena
	if err := o.repo.Create(ctx, dolje); err != nil {
		t.Fatal(err)
	}
	o.staraLetva(t, idPrekoObjekta(dolje.ID, drugaStrana))
	// očitanje koje je već upisao novi program nema što prepisati
	novo := ocitanjeObjekta(o.cs, cmPreko(121), nil)
	novo.MeasuredAt, novo.VrstaBiljeske = kadPreko.Add(time.Hour), models.BiljeskaProcjena
	if err := o.repo.Create(ctx, novo); err != nil {
		t.Fatal(err)
	}
	u := func(priprema string, ocekujem int) {
		t.Helper()
		tx, err := o.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(priprema); err != nil {
			t.Fatal(err)
		}
		n, err := prepisiLetveObjekata(ctx, tx, o.rec)
		if (err == nil) != (ocekujem >= 0) || (ocekujem >= 0 && n != ocekujem) {
			t.Errorf("uz %q: prepisano %d, %v", priprema, n, err)
		}
	}
	u(`SELECT 1`, 2)
	u(`ALTER TABLE record_versions RENAME TO rv2`, -1)
	u(`UPDATE readings SET measured_at = 'nije vrijeme' WHERE id = '`+idPrekoObjekta(rd.ID, prvaStrana).String()+`'`, -1)
	u(`UPDATE readings SET measured_at = 'nije vrijeme' WHERE id = '`+rd.ID.String()+`'`, -1)
	u(`CREATE TEMP TRIGGER ne_letvi BEFORE UPDATE ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`, -1)
	if err := RunFixups(ctx, o.db, o.rec); err != nil {
		t.Fatal(err)
	}
	if l := o.naPovrsini(t, idPrekoObjekta(rd.ID, prvaStrana)); l.VrstaBiljeske != models.BiljeskaIspod {
		t.Errorf("letva crpne stanice nakon prijepisa: %+v", l)
	}
	if l := o.naPovrsini(t, idPrekoObjekta(dolje.ID, drugaStrana)); l.VrstaBiljeske != models.BiljeskaProcjena {
		t.Errorf("nizvodna letva nakon prijepisa: %+v", l)
	}
}
