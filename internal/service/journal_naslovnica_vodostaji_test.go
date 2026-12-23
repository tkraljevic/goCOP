package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Kad je greška na naslovnici, osvježavanje to kaže umjesto da tvrdi kako
// nema očitanja: naslovnica bez letve, šifra koje nema u registru, i šifra
// bez registra uz letvu koja je osvježena. Letve i očitanje su izmišljeni.
func TestVodostajiKadJeGreskaNaNaslovnici(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	rec := ledger.New(p.baza, "test")
	stanice := repository.NewStationRepository(p.baza, rec)
	ocitanja := repository.NewReadingRepository(p.baza, rec)
	p.s = NewJournalService(p.repo, stanice, ocitanja)
	novaSporaPrognoza(t, p.s)
	letva := &models.Station{ID: uuid.New(), Code: "PRIMJER", Name: "Primjerovo"}
	if err := stanice.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	razina := 321
	if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: p.pocetak.Add(7 * time.Hour), LevelCm: &razina}); err != nil {
		t.Fatal(err)
	}
	_, perms := sektorski("B")
	for _, s := range []struct {
		letve       string
		stanje      VodostajiNaListu
		bezRegistra []string
	}{
		{"", VodostajiBezLetve, nil},
		{"NEPOZNATA", VodostajiBezRegistra, []string{"NEPOZNATA"}},
		{"NEPOZNATA,PRIMJER", VodostajiOsvjezeni, []string{"NEPOZNATA"}},
	} {
		j := p.dnevnikSKoordinatama()
		j.Gauges = s.letve
		list, _ := p.nalog(t, j, p.oUB)
		kopija := models.JournalSheet{ID: list.ID}
		v, err := p.s.RefreshWeather(ctx, perms, p.oUB, j, &kopija)
		if err != nil || v.Stanje != s.stanje || !slices.Equal(v.BezRegistra, s.bezRegistra) {
			t.Errorf("letve %q: %+v, %v; želim %v uz %v", s.letve, v, err, s.stanje, s.bezRegistra)
		}
	}
}
