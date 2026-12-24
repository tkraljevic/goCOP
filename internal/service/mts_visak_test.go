package service

import (
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Istu pošiljku zaprime dva računala prije razmjene. Višak se poslije razmjene
// vidi na oba, a nijedan zbroj robe na putu ga ne broji.
func TestMtsVisakPosiljke(t *testing.T) {
	const lopata = "lopata"
	danas := pocetakDana(time.Now().In(models.Zagreb))
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	poslano := func(t *testing.T) (a, b *racunalo, cilj *models.Skladiste, veza string) {
		a, b = novoRacunalo(t, "ured"), novoRacunalo(t, "teren")
		cilj = drugoSkladiste(t, a)
		a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: lopata, Kolicina: 100, Datum: danas.AddDate(0, 0, -5)})
		a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrijenos, VrstaID: lopata, Kolicina: 40, NaSkladisteID: cilj.ID, Datum: danas.AddDate(0, 0, -2)})
		posaljiSve(t, a, b)
		sve, err := a.s.NaPutu(a.ctx, repository.FiltarPosiljki{})
		if err != nil || len(sve) != 1 {
			t.Fatalf("na putu: %+v %v", sve, err)
		}
		return a, b, cilj, sve[0].Slanje.VezaID
	}
	zaprimi := func(t *testing.T, r *racunalo, veza string, k float64) {
		t.Helper()
		_, err := r.s.Zaprimi(r.ctx, r.u, admin, Zaprimanje{VezaID: veza, Kolicina: k})
		moraProci(t, err)
	}
	razmijeni := func(t *testing.T, a, b *racunalo) { posaljiSve(t, a, b); posaljiSve(t, b, a) }
	viskovi := func(t *testing.T, r *racunalo, f repository.FiltarPosiljki) []models.Posiljka {
		t.Helper()
		v, err := r.s.Viskovi(r.ctx, f)
		moraProci(t, err)
		return v
	}

	t.Run("cijela pošiljka dvaput", func(t *testing.T) {
		a, b, cilj, veza := poslano(t)
		zaprimi(t, a, veza, 40)
		zaprimi(t, b, veza, 40)
		if v := viskovi(t, a, repository.FiltarPosiljki{}); len(v) != 0 {
			t.Errorf("višak prije razmjene: %+v", v)
		}
		razmijeni(t, a, b)
		for _, r := range []*racunalo{a, b} {
			for ime, f := range map[string]repository.FiltarPosiljki{"odredište": {PremaSkladisteID: cilj.ID}, "izvor": {SkladisteID: a.sk.ID}, "sektor": {Sektor: "B"}} {
				if v := viskovi(t, r, f); len(v) != 1 || v[0].Zaprimljeno != 80 || v[0].Visak() != 40 || -v[0].Slanje.Kolicina != 40 {
					t.Errorf("%s, %s: %+v", r.ime, ime, v)
				}
			}
			if p, err := r.s.NaPutu(r.ctx, repository.FiltarPosiljki{}); err != nil || len(p) != 0 {
				t.Errorf("%s: na putu %+v %v", r.ime, p, err)
			}
			st, err := r.s.StanjeSektora(r.ctx, "B", nil)
			moraProci(t, err)
			for _, sv := range st {
				if sv.Vrsta.ID == lopata && (sv.NaPutu != 0 || sv.Ukupno != 140) {
					t.Errorf("%s: u sektoru %v, na putu %v", r.ime, sv.Ukupno, sv.NaPutu)
				}
			}
		}
		// otpis iste količine ne mora biti ispravak, pa pošiljka ostaje na popisu
		b.zahvat(t, cilj, Zahvat{Vrsta: models.PrometOtpis, VrstaID: lopata, Kolicina: 40})
		if v := viskovi(t, b, repository.FiltarPosiljki{}); len(v) != 1 || v[0].Visak() != 40 {
			t.Errorf("poslije otpisa: %+v", v)
		}
	})

	t.Run("dijelovi zajedno veći od poslanog", func(t *testing.T) {
		a, b, _, veza := poslano(t)
		zaprimi(t, a, veza, 30)
		zaprimi(t, b, veza, 25)
		razmijeni(t, a, b)
		if v := viskovi(t, a, repository.FiltarPosiljki{}); len(v) != 1 || v[0].Visak() != 15 {
			t.Errorf("višak: %+v", v)
		}
	})

	t.Run("manjak otpisan na oba nije višak", func(t *testing.T) {
		a, b, _, veza := poslano(t)
		zaprimi(t, a, veza, 30)
		posaljiSve(t, a, b)
		for _, r := range []*racunalo{a, b} {
			_, err := r.s.OtpisiManjak(r.ctx, r.u, admin, veza, "palo s kamiona")
			moraProci(t, err)
		}
		razmijeni(t, a, b)
		if v := viskovi(t, a, repository.FiltarPosiljki{}); len(v) != 0 {
			t.Errorf("višak: %+v", v)
		}
	})

	t.Run("izdano na teren", func(t *testing.T) {
		a, b, _, veza := poslano(t)
		zaprimi(t, a, veza, 40)
		a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometIzdano, VrstaID: lopata, Kolicina: 10, SectionCode: "B.34.1", AreaID: 34})
		posaljiSve(t, a, b)
		sve, err := a.s.NaPutu(a.ctx, repository.FiltarPosiljki{PremaAreaID: 34})
		if err != nil || len(sve) != 1 {
			t.Fatalf("na putu na teren: %+v %v", sve, err)
		}
		zaprimi(t, a, sve[0].Slanje.VezaID, 10)
		zaprimi(t, b, sve[0].Slanje.VezaID, 10)
		razmijeni(t, a, b)
		if v := viskovi(t, a, repository.FiltarPosiljki{PremaAreaID: 34}); len(v) != 1 || v[0].Visak() != 10 {
			t.Fatalf("višak na terenu: %+v", v)
		}
	})
}
