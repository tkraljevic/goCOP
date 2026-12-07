package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/repository"
)

// Popis propisa nosi stanje koje pokazuje stranica propisa (P2, Odluke
// (4. 12. 2026.)), na izmišljenom Zakonu o čuvanju nasipa s dvije izmjene
// i planu bez izmjena. Propis koji se ne da pročitati ostaje bez oznake.
func TestPopisNosiStanjeStranice(t *testing.T) {
	s, repo, baza := servisPropisa(t)
	s.sada = func() time.Time { return time.Date(2027, 6, 1, 10, 0, 0, 0, time.UTC) }
	ctx := context.Background()
	p, plan := zakonNasipa(), planObrane()
	spremiPropise(t, repo, p, plan)
	spremiIzmjene(t, repo, drugaIzmjenaNasipa(p), prvaIzmjenaNasipa(p))

	isto := func(korak string) {
		t.Helper()
		st, err := s.Propis(ctx, p.Adresa)
		if err != nil || st.Stanje == nil {
			t.Fatalf("%s: stranica %v", korak, err)
		}
		natpis := ""
		if st.Stanje.Procisceno {
			natpis = st.Stanje.Odabrano.Natpis
		}
		if z := sazetakPropisa(t, s, p.Adresa); z.Stanje != natpis || z.StanjeNepoznato {
			t.Errorf("%s: popis %q, stranica %q", korak, z.Stanje, natpis)
		}
		if z := sazetakPropisa(t, s, plan.Adresa); z.Stanje != "" || z.StanjeNepoznato {
			t.Errorf("%s: plan bez izmjena %+v", korak, z)
		}
	}
	isto("bez potvrda")
	potvrdiSve(t, s, p.Adresa, nnIzmjene)
	isto("prva izmjena potvrđena")
	if z := sazetakPropisa(t, s, p.Adresa); z.Stanje == "" {
		t.Fatalf("nakon potvrde prve izmjene popis i dalje piše izvorni tekst")
	}
	potvrdiSve(t, s, p.Adresa, nnDruge)
	isto("obje potvrđene")

	if _, err := baza.Exec(`UPDATE propisi_izmjene SET sadrzaj = '[1]' WHERE propis_id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if z := sazetakPropisa(t, s, p.Adresa); z.Stanje != "" || !z.StanjeNepoznato {
		t.Errorf("nečitljiv propis: %+v", z)
	}
	if z := sazetakPropisa(t, s, plan.Adresa); z.StanjeNepoznato {
		t.Errorf("plan bez izmjena ne smije stradati: %+v", z)
	}
}

// sazetakPropisa je redak popisa za propis s adresom
func sazetakPropisa(t *testing.T, s *PropisiService, adresa string) repository.SazetakPropisa {
	t.Helper()
	skupine, err := s.Popis(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, sk := range skupine {
		for _, z := range sk.Propisi {
			if z.Adresa == adresa {
				return z
			}
		}
	}
	t.Fatalf("propisa %s nema na popisu", adresa)
	return repository.SazetakPropisa{}
}
