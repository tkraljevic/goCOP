package repository

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// uvezenoSObjekta je očitanje objekta iz stare evidencije, sa stalnim
// identifikatorom
func uvezenoSObjekta(objekt string, gore, dolje *int) models.Reading {
	rd := ocitanjeObjekta(objekt, gore, dolje)
	rd.ID, rd.Origin, rd.SourceRef = uuid.New(), models.ReadingOriginBP16, "proba:1"
	return *rd
}

// Uvezeno očitanje objekta upisuje se kao kroz obrazac: vodostaji su na
// letvama, a zapornica na objektu. Prije je uvoz vodostaj ostavio na
// objektu, pa ga na letvi nije bilo.
func TestUvozVodostajObjektaPiseNaLetve(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	ustava := uvezenoSObjekta(o.ustava, cmPreko(140), cmPreko(90))
	ustava.Gate = models.GateClosed
	naLetvi := uvezenoSObjekta("", cmPreko(210), nil)
	naLetvi.StationID = o.treca
	serija := []models.Reading{ustava, naLetvi}
	if n, err := o.repo.UveziPrekoObjekta(ctx, serija); err != nil || n != 2 {
		t.Fatalf("upisano %d, %v", n, err)
	}
	if obj := o.naPovrsini(t, ustava.ID); obj == nil || obj.HasLevel() || obj.Gate != models.GateClosed {
		t.Errorf("na objektu: %+v", obj)
	}
	for strana, ocek := range map[int]struct {
		letva string
		cm    int
	}{prvaStrana: {o.gornja, 140}, drugaStrana: {o.donja, 90}} {
		l := o.naPovrsini(t, idPrekoObjekta(ustava.ID, strana))
		if l == nil || l.StationID != ocek.letva || l.LevelCm == nil || *l.LevelCm != ocek.cm || l.PrekoObjekta != o.ustava ||
			l.Origin != models.ReadingOriginBP16 || !l.MeasuredAt.Equal(kadPreko) {
			t.Errorf("strana %d: %+v", strana, l)
		}
	}
	if l := o.naPovrsini(t, naLetvi.ID); l == nil || *l.LevelCm != 210 || l.PrekoObjekta != "" {
		t.Errorf("očitanje letve: %+v", l)
	}

	// ponovljeni uvoz ne dodaje ni očitanja ni verzije
	verzija := brojRedaka(t, o.db, `SELECT count(*) FROM record_versions`)
	if n, err := o.repo.UveziPrekoObjekta(ctx, serija); err != nil || n != 0 {
		t.Errorf("ponovljeni uvoz: upisano %d, %v", n, err)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM record_versions`); n != verzija {
		t.Errorf("ponovljeni uvoz: %d verzija, bilo ih je %d", n, verzija)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings`); n != 4 {
		t.Errorf("u bazi %d očitanja, očekivano 4", n)
	}
}

// Računalo može imati očitanje letve, a očitanje objekta ne, jer idu
// različitim kanalima. Uvoz tada upiše objekt, a letvu ostavi kakva jest.
func TestUvozObjektaNeDiraPostojeceOcitanjeLetve(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	rd := uvezenoSObjekta(o.ustava, cmPreko(140), cmPreko(90))
	for strana, letva := range map[int]string{prvaStrana: o.gornja, drugaStrana: o.donja} {
		l := vodostajNaLetvi(&rd, idPrekoObjekta(rd.ID, strana), letva, cmPreko(77))
		l.PrekoObjekta = o.ustava
		if _, err := o.repo.ImportBatch(ctx, []models.Reading{l}); err != nil {
			t.Fatal(err)
		}
	}
	rd.Level2Cm = nil
	if n, err := o.repo.UveziPrekoObjekta(ctx, []models.Reading{rd}); err != nil || n != 1 {
		t.Fatalf("upisano %d, %v", n, err)
	}
	for _, strana := range []int{prvaStrana, drugaStrana} {
		if l := o.naPovrsini(t, idPrekoObjekta(rd.ID, strana)); l == nil || *l.LevelCm != 77 {
			t.Errorf("strana %d: %+v", strana, l)
		}
	}
}

