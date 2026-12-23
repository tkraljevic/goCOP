package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Uz zadnje mjerenje piše da kasnije vrijednosti mjernog uređaja nisu uzete
// samo kad poslije njega postoji očitanje koje je sito izbacilo, a ne kad
// izdanje ima napomenu o skoku ni kad je izbačeno samo ranije očitanje (skok
// u 5 h). Kad mjerenja nema, nego samo takva
// očitanja, piše da je uređaj u kvaru. Brojevi su izmišljeni.
func TestZadnjeMjerenjeUzIzbacenoOcitanje(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	rijeka := func() *rijekaSKvarom {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", dan.Add(-70*time.Hour), dan.Add(11*time.Hour), func(kad time.Time) int {
			if kad.Equal(dan.Add(5 * time.Hour)) {
				return 1400
			}
			return 120
		})
		r.satno("gornja", dan.Add(-70*time.Hour), dan.Add(13*time.Hour), mirno(60))
		r.upisi("srednja", izdano, 1400, models.ReadingSourceImport)
		return r
	}
	skok := prognoza.Upozorenje{Vrsta: prognoza.VrstaSkok, Letva: "srednja"}
	tudji := prognoza.Upozorenje{Vrsta: prognoza.VrstaSkok, Letva: "gornja"}
	r := rijeka()
	zadnje := func(izdano time.Time, u prognoza.Upozorenje) string {
		opisane := []LetvaPrognoze{{Kod: "srednja"}}
		r.h.zadnjaMjerenjaOdvojenih(context.Background(), opisane, []PregledLetve{{Letva: "srednja", Odvojena: true}},
			r.postaje, izdano, []prognoza.Upozorenje{u})
		return opisane[0].ZadnjeMjerenje
	}
	for _, s := range []struct {
		opis   string
		izdano time.Time
		u      prognoza.Upozorenje
		zelim  string
	}{
		{"skok poslije mjerenja, uz napomenu", izdano, skok, ". Kasnije vrijednosti mjernog uređaja nisu uzete, vidi napomene."},
		{"skok poslije mjerenja, bez napomene", izdano, tudji, ". Kasnije vrijednosti mjernog uređaja nisu uzete."},
		{"napomena, a poslije mjerenja nema ničega", izdano.Add(-time.Hour), skok, " u 11 h"},
	} {
		if z := zadnje(s.izdano, s.u); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") || !strings.HasSuffix(z, s.zelim) {
			t.Errorf("%s: %q, želim kraj %q", s.opis, z, s.zelim)
		}
	}

	r = rijeka()
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, dan.Add(-80*time.Hour), dan, dan); err != nil {
		t.Fatal(err)
	}
	if z := zadnje(izdano, tudji); z != "Mjerni uređaj je u kvaru, mjerenja nema." {
		t.Errorf("sve pod oznakom kvara: %q", z)
	}
}
