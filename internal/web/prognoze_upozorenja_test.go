package web

import (
	"encoding/json"
	stdhtml "html"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/xlsxw"
)

// izmisljenePostaje su registar izmišljenih letvi za tekstove upozorenja.
func izmisljenePostaje() map[string]models.Station {
	return map[string]models.Station{
		"gornja":  {Code: "gornja", Name: "Gornji Brod (Mađarska)"},
		"srednja": {Code: "srednja", Name: "Srednji Brod (Mađarska)", JavniURL: "https://www.primjer.hu/vodostaji?x=1"},
		"donja":   {Code: "donja", Name: "Donji Grad"},
		"treca":   {Code: "treca", Name: "Treće Selo"},
		"cetvrta": {Code: "cetvrta", Name: "Četvrti Most"},
		"preko":   {Code: "preko", Name: "Preko (Srbija)"},
	}
}

var daniUpozorenja = []string{"pet 9.10.", "sub 10.10.", "ned 11.10.", "pon 12.10.", "uto 13.10.", "sri 14.10."}

// letveBezDnevne su kartice Donjeg Grada i Preka u izdanju bez dnevne:
// od drugog dana satna s oznakom, peti i šesti dan prazni.
func letveBezDnevne() []LetvaPrognoze {
	dani := []CelijaDana{{}, {IzSatne: true}, {IzSatne: true}, {IzSatne: true}, {BezDnevne: true}, {BezDnevne: true}}
	return []LetvaPrognoze{{Kod: "donja", Dani: dani}, {Kod: "preko", Dani: dani}, {Kod: "cetvrta"}}
}

func satUTC(dan, sat int) int64 {
	return time.Date(2026, 10, dan, sat, 0, 0, 0, time.UTC).Unix() / 3600
}

// Letva bez mjerenja zbog koje dnevni model nije računao: ime s izvorom,
// od kada do kada, ciljevi bez dnevne, srpska letva s prenesenom, i koji
// dani u tablici stoje iz satne, a koji su prazni. Vremena su mjesna.
func TestTekstUpozorenjaKarike(t *testing.T) {
	izmisljeniCiljevi(t)
	p := pisacUpozorenja{postaje: izmisljenePostaje(), letve: letveBezDnevne(), dani: daniUpozorenja}
	u := prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
		Zadnje: satUTC(7, 9), Sljedece: satUTC(8, 7),
		Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}, {Letva: "preko", OdSata: -1, Dnevno: true},
			{Letva: "treca", OdSata: -1, Dnevno: true}}}
	otvorena, napomene := p.slozi([]prognoza.Upozorenje{u})
	if len(otvorena) != 1 || len(napomene) != 0 {
		t.Fatalf("otvorena %+v, napomene %+v", otvorena, napomene)
	}
	if got, want := otvorena[0].Sto, "Srednji Brod (primjer.hu): nema mjerenja od zadnjeg očitanja 7. 10. u 11 h do 8. 10. u 9 h, "+
		"pa dnevni model nije računao za Donji Grad i Treće Selo."; got != want {
		t.Errorf("što:\n %q\nželim\n %q", got, want)
	}
	if got, want := otvorena[0].Upitno, "Dnevne prognoze nema za Donji Grad i Treće Selo, a prenesene dnevne za Preko. U tablici "+
		"sub 10.10., ned 11.10. i pon 12.10. stoji satna (oznaka s), uto 13.10. i sri 14.10. bez vrijednosti."; got != want {
		t.Errorf("upitno:\n %q\nželim\n %q", got, want)
	}

	// Rupa koja još traje: karika je izračunata i satna niz lanac upitna.
	u.Sljedece = 0
	u.Upitno = append([]prognoza.Upitno{{Letva: "srednja", OdSata: 0}, {Letva: "cetvrta", OdSata: 7}}, u.Upitno...)
	u.Upitno[2].OdSata = 1 // donja
	otvorena, _ = p.slozi([]prognoza.Upozorenje{u})
	if got, want := otvorena[0].Sto, "Srednji Brod (primjer.hu): nema mjerenja od 7. 10. u 11 h, pa dnevni model nije računao za "+
		"Donji Grad i Treće Selo; vrijednost u satu izdanja izračunata je iz uzvodnih letvi."; got != want {
		t.Errorf("što:\n %q\nželim\n %q", got, want)
	}
	if !strings.HasPrefix(otvorena[0].Upitno, "Prognoza može biti manje točna na 3 letve u lancu, kad to do njih stigne: prvo Srednji Brod, od sata izdanja, "+
		"a zadnje Četvrti Most, najranije za 7 h. Dnevne prognoze nema za Donji Grad i Treće Selo") {
		t.Errorf("upitno: %q", otvorena[0].Upitno)
	}

	// Mjerenja nema jer je mjerni uređaj u kvaru.
	u.KvarOd = satUTC(7, 10)
	otvorena, _ = p.slozi([]prognoza.Upozorenje{u})
	if got, want := otvorena[0].Sto, "Srednji Brod (primjer.hu): mjerni uređaj je u kvaru od 7. 10. u 12 h, pa dnevni model nije računao za "+
		"Donji Grad i Treće Selo; vrijednost u satu izdanja izračunata je iz uzvodnih letvi."; got != want {
		t.Errorf("što:\n %q\nželim\n %q", got, want)
	}

	// Uz zamjenu dnevni model računa, pa popisa nema: rečenica ne smije ostati bez njega.
	u.Upitno = u.Upitno[:2]
	otvorena, _ = p.slozi([]prognoza.Upozorenje{u})
	if got, want := otvorena[0].Sto, "Srednji Brod (primjer.hu): mjerni uređaj je u kvaru od 7. 10. u 12 h; "+
		"vrijednost u satu izdanja izračunata je iz uzvodnih letvi."; got != want {
		t.Errorf("što:\n %q\nželim\n %q", got, want)
	}

	// Kvar je završio: kraj je zadnji sat kvara, a ne prvi sat iza rupe.
	zavrsen := prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
		Zadnje: satUTC(7, 9), Sljedece: satUTC(8, 7), KvarOd: satUTC(7, 10), KvarDo: satUTC(8, 5),
		Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}, {Letva: "treca", OdSata: -1, Dnevno: true}}}
	otvorena, _ = p.slozi([]prognoza.Upozorenje{zavrsen})
	if got, want := otvorena[0].Sto, "Srednji Brod (primjer.hu): mjerni uređaj je bio u kvaru od 7. 10. u 12 h do 8. 10. u 7 h, "+
		"pa dnevni model nije računao za Donji Grad i Treće Selo."; got != want {
		t.Errorf("što:\n %q\nželim\n %q", got, want)
	}

	// Sat iza rupe dala je druga obala, a kvar traje: piše se da je u kvaru.
	zavrsen.KvarDo = 0
	otvorena, _ = p.slozi([]prognoza.Upozorenje{zavrsen})
	if got := otvorena[0].Sto; !strings.HasPrefix(got, "Srednji Brod (primjer.hu): mjerni uređaj je u kvaru od 7. 10. u 12 h, pa") {
		t.Errorf("kvar traje: %q", got)
	}

	// Kvar dulji od onoga što program gleda unatrag ima samo donju granicu.
	zavrsen.KvarBaremOd = true
	otvorena, _ = p.slozi([]prognoza.Upozorenje{zavrsen})
	if got := otvorena[0].Sto; !strings.HasPrefix(got, "Srednji Brod (primjer.hu): mjerni uređaj je u kvaru barem od 7. 10. u 12 h, pa") {
		t.Errorf("barem od: %q", got)
	}
}

// Dani u tablici pišu se uz letve koje ih tako pokazuju: srpska letva s
// prenesenom dnevnom ima satnu 2.–4. dan i inače, bez oznake s, a cilj pri
// visokoj vodi (dnevna tek od 5. dana) ima samo prazne dane. Dani koje sve
// upitne letve pokazuju jednako pišu se bez imena.
// Zašto letvi fali mjerenje: kvar koji traje ili je završio, rupa koja traje
// ili je završila, ili ništa poznato. Sati su listopadski, UTC+2.
func TestZastoBezMjerenja(t *testing.T) {
	for _, c := range []struct {
		u    prognoza.Upozorenje
		want string
	}{
		{prognoza.Upozorenje{KvarOd: satUTC(7, 10), KvarDo: satUTC(8, 5)}, "mjerni uređaj je bio u kvaru od 7. 10. u 12 h do 8. 10. u 7 h"},
		{prognoza.Upozorenje{KvarOd: satUTC(7, 10), KvarBaremOd: true}, "mjerni uređaj je u kvaru barem od 7. 10. u 12 h"},
		{prognoza.Upozorenje{Zadnje: satUTC(7, 9), Sljedece: satUTC(8, 7)}, "nema mjerenja od zadnjeg očitanja 7. 10. u 11 h do 8. 10. u 9 h"},
		{prognoza.Upozorenje{Zadnje: satUTC(7, 9)}, "nema mjerenja od 7. 10. u 11 h"},
		{prognoza.Upozorenje{}, "nema mjerenja"},
	} {
		if got := zastoBezMjerenja(c.u); got != c.want {
			t.Errorf("%+v: %q, želim %q", c.u, got, c.want)
		}
	}
}

