package peers_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Brisanje kanala koji računalo više ne prati ne smije vratiti obrisano
// očitanje ni kad iznad tuđeg brisanja stoji automatski ispravak programa
// napisan na ovom računalu (sa ili bez ranije vlastite verzije). Kad je
// osoba na ovom računalu očitanje vratila, ono ostaje živo.
func TestBrisanjeKanalaOcitanjeIzaPrograma(t *testing.T) {
	pripremi := func(t *testing.T) (*node, *ledger.Recorder, string, string) {
		t.Helper()
		n := rubniCvorSBazom(t, "laptop-baranja")
		drugi := ledger.New(n.db, "cop-osijek-ured")
		kanal := ledger.ChannelFor(ledger.ChannelReadings, 16, 2026)
		letva := uuid.NewString()
		for _, q := range []string{
			`INSERT OR IGNORE INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`,
			`INSERT OR IGNORE INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (16, 'B', 'Baranja', 'VGI', 'x')`,
			`INSERT OR IGNORE INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.16.1', 16, 'B', 'Probna', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
			`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('` + letva + `', 'izmisljena', 'Izmišljena', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
			`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES ('` + uuid.NewString() + `', 'B.16.1', '` + letva + `', CURRENT_TIMESTAMP)`,
		} {
			if _, err := n.db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		return n, drugi, kanal, letva
	}

	kad := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	stanje := func(t *testing.T, n *node, id string) (k int) {
		t.Helper()
		if _, err := repository.ObnoviPovrsinu(ctxRub, n.db, n.rec); err != nil {
			t.Fatal(err)
		}
		if err := n.db.QueryRow(`SELECT COUNT(*) FROM readings WHERE id = ?`, id).Scan(&k); err != nil {
			t.Fatal(err)
		}
		return k
	}

	for _, s := range []struct {
		ime             string
		vlastitiUvoz    bool
		vlastitiProgram bool
		vlastitoBris    bool
		vratilaOsoba    bool
		uredUpisao      bool
		ocekivano       int
	}{
		{"tuđi program iznad tuđeg brisanja", true, false, false, false, false, 0},
		{"vlastiti program iznad tuđeg brisanja", true, true, false, false, false, 0},
		{"vlastiti program bez ranijeg vlastitog uvoza", false, true, false, false, false, 0},
		{"vlastito brisanje već čuva obrisano", true, true, true, false, false, 0},
		{"osoba vratila nakon tuđeg brisanja", true, false, false, true, false, 1},
		// broj ureda ode s kanalom, a ovaj otprije brisanja ne smije se vratiti
		{"ured obrisao pa upisao novi broj", true, false, false, false, true, 0},
	} {
		t.Run(s.ime, func(t *testing.T) {
			n, drugi, kanal, letva := pripremi(t)
			l, m := 300, 258
			rd := models.Reading{ID: uuid.New(), StationID: letva, MeasuredAt: kad, LevelCm: &l, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad, UpdatedAt: kad}
			id := rd.ID.String()
			prvi := drugi
			if s.vlastitiUvoz {
				prvi = n.rec
			}
			if _, err := prvi.RecordIn(ctxRub, n.db, kanal, repository.EntityReadings, id, rd); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Millisecond)
			if s.vlastitoBris {
				if _, err := n.rec.ArchiveIn(ctxRub, n.db, kanal, repository.EntityReadings, id, rd); err != nil {
					t.Fatal(err)
				}
				time.Sleep(2 * time.Millisecond)
			}
			if _, err := drugi.ArchiveIn(ctxRub, n.db, kanal, repository.EntityReadings, id, rd); err != nil {
				t.Fatal(err)
			}
			time.Sleep(2 * time.Millisecond)
			pr := rd
			pr.LevelCm, pr.SirovoCm, pr.UpdatedAt = &m, &l, kad.Add(time.Hour)
			if !s.vratilaOsoba && !s.uredUpisao {
				pr.Program = &models.UpisPrograma{Kad: pr.UpdatedAt}
			}
			r := drugi
			if s.vlastitiProgram || s.vratilaOsoba {
				r = n.rec
			}
			if _, err := r.RecordIn(ctxRub, n.db, kanal, repository.EntityReadings, id, pr); err != nil {
				t.Fatal(err)
			}
			prije := stanje(t, n, id)
			b := obrisiKanal(t, n, kanal)
			poslije := stanje(t, n, id)
			t.Logf("%s: na površini prije %d, poslije brisanja kanala %d (%+v)", s.ime, prije, poslije, b)
			if poslije != s.ocekivano {
				t.Errorf("%s: na površini %d, očekivano %d", s.ime, poslije, s.ocekivano)
			}
		})
	}

	// Kad je pod istim imenom zabilježen drugi ključ, nepotpisana verzija ne
	// dobiva spomenik (vracaSe), a greška baze u čitanju povijesti vraća grešku.
	t.Run("drugi ključ i otkazan kontekst", func(t *testing.T) {
		n, drugi, kanal, letva := pripremi(t)
		l, m := 300, 258
		rd := models.Reading{ID: uuid.New(), StationID: letva, MeasuredAt: kad, LevelCm: &l, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad, UpdatedAt: kad}
		id := rd.ID.String()
		if _, err := n.rec.RecordIn(ctxRub, n.db, kanal, repository.EntityReadings, id, rd); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
		if _, err := drugi.ArchiveIn(ctxRub, n.db, kanal, repository.EntityReadings, id, rd); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
		pr := rd
		pr.LevelCm, pr.SirovoCm, pr.UpdatedAt = &m, &l, kad.Add(time.Hour)
		pr.Program = &models.UpisPrograma{Kad: pr.UpdatedAt}
		if _, err := n.rec.RecordIn(ctxRub, n.db, kanal, repository.EntityReadings, id, pr); err != nil {
			t.Fatal(err)
		}
		// Označi nepotpisane verzije kao primljene izvana da nastalaOvdje vrati false.
		if _, err := n.db.Exec(`UPDATE record_versions SET primljeno = CURRENT_TIMESTAMP WHERE entity_id = ?`, id); err != nil {
			t.Fatal(err)
		}
		b := obrisiKanal(t, n, kanal)
		if b.VracaSeZapisa != 1 {
			t.Errorf("očekivan VracaSeZapisa=1 uz drugi ključ, dobiveno %+v", b)
		}
		otkazan, odustani := context.WithCancel(ctxRub)
		odustani()
		if _, err := n.svc.PregledBrisanja(otkazan, kanal); err == nil {
			t.Error("PregledBrisanja s otkazanim kontekstom nije vratio grešku")
		}
	})
}
