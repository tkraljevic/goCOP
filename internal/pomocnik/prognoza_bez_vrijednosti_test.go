package pomocnik

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Brojevi i letve u ovoj provjeri su izmišljeni.

// Letva u izdanju bez ijedne vrijednosti unaprijed (vrh lanca) ne nosi
// rečenice o tome što je u prognozi upitno, nego razlog zašto naše
// prognoze nema, s kartice stranice. Letva koja nije spojena sa živom
// vodom ima svoj razlog, pa drugi ne dobiva. Letva s prognozom zadržava
// upitno.
func TestPrognozaBezVrijednosti(t *testing.T) {
	upitno := []string{"Prognoza može biti manje točna najranije za 20 h."}
	samoSada := IzdanjeLetve{Izdanje: Izdanje{Izdano: izdanoProbe}, UIzdanju: true, SadaCm: new(263.0),
		Zaslon: []SatNiza{{Ima: true, Vrijednost: 263}, {}, {}}, Upitno: upitno, BezRacuna: BezRacunaVrh}
	st := &models.Station{Code: "x-vrh", Name: "Izmišljeni vrh"}

	vrh := prognozaUkratko(prognozaLetve{st: st, izd: samoSada})
	if vrh.Doubtful != nil || vrh.NoForecast != "Letva je vrh lanca, a uzvodno od nje nemamo ništa, pa naše prognoze za nju nema. Stoji samo zadnje mjerenje." {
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

// Razlog bez prognoze je po kartici: vrh, vrh koji ide po modelu, ulaz
// dnevne, letva samo za pregled, cilj dnevnog modela ili ništa od toga; uz tuđu prognozu
// upućuje na compare_forecasts. Nijedna ne kaže „prognoze nema” bez „naše”.
func TestRazlogBezPrognoze(t *testing.T) {
	pocetak := map[string]string{
		BezRacunaVrh:       "Letva je vrh lanca, a uzvodno od nje nemamo ništa",
		BezRacunaVrhModela: "Letva je vrh lanca i dalje od mjerenja ide po modelu",
		BezRacunaTudiVrh:   "Letva je vrh lanca i u ovom je izdanju išla po prognozi susjedne zemlje, a za ostale sate naše prognoze nema.",
		BezRacunaUlaz:      "Letva je ulaz dnevne prognoze",
		BezRacunaPregledna: "Letva je samo za pregled",
		BezRacunaDnevni:    "Letvu računa dnevni model, ali u ovom izdanju za nju nije dao",
		"":                 "U ovom izdanju za letvu nema nijedne vrijednosti unaprijed",
	}
	for vrsta, p := range pocetak {
		r := IzdanjeLetve{BezRacuna: vrsta}.razlogBezPrognoze(false)
		if !strings.HasPrefix(r, p) || !strings.Contains(r, "naše prognoze") || !strings.HasSuffix(r, "Stoji samo zadnje mjerenje.") {
			t.Errorf("%q: %q", vrsta, r)
		}
		if s := (IzdanjeLetve{BezRacuna: vrsta}).razlogBezPrognoze(true); s != r+" Tuđu prognozu za nju daje compare_forecasts." {
			t.Errorf("%q uz tuđu: %q", vrsta, s)
		}
	}
}

// bezVrijednosti je izmišljeni val bez ijedne vrijednosti unaprijed, s
// napomenom koja ima i rečenicu o upitnoj prognozi i napomenom koja ima
// samo nju. Broj u satu izdanja je iznad zadnjeg mjerenja, pa bi kraj
// dosega rekao da voda raste do kraja.
func bezVrijednosti() IzdanjeLetve {
	izd := valIzdanja()
	for i := range izd.Zaslon {
		if i > 0 {
			izd.Zaslon[i], izd.ZaslonQ[i] = SatNiza{}, SatNiza{}
		}
	}
	// u satu izdanja stoji samo broj lanca, malo iznad zadnjeg mjerenja
	izd.Zaslon[0] = SatNiza{Ima: true, Vrijednost: 252, Dolje: 248, Gore: 256}
	izd.BezRacuna = BezRacunaUlaz
	izd.Napomene = []Napomena{{Sto: "Gornja: nema mjerenja.", Upitno: "Prognoza može biti manje točna na izmišljenoj letvi."},
		{Upitno: "Prognoza može biti manje točna od +6 h."}}
	return izd
}

// get_forecast za letvu bez ijedne vrijednosti unaprijed kaže razlog u
// notes, a nigdje nema rečenice o upitnoj prognozi ni pragova u prognozi,
// ni kraja dosega; uz tuđu prognozu upućuje na compare_forecasts.
func TestGetForecastBezVrijednosti(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	k := izmisljeni("aanic", vodocuvar())
	s := o.servisPrognoze(t, &laznaPrognoza{izd: bezVrijednosti()})
	sirovo, err := pozoviJSON(t, s, k, "get_forecast", `{"station":"Ravnica"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sirovo, "manje točna") || strings.Contains(sirovo, "peak_beyond_reach") {
		t.Errorf("upitno ili kraj dosega uz letvu bez prognoze:\n%s", sirovo)
	}
	var out OdgovorPrognoze
	if err := json.Unmarshal([]byte(sirovo), &out); err != nil {
		t.Fatal(err)
	}
	razlog := bezVrijednosti().razlogBezPrognoze(false)
	if out.Doubtful != nil || out.ThresholdsInForecast.Note != pragoviBezPrognoze || len(out.Notes) != 2 ||
		out.Notes[0].What != "Gornja: nema mjerenja." || out.Notes[1].What != razlog {
		t.Errorf("upitno %v, pragovi %+v, napomene %+v", out.Doubtful, out.ThresholdsInForecast, out.Notes)
	}

	tuda := &laznaPrognoza{izd: bezVrijednosti(), tude: []TudaPrognoza{{Izvor: "hu", Oznaka: "HU", Naslov: "izmišljena"}}}
	out = pozovi[OdgovorPrognoze](t, o.servisPrognoze(t, tuda), k, "get_forecast", `{"station":"Ravnica"}`)
	if !slices.ContainsFunc(out.Notes, func(n NapomenaJa) bool { return strings.HasSuffix(n.What, "daje compare_forecasts.") }) {
		t.Errorf("uz tuđu: %+v", out.Notes)
	}

	out = pozovi[OdgovorPrognoze](t, o.servisPrognoze(t, &laznaPrognoza{izd: valIzdanja()}), k, "get_forecast", `{"station":"Ravnica"}`)
	if out.Doubtful == nil || slices.ContainsFunc(out.Notes, func(n NapomenaJa) bool { return strings.Contains(n.What, "naše prognoze") }) {
		t.Errorf("s prognozom: upitno %v, napomene %+v", out.Doubtful, out.Notes)
	}
}

// Letva bez vrijednosti unaprijed koja nije spojena sa živom vodom: u
// get_forecast ima samo not_connected, bez drugog razloga i bez upitnog.
func TestGetForecastNepovezanaBezVrijednosti(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	izd := bezVrijednosti()
	izd.Nepovezana = "Izmišljena letva sad nije spojena sa živom vodom, pa prognoze nema."
	out := pozovi[OdgovorPrognoze](t, o.servisPrognoze(t, &laznaPrognoza{izd: izd}), izmisljeni("aanic", vodocuvar()),
		"get_forecast", `{"station":"Ravnica"}`)
	if out.NotConnected != izd.Nepovezana || out.Doubtful != nil || len(out.Notes) != 1 || out.Notes[0].Doubtful != "" {
		t.Errorf("nepovezana: %+v", out)
	}
}

// U pregledu prognoza letva bez vrijednosti unaprijed uz tuđu prognozu
// upućuje na compare_forecasts.
func TestPregledBezVrijednostiUzTudu(t *testing.T) {
	izd := bezVrijednosti()
	l := &laznaPrognoza{izd: izd, svih: []LetvaUIzdanju{{Letva: "p-ravnica", Izdanje: izd}},
		tude: []TudaPrognoza{{Izvor: "hu", Oznaka: "HU", Naslov: "izmišljena"}}}
	o := novaOkolinaOcitanja(t)
	sirovo, err := pozoviJSON(t, o.servisPrognoze(t, l), izmisljeni("aanic", vodocuvar()), "get_forecasts_summary", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := izd.razlogBezPrognoze(true); !strings.Contains(sirovo, want) {
		t.Errorf("bez %q:\n%s", want, sirovo)
	}
}

// U pregledu prognoza napomena letve bez vrijednosti unaprijed ne nosi
// upitno, a napomena koja ima samo upitno otpada. Kad istu napomenu nosi i
// letva s prognozom, njezino upitno ostaje.
func TestPregledBezUpitnogZaLetvuBezPrognoze(t *testing.T) {
	bez := bezVrijednosti()
	val := valIzdanja()
	val.Napomene = []Napomena{{Sto: "Gornja: nema mjerenja.", Upitno: "Prognoza može biti manje točna na izmišljenoj letvi."}}
	o := novaOkolinaOcitanja(t)
	k := izmisljeni("aanic", vodocuvar())

	samo := &laznaPrognoza{izd: bez, svih: []LetvaUIzdanju{{Letva: "p-ravnica", Izdanje: bez}}}
	out := pozovi[OdgovorPregledaPrognoza](t, o.servisPrognoze(t, samo), k, "get_forecasts_summary", `{}`)
	if len(out.Notes) != 1 || out.Notes[0].What != "Gornja: nema mjerenja." || out.Notes[0].Doubtful != "" {
		t.Errorf("samo letva bez prognoze: %+v", out.Notes)
	}

	obje := &laznaPrognoza{izd: bez, svih: []LetvaUIzdanju{{Letva: "p-brdo", Izdanje: bez}, {Letva: "p-ravnica", Izdanje: val}}}
	out = pozovi[OdgovorPregledaPrognoza](t, o.servisPrognoze(t, obje), k, "get_forecasts_summary", `{}`)
	if len(out.Notes) != 1 || out.Notes[0].What != "Gornja: nema mjerenja." ||
		out.Notes[0].Doubtful != "Prognoza može biti manje točna na izmišljenoj letvi." {
		t.Errorf("uz letvu s prognozom: %+v", out.Notes)
	}
}

// Kad se dnevne prognoze ili upozorenja izdanja ne daju pročitati, izdanje to
// kaže, a razlog bez prognoze ne tvrdi da dnevni model nije dao vrijednost.
// Letvi koja dnevni model nema razlog ostaje isti. Isto vrijedi za kišu
// izdanja: alat kaže da se ne da pročitati, a ne da međusliva nema.
func TestIzdanjeBezProcitanogDijela(t *testing.T) {
	if s := izdanjeJa(Izdanje{}).UnreadNote; s != "" {
		t.Errorf("sve je pročitano: %q", s)
	}
	s := izdanjeJa(Izdanje{DnevneNeprocitane: true, UpozorenjaNeprocitana: true, IzborNeprocitan: true}).UnreadNote
	if !strings.Contains(s, "Dnevne prognoze") || !strings.Contains(s, "Upozorenja") || !strings.Contains(s, "rezervama i kiši") || strings.Count(s, "ne daju pročitati") != 3 {
		t.Errorf("napomena izdanja: %q", s)
	}
	k := KisaSlivova{Izdano: time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)}
	if n := kisaIzdanjaJa(k, k.Izdano).UnreadNote; n != "" {
		t.Errorf("kiša je pročitana: %q", n)
	}
	k.IzdanjeNeprocitano = true
	if n := kisaIzdanjaJa(k, k.Izdano).UnreadNote; n != kisaIzdanjaNeprocitana {
		t.Errorf("napomena kiše izdanja: %q", n)
	}
	var upit *GreskaUpita
	if err := nemaSliva(k, "Z"); err == nil || errors.As(err, &upit) || !strings.Contains(err.Error(), "ne da pročitati") {
		t.Errorf("međusliv uz nepročitanu kišu: %v", err)
	}
	for vrsta, neZnaSe := range map[string]bool{BezRacunaDnevni: true, BezRacunaVrhModela: true, "": true,
		BezRacunaVrh: false, BezRacunaUlaz: false, BezRacunaPregledna: false, BezRacunaTudiVrh: false} {
		r := IzdanjeLetve{BezRacuna: vrsta, Izdanje: Izdanje{DnevneNeprocitane: true}}.razlogBezPrognoze(false)
		if strings.HasPrefix(r, bezPrognozeNeprocitano) != neZnaSe || !strings.HasSuffix(r, bezPrognozeMjerenje) {
			t.Errorf("%q: %q", vrsta, r)
		}
	}
}
