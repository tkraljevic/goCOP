package svjeza

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// protokSpoja je satni protok letve „proba” u spoju kao „sat=protok”, sati
// u UTC-u.
func protokSpoja(t *testing.T, koren string) []string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "proba", nil); err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	v, err := stupac(a, `SELECT strftime('%H', vrijeme, 'unixepoch') || '=' || CAST(vrijednost AS INTEGER)
		FROM spoj WHERE letva = ? AND velicina = 'protok' AND korak = 'satni' ORDER BY vrijeme`, "proba")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// U niz mađarske službe ulaze i živa očitanja i službeni protok iz uvezene
// datoteke. Kad se živom očitanju poslije promijeni vodostaj (4 h), makne
// protok (5 h) ili kad se očitanje obriše (6 h), iz arhive izlazi samo protok
// koji je izvor dao uz to očitanje. Službeni od 5 do 8 h ostaje, i uz
// očitanje koje protok nikad nije imalo (7 i 8 h).
func TestSluzbeniProtokOstajeUzPromijenjenoOcitanje(t *testing.T) {
	ctx := context.Background()
	for _, x := range []struct {
		ime     string
		uvezeno float64 // protok u stablu od 5 do 8 h; 0: samo onaj uz očitanja
		zelim   []string
	}{
		{"službeni protok", 1200, append([]string{"02=900"}, zapisiSati(4, 7, 1200)...)},
		{"protok uz očitanje", 0, []string{"02=900"}},
	} {
		u, koren := cvor(t)
		repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
		var sva []models.Reading
		for h := 3; h <= 8; h++ {
			rd := preuzeto(h, 300)
			rd.Origin = javnivodostaji.PodrijetloVizugy
			if rd.FlowM3s = broj(900); h > 6 {
				rd.FlowM3s = nil
			}
			sva = append(sva, rd)
		}
		preuzmi(t, repo, sva...)
		ulozi(t, u, 25)
		if x.uvezeno > 0 {
			var r []arhiva.Redak
			for h := 5; h <= 8; h++ {
				r = append(r, arhiva.Redak{Vrijeme: zg(2026, 11, 24, h).UTC(), Vrijednost: x.uvezeno})
			}
			if _, err := arhiva.Dopuni(koren, "dunav", "proba", "vituki", "protok", "satni", r); err != nil {
				t.Fatal(err)
			}
		}
		kasnije := zg(2026, 11, 25, 10).UTC()
		izmijeni(t, u, `UPDATE readings SET level_cm = 290, sirovo_cm = 300, flow_note = ?, updated_at = ? WHERE id = ?`,
			models.BiljeskaNeispravljenogUredjaja, kasnije, sva[1].ID.String())
		izmijeni(t, u, `UPDATE readings SET flow_m3s = NULL, updated_at = ? WHERE id = ?`, kasnije, sva[2].ID.String())
		if err := repo.Delete(ctx, sva[3].ID); err != nil {
			t.Fatal(err)
		}
		izmijeni(t, u, `UPDATE readings SET level_cm = 290, sirovo_cm = 300, updated_at = ? WHERE id IN (?, ?)`, kasnije, sva[4].ID.String(), sva[5].ID.String())
		for _, dan := range []int{26, 27} {
			ulozi(t, u, dan)
			if q := protokSpoja(t, koren); !slices.Equal(q, x.zelim) {
				t.Errorf("%s, %d. 11.: protok %v, želim %v", x.ime, dan, q, x.zelim)
			}
		}
		// verzije očitanja sažete u knjizi: vrijedi što je u popisu već bilo
		izmijeni(t, u, `DELETE FROM record_versions WHERE version_id NOT IN (SELECT max(version_id) FROM record_versions GROUP BY entity_id)`)
		ulozi(t, u, 28)
		if q := protokSpoja(t, koren); !slices.Equal(q, x.zelim) {
			t.Errorf("%s, bez starih verzija: protok %v, želim %v", x.ime, q, x.zelim)
		}
	}
}

// Kad se verzije očitanja ne daju pročitati, ne zna se čiji je protok:
// upisani retci ostaju, a greška se javi.
func TestProtokOcitanjaNecitljivaKnjiga(t *testing.T) {
	u, koren, _ := letvaIzPreuzimanja(t)
	ulozi(t, u, 25)
	izmijeni(t, u, `UPDATE readings SET flow_m3s = NULL, updated_at = ? WHERE id = ?`, zg(2026, 11, 25, 9).UTC(), preuzeto(5, 300).ID.String())
	ulozi(t, u, 26)
	izmijeni(t, u, `UPDATE record_versions SET payload = 'nije JSON' WHERE entity_id = ?`, preuzeto(5, 300).ID.String())
	if _, err := u.Ulozi(zg(2026, 11, 27, 1), true, false); err == nil {
		t.Error("nečitljiva knjiga prošla je bez greške")
	}
	if p := razdobljaPopisa(t, koren); !slices.Equal(p, []string{"protok 05:00–05:00"}) {
		t.Errorf("popis %v", p)
	}
}

// Svaki živi izvor ima svoj niz ili je među službenima.
func TestZiviIzvorImaSvojNizIliJeSluzbeni(t *testing.T) {
	for podrijetlo, izvor := range IzvoriUzivo {
		if svoj := strings.HasSuffix(izvor, "-uzivo"); svoj == arhiva.Sluzbeni(izvor) {
			t.Errorf("%s (%s): svoj niz %v, službeni %v", podrijetlo, izvor, svoj, arhiva.Sluzbeni(izvor))
		}
	}
}
