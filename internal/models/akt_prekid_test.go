package models

import (
	"reflect"
	"testing"
	"time"
)

// aktNaDionicama je izmišljen ovjeren akt pripremnog stanja s danim brojem
func aktNaDionicama(id, radnja string, broj, sat int, dionice ...string) Akt {
	a := Akt{ID: id, Sektor: "P", Broj: broj, Godina: 2026, Radnja: radnja, Stupanj: PhasePrep, Status: AktOvjeren,
		Vrijedi: time.Date(2026, 3, 10, sat, 0, 0, 0, Zagreb)}
	for _, d := range dionice {
		a.Dionice = append(a.Dionice, AktDionica{Code: d})
	}
	return a
}

// Akt o uspostavi traje samo na dionicama na kojima njegov stadij nitko nije
// prekinuo, bez obzira na to na koji se akt prekid pozivao
func TestTrajePoAktu(t *testing.T) {
	prekid := aktNaDionicama("p1", AktPrekid, 3, 10, "P.1.1", "P.1.2")
	prekid.PrekidaAktID = "u2"
	akti := []Akt{
		aktNaDionicama("u1", AktUspostava, 1, 8, "P.1.1"),
		aktNaDionicama("u2", AktUspostava, 2, 9, "P.1.2"),
		prekid,
		aktNaDionicama("u3", AktUspostava, 4, 11, "P.1.2", "P.1.3", "P.1.1"),
		aktNaDionicama("p2", AktPrekid, 5, 12, "P.1.1"),
	}
	if got := TrajePoAktu(akti); !reflect.DeepEqual(got, map[string][]string{"u3": {"P.1.2", "P.1.3"}}) {
		t.Errorf("traje po aktu: %v", got)
	}
	if got := TrajePoAktu(nil); len(got) != 0 {
		t.Errorf("bez akata: %v", got)
	}
}

// Prekid stavlja izvan snage akt samo ako obuhvaća dionicu na kojoj taj još
// traje; kad ne obuhvaća sve njegove dionice, piše za koje
func TestUPrekidu(t *testing.T) {
	u := aktNaDionicama("u1", AktUspostava, 1, 8, "P.1.1", "P.1.2", "P.1.3")
	for ime, z := range map[string]struct {
		traje, prekid, dionice []string
		ima                    bool
	}{
		"cijeli akt":                 {[]string{"P.1.1", "P.1.2", "P.1.3"}, []string{"P.1.1", "P.1.2", "P.1.3", "P.1.4"}, nil, true},
		"dio akta":                   {[]string{"P.1.1", "P.1.2", "P.1.3"}, []string{"P.1.3", "P.1.1"}, []string{"P.1.1", "P.1.3"}, true},
		"ostatak akta":               {[]string{"P.1.2"}, []string{"P.1.2"}, []string{"P.1.2"}, true},
		"samo što još traje":         {[]string{"P.1.2", "P.1.3"}, []string{"P.1.1", "P.1.2"}, []string{"P.1.2"}, true},
		"dionica već prekinuta":      {[]string{"P.1.2"}, []string{"P.1.1"}, nil, false},
		"akt više nigdje ne vrijedi": {nil, []string{"P.1.1"}, nil, false},
	} {
		traje := append([]string(nil), z.traje...)
		got, ima := UPrekidu(u, traje, aktNaDionicama("p", AktPrekid, 2, 9, z.prekid...))
		if ima != z.ima || !reflect.DeepEqual(append([]string(nil), got.ZaDionice...), z.dionice) || ima && got.ID != "u1" {
			t.Errorf("%s: %v %v", ime, ima, got.ZaDionice)
		}
		if !reflect.DeepEqual(traje, append([]string(nil), z.traje...)) {
			t.Errorf("%s: promijenjen je popis dionica: %v", ime, traje)
		}
	}
}

// Rečenica navodi sve akte koje prekid stavlja izvan snage, od najranijeg, a
// uz akt koji se ne prekida cijeli i dionice
func TestRecenicaIzvanSnageViseAkata(t *testing.T) {
	prvi := AktUPrekidu{Akt: aktNaDionicama("u1", AktUspostava, 1, 8)}
	drugi := AktUPrekidu{Akt: aktNaDionicama("u2", AktUspostava, 2, 9), ZaDionice: []string{"P.1.2"}}
	treci := AktUPrekidu{Akt: aktNaDionicama("u3", AktUspostava, 3, 10), ZaDionice: []string{"P.1.3", "P.1.4", "P.1.5"}}
	const (
		o1 = "Obavijest o uspostavi pripremnog stanja obrane od poplava oznake P-1/2026 od 10.03.2026. u 08:00 sati"
		o2 = "Obavijest o uspostavi pripremnog stanja obrane od poplava oznake P-2/2026 od 10.03.2026. u 09:00 sati za dionicu P.1.2"
		o3 = "Obavijest o uspostavi pripremnog stanja obrane od poplava oznake P-3/2026 od 10.03.2026. u 10:00 sati za dionice P.1.3, P.1.4 i P.1.5"
	)
	for _, z := range []struct {
		akti []AktUPrekidu
		want string
	}{
		{nil, ""},
		{[]AktUPrekidu{prvi}, "Stavlja se izvan snage " + o1 + "."},
		{[]AktUPrekidu{drugi}, "Stavlja se izvan snage " + o2 + "."},
		{[]AktUPrekidu{drugi, prvi}, "Stavljaju se izvan snage " + o1 + " i " + o2 + "."},
		{[]AktUPrekidu{treci, drugi, prvi}, "Stavljaju se izvan snage " + o1 + ", " + o2 + " i " + o3 + "."},
	} {
		if got := RecenicaIzvanSnage(z.akti...); got != z.want {
			t.Errorf("\n %q\nočekivano\n %q", got, z.want)
		}
	}
}