func TestDaniBezDnevnePoLetvama(t *testing.T) {
	izmisljeniCiljevi(t)
	sa := []CelijaDana{{}, {IzSatne: true}, {IzSatne: true}, {IzSatne: true}, {BezDnevne: true}, {BezDnevne: true}}
	odTreceg := []CelijaDana{{}, {}, {IzSatne: true}, {IzSatne: true}, {BezDnevne: true}, {BezDnevne: true}}
	prazni := []CelijaDana{{}, {}, {}, {}, {BezDnevne: true}, {BezDnevne: true}}
	upitno := []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}, {Letva: "treca", OdSata: -1, Dnevno: true},
		{Letva: "preko", OdSata: -1, Dnevno: true}}
	for _, tc := range []struct {
		ime              string
		donja, treca, pr []CelijaDana
		want             string
	}{
		{"satna samo uz jednu letvu", sa, prazni, prazni,
			" U tablici sub 10.10., ned 11.10. i pon 12.10. stoji satna (oznaka s) za letvu Donji Grad, " +
				"uto 13.10. i sri 14.10. bez vrijednosti."},
		{"satna uz dvije od tri", sa, sa, prazni,
			" U tablici sub 10.10., ned 11.10. i pon 12.10. stoji satna (oznaka s) za letve Donji Grad i Treće Selo, " +
				"uto 13.10. i sri 14.10. bez vrijednosti."},
		{"različiti dani", sa, odTreceg, prazni,
			" U tablici sub 10.10., ned 11.10. i pon 12.10. stoji satna (oznaka s) za letvu Donji Grad, " +
				"ned 11.10. i pon 12.10. stoji satna (oznaka s) za letvu Treće Selo, uto 13.10. i sri 14.10. bez vrijednosti."},
		{"pri visokoj vodi bez oznake s", prazni, prazni, prazni, " U tablici uto 13.10. i sri 14.10. bez vrijednosti."},
		{"svima isto", sa, sa, sa,
			" U tablici sub 10.10., ned 11.10. i pon 12.10. stoji satna (oznaka s), uto 13.10. i sri 14.10. bez vrijednosti."},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			p := pisacUpozorenja{postaje: izmisljenePostaje(), dani: daniUpozorenja, letve: []LetvaPrognoze{
				{Kod: "donja", Dani: tc.donja}, {Kod: "treca", Dani: tc.treca}, {Kod: "preko", Dani: tc.pr}, {Kod: "cetvrta", Dani: sa}}}
			if got := p.daniBezDnevne(upitno); got != tc.want {
				t.Errorf("\n %q\nželim\n %q", got, tc.want)
			}
		})
	}
}

// Satna po dosezima: broj letvi, prva i zadnja; svaka letva svoj broj ima na
// kartici, pa se ostale ne nabrajaju. Bez dosega (samo dnevna) izostaje.
func TestTekstSatnihDosega(t *testing.T) {
	p := pisacUpozorenja{postaje: izmisljenePostaje()}
	const uvod = "Prognoza može biti manje točna na "
	for _, tc := range []struct {
		ime    string
		upitno []prognoza.Upitno
		want   string
	}{
		{"prva i zadnja", []prognoza.Upitno{{Letva: "cetvrta", OdSata: 13}, {Letva: "srednja", OdSata: 1},
			{Letva: "donja", OdSata: 4}, {Letva: "preko", OdSata: 4}, {Letva: "treca", OdSata: -1, Dnevno: true}, {Letva: "nepoznata", OdSata: 13}},
			uvod + "5 letvi u lancu, kad to do njih stigne: prvo Srednji Brod, najranije za 1 h, a zadnje Četvrti Most i nepoznata, najranije za 13 h."},
		{"od sata izdanja", []prognoza.Upitno{{Letva: "srednja", OdSata: 0}, {Letva: "donja", OdSata: 7}},
			uvod + "2 letve u lancu, kad to do njih stigne: prvo Srednji Brod, od sata izdanja, a zadnje Donji Grad, najranije za 7 h."},
		{"sve u istom satu", []prognoza.Upitno{{Letva: "srednja", OdSata: 4}, {Letva: "donja", OdSata: 4}, {Letva: "preko", OdSata: 4}},
			uvod + "3 letve u lancu, kad to do njih stigne: Srednji Brod, Donji Grad i Preko najranije za 4 h."},
		{"jedna letva", []prognoza.Upitno{{Letva: "donja", OdSata: 4}}, uvod + "letvi Donji Grad, najranije za 4 h."},
		{"jedna letva u satu izdanja", []prognoza.Upitno{{Letva: "donja", OdSata: 0}}, uvod + "letvi Donji Grad, od sata izdanja."},
		{"samo dnevna", []prognoza.Upitno{{Letva: "treca", OdSata: -1, Dnevno: true}}, ""},
	} {
		if got := p.satnaUpitna(tc.upitno); got != tc.want {
			t.Errorf("%s:\n %q\nželim\n %q", tc.ime, got, tc.want)
		}
	}
	// 21 letva, kao Botovo pri rezervi: jednina uz 21, množina uz 11 i 25
	for n, want := range map[int]string{21: "na 21 letvi u lancu", 11: "na 11 letvi u lancu", 22: "na 22 letve u lancu", 25: "na 25 letvi u lancu"} {
		mnogo := make([]prognoza.Upitno, n)
		for i := range mnogo {
			mnogo[i] = prognoza.Upitno{Letva: "donja", OdSata: i}
		}
		if got := p.satnaUpitna(mnogo); !strings.Contains(got, want) {
			t.Errorf("%d: %q, želim %q", n, got, want)
		}
	}
}

