package web

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Operater je upisao 412 cm, a drugo računalo je za isti sat preuzelo s
// izvora 340 cm i upisalo ga poslije njega. Naslovna, popis, stranica letve,
// karta, nacrt akta i pomoćnik uzimaju ručno, kao izvješće i dnevnik, pa i
// stadij obrane ide po njemu.
func TestIstiSatRucnoIspredUredjajaSvuda(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	ctx := context.Background()
	rucno, uredjaj := p.rucnoU(p.sat, 412), p.uredjajU(p.sat, 340)
	rucno.CreatedAt, uredjaj.CreatedAt = p.sat.Add(time.Minute), p.sat.Add(5*time.Minute)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sat.Add(-time.Hour), 340), rucno, uredjaj})

	s := p.prikaz(t)
	if s.naslovna == nil || s.naslovna.Vrijednost != "412 cm" || s.podrucje == nil || s.podrucje.Vrijednost != "412 cm" {
		t.Errorf("naslovna %+v, područje %+v", s.naslovna, s.podrucje)
	}
	izvanredna := p.luka.CalculateDefensePhase(412).Label()
	if s.popis != izvanredna || s.vrh != izvanredna {
		t.Errorf("popis „%s”, stranica letve „%s”, želim „%s”", s.popis, s.vrh, izvanredna)
	}

	karta, err := (&StationsHandler{readingService: p.h.readingService}).zadnjeNaKarti(ctx, p.luka.ID.String())
	if err != nil || len(karta) != 1 || *karta[0].LevelCm != 412 {
		t.Errorf("karta %+v %v", karta, err)
	}

	akti := service.NewAktService(repository.NewAktiRepository(p.baza, p.rec), p.stanice, repository.NewSectionRepository(p.baza, p.rec),
		nil, p.ocitanja, nil, nil, "cvor-proba")
	akti.SetProvjeraKvara(p.prov)
	izbor, err := akti.IzborOcitanja(ctx, p.luka, 20)
	if err != nil || izbor.Zadano != 0 || *izbor.Ocitanja[0].LevelCm != 412 {
		t.Errorf("nacrt akta %+v %v", izbor, err)
	}

	var letva pomocnik.LetvaJa
	zoviAlat(t, p.izvoriAlata(p.prov), "get_station", `{"station":"primjerska-luka"}`, &letva)
	var zadnja pomocnik.OdgovorZadnjih
	zoviAlat(t, p.izvoriAlata(p.prov), "get_latest_readings", `{}`, &zadnja)
	if letva.Latest == nil || letva.Latest.LevelCm == nil || *letva.Latest.LevelCm != 412 || len(zadnja.Stations) == 0 || *zadnja.Stations[0].LevelCm != 412 {
		t.Errorf("pomoćnik: letva %+v, zadnja %+v", letva.Latest, zadnja.Stations)
	}
}
