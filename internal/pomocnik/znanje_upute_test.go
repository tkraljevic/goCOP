package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Uputa se dijeli po ##: tekst prije prvog odjeljka je uvod, isti naslov
// drugi put dobiva broj, a uputa bez ## je jedan odjeljak bez sidra.
func TestOdjeljciUpute(t *testing.T) {
	s := sjemenka("prognoza", "Uvodna rečenica.\n\n## Kojim alatom?\n\nPrvo get_forecast.\n### Pod\nJoš.\n"+
		"## Kojim alatom?\nDrugi put.\n## Što je šifra čvora\nŠifra.\n##\nBez naslova.\n## Prazan\n")
	var got []string
	for _, o := range OdjeljciUpute(s) {
		got = append(got, o.Sidro+"|"+o.Naslov+"|"+o.Tekst)
	}
	want := []string{
		"uvod|Naslov prognoza|Uvodna rečenica.",
		"kojim-alatom|Naslov prognoza — Kojim alatom?|Prvo get_forecast.\n### Pod\nJoš.",
		"kojim-alatom-2|Naslov prognoza — Kojim alatom?|Drugi put.",
		"sto-je-sifra-cvora|Naslov prognoza — Što je šifra čvora|Šifra.\n##\nBez naslova.",
	}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Errorf("odjeljci\n%q\nželim\n%q", got, want)
	}
	if o := OdjeljciUpute(sjemenka("kratka", "Samo jedan odlomak.")); len(o) != 1 || o[0].Sidro != "" {
		t.Errorf("uputa bez ##: %+v", o)
	}
	if o := OdjeljciUpute(sjemenka("bez-uvoda", "## Jedini\nTekst.")); len(o) != 1 || o[0].Sidro != "jedini" {
		t.Errorf("jedan odjeljak: %+v", o)
	}
	if got := sidroIzNaslova("## ? !"); got != "odjeljak" {
		t.Errorf("sidro bez slova %q", got)
	}
}