// Akt o uspostavi prekinuli su akti koji su ukinuli baš njegov stadij, na
// bilo kojoj njegovoj dionici, a ne oni koji su prekinuli kasniju obranu
func TestPrekidiAkta(t *testing.T) {
	ponisten := aktNaDionicama("p0", AktPrekid, 2, 9, "P.1.1")
	ponisten.Storno = &StornoAkta{Razlog: "prerano"}
	akti := []Akt{
		aktNaDionicama("u1", AktUspostava, 1, 8, "P.1.1", "P.1.2", "P.1.3"),
		ponisten,
		aktNaDionicama("p2", AktPrekid, 4, 11, "P.1.1"),
		aktNaDionicama("p1", AktPrekid, 3, 10, "P.1.2", "P.1.3"),
		aktNaDionicama("u2", AktUspostava, 5, 12, "P.1.1"),
		aktNaDionicama("p3", AktPrekid, 6, 13, "P.1.1"),
	}
	oznake := func(id string) string {
		for _, a := range akti {
			if a.ID == id {
				if p := PrekidiAkta(akti, a); len(p) > 1 {
					return OznakeAkata(p)
				} else if len(p) == 1 {
					return p[0].Oznaka()
				}
			}
		}
		return ""
	}
	for id, zeli := range map[string]string{"u1": "P-3/2026 i P-4/2026", "u2": "P-6/2026", "p0": "", "p3": ""} {
		if ima := oznake(id); ima != zeli {
			t.Errorf("%s prekinut aktima %q, želim %q", id, ima, zeli)
		}
	}
}

// Prekid se uspoređuje s aktima koje bi naveo sada: po oznakama u rečenici i
// po aktu na koji je vezan
func TestPromjenaPrekida(t *testing.T) {
	u1, u2 := aktNaDionicama("u1", AktUspostava, 1, 8, "P.1.1"), aktNaDionicama("u2", AktUspostava, 2, 9, "P.1.2")
	p5 := aktNaDionicama("p5", AktPrekid, 5, 10, "P.1.3")
	for ime, z := range map[string]struct {
		vezan, recenica    string
		sada               []Akt
		izostavljeni, vise string
	}{
		"isti akti":                {"u2", "Izvan snage P-1/2026 i P-2/2026.", []Akt{u1, u2}, "", ""},
		"bez akata":                {"", "", nil, "", ""},
		"uspostava poslije nacrta": {"", "", []Akt{u1}, "P-1/2026", ""},
		"još jedna poslije nacrta": {"u1", "Izvan snage P-1/2026.", []Akt{u1, u2}, "P-2/2026", ""},
		"navedeni više ne traje":   {"u2", "Izvan snage P-1/2026 i P-2/2026.", []Akt{u2}, "", "P-1/2026"},
		"vezani više ne traje":     {"u1", "Izvan snage obavijest od jučer.", []Akt{u2}, "", "P-1/2026"},
		"oznake maknute rukom":     {"u1", "Izvan snage obavijest od jučer.", []Akt{u1, u2}, "", ""},
		"spomenut prekid":          {"u1", "Izvan snage P-1/2026, a P-5/2026 ostaje.", []Akt{u1}, "", ""},
	} {
		var sada []AktUPrekidu
		for _, a := range z.sada {
			sada = append(sada, AktUPrekidu{Akt: a})
		}
		izostavljeni, vise := PromjenaPrekida(Akt{Radnja: AktPrekid, PrekidaAktID: z.vezan, IzvanSnage: z.recenica}, sada, []Akt{u1, u2, p5})
		if OznakeAkata(izostavljeni) != z.izostavljeni || OznakeAkata(vise) != z.vise {
			t.Errorf("%s: izostavljeni %q, više ne traju %q", ime, OznakeAkata(izostavljeni), OznakeAkata(vise))
		}
	}

	// dva računala ovjerila su akte s istom oznakom: jedan traje, a drugi ne
	drugi := aktNaDionicama("u1b", AktUspostava, 1, 8, "P.1.4")
	for vezan, vise := range map[string]string{"u1": "", "u1b": "P-1/2026"} {
		p := Akt{Radnja: AktPrekid, PrekidaAktID: vezan, IzvanSnage: "Izvan snage P-1/2026."}
		if i, v := PromjenaPrekida(p, []AktUPrekidu{{Akt: u1}}, []Akt{u1, drugi}); len(i) != 0 || OznakeAkata(v) != vise {
			t.Errorf("ista oznaka, vezan na %s: izostavljeni %q, više ne traju %q", vezan, OznakeAkata(i), OznakeAkata(v))
		}
	}
}
