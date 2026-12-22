package pomocnik

import (
	"testing"

	"gocop/internal/models"
)

// Brojevi u ovoj provjeri su izmišljeni.

// Letva bez mjerenja u satu izdanja nema now_level_cm: broj prognoze stoji
// samo kao computed_now_cm, a now_not_measured kaže zašto, i u get_forecast
// i u pregledu.
func TestSadaBezMjerenja(t *testing.T) {
	izd := valIzdanja()
	izd.SadaCm, izd.SadaRacun, izd.BezMjerenja = nil, new(215.4), "u zadnja 24 h nema mjerenja"
	zelim := "Sadašnji vodostaj nije izmjeren: u zadnja 24 h nema mjerenja, pa je broj samo izračunat u prognozi."
	o := novaOkolinaOcitanja(t)
	s := o.servisPrognoze(t, &laznaPrognoza{izd: izd})
	out := pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.NowLevelCm != nil || out.ComputedNowCm == nil || *out.ComputedNowCm != 215 || out.NowNotMeasured != zelim {
		t.Errorf("get_forecast: sada %v, izračunato %v, %q", out.NowLevelCm, out.ComputedNowCm, out.NowNotMeasured)
	}
	u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd})
	if u.NowLevelCm != nil || u.ComputedNowCm == nil || u.NotMeasured != zelim {
		t.Errorf("pregled: %+v", u)
	}
	// izmjerena letva rečenicu nema
	if u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: valIzdanja()}); u.NotMeasured != "" {
		t.Errorf("izmjerena: %q", u.NotMeasured)
	}
}