// Kazalo ima odjeljke uputa: pogodak je odjeljak s poveznicom, a alati i
// kada upute podižu samo prvi odjeljak. read_help čita cijelu uputu i
// jedan odjeljak; administratorova uputa istog imena ima prednost.
func TestUputaUKazaluIReadHelp(t *testing.T) {
	ctx := context.Background()
	z := otvorenoZnanje(t)
	u := Sjemenka{Ime: "led", Naslov: "Kako čitati led", Alati: []string{"get_ice"}, Kada: "kad pita za led",
		Tekst: "## Zbroj hladnih dana\nFDD se zbraja svaki dan.\n## Kojim alatom\nZa led pozovi get_ice."}
	if err := z.Ucitaj(ctx, []Sjemenka{u}, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if p := trazi(t, z, "zbraja", 5); len(p) != 1 || p[0].Poveznica != "uputa:led#zbroj-hladnih-dana" ||
		p[0].Naslov != "Kako čitati led — Zbroj hladnih dana" || p[0].Tekst != "FDD se zbraja svaki dan." {
		t.Fatalf("odjeljak upute: %+v", p)
	}
	if p := trazi(t, z, "get_ice", 5); len(p) != 2 {
		t.Errorf("alat iz zaglavlja i iz teksta: %+v", p)
	}
	if p := trazi(t, z, "kad pita", 5); len(p) != 1 || p[0].Poveznica != "uputa:led#zbroj-hladnih-dana" {
		t.Errorf("kada samo uz prvi odjeljak: %+v", p)
	}

	o := novaOkolina(t)
	iz := Izvori{Znanje: z}
	for sidro, want := range map[string]string{
		"uputa:led":                  "uputa:led|Kako čitati led|2",
		" uputa:led#kojim-alatom ":   "uputa:led#kojim-alatom|Kako čitati led — Kojim alatom|1",
		"uputa:led#zbroj-hladnih-da": "",
		"uputa:nema":                 "",
	} {
		rez, err := iz.readHelp(ctx, izmisljeni("aanic", vodocuvar()), json.RawMessage(`{"anchor":"`+sidro+`"}`))
		if want == "" {
			if !errors.Is(err, ErrNemaUpute) {
				t.Errorf("%s: %v", sidro, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", sidro, err)
		}
		r := rez.(OdgovorPomoci)
		if got := r.Link + "|" + r.Title + "|" + string(rune('0'+strings.Count(r.Text, "## "))); got != want || r.Anchor != r.Link {
			t.Errorf("%s: %s, želim %s", sidro, got, want)
		}
	}
	if err := z.SpremiSjemenkuAdministratora(ctx, Sjemenka{Ime: "led", Naslov: "Led na našem području",
		Kada: "uvijek", Tekst: "Led prati dežurni."}); err != nil {
		t.Fatal(err)
	}
	if p, err := z.Uputa(ctx, "uputa:led"); err != nil || p.Naslov != "Led na našem području" || len(p.Dijelovi) != 1 {
		t.Errorf("administratorova uputa: %+v, %v", p, err)
	}
	// Pomoć i dalje ide po sidru
	if rez, err := (Izvori{Znanje: o.znanje}).readHelp(ctx, izmisljeni("aanic", vodocuvar()),
		json.RawMessage(`{"anchor":"/pomoc#dionica-obrana"}`)); err != nil || rez.(OdgovorPomoci).Link != "/pomoc#dionica-obrana" {
		t.Errorf("Pomoć: %+v, %v", rez, err)
	}
	if err := z.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := z.Uputa(ctx, "uputa:led"); err == nil || errors.Is(err, ErrNemaUpute) {
		t.Errorf("zatvorena baza: %v", err)
	}
}

// Kriva poveznica na uputu ide modelu kao greška upita s uputom da uzme
// poveznicu iz pretrage, a pravi kvar čitanja ostaje greška računala.
func TestReadHelpGreskaUpute(t *testing.T) {
	ctx := context.Background()
	o := novaOkolina(t)
	z := otvorenoZnanje(t)
	u := Sjemenka{Ime: "led", Naslov: "Kako čitati led", Kada: "kad pita za led", Tekst: "## Uvod\nTekst."}
	if err := z.Ucitaj(ctx, []Sjemenka{u}, nil, "test"); err != nil {
		t.Fatal(err)
	}
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: &lazniZapis{},
		Alati: OsnovniAlati(Izvori{Ustroj: o.ustroj, Moduli: o.moduli, Znanje: z})})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())
	for _, sidro := range []string{"uputa:nema", "uputa:led#krivi"} {
		_, err := s.Pozovi(ctx, k, "read_help", json.RawMessage(`{"anchor":"`+sidro+`"}`), IzvorMCP)
		if !errors.Is(err, ErrNemaUpute) {
			t.Fatalf("%s: očekivao ErrNemaUpute, dobio %v", sidro, err)
		}
		var gu *GreskaUpita
		if !errors.As(err, &gu) {
			t.Fatalf("%s: nije GreskaUpita: %v", sidro, err)
		}
		if !strings.Contains(err.Error(), "search_knowledge") || strings.Contains(err.Error(), "ovom računalu") {
			t.Errorf("%s: neočekivana poruka %q", sidro, err.Error())
		}
	}
	if err := z.Zatvori(); err != nil {
		t.Fatal(err)
	}
	_, err = s.Pozovi(ctx, k, "read_help", json.RawMessage(`{"anchor":"uputa:led"}`), IzvorMCP)
	var gr *greskaRacunala
	if !errors.As(err, &gr) {
		t.Errorf("zatvorena baza: očekivao greskaRacunala, dobio %T: %v", err, err)
	}
}

// Slaganje kazala vraća grešku baze u svakom koraku: brisanje, čitanje
// uputa, upis odjeljka i upis Pomoći.
func TestSlaziKazaloGreske(t *testing.T) {
	ctx := context.Background()
	for ime, pokvari := range map[string][]string{
		"nema kazala":     {`DROP TABLE kazalo`},
		"nema uputa":      {`DROP TABLE sjemenke`},
		"uputa bez imena": {`DROP TABLE sjemenke`, `CREATE TABLE sjemenke (vrsta, ime, naslov, alati, kada, tekst)`, `INSERT INTO sjemenke VALUES ('u', 'x', NULL, '', '', 't')`},
		"kazalo bez stupaca": {`DROP TABLE kazalo`, `CREATE TABLE kazalo (naslov)`,
			`INSERT INTO sjemenke (vrsta, ime, naslov, tekst, upisano) VALUES ('ugradjena', 'x', 'X', 't', CURRENT_TIMESTAMP)`},
		"nema Pomoći": {`DROP TABLE odlomci_pomoci`},
	} {
		z := otvorenoZnanje(t)
		tx, err := z.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range pokvari {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %s: %v", ime, q, err)
			}
		}
		if err := slaziKazalo(ctx, tx); err == nil {
			t.Errorf("%s: kazalo složeno bez greške", ime)
		}
		_ = tx.Rollback() // probna baza
	}
}

