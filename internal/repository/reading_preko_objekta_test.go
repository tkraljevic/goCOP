package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Upis preko objekta (Odluke (29. 11. 2026.), 1, 2, 4 i 5). Izmišljeni
// sektor P s područjima 1 i 2. Letve: Gornjevo (dionica P.1.1, BP 1),
// Donjevo (P.2.1, BP 2) i Trećevo (P.1.1). Ustava Primjerovo u BP 1 ima
// uzvodnu letvu Gornjevo i nizvodnu Donjevo u drugom području, crpna
// stanica Bezdolje samo unutarnju letvu Trećevo, a ustava Bezletvica
// nijednu.
type okolinaPreko struct {
	*cvorZaRazmjenu
	repo                 *ReadingRepository
	gornja, donja, treca string
	ustava, cs, bezLetve string
	kanal1, kanal2       string
}

const (
	letvaGornjevo  = "0d1e0000-0000-4000-8000-000000000001"
	letvaDonjevo   = "0d1e0000-0000-4000-8000-000000000002"
	letvaTrecevo   = "0d1e0000-0000-4000-8000-000000000003"
	ustavaPrimjer  = "0d1e0000-0000-4000-8000-000000000011"
	csBezdolje     = "0d1e0000-0000-4000-8000-000000000012"
	ustavaBezLetve = "0d1e0000-0000-4000-8000-000000000013"
)

// kadPreko je jutarnje očitanje 15. 11. 2026. u 7 h
var kadPreko = time.Date(2026, 11, 15, 7, 0, 0, 0, models.Zagreb)

func novaOkolinaPreko(t *testing.T, ime string) *okolinaPreko {
	t.Helper()
	c := noviCvorZaRazmjenu(t, ime)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI'), (2, 'P', 'Mali sliv Donjica', 'VGI')`,
		`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES
			('` + letvaGornjevo + `', 'gornjevo', 'Gornjevo', '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
			('` + letvaDonjevo + `', 'donjevo', 'Donjevo', '2026-01-01 00:00:00', '2026-01-01 00:00:00'),
			('` + letvaTrecevo + `', 'trecevo', 'Trećevo', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`,
		`INSERT INTO structures (id, code, name, kind, sector_id, area_id, station_id, station_down_id, created_at, updated_at) VALUES
			('` + ustavaPrimjer + `', 'u-primjerovo', 'Ustava Primjerovo', 'USTAVA', 'P', 1, '` + letvaGornjevo + `', '` + letvaDonjevo + `', '2026-01-01', '2026-01-01'),
			('` + csBezdolje + `', 'cs-bezdolje', 'CS Bezdolje', 'CRPNA_STANICA', 'P', 1, '` + letvaTrecevo + `', '', '2026-01-01', '2026-01-01'),
			('` + ustavaBezLetve + `', 'u-bezletvica', 'Ustava Bezletvica', 'USTAVA', 'P', 1, '', '', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := c.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []models.Section{{Code: "P.1.1", AreaID: 1, SectorID: "P"}, {Code: "P.2.1", AreaID: 2, SectorID: "P"}} {
		if err := db.WriteSection(ctx, c.db, &s); err != nil {
			t.Fatal(err)
		}
	}
	for i, v := range [][2]string{{"P.1.1", letvaGornjevo}, {"P.2.1", letvaDonjevo}, {"P.1.1", letvaTrecevo}} {
		if _, err := c.db.Exec(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, ?, ?, ?)`,
			"veza-"+string(rune('a'+i)), v[0], v[1], time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	return &okolinaPreko{cvorZaRazmjenu: c, repo: NewReadingRepository(c.db, c.rec),
		gornja: letvaGornjevo, donja: letvaDonjevo, treca: letvaTrecevo,
		ustava: ustavaPrimjer, cs: csBezdolje, bezLetve: ustavaBezLetve,
		kanal1: ledger.ChannelFor(ledger.ChannelReadings, 1, 2026), kanal2: ledger.ChannelFor(ledger.ChannelReadings, 2, 2026)}
}

func cmPreko(v int) *int { return &v }

