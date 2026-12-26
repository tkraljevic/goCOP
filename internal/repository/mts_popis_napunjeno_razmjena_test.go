package repository

import (
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Jedno računalo vrstu već vodi prazno i napunjeno, a drugo još bez oblika.
// Kad obje osobe zaključe istu inventuru prije razmjene, usklađenje napunjenih
// s prvog računala ne smije ostati kad je zaključeno drugo računalo pobijedilo;
// stanje mora biti jednako na oba računala bez obzira na redoslijed i
// ponovljeno primanje istih zapisa.
func TestZakljucenjeInventureOblikPunjenoRazmjena(t *testing.T) {
	dan := time.Date(2026, 9, 30, 0, 0, 0, 0, models.Zagreb)
	ukupno := func(t *testing.T, repo *MtsRepository, skladisteID string) float64 {
		t.Helper()
		st, err := repo.Stanje(ctxRaz, skladisteID, "", nil)
		nuzno(t, err)
		zbroj := 0.0
		for _, s := range st {
			if s.VrstaID == "vreca-proba" {
				zbroj += s.Kolicina
			}
		}
		return zbroj
	}

	pripremi := func(t *testing.T) (a, b *cvor, rA, rB *MtsRepository, skID, popisID string) {
		t.Helper()
		a, b = noviCvor(t, "cvor-oblici"), noviCvor(t, "cvor-bez")
		rA, rB = NewMtsRepository(a.db, a.rec), NewMtsRepository(b.db, b.rec)
		v := &models.VrstaSredstva{ID: "vreca-proba", Naziv: "Vreće probne", Jedinica: "kom", Aktivna: true}
		nuzno(t, rA.SaveVrsta(ctxRaz, v))
		sk := &models.Skladiste{Sektor: "P", AreaID: 1, Naziv: "Skladište Primjerovo", Aktivno: true}
		nuzno(t, rA.SaveSkladiste(ctxRaz, sk))
		nuzno(t, rA.SavePromet(ctxRaz, []models.Promet{{
			Datum: dan.AddDate(0, 0, -5), VrstaID: "vreca-proba", Oblik: models.OblikOsnovni,
			Kolicina: 100, Vrsta: models.PrometPrimka, Sektor: "P", SkladisteID: sk.ID, UserName: "Ana Anić",
		}}))
		p := &models.Popis{
			SkladisteID: sk.ID, Sektor: "P", Dan: dan, Godina: 2026, Izradio: "Ana Anić",
			Stavke: []models.PopisnaStavka{{VrstaID: "vreca-proba", Oblik: models.OblikOsnovni, Utvrdjeno: 100, Knjizno: 100}},
		}
		nuzno(t, rA.SavePopis(ctxRaz, p))
		razmijeni(t, a, b)
		// Samo čvor A počinje vrstu voditi prazno i napunjeno (bez razmjene te promjene na B)
		vOblici := *v
		vOblici.Oblici = []string{models.OblikPrazno, models.OblikPunjeno}
		nuzno(t, rA.SaveVrsta(ctxRaz, &vOblici))
		return a, b, rA, rB, sk.ID, p.ID
	}

	zakljuciA := func(t *testing.T, rA *MtsRepository, popisID string) {
		t.Helper()
		t1 := time.Date(2026, 10, 1, 9, 0, 0, 0, models.Zagreb)
		nuzno(t, rA.ZakljuciPopis(ctxRaz, popisID, func(z *Zakljucenje) ([]models.Promet, error) {
			z.Popis.ZakljucenoAt = &t1
			z.Popis.Stavke = []models.PopisnaStavka{
				{VrstaID: "vreca-proba", Oblik: models.OblikPrazno, Utvrdjeno: 90, Knjizno: 100},
				{VrstaID: "vreca-proba", Oblik: models.OblikPunjeno, Utvrdjeno: 25, Knjizno: 0},
			}
			return []models.Promet{
				{Datum: dan, VrstaID: "vreca-proba", Oblik: models.OblikPrazno, Kolicina: -10, Vrsta: models.PrometPopis, Sektor: "P", SkladisteID: z.Popis.SkladisteID, PopisID: z.Popis.ID},
				{Datum: dan, VrstaID: "vreca-proba", Oblik: models.OblikPunjeno, Kolicina: 25, Vrsta: models.PrometPopis, Sektor: "P", SkladisteID: z.Popis.SkladisteID, PopisID: z.Popis.ID},
			}, nil
		}))
	}

	zakljuciB := func(t *testing.T, rB *MtsRepository, popisID string) {
		t.Helper()
		t2 := time.Date(2026, 10, 1, 9, 5, 0, 0, models.Zagreb)
		nuzno(t, rB.ZakljuciPopis(ctxRaz, popisID, func(z *Zakljucenje) ([]models.Promet, error) {
			z.Popis.ZakljucenoAt = &t2
			z.Popis.Stavke = []models.PopisnaStavka{
				{VrstaID: "vreca-proba", Oblik: models.OblikOsnovni, Utvrdjeno: 95, Knjizno: 100},
			}
			return []models.Promet{
				{Datum: dan, VrstaID: "vreca-proba", Oblik: models.OblikOsnovni, Kolicina: -5, Vrsta: models.PrometPopis, Sektor: "P", SkladisteID: z.Popis.SkladisteID, PopisID: z.Popis.ID},
			}, nil
		}))
	}

	for _, sc := range []struct {
		ime      string
		prviB    bool
		redoslij string
		ocekuj   float64
	}{
		{"A pa B zaključe, prima A->B pa B->A", false, "AB", 95},
		{"A pa B zaključe, prima B->A pa A->B", false, "BA", 95},
		{"B pa A zaključe, prima A->B pa B->A", true, "AB", 115},
		{"B pa A zaključe, prima B->A pa A->B", true, "BA", 115},
	} {
		t.Run(sc.ime, func(t *testing.T) {
			a, b, rA, rB, skID, popisID := pripremi(t)
			if sc.prviB {
				zakljuciB(t, rB, popisID)
				zakljuciA(t, rA, popisID)
			} else {
				zakljuciA(t, rA, popisID)
				zakljuciB(t, rB, popisID)
			}

			// Svi zapisi oba čvora, da možemo testirati oba redoslijeda i ponovljeno primanje
			sveA, err := a.rec.Delta(ctxRaz, map[string]string{}, nil, 100000)
			nuzno(t, err)
			sveB, err := b.rec.Delta(ctxRaz, map[string]string{}, nil, 100000)
			nuzno(t, err)
			if sc.redoslij == "AB" {
				razmijeni(t, a, b)
				razmijeni(t, b, a)
			} else {
				razmijeni(t, b, a)
				razmijeni(t, a, b)
			}
			// Ponovljeno primanje istih zapisa ne smije promijeniti stanje
			primi(t, a, sveB)
			primi(t, b, sveA)
			primi(t, a, sveA)
			primi(t, b, sveB)
			_ = ledger.Version{}

			kA, kB := ukupno(t, rA, skID), ukupno(t, rB, skID)
			if kA != sc.ocekuj || kB != sc.ocekuj {
				t.Errorf("stanje A=%v, B=%v; očekivano %v na oba računala", kA, kB, sc.ocekuj)
			}
		})
	}
}