// Isti podnaslov h3 samo jednom: uz pogođeni h4 otpada njegov h3, a h4
// dobiva bolje mjesto; ista poveznica dolazi samo jednom.
func TestSazmiPogotke(t *testing.T) {
	pom := func(sidro, podnaslov string) Pogodak {
		return Pogodak{Vrsta: VrstaPomoc, Poveznica: "/pomoc#" + sidro, sidro: sidro, podnaslov: podnaslov}
	}
	uputa := Pogodak{Vrsta: VrstaUgradjena, Poveznica: "uputa:led#uvod"}
	veze := func(p []Pogodak) string {
		var out []string
		for _, x := range p {
			out = append(out, x.Poveznica)
		}
		return strings.Join(out, ",")
	}
	for ime, c := range map[string]struct {
		ulaz []Pogodak
		n    int
		want string
	}{
		"h3 pa h4":            {[]Pogodak{pom("akti", "akti"), uputa, pom("akti-ovjera", "akti")}, 5, "/pomoc#akti-ovjera,uputa:led#uvod"},
		"h4 pa h3":            {[]Pogodak{pom("akti-ovjera", "akti"), pom("akti", "akti"), uputa}, 5, "/pomoc#akti-ovjera,uputa:led#uvod"},
		"dva h4 istog h3":     {[]Pogodak{pom("akti", "akti"), pom("akti-ovjera", "akti"), pom("akti-broj", "akti")}, 5, "/pomoc#akti-ovjera,/pomoc#akti-broj"},
		"ista poveznica":      {[]Pogodak{pom("akti", "akti"), pom("akti", "akti"), uputa}, 5, "/pomoc#akti,uputa:led#uvod"},
		"poglavlje bez h3":    {[]Pogodak{pom("journals", ""), pom("users-odlazak", "")}, 5, "/pomoc#journals,/pomoc#users-odlazak"},
		"granica":             {[]Pogodak{pom("a", "a"), pom("b", "b"), pom("c", "c")}, 2, "/pomoc#a,/pomoc#b"},
		"h4 nakon granice":    {[]Pogodak{pom("a", "a"), pom("b", "b"), pom("a-1", "a")}, 2, "/pomoc#a,/pomoc#b"},
		"zamjena pod granicu": {[]Pogodak{pom("a", "a"), pom("a-1", "a"), pom("b", "b")}, 2, "/pomoc#a-1,/pomoc#b"},
	} {
		if got := veze(sazmiPogotke(c.ulaz, c.n)); got != c.want {
			t.Errorf("%s: %s, želim %s", ime, got, c.want)
		}
	}
}

// Prvi pogodak nosi cijeli tekst, ostali isječak; napomena o read_help
// ide samo kad ima isječaka.
func TestOdgovorZnanja(t *testing.T) {
	p := []Pogodak{
		{Vrsta: VrstaPomoc, Naslov: "Prognoze — Raspon", Tekst: "cijeli", Isjecak: "isj1", Poveznica: "/pomoc#prognoze-raspon"},
		{Vrsta: VrstaAdministrator, Naslov: "Pravila", Tekst: "cijela", Isjecak: "isj2", Poveznica: "uputa:pravila"},
	}
	o := odgovorZnanja(p)
	b, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"results":[{"kind":"pomoc","title":"Prognoze — Raspon","link":"/pomoc#prognoze-raspon","text":"cijeli"},` +
		`{"kind":"uputa","title":"Pravila","link":"uputa:pravila","snippet":"isj2"}],"more":"` + viseZnanja + `"}`
	if string(b) != want {
		t.Errorf("odgovor\n%s\nželim\n%s", b, want)
	}
	if o := odgovorZnanja(p[:1]); o.More != "" {
		t.Errorf("jedan pogodak s napomenom: %+v", o)
	}
	if b, err := json.Marshal(odgovorZnanja(nil)); err != nil || string(b) != `{"results":[]}` {
		t.Errorf("bez pogodaka %s, %v", b, err)
	}
}

// Najbolji odlomak Pomoći ide na prvo mjesto, ostali ostaju istim redom;
// bez Pomoći prvi ostaje prvi odjeljak upute.
func TestPomocPrva(t *testing.T) {
	u1 := Pogodak{Vrsta: VrstaUgradjena, Poveznica: "uputa:a"}
	u2 := Pogodak{Vrsta: VrstaAdministrator, Poveznica: "uputa:b"}
	p1 := Pogodak{Vrsta: VrstaPomoc, Poveznica: "/pomoc#a"}
	p2 := Pogodak{Vrsta: VrstaPomoc, Poveznica: "/pomoc#b"}
	for _, c := range []struct {
		ulaz []Pogodak
		want string
	}{
		{[]Pogodak{u1, u2, p1, p2}, "/pomoc#a uputa:a uputa:b /pomoc#b"},
		{[]Pogodak{p1, u1, p2}, "/pomoc#a uputa:a /pomoc#b"},
		{[]Pogodak{u1, u2}, "uputa:a uputa:b"},
		{nil, ""},
	} {
		var got []string
		for _, x := range pomocPrva(c.ulaz) {
			got = append(got, x.Poveznica)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%v, želim %s", got, c.want)
		}
	}
}
