package repository

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Šifra letve koja prijeđe na drugu letvu, i letva koja promijeni šifru pa se
// mijenja i dalje, na drugom računalu ispadnu jednako kao na prvom. Ne ovisi
// o tome stignu li promjene u istoj razmjeni ili jedna po jedna.
func TestPromjenaSifreLetveStizeCijela(t *testing.T) {
	type letve struct {
		a           *cvor
		repo        *StationRepository
		prva, druga *models.Station
	}
	promjene := map[string]func(*testing.T, *letve){
		"šifra obrisane letve": func(t *testing.T, l *letve) {
			nuzno(t, l.repo.DeleteStation(ctxRaz, l.prva.ID))
			l.druga.Code = l.prva.Code
			nuzno(t, l.repo.UpdateStation(ctxRaz, l.druga))
		},
		"nova šifra, pokretanje i izmjena": func(t *testing.T, l *letve) {
			l.druga.Code = "proba-treca"
			nuzno(t, l.repo.UpdateStation(ctxRaz, l.druga))
			pokreniPonovno(t, l.a)
			id, _ := letvaPoSifri(t, l.a, l.druga.Code)
			l.druga.ID, l.druga.Name = uuid.MustParse(id), "Druga poslije pokretanja"
			nuzno(t, l.repo.UpdateStation(ctxRaz, l.druga))
		},
	}
	primanja := map[string]func([]ledger.Version) [][]ledger.Version{
		"zajedno":        func(v []ledger.Version) [][]ledger.Version { return [][]ledger.Version{v} },
		"jedna po jedna": func(v []ledger.Version) [][]ledger.Version { return slices.Collect(slices.Chunk(v, 1)) },
	}
	for promjena, promijeni := range promjene {
		for oznaka, nova := range map[string]func() uuid.UUID{
			"stalna": func() uuid.UUID { return uuid.Nil }, "nasumična": func() uuid.UUID { return uuid.Must(uuid.NewV7()) },
		} {
			for primanje, podijeli := range primanja {
				t.Run(strings.Join([]string{promjena, oznaka, primanje}, "/"), func(t *testing.T) {
					sNedovrsenima(t)
					a, b := potpisan(noviCvor(t, "racunalo-a")), potpisan(noviCvor(t, "racunalo-b"))
					l := &letve{a: a, repo: NewStationRepository(a.db, a.rec),
						prva:  &models.Station{ID: nova(), Code: "proba-prva", Name: "Prva"},
						druga: &models.Station{ID: nova(), Code: "proba-druga", Name: "Druga"}}
					nuzno(t, l.repo.CreateStation(ctxRaz, l.prva))
					nuzno(t, l.repo.CreateStation(ctxRaz, l.druga))
					posalji(t, a, b)
					prije, err := a.rec.Since(ctxRaz, "", 0)
					nuzno(t, err)

					promijeni(t, l)
					sve, err := a.rec.Since(ctxRaz, "", 0)
					nuzno(t, err)
					slices.SortFunc(sve, func(x, y ledger.Version) int { return strings.Compare(x.VersionID, y.VersionID) })
					for _, dio := range podijeli(sve[len(prije):]) {
						primi(t, b, dio)
					}
					isteLetve(t, "poslije razmjene", a, b)
					pokreniPonovno(t, b)
					isteLetve(t, "poslije pokretanja", a, b)
				})
			}
		}
	}
}

// isteLetve provjeri da oba računala imaju letve istih šifara i naziva
func isteLetve(t *testing.T, kad string, a, b *cvor) {
	t.Helper()
	popis := func(n *cvor) (s string) {
		nuzno(t, n.db.QueryRow(`SELECT GROUP_CONCAT(x, ', ') FROM (SELECT code || ' ' || name AS x FROM stations ORDER BY code)`).Scan(&s))
		return s
	}
	if treba, ima := popis(a), popis(b); ima != treba {
		t.Errorf("%s: %s ima letve %q, a %s %q", kad, b.ime, ima, a.ime, treba)
	}
}
