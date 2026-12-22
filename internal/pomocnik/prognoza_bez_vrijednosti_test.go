package pomocnik

import (
	"slices"
	"testing"

	"gocop/internal/models"
)

// Brojevi i letve u ovoj provjeri su izmišljeni.

// Letva u izdanju bez ijedne vrijednosti unaprijed (vrh lanca) ne nosi
// rečenice o tome što je u prognozi upitno, nego razlog zašto prognoze
// nema. Letva koja nije spojena sa živom vodom ima svoj razlog, pa drugi
// ne dobiva. Letva s prognozom zadržava upitno.
func TestPrognozaBezVrijednosti(t *testing.T) {
	upitno := []string{"Prognoza može biti manje točna najranije za 20 h."}
	samoSada := IzdanjeLetve{Izdanje: Izdanje{Izdano: izdanoProbe}, UIzdanju: true, SadaCm: new(263.0),
		Zaslon: []SatNiza{{Ima: true, Vrijednost: 263}, {}, {}}, Upitno: upitno}
	st := &models.Station{Code: "x-vrh", Name: "Izmišljeni vrh"}

	vrh := prognozaUkratko(prognozaLetve{st: st, izd: samoSada})
	if vrh.Doubtful != nil || vrh.NoForecast != bezVrijednostiUIzdanju {
		t.Errorf("vrh lanca: upitno %v, razlog %q", vrh.Doubtful, vrh.NoForecast)
	}
	nespojena := samoSada
	nespojena.Nepovezana = "Izmišljena letva sad nije spojena sa živom vodom, pa prognoze nema."
	if n := prognozaUkratko(prognozaLetve{st: st, izd: nespojena}); n.Doubtful != nil || n.NoForecast != "" || n.NotConnected == "" {
		t.Errorf("nespojena: %+v", n)
	}
	sProtokom := samoSada
	sProtokom.ZaslonQ = []SatNiza{{}, {Ima: true, Vrijednost: 41}}
	if q := prognozaUkratko(prognozaLetve{st: st, izd: sProtokom}); !slices.Equal(q.Doubtful, upitno) || q.NoForecast != "" {
		t.Errorf("s protokom: %+v", q)
	}
	if s := prognozaUkratko(prognozaLetve{st: st, izd: valIzdanja()}); s.Doubtful == nil || s.NoForecast != "" {
		t.Errorf("s prognozom: %+v", s)
	}
}

// get_forecast za letvu bez ijedne vrijednosti unaprijed kaže razlog u
// notes i nema doubtful.
func TestGetForecastBezVrijednosti(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	izd := valIzdanja()
	for i := range izd.Zaslon {
		if i > 0 {
			izd.Zaslon[i], izd.ZaslonQ[i] = SatNiza{}, SatNiza{}
		}
	}
	s := o.servisPrognoze(t, &laznaPrognoza{izd: izd})
	out := pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.Doubtful != nil || !slices.ContainsFunc(out.Notes, func(n NapomenaJa) bool { return n.What == bezVrijednostiUIzdanju }) {
		t.Errorf("upitno %v, napomene %+v", out.Doubtful, out.Notes)
	}
	s = o.servisPrognoze(t, &laznaPrognoza{izd: valIzdanja()})
	out = pozovi[OdgovorPrognoze](t, s, izmisljeni("aanic", vodocuvar()), "get_forecast", `{"station":"Ravnica"}`)
	if out.Doubtful == nil || slices.ContainsFunc(out.Notes, func(n NapomenaJa) bool { return n.What == bezVrijednostiUIzdanju }) {
		t.Errorf("s prognozom: upitno %v, napomene %+v", out.Doubtful, out.Notes)
	}
}
