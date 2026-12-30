package repository

import (
	"bytes"
	"context"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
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

// Prijepis dodaje vrstu i napomenu, a kota upisana na letvi ostaje kota.
func TestPrijepisNeMijenjaUpisanuKotu(t *testing.T) {
	a := novaOkolinaPreko(t, "a")
	_, err := a.db.Exec(`UPDATE stations SET akumulacija_retencija = 1, zero_datum = 210, zero_datum_system = 'TRST' WHERE id = ?`, a.gornja)
	nuzno(t, err)
	rd := ocitanjeObjekta(a.ustava, cmPreko(21638), cmPreko(90))
	rd.Jedinica, rd.VrstaBiljeske, rd.Note = models.JedinicaM, models.BiljeskaProcjena, "s mosta"
	nuzno(t, a.repo.Create(context.Background(), rd))
	letva := idPrekoObjekta(rd.ID, prvaStrana)
	a.staraLetva(t, letva)
	nuzno(t, RunFixups(context.Background(), a.db, a.rec))
	l := a.naPovrsini(t, letva)
	if l.VrstaBiljeske != models.BiljeskaProcjena || *l.LevelCm != 638 || *l.ZaKnjigu().LevelCm != 21638 || l.Jedinica != models.JedinicaM {
		t.Errorf("poslije prijepisa: vrsta %q, na letvi %d, upisano %d, jedinica %q", l.VrstaBiljeske, *l.LevelCm, *l.ZaKnjigu().LevelCm, l.Jedinica)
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
// letvu, a očitanje koje je upisao novi program ne mijenja. Očitanje
// objekta čija se letva ili ono samo ne da pročitati ili upisati preskoči
// se, a ostala se prepišu: pokretanje ne smije pasti zbog jednog retka
// (nalaz pregleda #1123). Letva bez verzije u knjizi se ne dira. Greška
// čitanja popisa vraća se.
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
	u(`UPDATE readings SET measured_at = 'nije vrijeme' WHERE id = '`+idPrekoObjekta(rd.ID, prvaStrana).String()+`'`, 1)
	u(`UPDATE readings SET measured_at = 'nije vrijeme' WHERE id = '`+rd.ID.String()+`'`, 1)
	u(`CREATE TEMP TRIGGER ne_letvi BEFORE UPDATE ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`, 0)
	u(`DELETE FROM record_versions WHERE entity_id = '`+idPrekoObjekta(rd.ID, prvaStrana).String()+`'`, 1)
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

// Kad prijepis druge letve istog očitanja objekta ne uspije, vrati se i
// prva: ni na letvi ni u knjizi ne ostaje pola prijepisa, a ostala
// očitanja objekta se prepišu. Dnevnik kaže koji objekt i koja letva, da
// se prijepis neće ponoviti i koliko je preskočeno (drugi pregled #1123).
func TestPrijepisLosegRetkaVracaCijeloOcitanje(t *testing.T) {
	ctx := context.Background()
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	o := novaOkolinaPreko(t, "a")
	rd := o.staroOcitanjeObjekta(t, 0, models.BiljeskaProcjena, "")
	drugo := o.staroOcitanjeObjekta(t, 1, models.BiljeskaProcjena, "")
	gore, dolje := idPrekoObjekta(rd.ID, prvaStrana), idPrekoObjekta(rd.ID, drugaStrana)
	prije := len(o.kanali(t, gore))
	if _, err := o.db.Exec(`UPDATE readings SET measured_at = 'nije vrijeme' WHERE id = ?`, dolje.String()); err != nil {
		t.Fatal(err)
	}
	nuzno(t, RunFixups(ctx, o.db, o.rec))
	if l := o.naPovrsini(t, gore); l.VrstaBiljeske != "" || len(o.kanali(t, gore)) != prije {
		t.Errorf("prva letva lošeg očitanja: vrsta %q, %d verzija (prije %d)", l.VrstaBiljeske, len(o.kanali(t, gore)), prije)
	}
	for _, l := range o.letveObjekta(t, drugo) {
		if l.vrsta != models.BiljeskaProcjena {
			t.Errorf("drugo očitanje objekta nije prepisano: %+v", l)
		}
	}
	z := dnevnik.String()
	for _, dio := range []string{"preskočeno očitanje objekta Ustava Primjerovo, ", rd.ID.String() + ": letva Donjevo, nije vrijeme, " + dolje.String(),
		"Kad se prijepis dovrši, za njega se više neće ponavljati; ponovno spremi to očitanje objekta", "prepisano 2 očitanja letava, preskočeno 1 očitanja objekta"} {
		if !strings.Contains(z, dio) {
			t.Errorf("u dnevniku nema %q:\n%s", dio, z)
		}
	}
}

// Odraz (15.–29. 11. 2026.) procjene s objekta nema vrstu ni napomenu, pa
// je ulazio u račun kao izmjeren. Prijepis mu ih upiše s verzijom, a odraz
// ostaje odraz istog očitanja objekta (nalaz pregleda #1123).
func TestPrijepisOdrazaObjekta(t *testing.T) {
	ctx := context.Background()
	o := novaOkolinaPreko(t, "a")
	staro := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	staro.ID = uuid.New()
	staro.VrstaBiljeske, staro.Note = models.BiljeskaProcjena, "procjena s mosta"
	if _, err := o.repo.ImportBatch(ctx, []models.Reading{*staro}); err != nil {
		t.Fatal(err)
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.repo.odrazi(ctx, tx, staro); err != nil {
		t.Fatal(err)
	}
	nuzno(t, tx.Commit())
	verzija := map[int]int{}
	for _, s := range []int{prvaStrana, drugaStrana} {
		o.staraLetva(t, idOdraza(staro.ID.String(), s))
		verzija[s] = len(o.kanali(t, idOdraza(staro.ID.String(), s)))
	}
	nuzno(t, RunFixups(ctx, o.db, o.rec))
	for _, s := range []int{prvaStrana, drugaStrana} {
		id := idOdraza(staro.ID.String(), s)
		l := o.naPovrsini(t, id)
		if l.VrstaBiljeske != models.BiljeskaProcjena || l.Note != staro.Note || l.SourceRef != models.IzvorOdrazaObjekta+staro.ID.String() ||
			l.PrekoObjekta != "" || len(o.kanali(t, id)) != verzija[s]+1 {
			t.Errorf("odraz strane %d nakon prijepisa: vrsta %q, napomena %q, izvor %q, preko %q, %d verzija",
				s, l.VrstaBiljeske, l.Note, l.SourceRef, l.PrekoObjekta, len(o.kanali(t, id)))
		}
	}
}

// posaljiKanal prenosi drugom čvoru samo nove verzije zadanog kanala, kao
// razmjena računalu koje prati samo njega
func (o *okolinaPreko) posaljiKanal(t *testing.T, b *okolinaPreko, kanal string) {
	t.Helper()
	ctx := context.Background()
	vs, err := o.rec.Since(ctx, o.do, 0)
	if err != nil {
		t.Fatal(err)
	}
	o.do = vs[len(vs)-1].VersionID
	vs = slices.DeleteFunc(vs, func(v ledger.Version) bool { return v.Channel != kanal })
	if _, err := b.rec.Apply(ctx, vs); err != nil {
		t.Fatal(err)
	}
	nuzno(t, ApplyVersions(ctx, b.db, b.rec, vs))
}

// B je upisao očitanje objekta, a A ga je ispravio u pouzdano. B prati
// kanal nizvodne letve, ali ne i kanal objekta, pa ispravak objekta nije
// dobio, a ispravljenu letvu jest. B pri prijepisu tu letvu ne dira, jer joj
// zadnju verziju nije napisao on: stari objekt joj ne vraća procjenu (K1,
// nalaz pregleda #1123).
func TestPrijepisNeDiraLetvuKojuJeIspraviloDrugoRacunalo(t *testing.T) {
	ctx := context.Background()
	a, b := novaOkolinaPreko(t, "a"), novaOkolinaPreko(t, "b")
	rd := b.staroOcitanjeObjekta(t, 0, models.BiljeskaProcjena, "")
	b.posalji(t, a.cvorZaRazmjenu, "")
	izm := *rd
	izm.LevelCm, izm.Level2Cm, izm.VrstaBiljeske, izm.Note = cmPreko(155), cmPreko(95), "", ""
	izm.UpdatedAt = time.Now().UTC()
	nuzno(t, a.repo.Update(ctx, &izm))
	a.posaljiKanal(t, b, a.kanal2)
	dolje := idPrekoObjekta(rd.ID, drugaStrana)
	if l := b.naPovrsini(t, dolje); *l.LevelCm != 95 || l.VrstaBiljeske != "" {
		t.Fatalf("B nije dobio ispravljenu letvu: %+v", l)
	}
	nuzno(t, RunFixups(ctx, b.db, b.rec))
	if l := b.naPovrsini(t, dolje); *l.LevelCm != 95 || l.VrstaBiljeske != "" {
		t.Errorf("prijepis je pregazio letvu koju je ispravio A: %d cm, vrsta %q", *l.LevelCm, l.VrstaBiljeske)
	}
	if l := b.naPovrsini(t, idPrekoObjekta(rd.ID, prvaStrana)); l.VrstaBiljeske != models.BiljeskaProcjena {
		t.Errorf("vlastita letva B nije prepisana: vrsta %q", l.VrstaBiljeske)
	}
}

// Letvu čiju je zadnju verziju napisao noviji program prijepis ne smije
// prepisati: cijeli popravak se vrati i pokuša ponovno nakon nadogradnje,
// kao i drugi popravci, a pokretanje ne pada. Prijepis na završenoj
// transakciji vraća grešku.
func TestPrijepisLetveNovijeSheme(t *testing.T) {
	ctx := context.Background()
	o := novaOkolinaPreko(t, "a")
	rd := o.staroOcitanjeObjekta(t, 0, models.BiljeskaProcjena, "")
	gore := idPrekoObjekta(rd.ID, prvaStrana)
	if _, err := o.db.Exec(`UPDATE record_versions SET schema_version = ?
		WHERE version_id = (SELECT MAX(version_id) FROM record_versions WHERE entity_id = ?)`,
		ledger.ShemaEntiteta(EntityReadings)+1, gore.String()); err != nil {
		t.Fatal(err)
	}
	nuzno(t, RunFixups(ctx, o.db, o.rec))
	for _, l := range o.letveObjekta(t, rd) {
		if l.vrsta != "" {
			t.Errorf("letva je prepisana uz zapis novije sheme: %+v", l)
		}
	}
	var izveden int
	nuzno(t, o.db.QueryRow(`SELECT COUNT(*) FROM data_fixups WHERE name = ?`, prijepisLetavaObjekta.name).Scan(&izveden))
	if izveden != 0 {
		t.Error("prijepis je zabilježen kao izveden")
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	nuzno(t, tx.Rollback())
	if _, _, err := (&ReadingRepository{rec: o.rec}).prepisiPodTockom(ctx, tx, rd.ID.String()); err == nil {
		t.Error("prijepis na završenoj transakciji bez greške")
	}
}
