package web

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// redciKaoTekst opisuje pretvorene retke: dan kao sam datum, sat kao trenutak u UTC-u.
func redciKaoTekst(redci []arhiva.Redak) []string {
	var out []string
	for _, r := range redci {
		oblik := "2006-01-02 15:04"
		if r.PoDanu {
			oblik = "2006-01-02"
		}
		out = append(out, fmt.Sprintf("%s=%g", r.Vrijeme.UTC().Format(oblik), r.Vrijednost))
	}
	return out
}

// Jedan redak sa satom ne smije cijeli dnevni niz pretvoriti u satni: ponoć po
// našem vremenu pada u prethodni dan, pa bi se svaka vrijednost pomaknula za
// dan. O svakom retku odlučuje njegov zapis, a samo za cijeli Excelov broj, koji
// je i dan i ponoć, odabrana vrsta ili većina redaka s vrijednošću.
func TestDanIliSatOdlucujeSeZaSvakiRedak(t *testing.T) {
	// 45457 je 14. 6. 2024. u Excelu; ljeti je Europe/Zagreb dva sata ispred UTC-a.
	for _, s := range []struct {
		opis, vrsta string
		tijelo      [][]string
		zelim       []string
	}{
		{"datum ispisa sa satom, bez vrijednosti", "",
			[][]string{{"01.06.2024.", "101"}, {"02.06.2024.", "102"}, {"25.12.2026. 14:35", ""}},
			[]string{"2024-06-01=101", "2024-06-02=102"}},
		{"izvanredno očitanje u dnevnom nizu", "srednjak",
			[][]string{{"01.06.2024.", "101"}, {"02.06.2024.", "102"}, {"02.06.2024. 14:00", "110"}},
			[]string{"2024-06-01=101", "2024-06-02=102", "2024-06-02 12:00=110"}},
		{"datum kao tekst je dan i kad je odabrana satna vrsta", "satni",
			[][]string{{"01.06.2024.", "101"}, {"2024-06-02", "102"}},
			[]string{"2024-06-01=101", "2024-06-02=102"}},
		{"ponoć napisana kao tekst je sat", "satni",
			[][]string{{"01.06.2024. 00:00", "101"}},
			[]string{"2024-05-31 22:00=101"}},
		{"Excelov dnevni niz s jednim očitanjem sa satom, vrsta odabrana", "dnevni",
			[][]string{{"45457", "210"}, {"45458", "215"}, {"45458.5", "230"}},
			[]string{"2024-06-14=210", "2024-06-15=215", "2024-06-15 10:00=230"}},
		{"isto bez odabrane vrste: većina su dani", "",
			[][]string{{"45457", "210"}, {"45458", "215"}, {"45458.5", "230"}},
			[]string{"2024-06-14=210", "2024-06-15=215", "2024-06-15 10:00=230"}},
		{"sati bez vrijednosti ne ulaze u većinu", "",
			[][]string{{"45457", "210"}, {"45458", "215"}, {"45458.25", ""}, {"45458.5", ""}, {"45458.75", ""}},
			[]string{"2024-06-14=210", "2024-06-15=215"}},
		{"satni niz od kojeg su ostale samo ponoći", "satni",
			[][]string{{"45457", "210"}, {"45458", "215"}},
			[]string{"2024-06-13 22:00=210", "2024-06-14 22:00=215"}},
		{"dva puta na dan, jednom u ponoć", "dvokratni",
			[][]string{{"45457", "210"}, {"45457.5", "211"}, {"45458", "215"}, {"45458.5", "216"}},
			[]string{"2024-06-13 22:00=210", "2024-06-14 10:00=211", "2024-06-14 22:00=215", "2024-06-15 10:00=216"}},
	} {
		t.Run(s.opis, func(t *testing.T) {
			redci, preskoceno, err := pretvori(s.tijelo, UvozNiza{Velicina: "vodostaj", Vrsta: s.vrsta,
				Zona: "Europe/Zagreb", StupacVrijeme: 0, StupacVrijednost: 1})
			if err != nil || preskoceno != 0 {
				t.Fatalf("preskočeno %d, greška %v", preskoceno, err)
			}
			if got := redciKaoTekst(redci); !slices.Equal(got, s.zelim) {
				t.Errorf("pročitano %q, očekivano %q", got, s.zelim)
			}
		})
	}
}

