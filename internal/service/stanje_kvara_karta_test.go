package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// StanjaOcitanja vraća stanje kvara za skup očitanja: ručno ostaje bez kvara,
// ručna oznaka ima prednost, prepoznat kvar i čekanje daju nepotvrđeno, a
// greška čitanja ili nenaučena letva neprovjereno.
func TestStanjaOcitanja(t *testing.T) {
	ctx := context.Background()
	sad := time.Date(2026, 10, 25, 12, 0, 0, 0, models.Zagreb)
	sat := sad.Truncate(time.Hour)
	cm := 310
	auto := models.Reading{MeasuredAt: sat.Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceImport}
	rucno := models.Reading{MeasuredAt: sat.Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceManual}

	// nil provjera i prazna lista
	var nilP *ProvjeraKvara
	if got := nilP.StanjaOcitanja(ctx, []ProvjeraOcitanja{{Sifra: "a", Ocitanje: auto}}); len(got) != 1 || got[0].Slucaj != BezKvara {
		t.Fatalf("nil provjera: %+v", got)
	}
	p0 := NovaProvjeraKvara(nil, nil, nil)
	if got := p0.StanjaOcitanja(ctx, nil); len(got) != 0 {
		t.Fatalf("prazna lista: %+v", got)
	}
	if got := p0.StanjaOcitanja(ctx, []ProvjeraOcitanja{{Sifra: "a", Ocitanje: rucno}, {Sifra: "", Ocitanje: auto}}); got[0].Slucaj != BezKvara || got[1].Slucaj != BezKvara {
		t.Fatalf("samo ručno i bez šifre: %+v", got)
	}

	// skupne oznake + mjerila + čekanje
	oznake := map[string][]models.KvarUredjaja{
		"luka": {{Letva: "luka", Od: sat.Add(-3 * time.Hour)}},
	}
	mjerila := &probnaMjerila{kvar: &plato.Kvar{Vrsta: plato.Zaglavljen, Od: sat.Add(-2 * time.Hour), Do: sat, Traje: true}}
	p := NovaProvjeraKvara(mjerila, nil, nil).UzPopise(func(context.Context) (map[string][]models.KvarUredjaja, error) {
		return oznake, nil
	}, nil)
	p.sada = func() time.Time { return sad }
	got := p.StanjaOcitanja(ctx, []ProvjeraOcitanja{
		{Sifra: "luka", Ocitanje: auto},
		{Sifra: "brod", Ocitanje: auto},
		{Sifra: "brod", Ocitanje: auto}, // ista šifra dvaput pokriva granu vidjeno
		{Sifra: "luka", Ocitanje: rucno},
	})
	if got[0].Slucaj != KvarOznacen || got[1].Slucaj != KvarNepotvrden || got[2].Slucaj != KvarNepotvrden || got[3].Slucaj != BezKvara {
		t.Fatalf("skupne oznake: %+v", got)
	}

	// uređaj koji od početka oznake šuti: zadnje očitanje je prije nje, a
	// uređaj je svejedno u kvaru, isto kao na popisu letava
	prijeOznake := auto
	prijeOznake.MeasuredAt = sat.Add(-5 * time.Hour)
	if got := p.StanjaOcitanja(ctx, []ProvjeraOcitanja{{Sifra: "luka", Ocitanje: prijeOznake}}); got[0].Slucaj != KvarOznacen || got[0].Razlog != RazlogKvaraOperatera {
		t.Fatalf("uređaj šuti od oznake: %+v", got)
	}

	// kartica koja i sama traži jedan rok ostaje u roku cijelog prikaza
	if rok := SJednimRokom(ctx); SJednimRokom(rok) != rok {
		t.Error("ugniježđen prikaz počeo je čekati iznova")
	}

	// greška skupnih oznaka -> neprovjereno kad mjerila nemaju kvar
	pErr := NovaProvjeraKvara(&probnaMjerila{}, nil, nil).UzPopise(func(context.Context) (map[string][]models.KvarUredjaja, error) {
		return nil, errors.New("baza")
	}, nil)
	if got := pErr.StanjaOcitanja(ctx, []ProvjeraOcitanja{{Sifra: "brod", Ocitanje: auto}}); got[0].Slucaj != KvarNeprovjeren {
		t.Fatalf("greška skupnih oznaka: %+v", got)
	}

	// pojedinačne oznake (bez UzPopise) i ista šifra dvaput + greška
	poziva := 0
	pPojed := NovaProvjeraKvara(&probnaMjerila{}, func(_ context.Context, sifra string) ([]models.KvarUredjaja, error) {
		poziva++
		if sifra == "greska" {
			return nil, errors.New("baza")
		}
		return oznake[sifra], nil
	}, nil)
	got = pPojed.StanjaOcitanja(ctx, []ProvjeraOcitanja{
		{Sifra: "luka", Ocitanje: auto},
		{Sifra: "luka", Ocitanje: auto},
		{Sifra: "greska", Ocitanje: auto},
		{Sifra: "greska", Ocitanje: auto},
	})
	if got[0].Slucaj != KvarOznacen || got[1].Slucaj != KvarOznacen || got[2].Slucaj != KvarNeprovjeren || got[3].Slucaj != KvarNeprovjeren {
		t.Fatalf("pojedinačne oznake: %+v", got)
	}
	if poziva != 2 {
		t.Errorf("očekivana 2 poziva oznaka za 2 jedinstvene šifre, bilo %d", poziva)
	}

	// bez oznaka (sveOznake == nil && oznake == nil) ali s čekanjem ručnog
	pBezOz := NovaProvjeraKvara(&probnaMjerila{}, nil, probnoCekanje{c: models.CekanjeRucnog{Od: sat.Add(-2 * time.Hour), Stanje: models.CekaDrugoRucno}})
	pBezOz.sada = func() time.Time { return sad }
	if got := pBezOz.StanjaOcitanja(ctx, []ProvjeraOcitanja{{Sifra: "brod", Ocitanje: auto}}); got[0].Slucaj != KvarNepotvrden || got[0].Razlog != RazlogCekanjaRucnog {
		t.Fatalf("čekanje bez oznaka: %+v", got)
	}
}