// ocitanjeObjekta je ručno očitanje objekta iz obrasca
func ocitanjeObjekta(objekt string, gore, dolje *int) *models.Reading {
	return &models.Reading{StructureID: objekt, MeasuredAt: kadPreko, LevelCm: gore, Level2Cm: dolje,
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ivo Ivić", UserID: "0d1e0000-0000-4000-8000-0000000000aa"}
}

// naPovrsini je očitanje s površine kakvo je u bazi, bez dopune s letava
// uredjajIza upiše letvama očitanje mjernog uređaja pola sata iza
// očitanja objekta: stanje ispravka gleda samo ručno iza kojeg je preuzeto
// barem jedno očitanje uređaja. Broj je izmišljen.
func (o *okolinaPreko) uredjajIza(t *testing.T, letve ...string) {
	t.Helper()
	cm := 300
	for _, letva := range letve {
		if _, err := o.repo.ImportBatch(context.Background(), []models.Reading{{ID: uuid.New(), StationID: letva,
			MeasuredAt: kadPreko.Add(30 * time.Minute), LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "proba"}}); err != nil {
			t.Fatal(err)
		}
	}
}

func (o *okolinaPreko) naPovrsini(t *testing.T, id uuid.UUID) *models.Reading {
	t.Helper()
	rd, err := getReadingTx(context.Background(), o.db, id.String())
	if err != nil {
		t.Fatal(err)
	}
	return rd
}

// kanali vraća kanale svih verzija zapisa, redom nastanka, i kanal na površini
func (o *okolinaPreko) kanali(t *testing.T, id uuid.UUID) []string {
	t.Helper()
	rows, err := o.db.Query(`SELECT channel FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY version_id`, EntityReadings, id.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		out = append(out, k)
	}
	return out
}

func istiKanal(t *testing.T, opis string, kanali []string, broj int, kanal string) {
	t.Helper()
	if len(kanali) != broj {
		t.Errorf("%s: %d verzija, očekivano %d: %v", opis, len(kanali), broj, kanali)
	}
	for i, k := range kanali {
		if k != kanal {
			t.Errorf("%s: verzija %d u kanalu %q, a treba %q", opis, i+1, k, kanal)
		}
	}
}

func jednakCm(a, b *int) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// Ustava: uzvodni vodostaj na uzvodnu letvu, nizvodni na nizvodnu u drugom
// području, zapornica na objekt bez vodostaja, sve u jednom upisu i s istim
// vremenom; izmjena i brisanje na objektu idu na sva tri, a svako ostaje u
// kanalu onoga čemu pripada
func TestUpisPrekoObjektaPiseNaLetve(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	rd.Gate, rd.GatePct, rd.Note = models.GateOpen, cmPreko(40), "zapornica podignuta ujutro"
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	gore, dolje := idPrekoObjekta(rd.ID, prvaStrana), idPrekoObjekta(rd.ID, drugaStrana)
	obj := o.naPovrsini(t, rd.ID)
	if obj == nil || obj.LevelCm != nil || obj.Level2Cm != nil || obj.Gate != models.GateOpen || *obj.GatePct != 40 || obj.PrekoObjekta != "" {
		t.Fatalf("na objektu treba ostati samo zapornica: %+v", obj)
	}
	for _, s := range []struct {
		id    uuid.UUID
		letva string
		cm    int
	}{{gore, o.gornja, 120}, {dolje, o.donja, 80}} {
		l := o.naPovrsini(t, s.id)
		if l == nil || l.StationID != s.letva || l.StructureID != "" || *l.LevelCm != s.cm || l.PrekoObjekta != o.ustava ||
			!l.MeasuredAt.Equal(kadPreko) || l.Source != models.ReadingSourceManual || l.Observer != "Ivo Ivić" || l.UserID != rd.UserID ||
			l.Gate != "" || l.Note != "" || !l.UpisanoPrekoObjekta() || !l.VezanoUzObjekt() || l.JeOdrazObjekta() {
			t.Errorf("očitanje letve %s: %+v", s.letva, l)
		}
	}
	if !jednakCm(rd.LevelCm, cmPreko(120)) || !jednakCm(rd.Level2Cm, cmPreko(80)) {
		t.Errorf("upis je promijenio očitanje pozivatelja: %+v", rd)
	}

	// prikaz: objekt pokazuje vodostaje s letava, i nakon razmjene
	o.provjeriPrikaz(t, rd.ID, cmPreko(120), cmPreko(80))
	b := novaOkolinaPreko(t, "b")
	o.posalji(t, b.cvorZaRazmjenu, "")
	b.provjeriPrikaz(t, rd.ID, cmPreko(120), cmPreko(80))
	if l := b.naPovrsini(t, dolje); l == nil || l.PrekoObjekta != o.ustava {
		t.Fatalf("primljeno očitanje nizvodne letve: %+v", l)
	}

	// izmjena: novo vrijeme i uzvodni idu na letvu, nizvodnog više nema
	rd.MeasuredAt, rd.LevelCm, rd.Level2Cm = kadPreko.Add(5*time.Minute), cmPreko(118), nil
	if err := o.repo.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if l := o.naPovrsini(t, gore); l == nil || *l.LevelCm != 118 || !l.MeasuredAt.Equal(rd.MeasuredAt) {
		t.Errorf("uzvodna letva nakon izmjene: %+v", l)
	}
	if o.naPovrsini(t, dolje) != nil {
		t.Error("nizvodni vodostaj obrisan na objektu ostao je na letvi")
	}
	if obj = o.naPovrsini(t, rd.ID); obj.LevelCm != nil || !obj.MeasuredAt.Equal(rd.MeasuredAt) {
		t.Errorf("objekt nakon izmjene: %+v", obj)
	}
	o.provjeriPrikaz(t, rd.ID, cmPreko(118), nil)

	// nizvodni dopisan: vraća se na nizvodnu letvu pod istim identitetom
	rd.Level2Cm = cmPreko(77)
	if err := o.repo.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if l := o.naPovrsini(t, dolje); l == nil || l.StationID != o.donja || *l.LevelCm != 77 {
		t.Errorf("dopisani nizvodni: %+v", l)
	}

	if err := o.repo.Delete(ctx, rd.ID); err != nil {
		t.Fatal(err)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings`); n != 0 {
		t.Errorf("nakon brisanja na objektu ostalo je %d očitanja", n)
	}
	// upis, dvije izmjene i brisanje: svako u kanalu onoga čemu pripada
	istiKanal(t, "objekt", o.kanali(t, rd.ID), 4, o.kanal1)
	istiKanal(t, "uzvodna letva", o.kanali(t, gore), 4, o.kanal1)
	istiKanal(t, "nizvodna letva u drugom području", o.kanali(t, dolje), 4, o.kanal2)
	o.posalji(t, b.cvorZaRazmjenu, "")
	if n := brojRedaka(t, b.db, `SELECT count(*) FROM readings`); n != 0 {
		t.Errorf("drugi čvor nakon brisanja ima %d očitanja", n)
	}
}

// Obrazac objekta ima jedno polje vrste za oba vodostaja. Granica upisana na
// ustavi ide na obje letve, s napomenom, pa ručno očitanje ni na jednoj ne
// postavlja ispravak. Vrh ostaje samo na objektu: letve dobiju praznu vrstu i
// bez napomene, a izmjena s granice na vrh briše vrstu s letava. Drugo
// računalo dobiva isto.
func TestVrstaBiljeskePrekoObjekta(t *testing.T) {
	a, b := novaOkolinaPreko(t, "a"), novaOkolinaPreko(t, "b")
	ctx := context.Background()
	rd := ocitanjeObjekta(a.ustava, cmPreko(143), cmPreko(97))
	rd.VrstaBiljeske = models.BiljeskaIznad
	rd.Note = "voda preko letve"
	if err := a.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	a.uredjajIza(t, a.gornja)
	if s, err := a.repo.StanjeIspravka(ctx, a.gornja, kadPreko.Add(time.Hour)); err != nil || !s.RucnoKad.IsZero() {
		t.Errorf("granica preko objekta postavlja ispravak: %+v, %v", s, err)
	}
	letve := func(ime string, c *okolinaPreko, vrsta, napomena string) {
		t.Helper()
		for _, strana := range []int{prvaStrana, drugaStrana} {
			l := c.naPovrsini(t, idPrekoObjekta(rd.ID, strana))
			if l == nil || l.VrstaBiljeske != vrsta || l.Note != napomena {
				t.Errorf("%s, strana %d: očitanje letve %+v, očekivana vrsta %q i napomena %q", ime, strana, l, vrsta, napomena)
			}
		}
	}
	letve("a", a, models.BiljeskaIznad, "voda preko letve")
	for _, k := range []struct{ objekt, letve, napomena string }{
		{models.BiljeskaVrh, "", ""},
		{models.BiljeskaNepouzdano, models.BiljeskaNepouzdano, "voda preko letve"},
		{models.BiljeskaDogadaj, "", ""},
		{models.BiljeskaProcjena, models.BiljeskaProcjena, "voda preko letve"},
		{"", "", ""},
	} {
		rd.VrstaBiljeske = k.objekt
		if err := a.repo.Update(ctx, rd); err != nil {
			t.Fatal(err)
		}
		a.posalji(t, b.cvorZaRazmjenu, "")
		letve("a", a, k.letve, k.napomena)
		letve("b", b, k.letve, k.napomena)
		if o := a.naPovrsini(t, rd.ID); o.VrstaBiljeske != k.objekt {
			t.Errorf("objekt ima vrstu %q, a upisano je %q", o.VrstaBiljeske, k.objekt)
		}
	}
	rd.VrstaBiljeske = models.BiljeskaVrh
	if err := a.repo.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if s, err := a.repo.StanjeIspravka(ctx, a.gornja, kadPreko.Add(time.Hour)); err != nil || s.RucnoKad.IsZero() {
		t.Errorf("vrh na objektu ne postavlja ispravak na letvi: %+v, %v", s, err)
	}
}

// Sumnjivo očitanje upisano na objektu je sumnjivo i na letvama, pa ni na
// gornjoj ni na donjoj ne postavlja ispravak mjernog uređaja; isto očitanje
// bez oznake ga postavlja na obje.
func TestSumnjivoPrekoObjektaBezIspravka(t *testing.T) {
	for _, kvaliteta := range []string{models.QualityUncertain, ""} {
		o := novaOkolinaPreko(t, "a")
		ctx := context.Background()
		rd := ocitanjeObjekta(o.ustava, cmPreko(143), cmPreko(97))
		rd.Quality = kvaliteta
		if err := o.repo.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
		o.uredjajIza(t, o.gornja, o.donja)
		for _, letva := range []string{o.gornja, o.donja} {
			s, err := o.repo.StanjeIspravka(ctx, letva, kadPreko.Add(time.Hour))
			if err != nil || s.RucnoKad.IsZero() != (kvaliteta == models.QualityUncertain) {
				t.Errorf("kvaliteta %q, letva %s: zadnje ručno %v (%v)", kvaliteta, letva, s.RucnoKad, err)
			}
		}
	}
}

// Letve sumnjivog očitanja objekta koje je stariji program ostavio bez
// kvalitete dobiju je natrag kad se objekt ponovno spremi.
func TestSumnjivoSeVracaNaLetvePriIzmjeni(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(143), cmPreko(97))
	rd.Quality = models.QualityUncertain
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if _, err := o.db.Exec(`UPDATE readings SET quality = '' WHERE id IN (?, ?)`,
		idPrekoObjekta(rd.ID, prvaStrana).String(), idPrekoObjekta(rd.ID, drugaStrana).String()); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	for _, strana := range []int{prvaStrana, drugaStrana} {
		if l := o.naPovrsini(t, idPrekoObjekta(rd.ID, strana)); l == nil || l.Quality != models.QualityUncertain {
			t.Errorf("strana %d nakon izmjene objekta: %+v", strana, l)
		}
	}
}

// provjeriPrikaz: Get, List, ListForGauges i LatestPerGauge pokazuju na
// objektu vodostaje s letava
func (o *okolinaPreko) provjeriPrikaz(t *testing.T, id uuid.UUID, gore, dolje *int) {
	t.Helper()
	ctx := context.Background()
	jedno, err := o.repo.Get(ctx, id)
	if err != nil || jedno == nil {
		t.Fatalf("Get: %+v %v", jedno, err)
	}
	objekt := jedno.StructureID
	popis, err := o.repo.List(ctx, ReadingFilter{StructureID: objekt})
	if err != nil || len(popis) != 1 {
		t.Fatalf("List: %+v %v", popis, err)
	}
	zaLetve, err := o.repo.ListForGauges(ctx, nil, []string{objekt}, time.Time{}, time.Time{})
	if err != nil || len(zaLetve) != 1 {
		t.Fatalf("ListForGauges: %+v %v", zaLetve, err)
	}
	zadnja, err := o.repo.LatestPerGauge(ctx)
	if err != nil || len(zadnja["structure:"+objekt]) != 1 {
		t.Fatalf("LatestPerGauge: %+v %v", zadnja, err)
	}
	rucno, err := o.repo.ZadnjeRucnoOd(ctx, "", objekt, time.Time{})
	if err != nil || rucno == nil {
		t.Fatalf("ZadnjeRucnoOd: %+v %v", rucno, err)
	}
	for opis, rd := range map[string]*models.Reading{"Get": jedno, "List": &popis[0], "ListForGauges": &zaLetve[0],
		"LatestPerGauge": &zadnja["structure:"+objekt][0], "ZadnjeRucnoOd": rucno} {
		if !jednakCm(rd.LevelCm, gore) || !jednakCm(rd.Level2Cm, dolje) {
			t.Errorf("%s: objekt pokazuje %v / %v", opis, rd.LevelCm, rd.Level2Cm)
		}
	}
}

// Objekt bez letve za neku stranu: vodostaj te strane ostaje na objektu, i
// pri izmjeni, a drugi ide na letvu (plan, „Objekt bez letve”)
func TestObjektBezLetveZaStranu(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.cs, cmPreko(50), cmPreko(30))
	rd.StructureState = models.StructureStateIdle
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if obj := o.naPovrsini(t, rd.ID); obj.LevelCm != nil || !jednakCm(obj.Level2Cm, cmPreko(30)) || obj.StructureState != models.StructureStateIdle {
		t.Fatalf("crpna stanica bez vanjske letve: %+v", obj)
	}
	if l := o.naPovrsini(t, idPrekoObjekta(rd.ID, prvaStrana)); l == nil || l.StationID != o.treca || *l.LevelCm != 50 {
		t.Fatalf("unutarnja letva: %+v", l)
	}
	if o.naPovrsini(t, idPrekoObjekta(rd.ID, drugaStrana)) != nil {
		t.Fatal("vanjski vodostaj bez letve upisan je na letvu")
	}
	o.provjeriPrikaz(t, rd.ID, cmPreko(50), cmPreko(30))

	// vanjska letva upisana poslije: vodostaj koji je stajao na objektu ostaje
	// na objektu dok ga prijenos ne prebaci
	if _, err := o.db.Exec(`UPDATE structures SET station_down_id = ? WHERE id = ?`, o.donja, o.cs); err != nil {
		t.Fatal(err)
	}
	rd.Level2Cm = cmPreko(31)
	if err := o.repo.Update(ctx, rd); err != nil {
		t.Fatal(err)
	}
	if obj := o.naPovrsini(t, rd.ID); !jednakCm(obj.Level2Cm, cmPreko(31)) || o.naPovrsini(t, idPrekoObjekta(rd.ID, drugaStrana)) != nil {
		t.Errorf("vanjski vodostaj nakon izmjene: %+v", obj)
	}

	samo := ocitanjeObjekta(o.bezLetve, cmPreko(12), cmPreko(11))
	if err := o.repo.Create(ctx, samo); err != nil {
		t.Fatal(err)
	}
	if obj := o.naPovrsini(t, samo.ID); !jednakCm(obj.LevelCm, cmPreko(12)) || !jednakCm(obj.Level2Cm, cmPreko(11)) {
		t.Errorf("ustava bez letava: %+v", obj)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings WHERE preko_objekta = ?`, o.bezLetve); n != 0 {
		t.Errorf("ustava bez letava upisala je %d očitanja letve", n)
	}
}

// Staro očitanje objekta (vodostaj na objektu, kao iz uvoza) pri izmjeni
// zadržava vodostaj na objektu; novi vodostaj strane koja ga nije imala ide
// na letvu. Odraz staroga očitanja prati objekt i briše se s njim.
func TestStaroOcitanjeObjektaPriIzmjeni(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	staro := ocitanjeObjekta(o.ustava, cmPreko(140), nil)
	staro.ID, staro.Origin = uuid.New(), models.ReadingOriginBP16
	if _, err := o.repo.ImportBatch(ctx, []models.Reading{*staro}); err != nil {
		t.Fatal(err)
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.repo.odrazi(ctx, tx, staro); err != nil { // odraz kakav je pisao program od 15. 11.
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	odraz := idOdraza(staro.ID.String(), 1)
	staro.LevelCm, staro.Level2Cm = cmPreko(141), cmPreko(90)
	if err := o.repo.Update(ctx, staro); err != nil {
		t.Fatal(err)
	}
	if obj := o.naPovrsini(t, staro.ID); !jednakCm(obj.LevelCm, cmPreko(141)) || obj.Level2Cm != nil {
		t.Errorf("staro očitanje nakon izmjene: %+v", obj)
	}
	if o.naPovrsini(t, idPrekoObjekta(staro.ID, prvaStrana)) != nil {
		t.Error("uzvodni vodostaj staroga očitanja prešao je na letvu")
	}
	if l := o.naPovrsini(t, idPrekoObjekta(staro.ID, drugaStrana)); l == nil || *l.LevelCm != 90 || l.StationID != o.donja {
		t.Errorf("novi nizvodni: %+v", l)
	}
	if l := o.naPovrsini(t, odraz); l == nil || *l.LevelCm != 141 || !l.JeOdrazObjekta() {
		t.Errorf("odraz staroga očitanja ne prati objekt: %+v", l)
	}
	o.provjeriPrikaz(t, staro.ID, cmPreko(141), cmPreko(90))
	if err := o.repo.Delete(ctx, staro.ID); err != nil {
		t.Fatal(err)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings`); n != 0 {
		t.Errorf("nakon brisanja staroga očitanja ostalo je %d očitanja", n)
	}

	// očitanje bez odraza ga izmjenom ne dobiva
	novo := ocitanjeObjekta(o.ustava, cmPreko(100), nil)
	novo.ID = uuid.New()
	if _, err := o.repo.ImportBatch(ctx, []models.Reading{*novo}); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.Update(ctx, novo); err != nil {
		t.Fatal(err)
	}
	if o.naPovrsini(t, idOdraza(novo.ID.String(), 1)) != nil {
		t.Error("izmjena je napravila odraz")
	}
}

// Očitanje letve s objektom i letvom ide po letvi: kanal letve, i kad je
// očitanje vezano uz objekt drugog područja
func TestKanalOcitanjaLetvePoLetvi(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := &models.Reading{StationID: o.donja, StructureID: o.ustava, MeasuredAt: kadPreko}
	if k := readingChannel(ctx, o.db, rd); k != o.kanal2 {
		t.Errorf("kanal očitanja letve: %q, treba %q", k, o.kanal2)
	}
	if k := readingChannel(ctx, o.db, &models.Reading{StructureID: o.ustava, MeasuredAt: kadPreko}); k != o.kanal1 {
		t.Errorf("kanal očitanja objekta: %q, treba %q", k, o.kanal1)
	}
}

// ocitanjeStarijegCvora je očitanje kako ga zapisuje program koji polje
// preko_objekta ne poznaje (skraćeno na ono što test mijenja)
type ocitanjeStarijegCvora struct {
	ID         uuid.UUID `json:"id"`
	StationID  string    `json:"station_id"`
	MeasuredAt time.Time `json:"measured_at"`
	LevelCm    *int      `json:"level_cm"`
	Source     string    `json:"source"`
	Note       string    `json:"note"`
}

// Stariji čvor polje ne poznaje: kad sam izmijeni očitanje letve, knjiga ga
// prepiše iz prethodne verzije, pa veza s objektom ostaje
func TestPrekoObjektaPrezivljavaIzmjenuStarijegCvora(t *testing.T) {
	a, b := novaOkolinaPreko(t, "a"), novaOkolinaPreko(t, "b")
	ctx := context.Background()
	rd := ocitanjeObjekta(a.ustava, cmPreko(120), nil)
	if err := a.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	a.posalji(t, b.cvorZaRazmjenu, "")
	gore := idPrekoObjekta(rd.ID, prvaStrana)
	stari := ocitanjeStarijegCvora{ID: gore, StationID: a.gornja, MeasuredAt: kadPreko.UTC(), LevelCm: cmPreko(121),
		Source: models.ReadingSourceManual, Note: "ispravio Ivo Ivić"}
	if _, err := b.rec.RecordIn(ctx, b.db, a.kanal1, EntityReadings, gore.String(), stari); err != nil {
		t.Fatal(err)
	}
	v, err := b.rec.Latest(ctx, EntityReadings, gore.String())
	if err != nil {
		t.Fatal(err)
	}
	var polja map[string]json.RawMessage
	if err := json.Unmarshal(v.Payload, &polja); err != nil || string(polja["preko_objekta"]) != `"`+a.ustava+`"` {
		t.Fatalf("verzija starijeg čvora nije zadržala vezu s objektom: %s, %v", v.Payload, err)
	}
	b.posalji(t, a.cvorZaRazmjenu, "")
	if l := a.naPovrsini(t, gore); l == nil || l.PrekoObjekta != a.ustava || *l.LevelCm != 121 || l.Note != "ispravio Ivo Ivić" {
		t.Fatalf("očitanje letve nakon izmjene starijeg čvora: %+v", l)
	}
	a.provjeriPrikaz(t, rd.ID, cmPreko(121), nil)
}

// Vodostaj upisan preko objekta ne broji se kao navika na letvi: osoba je
// očitala objekt, a on se broji kao i dosad
func TestNavikePreskacuVodostajPrekoObjekta(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	rd.MeasuredAt = time.Now().Add(-time.Hour)
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	navike, err := o.repo.HabitsFor(ctx, rd.UserID, rd.Observer, time.Now().AddDate(0, 0, -1))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"structure:" + o.ustava}; !reflect.DeepEqual(kljuceviNavika(navike), want) {
		t.Errorf("navike: %v, očekivano %v", kljuceviNavika(navike), want)
	}
}

func kljuceviNavika(n map[string]GaugeHabit) []string {
	var out []string
	for k := range n {
		out = append(out, k)
	}
	return out
}

// Dnevnik vodočuvara: očitanje ustave upisano preko objekta stoji jednom, s
// imenom objekta i oba vodostaja s letava
func TestOcitanjaDanaPrekoObjekta(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	bez := ocitanjeObjekta(o.cs, nil, nil)
	bez.StructureState = models.StructureStateIdle
	if err := o.repo.Create(ctx, bez); err != nil {
		t.Fatal(err)
	}
	l, err := NewVodocuvarRepository(o.db, o.rec).OcitanjaDana(ctx, rd.UserID, kadPreko)
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 1 || l[0].Postaja != "Ustava Primjerovo" || l[0].Vrsta != models.StructureKindSluice ||
		!jednakCm(l[0].Vodostaj, cmPreko(120)) || !jednakCm(l[0].Vodostaj2, cmPreko(80)) {
		t.Errorf("očitanja dana: %+v", l)
	}
}

// Greška baze u upisu preko objekta vraća se, pa se cijeli upis poništi:
// objekt i letve ne smiju se razići
func TestUpisPrekoObjektaGreskeBaze(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	o.db.SetMaxOpenConns(1) // privremeni okidač vrijedi samo na svojoj vezi
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(80))
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	okidac := func(sql string) {
		t.Helper()
		if _, err := o.db.Exec(`DROP TRIGGER IF EXISTS temp.ne_letvi; ` + sql); err != nil {
			t.Fatal(err)
		}
	}
	okidac(`CREATE TEMP TRIGGER ne_letvi BEFORE INSERT ON readings WHEN NEW.preko_objekta != '' BEGIN SELECT RAISE(ABORT, 'ne'); END`)
	if err := o.repo.Create(ctx, ocitanjeObjekta(o.ustava, cmPreko(1), nil)); err == nil {
		t.Error("upis na objekt prošao je bez letve")
	}
	okidac(`CREATE TEMP TRIGGER ne_letvi BEFORE UPDATE ON readings WHEN NEW.preko_objekta != '' BEGIN SELECT RAISE(ABORT, 'ne'); END`)
	izmjena := *rd
	izmjena.LevelCm = cmPreko(2)
	if err := o.repo.Update(ctx, &izmjena); err == nil {
		t.Error("izmjena na objektu prošla je bez letve")
	}
	okidac(`CREATE TEMP TRIGGER ne_letvi BEFORE DELETE ON readings WHEN OLD.preko_objekta != '' BEGIN SELECT RAISE(ABORT, 'ne'); END`)
	if err := o.repo.Delete(ctx, rd.ID); err == nil {
		t.Error("brisanje na objektu prošlo je bez letve")
	}
	izmjena.Level2Cm = nil
	if err := o.repo.Update(ctx, &izmjena); err == nil {
		t.Error("izmjena je obrisala nizvodni vodostaj bez brisanja na letvi")
	}
	okidac(`CREATE TEMP TRIGGER ne_letvi BEFORE INSERT ON readings WHEN NEW.structure_id != '' BEGIN SELECT RAISE(ABORT, 'ne'); END`)
	if err := o.repo.Create(ctx, ocitanjeObjekta(o.ustava, cmPreko(1), nil)); err == nil {
		t.Error("upis bez objekta")
	}
	okidac(`CREATE TEMP TRIGGER ne_letvi BEFORE UPDATE OF level_cm ON readings WHEN NEW.structure_id != '' BEGIN SELECT RAISE(ABORT, 'ne'); END`)
	if err := o.repo.Update(ctx, &izmjena); err == nil {
		t.Error("izmjena bez objekta")
	}
	okidac(``)
	o.provjeriPrikaz(t, rd.ID, cmPreko(120), cmPreko(80))

	u := func(priprema string, radnja func(*sql.Tx) error) {
		t.Helper()
		tx, err := o.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(priprema); err != nil {
			t.Fatal(err)
		}
		if radnja(tx) == nil {
			t.Errorf("bez greške uz: %s", priprema)
		}
	}
	upisi := func(tx *sql.Tx) error { return o.repo.upisiNovo(ctx, tx, ocitanjeObjekta(o.ustava, cmPreko(3), nil)) }
	izmijeni := func(tx *sql.Tx) error { return o.repo.izmijeni(ctx, tx, &izmjena, rd) }
	u(`ALTER TABLE structures RENAME TO s2`, upisi)
	u(`ALTER TABLE structures RENAME TO s2`, izmijeni)
	u(`ALTER TABLE readings RENAME TO r2`, upisi)
	u(`ALTER TABLE readings RENAME TO r2`, func(tx *sql.Tx) error { return o.repo.obrisiSObjektom(ctx, tx, rd) })
	u(`ALTER TABLE readings RENAME TO r2`, func(tx *sql.Tx) error { _, err := imaOdraz(ctx, tx, rd.ID.String()); return err })
	u(`ALTER TABLE readings RENAME TO r2`, func(tx *sql.Tx) error { return o.repo.odrazi(ctx, tx, rd) })
	u(`DROP TABLE record_versions`, func(tx *sql.Tx) error { return o.repo.izmijeni(ctx, tx, &izmjena, &models.Reading{ID: rd.ID}) })
	u(`CREATE TEMP TRIGGER ne_odrazu BEFORE DELETE ON readings BEGIN SELECT RAISE(ABORT, 'ne'); END`,
		func(tx *sql.Tx) error { return o.repo.obrisiSObjektom(ctx, tx, rd) })
}

// Greška baze pri čitanju za prikaz i pri izmjeni vraća se
func TestPrikazPrekoObjektaGreskeBaze(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), nil)
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	zatvorena := zatvorenaBaza(t)
	if err := dopuniSLetava(ctx, zatvorena, []models.Reading{*rd}); err == nil {
		t.Error("dopuna iz zatvorene baze bez greške")
	}
	if err := o.repo.odrazi(ctx, nil, &models.Reading{StationID: o.gornja}); err != nil {
		t.Errorf("očitanje letve nema odraza: %v", err)
	}
	// izmjena kad se očitanje ne da pročitati
	if _, err := o.db.Exec(`ALTER TABLE readings RENAME TO r2`); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.Update(ctx, rd); err == nil {
		t.Error("izmjena bez tablice očitanja bez greške")
	}
	if _, err := o.db.Exec(`ALTER TABLE r2 RENAME TO readings`); err != nil {
		t.Fatal(err)
	}
	// stupac vodostaja koji nije broj ne da se pročitati; letva je maknuta, pa
	// ga čita samo dopuna s letava
	if _, err := o.db.Exec(`UPDATE readings SET level_cm = 'nije broj', station_id = '' WHERE preko_objekta != ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.repo.Get(ctx, rd.ID); err == nil {
		t.Error("Get s nečitljivim vodostajem letve bez greške")
	}
	if _, err := o.repo.LatestPerGauge(ctx); err == nil {
		t.Error("LatestPerGauge s nečitljivim vodostajem letve bez greške")
	}
	if _, err := o.repo.List(ctx, ReadingFilter{StructureID: o.ustava}); err == nil {
		t.Error("List s nečitljivim vodostajem letve bez greške")
	}
	if err := o.repo.Update(ctx, &models.Reading{ID: uuid.New(), MeasuredAt: kadPreko}); err == nil {
		t.Error("izmjena nepostojećeg očitanja bez greške")
	}
	zatvoreni := NewReadingRepository(zatvorena, o.rec)
	if err := zatvoreni.Update(ctx, rd); err == nil {
		t.Error("izmjena u zatvorenoj bazi bez greške")
	}
	if _, err := zatvoreni.Get(ctx, rd.ID); err == nil {
		t.Error("Get iz zatvorene baze bez greške")
	}
	if _, err := zatvoreni.List(ctx, ReadingFilter{}); err == nil {
		t.Error("List iz zatvorene baze bez greške")
	}
	if _, err := NewVodocuvarRepository(o.db, o.rec).OcitanjaDana(ctx, rd.UserID, kadPreko); err == nil {
		t.Error("očitanja dana s nečitljivim vodostajem letve bez greške")
	}
}

// Veliki popis traži vodostaje s letava u dijelovima, ne jednim upitom
func TestVodostajiLetavaUDijelovima(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), nil)
	if err := o.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, 2*najviseUUpitu+1)
	for range 2 * najviseUUpitu {
		ids = append(ids, uuid.NewString())
	}
	ids = append(ids, idPrekoObjekta(rd.ID, prvaStrana).String())
	got, err := vodostajiLetava(ctx, o.db, ids)
	if err != nil || len(got) != 1 || *got[ids[len(ids)-1]].cm != 120 {
		t.Errorf("vodostaji u dijelovima: %v %v", got, err)
	}
}