// Redak koji se ne da pročitati i ponovljeni trenutak broje se kao preskočeni, a
// prazan redak ne. Nepoznata zona zaustavlja uvoz.
func TestPreskoceniRedciNiza(t *testing.T) {
	u := UvozNiza{Velicina: "vodostaj", StupacVrijeme: 0, StupacVrijednost: 1}
	redci, preskoceno, err := pretvori([][]string{
		{"2024-06-01 07:00", "101"}, {"2024-06-01 07:00", "102"}, {"", ""}, {}, {"nije vrijeme", "5"},
		{"2024-06-01 08:00", "nije broj"}, {"2024-06-01 09:00", "9999999"},
	}, u)
	if err != nil || preskoceno != 4 || !slices.Equal(redciKaoTekst(redci), []string{"2024-06-01 07:00=101"}) {
		t.Errorf("pročitano %q, preskočeno %d, greška %v", redciKaoTekst(redci), preskoceno, err)
	}
	u.Zona = "Nigdje/Nema"
	if _, _, err := pretvori(nil, u); err == nil || !strings.Contains(err.Error(), "Nigdje/Nema") {
		t.Errorf("nepoznata zona: %v", err)
	}
}

func TestOpisVrijednostiNiza(t *testing.T) {
	niz := func(dana, sati int) []arhiva.Redak {
		return append(slices.Repeat([]arhiva.Redak{{PoDanu: true}}, dana), slices.Repeat([]arhiva.Redak{{}}, sati)...)
	}
	for _, s := range []struct {
		dana, sati int
		zelim      string
	}{
		{0, 0, ""}, {3, 0, "dnevne vrijednosti"}, {0, 1, "satne vrijednosti"},
		{1200, 1, "1.200 dnevnih i 1 satna vrijednost"}, {1, 3, "1 dnevna i 3 satne vrijednosti"},
		{2, 11, "2 dnevne i 11 satnih vrijednosti"},
	} {
		if got := opisVrijednosti(niz(s.dana, s.sati)); got != s.zelim {
			t.Errorf("%d dana i %d sati: %q, očekivano %q", s.dana, s.sati, got, s.zelim)
		}
	}
}