// Rezerva i zadržano mjerenje imenuju ulaz koji je ispao. Kad ih je ispalo više,
// zna se samo da bar jedan nema svježih mjerenja. Dva puta s istim letvama u
// drugoj veličini ne imenuju nikoga, a opis drugog oblika ostaje izdavaču.
func TestPutRacuna(t *testing.T) {
	p := pisacUpozorenja{postaje: izmisljenePostaje()}
	for opis, want := range map[string]string{
		"rezerva: treca + gornja umjesto srednja + gornja":       "Srednji Brod nema svježih mjerenja, pa se računa iz letvi Treće Selo i Gornji Brod",
		"rezerva: treca umjesto srednja":                         "Srednji Brod nema svježih mjerenja, pa se računa iz letve Treće Selo",
		"rezerva: treca umjesto srednja + gornja":                "Srednji Brod ili Gornji Brod nema svježih mjerenja, pa se računa iz letve Treće Selo",
		"rezerva: treca + gornja umjesto gornja + treca":         "računa se iz letvi Treće Selo i Gornji Brod, a to je rezerva",
		"bez svježeg ulaza (srednja): drži se zadnje mjerenje":   "Srednji Brod nema svježih mjerenja." + " Ova letva zato nema satnu prognozu, a letve nizvodno računaju se iz njezina zadnjeg mjerenja",
		"bez svježeg ulaza (srednja + gornja): drži se mjerenje": "Srednji Brod ili Gornji Brod nema svježih mjerenja." + " Ova letva zato nema satnu prognozu, a letve nizvodno računaju se iz njezina zadnjeg mjerenja",
	} {
		if got, ima := p.putRacuna(opis); !ima || got != want {
			t.Errorf("%s:\n %q\nželim\n %q", opis, got, want)
		}
	}
	for _, opis := range []string{"rezerva: treca", "bez svježeg ulaza (srednja", "dnevni model: treca umjesto srednja",
		"bez svježeg ulaza (): drži se zadnje mjerenje", "rezerva:  umjesto srednja", "rezerva: treca umjesto ",
		"bez svježih podataka ni na ulazu (srednja", "bez svježih podataka ni na ulazu () ni na letvi"} {
		if got, ima := p.putRacuna(opis); ima {
			t.Errorf("%s: %q, a treba ostati opis izdavača", opis, got)
		}
	}
	// starija izdanja nosila su u zagradi i tuđu prognozu
	// i izdanja do 12. 12. 2026. pišu se istim riječima kao nova
	for _, opis := range []string{"nema budućnosti vrha (dnevni model, tuđa prognoza); drži se zadnje mjerenje",
		"nema budućnosti vrha (dnevni model); drži se zadnje mjerenje"} {
		if got := p.sto(prognoza.Upozorenje{Vrsta: prognoza.VrstaVrh, Letva: "gornja", Opis: opis}); !strings.HasPrefix(got, "Gornji Brod: dnevni model nije dao prognozu, pa se drži zadnje mjerenje.") {
			t.Errorf("%q", got)
		}
	}
	// rupa koja je završila: letva danas mjeri, pa kartica ne smije reći da nema mjerenja
	if got := p.uzrok(prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Letva: "srednja", Sljedece: 5}); got != ", jer letvi Srednji Brod fali dio mjerenja" {
		t.Errorf("%q", got)
	}
	// dok kvar mjernog uređaja traje, kartica kaže kvar, i kad sat iza rupe
	// dâ druga obala; kad je završio, da fali dio mjerenja
	for _, tc := range []struct {
		u    prognoza.Upozorenje
		want string
	}{
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Letva: "srednja", KvarOd: 3}, ", jer je mjerni uređaj letve Srednji Brod u kvaru"},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Letva: "srednja", KvarOd: 3, Sljedece: 5}, ", jer je mjerni uređaj letve Srednji Brod u kvaru"},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Letva: "srednja", KvarOd: 3, KvarDo: 4, Sljedece: 5}, ", jer letvi Srednji Brod fali dio mjerenja"},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Letva: "srednja", KvarOd: 3, KvarDo: 4}, ", jer Srednji Brod nema mjerenja"},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUlaz, Letva: "srednja"}, ", jer Srednji Brod nema mjerenja"},
	} {
		if got := p.uzrok(tc.u); got != tc.want {
			t.Errorf("%+v: %q, želim %q", tc.u, got, tc.want)
		}
	}
	// letva bez svježih podataka nema prognoze: napomena i kartica to kažu, a ne
	// da se računa iz rezerve
	bezSvjezih := "bez svježih podataka ni na ulazu (srednja + gornja) ni na letvi: nema prognoze u ovom izdanju"
	if got := p.sto(prognoza.Upozorenje{Vrsta: prognoza.VrstaDrzi, Letva: "treca", Opis: bezSvjezih}); got != "Treće Selo: Srednji Brod ili Gornji Brod nema svježih mjerenja, a nema ih ni ova letva. Zato ova letva u ovom izdanju nema prognoze." {
		t.Errorf("%q", got)
	}
	if got := opisRezerve(bezSvjezih, izmisljenePostaje()); got != "Srednji Brod ili Gornji Brod nema svježih mjerenja, a nema ih ni ova letva. Zato ova letva u ovom izdanju nema prognoze." {
		t.Errorf("%q", got)
	}
	// novija izdanja kažu i kad su ulazi i letva zadnji put izmjereni
	if got := p.sto(prognoza.Upozorenje{Vrsta: prognoza.VrstaDrzi, Letva: "treca", Opis: bezSvjezih +
		"; zadnje mjerenje: srednja 4.12. u 22:00, gornja (protok) 4.12. u 20:00, treca nema"}); got != "Treće Selo: Srednji Brod ili Gornji Brod nema svježih mjerenja, a nema ih ni ova letva. Zato ova letva u ovom izdanju nema prognoze. "+
		"Zadnje mjerenje: Srednji Brod 4.12. u 22:00, Gornji Brod (protok) 4.12. u 20:00, Treće Selo bez ijednog mjerenja." {
		t.Errorf("%q", got)
	}
	// prazan opis zamjene iz razmjene ne ruši stranicu
	if got := opisRezerve("zamjena: ", izmisljenePostaje()); got != "." {
		t.Errorf("%q", got)
	}
	// opis koji ne znamo piše se kako ga je izdavač napisao
	if got := p.sto(prognoza.Upozorenje{Vrsta: prognoza.VrstaRezerva, Letva: "gornja", Opis: "rezerva: treca"}); got != "Gornji Brod: računa se iz rezerve: Treće Selo." {
		t.Errorf("%q", got)
	}
	if got := p.sto(prognoza.Upozorenje{Vrsta: prognoza.VrstaVrh, Letva: "gornja", Opis: "novi razlog iz srednja"}); got != "Gornji Brod: prva je letva u lancu: novi razlog iz Srednji Brod." {
		t.Errorf("%q", got)
	}
}

