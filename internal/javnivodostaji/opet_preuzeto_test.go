package javnivodostaji

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Sat koji je čovjek promijenio, pa poništio izmjenu, opet vrijedi kao
// preuzet: ponovno je preuzet poslije brisanja, ili je čovjek sam upisao
// stari broj. Dobije isti ispravak kao susjedni sati, na oba računala, i to
// jednom. Letve i vodostaji su izmišljeni: uređaj stalno pokazuje 355.
func TestOpetPreuzeto(t *testing.T) {
	const krug, sat, uredjaj = 60, 50, 355
	ctx := context.Background()
	obrisi := func(t *testing.T, p *preuzimanjeUBazu) {
		t.Helper()
		if err := p.ocitanja.Delete(ctx, p.preuzetoU(t, sat).ID); err != nil {
			t.Fatal(err)
		}
	}
	ukloni := func(t *testing.T, p *preuzimanjeUBazu) {
		t.Helper()
		rd := p.preuzetoU(t, sat)
		if err := p.ocitanja.IspraviPreuzeta(ctx, repository.IspravakOcitanja{Radnja: repository.RadnjaUkloni},
			[]repository.StavkaIspravka{{ID: rd.ID.String(), Letva: p.st.Code, Kad: rd.MeasuredAt, Stara: float64(*rd.LevelCm)}}, "proba", uSat(0, sat+1)); err != nil {
			t.Fatal(err)
		}
	}
	// opetPreuzmi upiše sat kad ga na letvi nema, s ispravkom koji sad vrijedi
	opetPreuzmi := func(t *testing.T, r racunalo, id uuid.UUID) {
		t.Helper()
		pomak := r.ispravakNovih(t, krug, uredjaj)
		if r.broj(t, `SELECT COUNT(*) FROM readings WHERE source = ? AND measured_at = ?`, models.ReadingSourceImport, uSat(0, sat)) > 0 {
			return
		}
		rd := models.Reading{ID: id, StationID: r.st.ID.String(), MeasuredAt: uSat(0, sat), LevelCm: intPtr(uredjaj + pomak),
			Source: models.ReadingSourceImport, Origin: probnoPodrijetlo}.SVrijednoscuUredjaja(uredjaj)
		if n, err := r.u.Spremiste.Upisi(ctx, []models.Reading{rd}); err != nil || n != 1 {
			t.Fatalf("ponovno preuzimanje: %d %v", n, err)
		}
	}
	for _, s := range []struct {
		pomak  int  // s kojim su očitanja upisana
		noviID bool // ponovno preuzet sat ne dobije stari ID (stari zapisi)
	}{{0, false}, {-20, false}, {-20, true}} {
		pomak, noviID, stari := s.pomak, s.noviID, uredjaj+s.pomak
		for _, s := range []struct {
			ime    string
			covjek func(*testing.T, *preuzimanjeUBazu)
			cm     int  // na kraju; susjedi imaju 313
			ostaje bool // sat ostaje čovjekov
		}{
			{"promijenjen pa obrisan", func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320); obrisi(t, p) }, 313, false},
			{"dvaput promijenjen pa obrisan", func(t *testing.T, p *preuzimanjeUBazu) {
				obrascem(t, p, sat, 320)
				alatom(t, p, sat, 325)
				obrisi(t, p)
			}, 313, false},
			{"ispražnjen pa obrisan", func(t *testing.T, p *preuzimanjeUBazu) { isprazni(t, p, sat); obrisi(t, p) }, 313, false},
			{"stari broj obrascem", func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320); obrascem(t, p, sat, stari) }, 313, false},
			{"stari broj alatom", func(t *testing.T, p *preuzimanjeUBazu) { alatom(t, p, sat, 320); alatom(t, p, sat, stari) }, 313, false},
			{"samo obrisan", obrisi, 313, false},
			{"uklonjen alatom", ukloni, stari, true},
			{"promijenjen", func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320) }, 320, true},
		} {
			t.Run(s.ime, func(t *testing.T) {
				a := racunalo{novoPreuzimanjeUBazu(t), nil}
				a.knjiga = ledger.New(a.baza, "cvor-p")
				a.upisiUredjaj(t, 0, krug, stalno(uredjaj), stalno(pomak))
				b := drugoRacunalo(t, a.st)
				a.posalji(t, b)

				id := a.preuzetoU(t, sat).ID
				if noviID {
					id = uuid.New()
				}
				s.covjek(t, a.preuzimanjeUBazu)
				a.posalji(t, b)
				// oba računala sat ponovno preuzmu prije nego što se čuju
				opetPreuzmi(t, a, id)
				opetPreuzmi(t, b, id)
				a.upisiRucno(t, 12, 312)
				a.upisiRucno(t, 36, 313)
				for range 2 {
					a.posalji(t, b)
					b.posalji(t, a)
					a.ispravakNovih(t, krug, uredjaj)
					b.ispravakNovih(t, krug, uredjaj)
				}
				a.posalji(t, b)
				b.posalji(t, a)
				a.ispravakNovih(t, krug, uredjaj)
				b.ispravakNovih(t, krug, uredjaj)
				if n := a.posalji(t, b) + b.posalji(t, a); n != 0 {
					t.Errorf("mirni krug napravio je %d verzija", n)
				}
				for ime, r := range map[string]racunalo{"a": a, "b": b} {
					var covjekov bool
					rd := r.preuzetoU(t, sat)
					if err := r.baza.QueryRow(`SELECT `+models.UvjetZamijenjenog("readings")+` FROM readings WHERE id = ?`, rd.ID.String()).Scan(&covjekov); err != nil {
						t.Fatal(err)
					}
					if *rd.LevelCm != s.cm || covjekov != s.ostaje || rd.SirovoCm != nil && *rd.SirovoCm != uredjaj {
						t.Errorf("ispravak prije %d, računalo %s: vodostaj %d uz uređaj %s, čovjekov %v; želim %d, čovjekov %v",
							pomak, ime, *rd.LevelCm, broj(rd.SirovoCm), covjekov, s.cm, s.ostaje)
					}
				}
			})
		}
	}
}
