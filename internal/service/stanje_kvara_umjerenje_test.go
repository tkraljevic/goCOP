package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letva čiji uređaj stalno pokazuje 220 cm više ima umjerenje, pa razlika
// vodostaja i broja s uređaja nije ispravak ni znak kvara. Letve i brojke su
// izmišljene.

// preuzetoUzUredjaj je preuzeto očitanje s brojem koji je uređaj poslao.
func preuzetoUzUredjaj(cm, uredjaj int, kad time.Time) models.Reading {
	r := uredjaja(cm, kad)
	r.SirovoCm = &uredjaj
	return r
}

func TestUmjerenjeNijePrevelikIspravak(t *testing.T) {
	umjerena := *ravnica
	umjerena.UmjerenjeOdsjecak, umjerena.UmjerenjeNagib = new(220.0), new(1.0)
	p := NovaProvjeraKvara(&probnaMjerila{}, nil, nil)
	p.sada = func() time.Time { return uSat(12, 0) }
	ctx := context.Background()
	for _, s := range []struct {
		ime    string
		letva  *models.Station
		o      models.Reading
		slucaj SlucajKvara
	}{
		{"preračunato po umjerenju", &umjerena, preuzetoUzUredjaj(300, 520, uSat(7, 0)), BezKvara},
		{"preračunato i malo ispravljeno", &umjerena, preuzetoUzUredjaj(280, 520, uSat(7, 0)), BezKvara},
		{"preračunato i previše ispravljeno", &umjerena, preuzetoUzUredjaj(140, 520, uSat(7, 0)), KvarNepotvrden},
		{"isti brojevi bez umjerenja", ravnica, preuzetoUzUredjaj(300, 520, uSat(7, 0)), KvarNepotvrden},
	} {
		dokumenta := p.Letve(ctx, s.letva, danKvara, danKvara.AddDate(0, 0, 1)).Za(s.o)
		sada := p.Trenutno(ctx, s.letva, danKvara).Za(s.o)
		if dokumenta.Slucaj != s.slucaj || sada.Slucaj != s.slucaj {
			t.Errorf("%s: dokument %+v, sada %+v, očekivano %v", s.ime, dokumenta, sada, s.slucaj)
		}
	}
}

// Popis letava i zid: letva s umjerenjem ostaje bez napomene, a pod ručnom
// oznakom stadij joj je iz zadnjeg dobrog preračunatog očitanja.
func TestUmjerenaLetvaNaPopisuIZidu(t *testing.T) {
	p := noviPopisStanja(t)
	ctx := context.Background()
	rec := ledger.New(p.baza, "test")
	stanice := repository.NewStationRepository(p.baza, rec)
	p.primjerovo.UmjerenjeOdsjecak, p.primjerovo.UmjerenjeNagib = new(220.0), new(1.0)
	if err := stanice.UpdateStation(ctx, p.primjerovo); err != nil {
		t.Fatal(err)
	}
	upisi := func(prijeSati, uredjaj int) {
		p.upisi(t, models.Reading{StationID: p.primjerovo.ID.String(), MeasuredAt: p.sada.Add(-time.Duration(prijeSati) * time.Hour),
			LevelCm: new(p.primjerovo.Umjeri(uredjaj)), SirovoCm: &uredjaj, Source: models.ReadingSourceImport, Origin: "primjer.test"})
	}
	upisi(6, 740) // 520 cm na letvi, redovna obrana
	if k := p.stadij(t); k != nil {
		t.Errorf("umjerena letva na popisu: %+v", k)
	}
	zid := NewZidService(rec, nil, repository.NewSectionRepository(p.baza, rec), nil, p.users, stanice, nil)
	zid.SetProvjeraKvara(p.provjera())
	dog, _, err := zid.Zadnji(ctx, &models.UserPermissions{IsGlobalAdmin: true}, FiltarZida{Modul: ModulOcitanja, Limit: 5})
	if err != nil || len(dog) != 1 || !strings.Contains(dog[0].Tekst, "Redovna obrana ·") || strings.Contains(dog[0].Tekst, "nije") {
		t.Errorf("zid: %+v, %v", dog, err)
	}

	upisi(1, 1030) // 810 cm na letvi, pod oznakom kvara
	p.oznake = map[string][]models.KvarUredjaja{p.primjerovo.Code: {{Letva: p.primjerovo.Code, Od: p.sada.Add(-2 * time.Hour)}}}
	p.iz(t, "umjerena letva pod oznakom", models.PhaseRegular, "", 520)
}