// Dnevna koja je izdana ne smije pisati da je nema: iz rezerve je, bez kiše ili
// iz rekonstruiranih sati, a bez njih dnevne doista nema.
func TestRecenicaDnevne(t *testing.T) {
	izmisljeniCiljevi(t)
	p := pisacUpozorenja{postaje: izmisljenePostaje(), letve: letveBezDnevne(), dani: daniUpozorenja}
	cilj := prognoza.Upitno{Letva: "donja", OdSata: -1, Dnevno: true}
	preneseno := prognoza.Upitno{Letva: "preko", OdSata: -1, Dnevno: true}
	for _, tc := range []struct {
		vrsta  string
		upitno []prognoza.Upitno
		want   string
	}{
		{prognoza.VrstaDnevnaRezerva, []prognoza.Upitno{cilj}, "Dnevna prognoza može biti manje točna za Donji Grad."},
		{prognoza.VrstaKisa, []prognoza.Upitno{cilj, preneseno}, "Dnevna prognoza može biti manje točna za Donji Grad, a prenesena dnevna za Preko."},
		{prognoza.VrstaRekonstrukcija, []prognoza.Upitno{preneseno}, "Prenesena dnevna prognoza može biti manje točna za Preko."},
		{prognoza.VrstaDnevni, []prognoza.Upitno{preneseno}, "Prenesene dnevne prognoze nema za Preko."},
	} {
		got := p.upitno(prognoza.Upozorenje{Vrsta: tc.vrsta, Upitno: tc.upitno})
		if !strings.HasPrefix(got, tc.want) {
			t.Errorf("%s:\n %q\nželim početak\n %q", tc.vrsta, got, tc.want)
		}
	}
	if got := p.upitno(prognoza.Upozorenje{Vrsta: prognoza.VrstaDnevni}); got != "" {
		t.Errorf("bez upitnih letvi: %q", got)
	}
	// rekonstrukcija je dnevnu izdala, i na grafu kao na kartici
	u := []prognoza.Upozorenje{{Vrsta: prognoza.VrstaRekonstrukcija, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja", Upitno: []prognoza.Upitno{cilj}}}
	if got := upitnoLetve(u, "donja"); got != "Dnevna prognoza može biti manje točna" {
		t.Errorf("graf: %q", got)
	}
}

// Svaka vrsta upozorenja ima svoj tekst i svoj uzrok na kartici.
func TestTekstSvihVrsta(t *testing.T) {
	izmisljeniCiljevi(t)
	p := pisacUpozorenja{postaje: izmisljenePostaje(), letve: letveBezDnevne(), dani: daniUpozorenja}
	jedan := []prognoza.Upitno{{Letva: "donja", OdSata: 3}}
	for _, tc := range []struct {
		u            prognoza.Upozorenje
		sto, kartica string
	}{
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaDnevni, Opis: "nema arhive za srednja", Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}}},
			"Dnevni model nije računao za Donji Grad: nema arhive za Srednji Brod.", "Dnevna prognoza nije izdana, jer dnevni model nije računao."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaRezerva, Letva: "gornja", Opis: "rezerva: treca umjesto srednja", Upitno: jedan},
			"Gornji Brod: Srednji Brod nema svježih mjerenja, pa se računa iz letve Treće Selo.", "Prognoza može biti manje točna najranije za 3 h, jer se Gornji Brod računa iz rezerve."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaDrzi, Letva: "gornja", Opis: "bez svježeg ulaza (srednja): drži se zadnje mjerenje", Upitno: jedan},
			"Gornji Brod: Srednji Brod nema svježih mjerenja. Ova letva zato nema satnu prognozu, a letve nizvodno računaju se iz njezina zadnjeg mjerenja.", "Prognoza može biti manje točna najranije za 3 h, jer se računa iz zadnjeg mjerenja letve Gornji Brod."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaVrh, Letva: "gornja", Opis: prognoza.OpisVrhaBezDnevnog, Upitno: jedan},
			"Gornji Brod: dnevni model nije dao prognozu, pa se drži zadnje mjerenje. Ova letva zato nema satnu prognozu, a letve nizvodno računaju se iz njezina zadnjeg mjerenja.", "Prognoza može biti manje točna najranije za 3 h, jer se računa iz zadnjeg mjerenja letve Gornji Brod."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaVrh, Letva: "gornja", Opis: prognoza.OpisVrhaBezKise, Upitno: jedan},
			"Gornji Brod: nema prognoze kiše, pa se drži zadnje mjerenje. Ova letva zato nema satnu prognozu, a letve nizvodno računaju se iz njezina zadnjeg mjerenja.", "Prognoza može biti manje točna najranije za 3 h, jer se računa iz zadnjeg mjerenja letve Gornji Brod."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaKisa, Opis: "dnevni model računa bez kiše: oborine nisu uključene", Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}}},
			"Dnevni model računa bez kiše: oborine nisu uključene.", "Dnevna prognoza može biti manje točna, jer prognoza računa bez kiše."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaDnevnaRezerva, Tezina: prognoza.TezinaNapomena, Letva: "donja", Opis: "dnevni model: treca umjesto srednja"},
			"Donji Grad: dnevna prognoza iz rezerve: Treće Selo umjesto Srednji Brod.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaZamjena, Tezina: prognoza.TezinaNapomena, Letva: "gornja", Opis: "zamjena: mjerenje kasni 2 h"},
			"Gornji Brod: mjerenje kasni 2 h.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaRekonstrukcija, Tezina: prognoza.TezinaNapomena, Letva: "gornja",
			Opis: "rekonstrukcija: nema mjerenja od 11.10. u 04:00; 10 h izračunato je iz kretanja vode letve treca 4 h uzvodno; u provjeri na starim mjerenjima 95 % procjena bilo je unutar ±10 cm"},
			"Gornji Brod: procijenjeno iz susjednih letvi: nema mjerenja od 11.10. u 04:00; 10 h izračunato je iz kretanja vode letve Treće Selo 4 h uzvodno; u provjeri na starim mjerenjima 95 % procjena bilo je unutar ±10 cm.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaRekonstrukcija, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
			Opis:   "rekonstrukcija: nema mjerenja od 11.10. u 04:00; 10 h izračunato je iz kretanja vode letve gornja 2 h uzvodno; voda je izvan razine na kojoj je procjena provjerena (od -107 do 569 cm), pa se ne zna koliko je točna",
			Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: 3, Dnevno: true}}},
			"Srednji Brod: procijenjeno iz susjednih letvi: nema mjerenja od 11.10. u 04:00; 10 h izračunato je iz kretanja vode letve Gornji Brod 2 h uzvodno; voda je izvan razine na kojoj je procjena provjerena (od -107 do 569 cm), pa se ne zna koliko je točna.",
			"Satna i dnevna prognoza mogu biti manje točne, satna najranije za 3 h, jer mjerenja letve Srednji Brod nedostaju i procijenjena su iz susjednih letvi, a voda je izvan razine na kojoj je procjena provjerena."},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaBezPrognoze, Tezina: prognoza.TezinaNapomena, Letva: "cetvrta", Opis: "nema ulaza za nijedan sat unaprijed"},
			"Četvrti Most: nema prognoze (nema ulaza za nijedan sat unaprijed).", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaCeka, Tezina: prognoza.TezinaNapomena, Letva: "gornja", Zadnje: satUTC(8, 3)},
			"Gornji Brod: zadnje mjerenje je od 8. 10. u 5 h. Prognoza čeka ovu letvu, pa je izdana za raniji sat, iako ostale letve već imaju novija mjerenja.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaKrivulja, Tezina: prognoza.TezinaNapomena, Upitno: []prognoza.Upitno{
			{Letva: "donja", Velicina: "protok", OdSata: 0}, {Letva: "treca", Velicina: "protok", OdSata: 12}, {Letva: "cetvrta", Velicina: "vodostaj"}}},
			"Krivulja protoka ne seže do ove vode, pa je produžena preko ruba: vodostaj Četvrti Most; protok Donji Grad i Treće Selo od +12 h.", ""},
		{prognoza.Upozorenje{Vrsta: "buduca", Tezina: prognoza.TezinaNapomena, Opis: "nešto novo na srednja"},
			"Nešto novo na Srednji Brod.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUzvodno, Tezina: prognoza.TezinaNapomena, Letva: "srednja", Zadnje: satUTC(21, 15),
			Opis: "nema mjerenja od 21. 10. u 17 h; dnevna prognoza Dunava od 4. dana ispravlja se samo prema letvi gornja"},
			"Srednji Brod (primjer.hu): nema mjerenja od 21. 10. u 17 h; dnevna prognoza Dunava od 4. dana ispravlja se samo prema letvi Gornji Brod.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUzvodno, Tezina: prognoza.TezinaNapomena, Letva: "srednja",
			Opis: "nema mjerenja za 22. 10. u 17 h (prije 24 sata); dnevna prognoza Dunava od 4. dana ispravlja se samo prema letvi gornja"},
			"Srednji Brod (primjer.hu): nema mjerenja za 22. 10. u 17 h (prije 24 sata); dnevna prognoza Dunava od 4. dana ispravlja se samo prema letvi Gornji Brod.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUzvodno, Tezina: prognoza.TezinaNapomena, Letva: "gornja",
			Opis: "nema mjerenja; dnevna prognoza Dunava od 4. dana računa se bez ispravka prema uzvodnim letvama"},
			"Gornji Brod: nema mjerenja; dnevna prognoza Dunava od 4. dana računa se bez ispravka prema uzvodnim letvama.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaUzvodno, Tezina: prognoza.TezinaNapomena,
			Opis: "prema uzvodnim letvama dnevna prognoza podignuta je za više od 50 cm: donja 6. dan za 62 cm, treca 5. dan za 55 cm. U velikoj vodi zna se tako podići i previsoko"},
			"Prema uzvodnim letvama dnevna prognoza podignuta je za više od 50 cm: Donji Grad 6. dan za 62 cm, Treće Selo 5. dan za 55 cm. U velikoj vodi zna se tako podići i previsoko.", ""},
		{prognoza.Upozorenje{Vrsta: prognoza.VrstaTudaDatumi, Tezina: prognoza.TezinaUpozorenje,
			Opis: "srpska prognoza (hidmet.gov.rs) od 10. 10.: datumi u tablici ne idu dan za danom (10. 10., 11. 10., 11. 10., 12. 10., 13. 10.); " +
				"uz našu prognozu njihova stoji samo do 11. 10., jer se za ostale stupce ne zna kojem danu pripadaju"},
			"Srpska prognoza (hidmet.gov.rs) od 10. 10.: datumi u tablici ne idu dan za danom (10. 10., 11. 10., 11. 10., 12. 10., 13. 10.); " +
				"uz našu prognozu njihova stoji samo do 11. 10., jer se za ostale stupce ne zna kojem danu pripadaju.", ""},
		// vrste koje ova inačica ne zna: izbačena „bez-tude” i nova bez letve
		{prognoza.Upozorenje{Vrsta: "bez-tude", Tezina: prognoza.TezinaUpozorenje, Letva: "srednja", Upitno: jedan,
			Opis: "mađarska prognoza (hydroinfo.hu) nije stigla, pa ga računa naš lanac, koji pri valu griješi više od nje"},
			"Srednji Brod: mađarska prognoza (hydroinfo.hu) nije stigla, pa ga računa naš lanac, koji pri valu griješi više od nje.",
			"Prognoza može biti manje točna najranije za 3 h zbog letve Srednji Brod."},
		{prognoza.Upozorenje{Vrsta: "buduca", Tezina: prognoza.TezinaUpozorenje, Opis: "nešto novo na srednja", Upitno: jedan},
			"Nešto novo na Srednji Brod.", "Prognoza može biti manje točna najranije za 3 h (vidi upozorenja uz izdanje)."},
	} {
		if got := p.sto(tc.u); got != tc.sto {
			t.Errorf("%s:\n %q\nželim\n %q", tc.u.Vrsta, got, tc.sto)
		}
		if tc.kartica == "" {
			continue
		}
		if got := p.naKartici(tc.u, tc.u.Upitno[0]); got != tc.kartica {
			t.Errorf("%s kartica:\n %q\nželim\n %q", tc.u.Vrsta, got, tc.kartica)
		}
	}
	// krivulja nema rečenicu o točnosti, kiša nema dane tablice
	if s := p.upitno(prognoza.Upozorenje{Vrsta: prognoza.VrstaKrivulja, Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: 1}}}); s != "" {
		t.Errorf("krivulja: %q", s)
	}
	if s := p.upitno(prognoza.Upozorenje{Vrsta: prognoza.VrstaKisa, Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}}}); s != "Dnevna prognoza može biti manje točna za Donji Grad." {
		t.Errorf("kiša: %q", s)
	}
	if s := p.upitno(prognoza.Upozorenje{Vrsta: prognoza.VrstaRekonstrukcija, Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: -1, Dnevno: true}}}); s != "Dnevna prognoza može biti manje točna za Donji Grad." {
		t.Errorf("rekonstrukcija: %q", s)
	}
	if s := p.upitno(prognoza.Upozorenje{Vrsta: prognoza.VrstaCeka}); s != "" {
		t.Errorf("bez upitnih: %q", s)
	}
	// napomena uzvodnog ispravka je sklopljena i ne kaže da je išta upitno
	if otvorena, napomene := p.slozi([]prognoza.Upozorenje{{Vrsta: prognoza.VrstaUzvodno, Tezina: prognoza.TezinaNapomena,
		Letva: "gornja", Opis: "x"}}); len(otvorena) != 0 || len(napomene) != 1 || napomene[0].Upitno != "" {
		t.Errorf("uzvodno: otvorena %+v, napomene %+v", otvorena, napomene)
	}
	// dnevna bez kartica u tablici: bez rečenice o danima
	if s := (pisacUpozorenja{postaje: izmisljenePostaje()}).dnevnaUpitna(prognoza.Upozorenje{Upitno: []prognoza.Upitno{{Letva: "treca", Dnevno: true}}}); s != "Dnevne prognoze nema za Treće Selo." {
		t.Errorf("bez kartica: %q", s)
	}
}

