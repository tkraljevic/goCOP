package pomocnik

import (
	"strings"
	"testing"
)

// Za razdoblje starije od 90 dana baza očitanja više ne drži sve, a prazan
// odgovor ne smije značiti da podataka nema: upućuje na get_archive_series i
// na historijat letve.
func TestGetReadingsStarijeJeUArhivi(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s, k := o.servis(t, nil), izmisljeni("aanic", vodocuvar())
	for naziv, x := range map[string]struct {
		upit, ima, nema string
		ukupno          int
	}{
		"staro i prazno": {`{"station":"p-ravnica","from":"2013-06-12","to":"2013-06-13"}`, "to ne znači da podataka nema", "nema podataka.", 0},
		"novo i prazno":  {`{"station":"p-tiho"}`, "reci korisniku da nema podataka", "arhiv", 0},
		"novo":           {`{"station":"p-ravnica"}`, "", "arhiv", 2},
	} {
		r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", x.upit)
		if r.Total != x.ukupno || !strings.Contains(r.Note, x.ima) || strings.Contains(r.Note, x.nema) {
			t.Errorf("%s: %d, %q", naziv, r.Total, r.Note)
		}
		if x.ima == "to ne znači da podataka nema" && (!strings.Contains(r.Note, "Zovi get_archive_series") ||
			!strings.Contains(r.Note, "/stations/"+r.Station.ID+"/historijat")) {
			t.Errorf("%s: ne upućuje na arhivu: %q", naziv, r.Note)
		}
	}
	// i kad baza za staro razdoblje nešto ima, popis može biti nepotpun
	staro := OdgovorOcitanja{Total: 1, Readings: []OcitanjeJa{{}}, arhivirano: true}
	if n := napomenaOcitanja(staro); !strings.HasPrefix(n, "Popis može biti nepotpun: ") {
		t.Errorf("staro s jednim očitanjem: %q", n)
	}
}