// Greška na objektu ili na letvi poništi cijelu seriju i kaže koje je
// očitanje u pitanju.
func TestUvozVodostajObjektaGreske(t *testing.T) {
	ctx := context.Background()
	for ime, s := range map[string]struct{ kvar, poruka string }{
		"letva":    {`CREATE TRIGGER pun_disk BEFORE INSERT ON readings WHEN NEW.preko_objekta != '' BEGIN SELECT RAISE(ABORT, 'disk pun'); END`, "vodostaj na letvi, očitanje proba:1: "},
		"objekt":   {`CREATE TRIGGER pun_disk BEFORE INSERT ON readings WHEN NEW.structure_id != '' BEGIN SELECT RAISE(ABORT, 'disk pun'); END`, "greška pri uvozu očitanja proba:1: "},
		"registar": {`ALTER TABLE structures RENAME COLUMN station_down_id TO druga`, "station_down_id"},
	} {
		o := novaOkolinaPreko(t, "a")
		if _, err := o.db.Exec(s.kvar); err != nil {
			t.Fatal(err)
		}
		n, err := o.repo.UveziPrekoObjekta(ctx, []models.Reading{uvezenoSObjekta(o.ustava, cmPreko(140), nil)})
		if err == nil || !strings.Contains(err.Error(), s.poruka) || n != 0 {
			t.Errorf("%s: upisano %d, %v", ime, n, err)
		}
		if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings`); n != 0 {
			t.Errorf("%s: u bazi ostalo %d očitanja", ime, n)
		}
	}
}

// Obrisana očitanja letava čitaju se iz knjige, samo za zadano podrijetlo i s
// podacima koje su imala pri brisanju. Očitanje objekta nema letvu, pa ga
// nema ni na popisu.
func TestObrisanaPodrijetla(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	ustava, drugo, ostaje := uvezenoSObjekta(o.ustava, cmPreko(140), nil), uvezenoSObjekta("", cmPreko(55), nil), uvezenoSObjekta("", cmPreko(56), nil)
	ustava.Gate = models.GateClosed
	drugo.StationID, drugo.Origin = o.treca, "DRUGO"
	ostaje.StationID = o.treca
	if n, err := o.repo.UveziPrekoObjekta(ctx, []models.Reading{ustava, drugo, ostaje}); err != nil || n != 3 {
		t.Fatalf("upisano %d, %v", n, err)
	}
	for _, id := range []uuid.UUID{ustava.ID, drugo.ID} {
		if err := o.repo.Delete(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	obrisana, err := o.repo.ObrisanaPodrijetla(ctx, models.ReadingOriginBP16)
	if err != nil || len(obrisana) != 1 {
		t.Fatalf("obrisana: %+v, %v", obrisana, err)
	}
	if rd := obrisana[0]; rd.StationID != o.gornja || !rd.MeasuredAt.Equal(kadPreko) || rd.LevelCm == nil || *rd.LevelCm != 140 {
		t.Errorf("obrisano očitanje: %+v", rd)
	}
	if err := o.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := o.repo.ObrisanaPodrijetla(ctx, models.ReadingOriginBP16); err == nil {
		t.Error("zatvorena baza ne daje grešku")
	}
}

// uklonjeniDani su dani studenoga 2026. za koje letva ima uklonjen vodostaj
func uklonjeniDani(t *testing.T, o *okolinaPreko, letva string) []int {
	t.Helper()
	uklonjeni, err := o.repo.UklonjeniVodostaji(context.Background(), letva)
	if err != nil {
		t.Fatal(err)
	}
	dani := make([]int, 0, len(uklonjeni))
	for _, rd := range uklonjeni {
		dani = append(dani, rd.MeasuredAt.In(models.Zagreb).Day())
	}
	slices.Sort(dani)
	return dani
}

// Uklonjen je samo vodostaj uređaja koji je netko ispraznio ili obrisao.
// Očitanje koje vodostaj nikad nije imalo, ručno, vraćeno, premješteno na
// drugu letvu ili pospremljeno u arhivu nije među njima.
func TestUklonjeniVodostaji(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx := context.Background()
	temp := 8.5
	upisi := func(dan int, izvor string, cm *int) models.Reading {
		t.Helper()
		rd := models.Reading{ID: uuid.New(), StationID: o.gornja, MeasuredAt: kadPreko.AddDate(0, 0, dan-15), LevelCm: cm,
			TempC: &temp, Source: izvor, Origin: "PROBNI"}
		if n, err := o.repo.ImportBatch(ctx, []models.Reading{rd}); err != nil || n != 1 {
			t.Fatalf("upisano %d, %v", n, err)
		}
		return rd
	}
	uradi := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	isprazni := func(rd models.Reading) {
		t.Helper()
		rd.LevelCm = nil
		uradi(o.repo.Update(ctx, &rd))
	}
	obrisi := func(rd models.Reading) { t.Helper(); uradi(o.repo.Delete(ctx, rd.ID)) }
	// premjesti upisuje obrisano očitanje opet pod istom oznakom, kao kad se
	// ispravak vrati ili kad objekt dobije drugu letvu
	premjesti := func(rd models.Reading, letva string) {
		t.Helper()
		obrisi(rd)
		rd.StationID = letva
		tx, err := o.db.BeginTx(ctx, nil)
		uradi(err)
		uradi(o.repo.upisiNaLetvu(ctx, tx, &rd))
		uradi(tx.Commit())
	}
	uredjaj, rucno := models.ReadingSourceImport, models.ReadingSourceManual

	isprazni(upisi(1, uredjaj, cmPreko(140)))
	obrisi(upisi(2, uredjaj, cmPreko(141)))
	oboje := upisi(3, uredjaj, cmPreko(142))
	isprazni(oboje)
	obrisi(oboje)

	upisi(4, uredjaj, nil)
	obrisi(upisi(5, uredjaj, nil))
	obrisi(upisi(6, rucno, cmPreko(143)))
	isprazni(upisi(7, rucno, cmPreko(144)))
	upisi(8, uredjaj, cmPreko(145))
	premjesti(upisi(9, uredjaj, cmPreko(146)), o.gornja)
	premjesti(upisi(10, uredjaj, cmPreko(147)), o.donja)
	var pospremljena []string
	for dan := 12; dan <= 14; dan++ {
		pospremljena = append(pospremljena, upisi(dan, uredjaj, cmPreko(150)).ID.String())
	}
	if _, err := o.rec.ObrisiSVerzijama(ctx, EntityReadings, pospremljena, obrisiOcitanja); err != nil {
		t.Fatal(err)
	}
	if dani := uklonjeniDani(t, o, o.gornja); !slices.Equal(dani, []int{1, 2, 3}) {
		t.Errorf("uklonjeni vodostaji: %v", dani)
	}
	if dani := uklonjeniDani(t, o, o.donja); len(dani) != 0 {
		t.Errorf("na drugoj letvi: %v", dani)
	}

	// sažimanje briše ranije verzije: obrisano ostaje, a ništa se ne dodaje
	if n, err := SazmiKnjigu(ctx, o.db, o.rec, time.Now().Add(time.Hour)); err != nil || n == 0 {
		t.Fatalf("sažeto %d, %v", n, err)
	}
	if dani := uklonjeniDani(t, o, o.gornja); !slices.Equal(dani, []int{2}) {
		t.Errorf("poslije sažimanja: %v", dani)
	}

	uradi(o.db.Close())
	if _, err := o.repo.UklonjeniVodostaji(ctx, o.gornja); err == nil {
		t.Error("zatvorena baza ne daje grešku")
	}
}

// UklonjeniVodostaji mora prepoznati obrisano i ispražnjeno preuzeto očitanje
// i kad iznad njega stoji automatski ispravak programa koji za brisanje nije znao.
func TestUklonjeniVodostajiIzaPrograma(t *testing.T) {
	ctx := context.Background()
	for _, vrsta := range []string{"brisanje", "praznjenje"} {
		for _, program := range []bool{false, true} {
			c := noviCiljOcitanja(t)
			if vrsta == "brisanje" {
				c.brise(0)
			} else {
				c.osoba(0, nil, "")
			}
			if program {
				c.program(1, -42)
			}
			c.doMira()
			u, err := c.repo[0].UklonjeniVodostaji(ctx, c.letva.ID.String())
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s, iznad njega program %v: površina %s, uklonjenih %d", vrsta, program, c.stanje(0), len(u))
			if len(u) != 1 {
				t.Errorf("%s, program %v: uklonjeni vodostaj nije na popisu", vrsta, program)
			}
		}
	}

	// zadnjaVerzijaOcitanja / PlanVracanja čita važeći spomenik umjesto
	// nadređenog automatskog ispravka programa i briše polje Program.
	c := noviCiljOcitanja(t)
	rd := c.sad(0)
	if err := c.repo[0].IspraviPreuzeta(ctx, IspravakOcitanja{Radnja: RadnjaUkloni, Uvjet: UvjetSve},
		[]StavkaIspravka{{ID: c.p.id.String(), Letva: c.letva.Code, Kad: c.p.kad, Stara: float64(*rd.LevelCm)}}, "p-vr", time.Now()); err != nil {
		t.Fatal(err)
	}
	if c.sad(0) != nil {
		c.brise(0)
	}
	c.program(1, -42)
	c.doMira()
	z, err := c.repo[0].zadnjaVerzijaOcitanja(ctx, c.p.id.String())
	if err != nil || z == nil || z.Program != nil {
		t.Fatalf("zadnjaVerzijaOcitanja iza programa: %+v, %v", z, err)
	}
	if _, _, err := c.repo[0].uklonjenoOcitanje(ctx, uuid.NewString()); err != nil {
		t.Errorf("nepostojeće očitanje: %v", err)
	}
	// Neispravna vrsta polja u valjanom JSON-u spomenika vraća grešku iz uklonjenoOcitanje i UklonjeniVodostaji.
	losJSON := `{"id":"` + c.p.id.String() + `","station_id":"` + c.letva.ID.String() + `","level_cm":"x"}`
	if _, err := c.cv[0].db.Exec(`UPDATE record_versions SET payload = ? WHERE entity = ? AND entity_id = ? AND archived = 1`, losJSON, EntityReadings, c.p.id.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.repo[0].UklonjeniVodostaji(ctx, c.letva.ID.String()); err == nil {
		t.Error("UklonjeniVodostaji na neispravnom JSON-u nije vratio grešku")
	}
}

// Kad se uvoz prekine prije kraja, od cijele serije ne ostane ništa.
func TestPrekinutaSerijaNeOstavljaNista(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	ctx, prekini := context.WithCancel(context.Background())
	rd := uvezenoSObjekta("", cmPreko(210), nil)
	rd.StationID = o.treca
	n, err := o.repo.uveziSeriju(ctx, []models.Reading{rd}, func(ctx context.Context, s *serijaUvoza, rd *models.Reading) (bool, error) {
		defer prekini()
		return o.repo.uveziRedak(ctx, s, rd)
	})
	// database/sql transakciju prekinutog konteksta poništi sam; stigne li to
	// prije potvrde, ona javi ErrTxDone, a ne prekid
	if n != 0 || !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrTxDone) {
		t.Errorf("upisano %d, %v", n, err)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings`); n != 0 {
		t.Errorf("u bazi je ostalo %d očitanja", n)
	}
}
