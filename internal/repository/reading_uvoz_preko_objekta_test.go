package repository

import (
	"context"
	"errors"
	"strings"
	"testing"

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
	if n != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("upisano %d, %v", n, err)
	}
	if n := brojRedaka(t, o.db, `SELECT count(*) FROM readings`); n != 0 {
		t.Errorf("u bazi je ostalo %d očitanja", n)
	}
}