// URokuUredjaja vraća true kad posao završi u roku. Posao koji ne stigne
// nastavlja se u pozadini, a otkazan kontekst posao ne pokreće.
func TestURokuUredjaja(t *testing.T) {
	stari := RokUredjaja
	RokUredjaja = 80 * time.Millisecond
	t.Cleanup(func() { RokUredjaja = stari })

	zahtjev, zatvori := context.WithCancel(context.Background())
	defer zatvori()
	ctx := SJednimRokom(zahtjev)
	pozvan := false
	if !URokuUredjaja(ctx, func(context.Context) { pozvan = true }) || !pozvan {
		t.Fatal("brz posao mora završiti u roku")
	}

	pusti, gotov := make(chan struct{}), make(chan error, 2)
	spor := func(c context.Context) {
		<-pusti
		gotov <- c.Err()
	}
	if URokuUredjaja(ctx, spor) {
		t.Fatal("spor posao ne smije proći kao dovršen u roku")
	}
	if r := jedanRokIz(ctx); r.cekao < 80*time.Millisecond {
		t.Errorf("čekanje nije zabilježeno: %v", r.cekao)
	}
	// korisnik zatvori stranicu dok posao traje: ne čeka se do roka, a posao
	// se svejedno dovrši
	time.AfterFunc(10*time.Millisecond, zatvori)
	if URokuUredjaja(ctx, spor) {
		t.Fatal("prekinuto čekanje ne smije proći kao dovršeno")
	}
	close(pusti)
	for range 2 {
		select {
		case err := <-gotov:
			if err != nil {
				t.Errorf("posao je prekinut: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("posao se nije nastavio u pozadini")
		}
	}

	usao := false
	if URokuUredjaja(ctx, func(context.Context) { usao = true }) || usao {
		t.Fatal("otkazan kontekst ne smije pokrenuti posao")
	}
}