// Kartica letve u otvorenom upozorenju dobiva redak; napomene ga ne daju.
func TestUpozorenjeNaKartici(t *testing.T) {
	izmisljeniCiljevi(t)
	letve := letveBezDnevne()
	p := pisacUpozorenja{postaje: izmisljenePostaje(), letve: letve}
	p.oznaciLetve([]prognoza.Upozorenje{
		{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
			Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: 1, Dnevno: true}}},
		{Vrsta: prognoza.VrstaBezPrognoze, Tezina: prognoza.TezinaNapomena, Letva: "cetvrta", Upitno: []prognoza.Upitno{{Letva: "cetvrta", OdSata: 0}}},
	})
	if got, want := letve[0].Upozorenje, "Satna prognoza može biti manje točna najranije za 1 h, a dnevna nije izdana, jer Srednji Brod nema mjerenja."; got != want {
		t.Errorf("Donji Grad: %q, želim %q", got, want)
	}
	if letve[1].Upozorenje != "" || letve[2].Upozorenje != "" {
		t.Errorf("Preko %q, Četvrti Most %q: bez retka", letve[1].Upozorenje, letve[2].Upozorenje)
	}
}

// Izdanje starije od tri sata: stranica to kaže sama, na svakom čvoru.
func TestZastarjeloIzdanje(t *testing.T) {
	izdano := time.Date(2026, 10, 8, 19, 0, 0, 0, time.UTC)
	if s := zastarjelo(izdano, izdano.Add(2*time.Hour)); s != "" {
		t.Errorf("dva sata: %q", s)
	}
	if s, want := zastarjelo(izdano, izdano.Add(5*time.Hour+20*time.Minute)),
		"Zadnja prognoza je za 8. 10. u 21 h, prije 5 h. Novija nije stigla ni izračunata, pa su sve vrijednosti upitne."; s != want {
		t.Errorf("%q\nželim\n%q", s, want)
	}
	// pomoćnik dobiva rečenicu koja govori o starosti izdanja, a ne o roku
	if s := zastarjeloPomocniku(izdano, izdano.Add(2*time.Hour)); s != "" {
		t.Errorf("pomoćniku, dva sata: %q", s)
	}
	if s, want := zastarjeloPomocniku(izdano, izdano.Add(5*time.Hour+20*time.Minute)),
		"Naša zadnja prognoza izdana je 8. 10. u 21 h, prije 5 h. Novija nije stigla ni izračunata, pa su sve "+
			"vrijednosti upitne. To je starost izdanja, ne rok valjanosti."; s != want {
		t.Errorf("pomoćniku: %q\nželim\n%q", s, want)
	}
}

// Izdavač koji upozorenja ne zapisuje: napomena samo uz izdanje drugog čvora.
func TestIzdavacBezZapisa(t *testing.T) {
	if n := bezZapisa(false, "cvor-izdavac"); len(n) != 1 || !strings.Contains(n[0].Sto, "ne šalje upozorenja") {
		t.Errorf("stari izdavač: %+v", n)
	}
	if n := bezZapisa(true, "cvor-izdavac"); n != nil {
		t.Errorf("zapisano: %+v", n)
	}
	if n := bezZapisa(false, ""); n != nil {
		t.Errorf("vlastito izdanje: %+v", n)
	}
	var nema *CitacPrognoza
	if u, zapisano, err := nema.Upozorenja(time.Now()); u != nil || zapisano || err != nil {
		t.Errorf("bez baze: %v %v %v", u, zapisano, err)
	}
}