// spojeno čita spojeni niz iz izgrađene arhive: korak, vrijeme i vrijednost
func spojeno(t *testing.T, baza string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	redci, err := db.Query(`SELECT korak, vrijeme, vrijednost FROM spoj ORDER BY korak, vrijeme`)
	if err != nil {
		t.Fatal(err)
	}
	defer redci.Close()
	var out []string
	for redci.Next() {
		var korak string
		var kad int64
		var v float64
		if err := redci.Scan(&korak, &kad, &v); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s %s=%g", korak, time.Unix(kad, 0).UTC().Format("2006-01-02 15:04"), v))
	}
	if err := redci.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Od datoteke do spojenog niza: dnevne vrijednosti ostaju na svom danu i kad je
// na dnu izvoza datum ispisa sa satom ili kad je među njima jedno izvanredno
// očitanje. Drugi uvoz iste datoteke ne udvostručuje dane.
func TestDnevniNizSaSatomNaDnuOstajeNaSvomDanu(t *testing.T) {
	const dani = "datum;vodostaj\n01.06.2013.;101\n02.06.2013.;102\n03.06.2013.;103\n"
	zelim := []string{"dnevni 2013-06-01 00:00=101", "dnevni 2013-06-02 00:00=102", "dnevni 2013-06-03 00:00=103"}
	for opis, sadrzaj := range map[string]string{
		"samo dani":                      dani,
		"datum ispisa na dnu":            dani + "25.12.2026. 14:35;\n",
		"izvanredno očitanje na dnu":     dani + "03.06.2013. 14:00;110\n",
		"izvanredno očitanje na početku": strings.Replace(dani, "01.06.", "31.05.2013. 14:00;99\n01.06.", 1),
	} {
		t.Run(opis, func(t *testing.T) {
			koren, baza := filepath.Join(t.TempDir(), "stablo"), filepath.Join(t.TempDir(), "a.db")
			p, tijelo, err := pogodi("izvoz.csv", []byte(sadrzaj))
			if err != nil {
				t.Fatal(err)
			}
			u := UvozNiza{Velicina: "vodostaj", Vrsta: "srednjak", Zona: "Europe/Zagreb",
				StupacVrijeme: p.StupacVrijeme, StupacVrijednost: p.StupacVrijednost}
			redci, _, err := pretvori(tijelo, u)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := arhiva.Dopuni(koren, "drava", "primjer", "his2000", u.Velicina, u.Vrsta, redci); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := arhiva.Izgradi(koren, baza, "primjer", io.Discard); err != nil {
				t.Fatal(err)
			}
			got := spojeno(t, baza)
			for _, dan := range zelim {
				if !slices.Contains(got, dan) {
					t.Errorf("spojeni niz nema %q: %q", dan, got)
				}
			}
		})
	}
}

// Pregled prije upisa kaže što je pročitano, a kad se promijeni vrsta, i što bi
// se tada pročitalo. Dok vrstu nitko ne odabere, nudi se ona koju niz pokazuje.
func TestPregledKazeDnevneIliSatneVrijednosti(t *testing.T) {
	o := novaOkolinaVrata(t)
	const mijesano = "datum;vodostaj_cm\n2026-03-01;120\n2026-03-02;125\n2026-03-02 14:00;131\n"
	id := o.posalji(t, o.pero, o.peroOvl, "satni.csv", mijesano)
	forma := url.Values{"id": {id}, "sliv": {"primjerica"}, "letva": {"primjerovo"}, "izvor": {"probni"}, "velicina": {"vodostaj"}}
	w := o.zovi(o.h.PonoviPregled, o.pero, o.peroOvl, "/administracija/uvoz-niza/pregled-opet", forma)
	for _, treba := range []string{"<strong>2 dnevne i 1 satna vrijednost</strong>", `<option value="dnevni" selected>`} {
		if !strings.Contains(w.Body.String(), treba) {
			t.Errorf("pregled nema %q", treba)
		}
	}

	id = o.posalji(t, o.pero, o.peroOvl, "satni.csv", "vrijeme;vodostaj_cm\n2026-03-01 07:00;120\n2026-03-01 08:00;125\n")
	forma.Set("id", id)
	w = o.zovi(o.h.PonoviPregled, o.pero, o.peroOvl, "/administracija/uvoz-niza/pregled-opet", forma)
	for _, treba := range []string{"<strong>satne vrijednosti</strong>", `<option value="satni" selected>`} {
		if !strings.Contains(w.Body.String(), treba) {
			t.Errorf("pregled satnog niza nema %q", treba)
		}
	}

	id = o.posalji(t, o.pero, o.peroOvl, "niz.csv", "vrijeme;vodostaj_cm\n46082;120\n46083;125\n")
	forma.Set("id", id)
	for vrsta, treba := range map[string]string{"srednjak": "dnevne vrijednosti", "satni": "satne vrijednosti"} {
		forma.Set("vrsta", vrsta)
		w := o.zovi(o.h.Zatecen, o.pero, o.peroOvl, "/administracija/uvoz-niza/zatecen", forma)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<strong>"+treba+"</strong>") {
			t.Errorf("vrsta %s: %d %q", vrsta, w.Code, w.Body.String())
		}
	}
}
