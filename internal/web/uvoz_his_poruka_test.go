package web

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/uvoz/izvori"
)

// cekaHIS sprema potvrdu uvoza iz HIS-2000 za letvu primjerovo
func (o *okolinaVrata) cekaHIS(t *testing.T, u *models.User, dat ...izvori.Datoteka) string {
	t.Helper()
	f, _ := izvori.Nadji("his2000")
	id := novIdUvoza()
	uvoziIzvora.spremi(id, cekaIzvor{format: f.Kod, zadatak: izvori.Zadatak{Koren: o.koren, Sliv: "primjerica",
		Letva: "primjerovo", Izvor: "his2000"}, datoteke: dat, korisnik: u.ID.String()})
	t.Cleanup(func() { uvoziIzvora.makni(id) })
	return id
}

// Zatečeni dnevni niz letve primjerovo s jednim danom; služi za slučajeve u
// kojima HIS ostavi zatečeno ili proglasi spornim.
func (o *okolinaVrata) zateceniHISNiz(t *testing.T, redci string) {
	t.Helper()
	put := filepath.Join(o.koren, "primjerica", "primjerovo", "primjerovo_his2000_vodostaj_srednjak_2001-2001.csv")
	if err := os.WriteFile(put, []byte(redci), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sazetakHIS slaže poruku od brojeva; tu se vidi svaki slučaj zasebno, bez
// pokretanja uvoza.
func TestSazetakHIS(t *testing.T) {
	for _, s := range []struct {
		his  izvori.HisDatoteke
		zeli string
	}{
		{izvori.HisDatoteke{Sporno: 1},
			"Ništa nije upisano. U 1 datoteci vrijednosti se razlikuju od zatečenih, pa je ostalo što je bilo. " +
				"Ako su nove točne, ponovi uvoz i označi „prepiši zatečeni niz i kad se vrijednosti razlikuju”."},
		{izvori.HisDatoteke{Ostavljeno: 2},
			"Ništa nije upisano. 2 datoteke ostale su kakve jesu jer u novom izvozu nema svih podataka koje već imamo."},
		{izvori.HisDatoteke{Upisano: 3, Sporno: 1},
			"Upisane su 3 datoteke. U 1 datoteci vrijednosti se razlikuju od zatečenih, pa je ostalo što je bilo. " +
				"Ako su nove točne, ponovi uvoz i označi „prepiši zatečeni niz i kad se vrijednosti razlikuju”. " +
				"Primjerovo je ponovno izgrađena."},
		{izvori.HisDatoteke{Preskoceno: 1},
			"Ništa nije upisano. Preskočena je 1 datoteka; razlozi su u ispisu posla."},
		{izvori.HisDatoteke{Upisano: 1},
			"Upisana je 1 datoteka. Primjerovo je ponovno izgrađena."},
	} {
		if got := sazetakHIS(&s.his, []string{"primjerovo"}); got != s.zeli {
			t.Errorf("%+v: %q, očekivano %q", s.his, got, s.zeli)
		}
	}
}

// Kad uvoz iz HIS-2000 ne upiše nijednu datoteku jer se vrijednosti razlikuju,
// završna poruka mora to reći prvo, a ne tvrditi da je upisano ni da je letva
// ponovno izgrađena.
func TestHISPorukaKadNistaNijeUpisano(t *testing.T) {
	o, _, _ := okolinaUpisa(t)
	// Zatečeni niz nosi drugu vrijednost nego novi izvoz, pa HIS ostavi
	// zatečeno i broji sporno, a ne upiše ništa.
	o.zateceniHISNiz(t, "datum;vodostaj_cm\n2001-01-01;176\n")
	id := o.cekaHIS(t, o.pero, izvori.Datoteka{
		Ime:     "vodostaj.csv",
		Sadrzaj: []byte("Dnevni podaci postaje PRIMJEROVO - PRIMJERICA,  VODOSTAJ  (cm)\r\n01.01.2001;180;\r\n"),
	})
	w := odgovor(o.h.UpisiIzvor, obicniObrazac("/administracija/uvoz-izvora/upisi", "id="+id), o.pero, o.peroOvl)
	p := posaoSaStranice(t, o.h.poslovi, w.Body.String(), o.pero)
	if g := p.Greska(); g != "" {
		t.Fatalf("posao uvoza: %q", g)
	}
	sazetak := p.Stanje().Sazetak
	if !strings.HasPrefix(sazetak, "Ništa nije upisano. ") {
		t.Errorf("sažetak %q ne kaže prvo da ništa nije upisano", sazetak)
	}
	if !strings.Contains(sazetak, "vrijednosti se razlikuju od zatečenih") {
		t.Errorf("sažetak %q ne kaže što je sporno", sazetak)
	}
	if strings.Contains(sazetak, "ponovno izgrađena") {
		t.Errorf("sažetak %q spominje gradnju iako ništa nije upisano", sazetak)
	}
}

// Kad uvoz iz HIS-2000 upiše datoteke, završna poruka kaže koliko i spominje
// ponovnu gradnju letve.
func TestHISPorukaKadJeUpisano(t *testing.T) {
	o, _, _ := okolinaUpisa(t)
	id := o.cekaHIS(t, o.pero, izvori.Datoteka{
		Ime:     "vodostaj.csv",
		Sadrzaj: []byte("Dnevni podaci postaje PRIMJEROVO - PRIMJERICA,  VODOSTAJ  (cm)\r\n01.01.2001;180;\r\n"),
	})
	w := odgovor(o.h.UpisiIzvor, obicniObrazac("/administracija/uvoz-izvora/upisi", "id="+id), o.pero, o.peroOvl)
	p := posaoSaStranice(t, o.h.poslovi, w.Body.String(), o.pero)
	if g := p.Greska(); g != "" {
		t.Fatalf("posao uvoza: %q", g)
	}
	sazetak := p.Stanje().Sazetak
	if !strings.HasPrefix(sazetak, "Upisana je 1 datoteka. ") || !strings.Contains(sazetak, "Primjerovo je ponovno izgrađena.") {
		t.Errorf("sažetak %q ne kaže koliko je upisano i da je letva izgrađena", sazetak)
	}
}

// Datoteku koju HIS ne čita uvoz preskoči; poruka kaže koliko ih je, a razlog
// ostaje u ispisu posla.
func TestHISPorukaKadJePreskoceno(t *testing.T) {
	o, _, _ := okolinaUpisa(t)
	id := o.cekaHIS(t, o.pero, izvori.Datoteka{
		Ime:     "nepoznato.csv",
		Sadrzaj: []byte("Nesto;drugo\n"),
	})
	w := odgovor(o.h.UpisiIzvor, obicniObrazac("/administracija/uvoz-izvora/upisi", "id="+id), o.pero, o.peroOvl)
	p := posaoSaStranice(t, o.h.poslovi, w.Body.String(), o.pero)
	if g := p.Greska(); g != "" {
		t.Fatalf("posao uvoza: %q", g)
	}
	if s := p.Stanje().Sazetak; !strings.HasPrefix(s, "Ništa nije upisano. ") || !strings.Contains(s, "Preskočena je 1 datoteka") {
		t.Errorf("sažetak %q ne kaže da je jedna datoteka preskočena", s)
	}
	if d := p.Dnevnik(); !strings.Contains(d, "preskočeno: nepoznato.csv") {
		t.Errorf("ispis posla ne nosi razlog preskoka:\n%s", d)
	}
}

// Uvoz izvoza postaje (HIS-2000) preko weba prepoznaje sustav snimke korita
// po kotama letve, ne prepisuje zatečenu snimku istog dana i preskače snimku
// neprepoznatog sustava. Greška čitanja kota letve zaustavlja pregled i upis.
func TestHISUvozSnimkaKoritaSustavIZatecena(t *testing.T) {
	o, _ := okolinaSnimki(t)
	mapa := filepath.Join(o.koren, "primjerica", "primjerovo", "profil")
	if err := os.MkdirAll(mapa, 0o755); err != nil {
		t.Fatal(err)
	}
	zatecena := filepath.Join(mapa, "primjerovo_profil_2021-06-15.csv")
	if err := os.WriteFile(zatecena, []byte("# zatečena\nstacionaza_m;visina_m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := viseDijelni(t, "/administracija/uvoz-izvora/pregled",
		map[string]string{"format": "his2000", "letva": "primjerovo", "sliv": "primjerica"},
		datotekaObrasca{"datoteke", "nova.csv", snimkaKorita("3/1/2020", "100,00", 120, 4)},
		datotekaObrasca{"datoteke", "zatecena.csv", snimkaKorita("6/15/2021", "99,80", 80, 4)},
		datotekaObrasca{"datoteke", "nepoznat.csv", snimkaKorita("9/9/2022", "50,00", 60, 4)})
	w := odgovor(o.h.PregledIzvora, r, o.pero, o.peroOvl)
	html := htmlUTekst(w.Body.String())
	if g := porukaGreske(html); g != "" {
		t.Fatalf("pregled HIS: %q", g)
	}
	id := reIdObrasca.FindStringSubmatch(html)
	if id == nil {
		t.Fatal("pregled HIS nema id za potvrdu")
	}
	wUpis := odgovor(o.h.UpisiIzvor, obicniObrazac("/administracija/uvoz-izvora/upisi", "id="+id[1]), o.pero, o.peroOvl)
	p := posaoSaStranice(t, o.h.poslovi, wUpis.Body.String(), o.pero)
	if g := p.Greska(); g != "" {
		t.Fatalf("upis HIS: %q", g)
	}
	if got := procitaj(t, filepath.Join(mapa, "primjerovo_profil_2020-03-01.csv")); !strings.Contains(got, "kota nule 100,00 TRST\n") {
		t.Errorf("nova snimka nije upisana sa sustavom TRST:\n%s", got)
	}
	if got := procitaj(t, zatecena); got != "# zatečena\nstacionaza_m;visina_m\n" {
		t.Errorf("zatečena snimka je prepisana:\n%s", got)
	}
	if postoji(filepath.Join(mapa, "primjerovo_profil_2022-09-09.csv")) {
		t.Error("snimka neprepoznatog sustava je upisana")
	}
	for _, dio := range []string{"zatecena.csv", "Snimke poprečnog profila korita", "nepoznat.csv"} {
		if !strings.Contains(p.Dnevnik(), dio) {
			t.Errorf("dnevnik nema %q:\n%s", dio, p.Dnevnik())
		}
	}

	// Greška čitanja kota letve javlja kratku poruku bez prolaza u uvoz.
	o.h.SetKoteLetve(func(string) (float64, float64, bool, error) {
		return 0, 0, false, errors.New("sql: baza zaključana")
	})
	rKvar := viseDijelni(t, "/administracija/uvoz-izvora/pregled",
		map[string]string{"format": "his2000", "letva": "primjerovo", "sliv": "primjerica"},
		datotekaObrasca{"datoteke", "nova.csv", snimkaKorita("3/1/2020", "100,00", 120, 4)})
	wKvar := odgovor(o.h.PregledIzvora, rKvar, o.pero, o.peroOvl)
	if g := porukaGreske(htmlUTekst(wKvar.Body.String())); g == "" || strings.Contains(g, "sql:") {
		t.Errorf("greška čitanja kota: %q", g)
	}
}