// izdanjeKodPrimatelja zapisuje izdanje kod izdavača i prenosi ga u bazu
// primatelja kako ide razmjenom; s bezUpozorenja paket je kakav šalje
// izdavač na starijoj inačici. Vraća put do baze primatelja.
func izdanjeKodPrimatelja(t *testing.T, izdano int64, u []prognoza.Upozorenje, bezUpozorenja bool) string {
	t.Helper()
	dir := t.TempDir()
	izdavac, err := prognoza.Otvori(filepath.Join(dir, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer izdavac.Close()
	ishod := &prognoza.Ishod{Sada: izdano, Upozorenja: u, Izdane: []prognoza.Izdana{
		{Letva: "donja", Velicina: "vodostaj", Izdano: izdano, Ciljni: izdano, Vrijednost: 100, Dolje: 100, Gore: 100, Model: prognoza.ModelLanac},
		{Letva: "donja", Velicina: "vodostaj", Izdano: izdano, Ciljni: izdano + 6, Vrijednost: 104, Dolje: 100, Gore: 108, Model: prognoza.ModelLanac}}}
	o := &prognoza.Osvjezivac{Baza: izdavac, Cvor: "cvor-izdavac"}
	if err := o.Zapisi(ishod); err != nil {
		t.Fatal(err)
	}
	paket, err := prognoza.SastaviIzdanje(izdavac, ishod)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]map[string]any
	sirovo, _ := json.Marshal(paket)
	if err := json.Unmarshal(sirovo, &m); err != nil {
		t.Fatal(err)
	}
	if bezUpozorenja {
		delete(m["zapis"], "Upozorenja")
	}
	om, err := prognoza.Zamotaj(prognoza.Omotnica{Izdano: izdano, Cvor: o.Cvor}, m)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(om)
	var stigao prognoza.PaketIzdanja
	if _, err := prognoza.Odmotaj(payload, &stigao); err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(dir, "b.db")
	primatelj, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer primatelj.Close()
	if ok, err := prognoza.PrimiIzdanje(primatelj, "v1", stigao); err != nil || !ok {
		t.Fatalf("primanje: %v %v", ok, err)
	}
	return put
}

// Primatelj pokazuje upozorenje izdavača, ne svoje: izdanje stiže
// razmjenom, a stranica ga piše imenima iz svog registra.
func TestPrimateljPokazujeUpozorenjeIzdavaca(t *testing.T) {
	izmisljeniCiljevi(t)
	izdano := satUTC(8, 19)
	u := []prognoza.Upozorenje{{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja", Zadnje: izdano - 11,
		Upitno: []prognoza.Upitno{{Letva: "srednja", OdSata: 0}, {Letva: "donja", OdSata: 1, Dnevno: true}}},
		{Vrsta: prognoza.VrstaBezPrognoze, Tezina: prognoza.TezinaNapomena, Letva: "cetvrta", Opis: "nema ulaza za nijedan sat unaprijed"}}
	c, err := OtvoriPrognoze(izdanjeKodPrimatelja(t, izdano, u, false))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data := PrognozePageData{CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		ActiveNav: "prognoze", Izdano: "8.10.2026. u 21:00", Udio: 70, Dani: daniUpozorenja, IzdaoCvor: c.Izdavac(),
		Letve: []LetvaPrognoze{{Kod: "donja", Naziv: "Donji Grad", Racuna: "vodostaj"}}}
	izd := time.Unix(izdano*3600, 0)
	upozorenja, zapisano, err := c.Upozorenja(izd)
	primijeniUpozorenjaStranice(&data, upozorenja, zapisano, err, izd, izd.Add(time.Hour), izmisljenePostaje())
	data.Tablice = []TablicaPrognoza{{Naslov: "Rijeka", Letve: data.Letve}}
	if data.IzdaoCvor != "cvor-izdavac" || len(data.Upozorenja) != 1 || len(data.Napomene) != 1 || data.Zastarjelo != "" {
		t.Fatalf("izdavač %q, upozorenja %+v, napomene %+v, zastarjelo %q", data.IzdaoCvor, data.Upozorenja, data.Napomene, data.Zastarjelo)
	}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", data))
	for _, want := range []string{"Upozorenja uz ovo izdanje", "Srednji Brod (primjer.hu): nema mjerenja od 8. 10. u 10 h",
		"a zadnje Donji Grad, najranije za 1 h", "Napomene uz ovo izdanje (1)", "Četvrti Most: nema prognoze",
		"prog-upozorenje", "Satna prognoza može biti manje točna najranije za 1 h, a dnevna nije izdana, jer Srednji Brod nema mjerenja."} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	// na vrhu je traka s glavnim upozorenjem, a popis je ispod letvi, sklopljen
	vrh, popis, letva := strings.Index(html, `class="prog-traka prog-glavno-upozorenje"`), strings.Index(html, `id="upozorenja-izdanja"`), strings.Index(html, `class="prog-kartica`)
	if vrh < 0 || letva < 0 || !(vrh < letva && letva < popis) {
		t.Errorf("traka na vrhu %d, letva %d, popis %d", vrh, letva, popis)
	}
	if glavno := html[vrh:letva]; !strings.Contains(glavno, "Srednji Brod (primjer.hu): nema mjerenja od 8. 10. u 10 h") || strings.Contains(glavno, "i još") {
		t.Errorf("traka ne piše jedino upozorenje cijelim tekstom: %s", glavno)
	}
	// bez skripte popis stoji otvoren, a skripta ga sklopi
	if !strings.Contains(html, `<details class="prog-sva-upozorenja" id="upozorenja-izdanja" open>`) ||
		!strings.Contains(html, "<summary>Sva upozorenja i napomene uz izdanje (2)</summary>") ||
		!strings.Contains(html, "Upozorenja uz ovo izdanje (1)") || !strings.Contains(html, "popis.open = false") {
		t.Error("popis upozorenja i napomena nije ispod letvi, otvoren bez skripte")
	}
}

// Izdavač na starijoj inačici šalje upozorenje vrste koje više nema
// („bez-tude”, Komárom bez mađarske prognoze). Primatelj ga piše opisom
// izdavača, a na kartici stoji ime letve, ne nagađani razlog.
func TestPrimateljPokazujeIzbacenuVrstuUpozorenja(t *testing.T) {
	izdano := satUTC(8, 19)
	u := []prognoza.Upozorenje{{Vrsta: "bez-tude", Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
		Opis:   "mađarska prognoza (hydroinfo.hu) nije stigla, pa ga računa naš lanac, koji pri valu griješi više od nje",
		Upitno: []prognoza.Upitno{{Letva: "srednja", OdSata: 1}, {Letva: "donja", OdSata: 4}}}}
	c, err := OtvoriPrognoze(izdanjeKodPrimatelja(t, izdano, u, false))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data := PrognozePageData{CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		ActiveNav: "prognoze", Izdano: "8.10.2026. u 21:00", Udio: 70, Dani: daniUpozorenja, IzdaoCvor: c.Izdavac(),
		Letve: []LetvaPrognoze{{Kod: "donja", Naziv: "Donji Grad", Racuna: "vodostaj"}}}
	izd := time.Unix(izdano*3600, 0)
	upozorenja, zapisano, err := c.Upozorenja(izd)
	primijeniUpozorenjaStranice(&data, upozorenja, zapisano, err, izd, izd.Add(time.Hour), izmisljenePostaje())
	data.Tablice = []TablicaPrognoza{{Naslov: "Rijeka", Letve: data.Letve}}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", data))
	for _, want := range []string{"Upozorenja uz ovo izdanje",
		"Srednji Brod: mađarska prognoza (hydroinfo.hu) nije stigla, pa ga računa naš lanac, koji pri valu griješi više od nje.",
		"Prognoza može biti manje točna na 2 letve u lancu, kad to do njih stigne: prvo Srednji Brod, najranije za 1 h, a zadnje Donji Grad, najranije za 4 h.",
		"Prognoza može biti manje točna najranije za 4 h zbog letve Srednji Brod."} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
}

// Izdanje od izdavača koji upozorenja ne bilježi: primatelj ne kaže da je
// sve u redu, nego da izdavač upozorenja ne zapisuje.
func TestPrimateljStarijegIzdavaca(t *testing.T) {
	izdano := satUTC(8, 19)
	c, err := OtvoriPrognoze(izdanjeKodPrimatelja(t, izdano, []prognoza.Upozorenje{}, true))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data := PrognozePageData{IzdaoCvor: c.Izdavac()}
	izd := time.Unix(izdano*3600, 0)
	upozorenja, zapisano, err := c.Upozorenja(izd)
	primijeniUpozorenjaStranice(&data, upozorenja, zapisano, err, izd, izd, nil)
	if len(data.Upozorenja) != 0 || len(data.Napomene) != 1 || !strings.Contains(data.Napomene[0].Sto, "ne šalje upozorenja") {
		t.Errorf("upozorenja %+v, napomene %+v", data.Upozorenja, data.Napomene)
	}
}

// Stranica: zastarjelost, otvorena upozorenja, sklopljene napomene i redak
// na kartici; bez ičega od toga nema ni okvira.
func TestStranicaPrognozaUpozorenja(t *testing.T) {
	osnova := PrognozePageData{CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		ActiveNav: "prognoze", Izdano: "8.10.2026. u 21:00", Udio: 70}
	html := iscrtaj(t, "prognoze.html", osnova)
	for _, nema := range []string{"Upozorenja uz ovo izdanje", "Napomene uz ovo izdanje", "prog-zastarjelo",
		"prog-sva-upozorenja", "prog-glavno-upozorenje"} {
		if strings.Contains(html, nema) {
			t.Errorf("stranica bez upozorenja ima %q", nema)
		}
	}
	d := osnova
	d.Zastarjelo = "Zadnja prognoza izdana je za 8. 10. u 21 h — prije 5 h."
	d.Napomene = []UpozorenjeStranice{{Sto: "Četvrti Most: nema prognoze."}}
	html = iscrtaj(t, "prognoze.html", d)
	for _, want := range []string{"prog-zastarjelo", "prije 5 h", "Napomene uz ovo izdanje (1)", "Četvrti Most: nema prognoze.",
		"prog-sva-upozorenja", "<summary>Napomene uz izdanje (1)</summary>"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	for _, nema := range []string{"Upozorenja uz ovo izdanje", "prog-glavno-upozorenje", "Sva upozorenja"} {
		if strings.Contains(html, nema) {
			t.Errorf("samo napomene, a stoji %q", nema)
		}
	}
	// samo upozorenja: sažetak ne spominje napomene
	d = osnova
	d.Upozorenja = []UpozorenjeStranice{{Sto: "Gornji Most ne javlja od 5 h."}}
	html = iscrtaj(t, "prognoze.html", d)
	if !strings.Contains(html, "<summary>Sva upozorenja uz izdanje (1)</summary>") || strings.Contains(html, "Napomene uz") {
		t.Error("samo upozorenja, a sažetak ne odgovara")
	}
}

// Izvor uz ime stoji samo kad ga registar ima i kad se adresa da pročitati.
func TestImeSIzvorom(t *testing.T) {
	p := pisacUpozorenja{postaje: izmisljenePostaje()}
	for kod, want := range map[string]string{"srednja": "Srednji Brod (primjer.hu)", "donja": "Donji Grad", "nepoznata": "nepoznata"} {
		if got := p.imeSIzvorom(kod); got != want {
			t.Errorf("%s: %q, želim %q", kod, got, want)
		}
	}
	if h := izvorMjerenja("http://[::1"); h != "" {
		t.Errorf("pokvarena adresa: %q", h)
	}
	if s := velikoSlovo(""); s != "" {
		t.Errorf("prazno: %q", s)
	}
	if s := velikoSlovo("čeka se"); s != "Čeka se" {
		t.Errorf("%q", s)
	}
}

// Napomena lista izvoza počinje upozorenjima koja imenuju letve tog lista,
// i zastarjelošću; upozorenje o letvama drugog lista tu ne stoji.
func TestListPrognozeNapomenaUpozorenja(t *testing.T) {
	v := func(x float64) *float64 { return &x }
	// List nosi i redak vode (pritoka na listu rijeke), protok uz satni
	// termin i dan koji letva nema, da se vidi da napomena ne smeta ostalom.
	data := PrognozePageData{Udio: 70, Izdano: "8.10.2026. u 21:00", Dani: []string{"pet 9.10.", "sub 10.10."}, Bliski: []int{6},
		Zastarjelo: "Zadnja prognoza izdana je za 8. 10. u 21 h — prije 5 h.",
		Upozorenja: []UpozorenjeStranice{
			{Sto: "Srednji Brod: nema mjerenja.", Upitno: "Upitno: satna prognoza Donji Grad najranije od +1 h.", letve: []string{"srednja", "donja"}},
			{Sto: "Daleki Vrh: nema mjerenja.", letve: []string{"daleko"}},
		}}
	tab := TablicaPrognoza{Naslov: "Rijeka", Letve: []LetvaPrognoze{{Kod: "donja", Naziv: "Donji Grad", Voda: "Pritoka", Racuna: "vodostaj", SadaCmV: v(100),
		Vrijednosti: []VrijednostPrognoze{{DosegH: 6, Ima: true, CmV: v(102), QV: v(40)}},
		Dani:        []CelijaDana{{CmV: v(101)}}}}}
	k := &xlsxw.Knjiga{}
	listPrognoze(k, ZaglavljeIzvoza{Potpisnici: []PotpisnikIzvoza{{Funkcija: "voditelj Centra obrane od poplava", Ime: "Ana Anić"}}}, data, tab)
	txt := tekstKnjige(t, k)
	for _, want := range []string{">Pritoka<", ">40<", "sub 10.10. 07 h", "Zadnja prognoza izdana je za 8. 10. u 21 h", "Upozorenje: Srednji Brod: nema mjerenja. Upitno: satna prognoza Donji Grad najranije od +1 h."} {
		if !strings.Contains(txt, want) {
			t.Errorf("u napomeni nema %q", want)
		}
	}
	if strings.Contains(txt, "Daleki Vrh") {
		t.Error("upozorenje drugog lista u napomeni")
	}
	if s := upozorenjaIzvoza(PrognozePageData{}, tab.Letve); s != "" {
		t.Errorf("bez upozorenja: %q", s)
	}
}

// Sažetak počinje svim otvorenim upozorenjima; postaja nosi svoj redak u
// napomeni.
func TestSazetakUpozorenja(t *testing.T) {
	data := PrognozePageData{Zastarjelo: "Zadnja prognoza izdana je prije 5 h.",
		Upozorenja: []UpozorenjeStranice{{Sto: "Srednji Brod: nema mjerenja.", Upitno: "Upitno: dnevna prognoza Donji Grad."}, {Sto: "Daleki Vrh: nema mjerenja."}}}
	if got, want := upozorenjaSazetka(data), "Upozorenja uz izdanje: Zadnja prognoza izdana je prije 5 h. Srednji Brod: nema mjerenja. "+
		"Upitno: dnevna prognoza Donji Grad. Daleki Vrh: nema mjerenja."; got != want {
		t.Errorf("%q\nželim\n%q", got, want)
	}
	if s := upozorenjaSazetka(PrognozePageData{}); s != "" {
		t.Errorf("bez upozorenja: %q", s)
	}
	if n := neprazno("", "a", ""); len(n) != 1 || n[0] != "a" {
		t.Errorf("neprazno: %q", n)
	}
	sve := postajeSazetka(PrognozePageData{Letve: []LetvaPrognoze{{Kod: sazetakSkupine[0].Letve[0], Naziv: "X", Upozorenje: "Dnevna nije izdana (Srednji Brod bez mjerenja)."}}})
	if p := sve[sazetakSkupine[0].Voda]; len(p) != 1 || p[0].Upozorenje != "Dnevna nije izdana (Srednji Brod bez mjerenja)." {
		t.Errorf("postaja sažetka: %+v", p)
	}
}

// Natpis grafa letve kaže, bez imena, od kojeg je dosega satna upitna i je
// li dnevna izdana; prognoza se čita iz baze kakva je stigla razmjenom.
func TestNatpisGrafaUpitno(t *testing.T) {
	izdano := satUTC(8, 19)
	u := []prognoza.Upozorenje{
		{Vrsta: prognoza.VrstaUlaz, Tezina: prognoza.TezinaUpozorenje, Letva: "srednja",
			Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: 7, Dnevno: true}}},
		{Vrsta: prognoza.VrstaRezerva, Tezina: prognoza.TezinaUpozorenje, Letva: "gornja",
			Upitno: []prognoza.Upitno{{Letva: "donja", OdSata: 4}, {Letva: "treca", OdSata: -1, Dnevno: true}}},
		{Vrsta: prognoza.VrstaKisa, Tezina: prognoza.TezinaUpozorenje, Upitno: []prognoza.Upitno{{Letva: "cetvrta", OdSata: -1, Dnevno: true}}},
		{Vrsta: prognoza.VrstaKrivulja, Tezina: prognoza.TezinaNapomena, Upitno: []prognoza.Upitno{{Letva: "cetvrta", Velicina: "protok", OdSata: 0}}},
	}
	for letva, want := range map[string]string{"donja": "Satna prognoza može biti manje točna najranije za 4 h, a dnevna nije izdana",
		"treca": "Dnevna prognoza nije izdana", "cetvrta": "Dnevna prognoza može biti manje točna", "peta": ""} {
		if got := upitnoLetve(u, letva); got != want {
			t.Errorf("%s: %q, želim %q", letva, got, want)
		}
	}
	c, err := OtvoriPrognoze(izdanjeKodPrimatelja(t, izdano, u, false))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p := c.ZaLetvu("donja", "vodostaj")
	if p == nil || p.Upitno != "Satna prognoza može biti manje točna najranije za 4 h, a dnevna nije izdana" {
		t.Fatalf("prognoza niza: %+v", p)
	}
	g := crtajNizSPrognozom(nizOcitanja(p.Izdano, 24), "vodostaj", nil, nil, p)
	if !strings.HasSuffix(g.PrognozaNatpis, "slučajeva. Satna prognoza može biti manje točna najranije za 4 h, a dnevna nije izdana.") {
		t.Errorf("natpis: %q", g.PrognozaNatpis)
	}
	if g := crtajNizSPrognozom(nizOcitanja(p.Izdano, 24), "vodostaj", nil, nil, nizPrognoze(p.Izdano, 24)); !strings.HasSuffix(g.PrognozaNatpis, "slučajeva.") {
		t.Errorf("natpis bez upozorenja: %q", g.PrognozaNatpis)
	}
}

