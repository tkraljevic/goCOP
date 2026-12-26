package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Srednjoj je mjerni uređaj 12 sati javljao 1400 cm umjesto 120, a baza je
// zaboravila očitanja do 6. 3. u ponoć: prvih šest sati kvara drži samo
// arhiva, a zadnjih šest baza. Nitko kvar nije označio. Sito koje gleda samo
// bazu vidi šest sati od 1400 bez početka kvara i ne prepozna ga, pa je
// stranica letve 1400 pokazivala kao najviši vodostaj. Kandidat iz baze sad
// prosijava očitanja i iz arhive. Brojevi su izmišljeni.
func TestKvarPrekoGraniceZaborava(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	id := r.postaje["srednja"].ID.String()
	od, granica := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC)
	pocetak, kraj := granica.Add(-6*time.Hour), granica.Add(5*time.Hour)
	arh := arhivaSrednje(t, od, granica.Add(-time.Hour), uKvaru(pocetak, kraj))
	r.satno("srednja", granica, granica.Add(48*time.Hour), uKvaru(pocetak, kraj))
	r.satno("gornja", od, granica.Add(48*time.Hour), mirno(60))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: id,
		Origin: "hv-javno", Od: od, Do: granica}); err != nil {
		t.Fatal(err)
	}
	rs := r.h.readings
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return r.sito }))
	rs.SetSitoArhive(sitoKrajnostiArhive(func() SitoOcitanja { return r.sito }))
	k, n, _, _, err := rs.KrajnostiBezKvara(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(k) != 2 || k[0].Kind != models.ExtremeMax || k[0].LevelCm != 120 || k[1].LevelCm != 120 {
		t.Errorf("najviši i najniži: %+v", k)
	}
	if n < 12 {
		t.Errorf("izostavljeno %d, želim bar 12 sati kvara", n)
	}
}

// Sito koje ne zna prosijati zadana očitanja (samo Prosij) i uz postavljeno
// sito arhive kandidatima iz baze sudi iz baze: kvar Srednje nije najviši.
// Brojevi su izmišljeni.
func TestSitoArhiveBezProsijavanjaOcitanjaGledaBazu(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, uKvaru(kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)))
	r.satno("gornja", kraj.Add(-47*time.Hour), kraj, mirno(60))
	b := &brojiSito{s: r.sito}
	rs := r.h.readings
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return b }))
	rs.SetSitoArhive(sitoKrajnostiArhive(func() SitoOcitanja { return b }))
	if k, _, _, _, err := rs.KrajnostiBezKvara(ctx, r.postaje["srednja"].ID.String()); err != nil || len(k) != 2 || k[0].LevelCm != 120 || b.pitano == 0 {
		t.Errorf("krajnosti %+v, %v, sito pitano %d puta", k, err, b.pitano)
	}
}
