package pomocnik

import (
	"testing"

	"gocop/internal/models"
)

// Brojevi u ovoj provjeri su izmišljeni.

// Mali protok u prognozi ne pada na nulu: sadašnji protok, protok na
// zaslonu i u dnevnom modelu zaokružuju se istim pravilom kao u ostalim
// alatima, a vodostaj ostaje cijeli broj.
func TestProtokPrognozeMaliVodotok(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	izd := valIzdanja()
	izd.Racuna = "protok"
	izd.SadaQ = new(0.354)
	izd.ZaslonQ[24] = SatNiza{Ima: true, Vrijednost: 4.36}
	izd.Dnevni[1].Q = new(0.0789)
	s := o.servisPrognoze(t, &laznaPrognoza{izd: izd})
	out := pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.NowFlowM3s == nil || *out.NowFlowM3s != 0.35 || out.Screen[0].FlowM3s == nil || *out.Screen[0].FlowM3s != 4.4 ||
		*out.Screen[0].LevelCm != 274 {
		t.Errorf("sada %v, zaslon %+v", out.NowFlowM3s, out.Screen[0])
	}
	if d := out.DailyModel[1]; d.FlowM3s == nil || *d.FlowM3s != 0.08 {
		t.Errorf("dnevni model %+v", d)
	}
	u := prognozaUkratko(prognozaLetve{st: &models.Station{Name: "Izmišljena"}, izd: izd})
	if u.NowFlowM3s == nil || *u.NowFlowM3s != 0.35 {
		t.Errorf("pregled: %v", u.NowFlowM3s)
	}
}