// Pločica kiše bez prognoze to kaže, umjesto da porast tiho izostane.
func TestKisaSlivovaBezPrognoze(t *testing.T) {
	sliv := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Razina: 1}, Naziv: "Gornji sliv", Klasa: "kisa-zuto",
		Letve: []PorastLetve{{Naziv: "Donji Grad"}}}
	var b strings.Builder
	if err := kisaSlivovaTmpl.Execute(&b, kisaSlivovaPodaci{Slivovi: []SlivUKisi{sliv}, Upozorenja: []SlivUKisi{sliv}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(prognoze nema)", "nijedna prognoza još nije izdana"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("pločica nema %q", want)
		}
	}
	b.Reset()
	sliv.Letve[0].Ima, sliv.Letve[0].Cm, sliv.Letve[0].Dan = true, 12, 2
	if err := kisaSlivovaTmpl.Execute(&b, kisaSlivovaPodaci{Slivovi: []SlivUKisi{sliv}, Upozorenja: []SlivUKisi{sliv}, Izdano: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "prognoze nema") || !strings.Contains(b.String(), "Porast vode iz prognoze izdane") {
		t.Errorf("pločica s prognozom: %s", b.String())
	}
}

// Kad prognoze nema samo za neke letve, a za druge u izdanju ima, pločica mora
// reći za koje, umjesto da im porast tiho izostane.
func TestKisaSlivovaBezPrognozeZaDioLetvi(t *testing.T) {
	iscrtajSliv := func(letve ...PorastLetve) string {
		t.Helper()
		sliv := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "H", Razina: 1}, Naziv: "Donji sliv", Klasa: "kisa-zuto", Letve: letve}
		var b strings.Builder
		if err := kisaSlivovaTmpl.Execute(&b, kisaSlivovaPodaci{Slivovi: []SlivUKisi{sliv}, Upozorenja: []SlivUKisi{sliv},
			Izdano: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	s := iscrtajSliv(PorastLetve{Naziv: "Donji Grad"}, PorastLetve{Naziv: "Preko"}, PorastLetve{Naziv: "Belo Selo", Ima: true, Cm: 12, Dan: 2})
	for _, want := range []string{"(bez prognoze: Donji Grad, Preko)", "+12 cm (2. dan)", "Porast vode iz prognoze izdane"} {
		if !strings.Contains(s, want) {
			t.Errorf("pločica nema %q:\n%s", want, s)
		}
	}
	if s := iscrtajSliv(PorastLetve{Naziv: "Donji Grad"}, PorastLetve{Naziv: "Preko"}); !strings.Contains(s, "(prognoze nema)") {
		t.Errorf("nijedna letva sliva nema prognozu, a pločica to ne kaže:\n%s", s)
	}
}

// Prag od 0 mm znači da praga nema (Odluke (13. 10. 2026.)), pa tablica
// kiše po međuslivovima tada pokazuje crticu, a ne prag od 0,0 mm.
func TestKisaSlivovaBezPragaTrijuDana(t *testing.T) {
	prag := func(dan3 float64) string {
		t.Helper()
		sliv := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, Palo24: 2,
			Pragovi: prognoza.PragoviKise{Dan1: [3]float64{20, 40, 80}, Dan3: [3]float64{dan3}}}, Naziv: "Gornji sliv"}
		var b strings.Builder
		if err := kisaSlivovaTmpl.Execute(&b, kisaSlivovaPodaci{Slivovi: []SlivUKisi{sliv}}); err != nil {
			t.Fatal(err)
		}
		const celija = `<td class="mono reg-card-sub" style="text-align:right;">`
		s := b.String()
		i := strings.Index(s, celija)
		if i < 0 {
			t.Fatalf("tablica nema stupca s pragom:\n%s", s)
		}
		s = s[i+len(celija):]
		return s[:strings.Index(s, "</td>")]
	}
	if got := prag(0); got != "—" {
		t.Errorf("bez praga triju dana stupac kaže %q, želim crticu", got)
	}
	if got := prag(31.5); got != "31,5" {
		t.Errorf("prag triju dana %q, želim 31,5", got)
	}
}

// Izdanje iz vremena kad je Komárom vodila mađarska prognoza (do 22. 10.
// 2026.), ili izdanje izdavača na starijoj inačici, u izboru nosi vrh po
// tuđoj prognozi. Kartica takvog vrha i dalje kaže da je u tom izdanju išao
// po tuđoj prognozi, s izvorom iz zapisa, a ne da ga vodi naš dnevni model.
// Mađarska prognoza stoji u tablici dana uz našu, radi usporedbe.
func TestIzdanjeSVrhomPoTudojPrognozi(t *testing.T) {
	put := bazaPrognoza(t, satStarog)
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	opis := "dok je svježa, vodi je tuđa prognoza (hydroinfo.hu), jer je na valovima bolja od našeg lanca; bez nje računa se iz: moslavina"
	if err := prognoza.SpremiIzbor(pb, satStarog, map[string]prognoza.Izbor{"vrh:donji-miholjac": {Inacica: 2, Opis: opis}}); err != nil {
		t.Fatal(err)
	}
	_, ciljevi := daniPregleda(satOdEpohe(satStarog))
	if _, err := pb.Exec(`INSERT INTO tude (izvor, letva, izdano, ciljni, vrijednost, raspon) VALUES (?, 'belisce', ?, ?, 222, 0)`,
		prognoza.Podrijetlo, satStarog-2, ciljevi[0]); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	data := podaciRanijeg(rukovateljBaze(t, put), satStarog)
	letva := func(kod string) LetvaPrognoze {
		t.Helper()
		i := slices.IndexFunc(data.Letve, func(l LetvaPrognoze) bool { return l.Kod == kod })
		if i < 0 {
			t.Fatalf("nema kartice %s: %+v", kod, data.Letve)
		}
		return data.Letve[i]
	}
	if dm := letva("donji-miholjac"); !dm.TudiVrh || dm.NasVrh || dm.Racuna != "" || !strings.Contains(dm.Rezerva, opis) {
		t.Errorf("vrh po tuđoj prognozi: tuđi %v, naš %v, računa %q, redak %q", dm.TudiVrh, dm.NasVrh, dm.Racuna, dm.Rezerva)
	}
	if b := letva("belisce"); len(b.Dani) == 0 ||
		!slices.ContainsFunc(b.Dani[0].Tude, func(x TudaCelija) bool { return x.Oznaka == "HU" && x.CmV == 222 }) {
		t.Errorf("Belišće bez mađarske prognoze u tablici dana: %+v", b.Dani)
	}
	data.CurrentUser, data.Permissions = &models.User{FullName: "P"}, &models.UserPermissions{IsGlobalAdmin: true}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", data))
	for _, want := range []string{"vrh lanca; u ovom izdanju dalje od mjerenja ide po tuđoj prognozi", opis} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
}

// Letva koja u satu izdanja nije povezana sa živom vodom na kartici kaže iz
// kojeg ulaza i ispod kojeg praga, imenima iz registra.
func TestKarticaNepovezaneLetve(t *testing.T) {
	h := NewPrognozeHandler(nil, nil, nil)
	popis := map[string]models.Station{
		"gornja":  {Code: "gornja", Name: "Gornji Brod (Mađarska)"},
		"rukavac": {Code: "rukavac", Name: "Rukavac"},
	}
	got := h.opisiLetve(popis, []PregledLetve{{Letva: "rukavac", Racuna: "vodostaj", Ulazi: []string{"gornja"},
		Nepovezana: true, PragPovezanosti: 123}})
	want := "Rukavac sad nije spojen sa živom vodom (Gornji Brod ispod 123 cm), pa prognoze nema."
	if len(got) != 1 || got[0].Nepovezana != want {
		t.Errorf("kartica %+v\nželim %q", got, want)
	}
}

// Opis izdavača koji završava datumom ne dobiva još jednu točku.
func TestUpozorenjeBezDvijeTocke(t *testing.T) {
	p := pisacUpozorenja{}
	for _, tc := range []struct{ letva, tekst, want string }{
		{"", "srpska prognoza stoji redom do 29. 10.", "Srpska prognoza stoji redom do 29. 10."},
		{"", "nema ulaza", "Nema ulaza."},
		{"x", "nema prognoze", "x: nema prognoze."},
	} {
		if got := p.uLetvi(tc.letva, tc.tekst); got != tc.want {
			t.Errorf("uLetvi(%q, %q) = %q, želim %q", tc.letva, tc.tekst, got, tc.want)
		}
	}
}

// Glavno upozorenje je najteže, a od jednako teških prvo po redu.
func TestGlavnoUpozorenje(t *testing.T) {
	if g := glavnoUpozorenje(nil); g != nil {
		t.Errorf("bez upozorenja glavno je %+v", g)
	}
	u := []UpozorenjeStranice{{Sto: "prvo", tezina: 2}, {Sto: "drugo", tezina: 3}, {Sto: "treće", tezina: 3}}
	if g := glavnoUpozorenje(u); g == nil || g.Sto != "drugo" {
		t.Errorf("najteže pa prvo po redu: %+v", g)
	}
	if g := glavnoUpozorenje(u[:1]); g == nil || g.Sto != "prvo" {
		t.Errorf("jedino upozorenje: %+v", g)
	}
	d := PrognozePageData{Upozorenja: u, Napomene: []UpozorenjeStranice{{Sto: "napomena"}}}
	if d.JosUpozorenja() != 2 || d.SvaUpozorenja() != 4 || (PrognozePageData{}).JosUpozorenja() != 0 {
		t.Errorf("još %d, svih %d", d.JosUpozorenja(), d.SvaUpozorenja())
	}
}

// Traka ispod zaglavlja piše glavno upozorenje cijelim tekstom i „i još N”
// kao poveznicu na sklopljeni popis; popis broji upozorenja i napomene, a
// adresa s #upozorenja-izdanja ga otvara skriptom.
func TestTrakaGlavnogUpozorenja(t *testing.T) {
	data := PrognozePageData{CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		ActiveNav: "prognoze", Izdano: "8.10.2026. u 21:00", Udio: 70,
		Upozorenja: []UpozorenjeStranice{{Sto: "Gornji Most ne javlja od 5 h.", tezina: 2},
			{Sto: "Donji Grad: prognoza ide po dnevnom modelu.", Upitno: "Satna upitna od +8 h.", tezina: 3},
			{Sto: "Treće upozorenje.", tezina: 2}},
		Napomene: []UpozorenjeStranice{{Sto: "Četvrti Most: nema prognoze."}}}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", data))
	vrh := strings.Index(html, `class="prog-traka prog-glavno-upozorenje"`)
	if vrh < 0 {
		t.Fatal("nema trake glavnog upozorenja")
	}
	traka := html[vrh : vrh+strings.Index(html[vrh:], "</div>")]
	for _, want := range []string{"Donji Grad: prognoza ide po dnevnom modelu.", "Satna upitna od +8 h.",
		`<a href="#upozorenja-izdanja" class="prog-jos">i još 2</a>`} {
		if !strings.Contains(traka, want) {
			t.Errorf("traka nema %q: %s", want, traka)
		}
	}
	if strings.Contains(traka, "Gornji Most") {
		t.Error("u traci je lakše upozorenje umjesto najtežeg")
	}
	for _, want := range []string{"<summary>Sva upozorenja i napomene uz izdanje (4)</summary>", "Upozorenja uz ovo izdanje",
		"Gornji Most ne javlja od 5 h.", "Treće upozorenje.", "Napomene uz ovo izdanje (1)", "Četvrti Most: nema prognoze.",
		"location.hash !== '#upozorenja-izdanja'", "popis.open = true"} {
		if !strings.Contains(html, want) {
			t.Errorf("stranica nema %q", want)
		}
	}
	if strings.Contains(html, "Upozorenja uz ovo izdanje:") {
		t.Error("ostao je stari redak s brojem upozorenja")
	}
}
