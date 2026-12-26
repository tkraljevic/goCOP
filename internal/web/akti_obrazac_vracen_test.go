package web

import (
	"html"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kad se nacrt ne može sastaviti, obrazac se vrati sa svime što je u njemu
// bilo upisano, bez obzira na to što je nacrt zaustavilo
func TestObrazacAktaVratiCijeliUnosNakonGreske(t *testing.T) {
	o := novaOkolinaObrasca(t)
	u := o.ovjeri(o.polja("USPOSTAVA", 10, "P.1.1", "P.1.2"))
	za9dana := time.Now().AddDate(0, 0, 9).In(models.Zagreb).Format("2006-01-02T15:04")

	unos := o.polja("PREKID", 2, "P.1.2", "P.1.3")
	unos.Set("dionice", "1")
	unos.Set("dijelovi", "1")
	unos["dio"] = []string{"P.1.3/3"}
	unos.Set("prekida_akt_id", u.ID)
	unos.Set("tendencija", models.TendencijaOpadanje)
	unos.Set("napomena", "Voda se povukla u korito")
	unos.Set("vodostaj_rucno", "305")
	unos.Set("vodostaj_kad", unos.Get("vrijedi"))
	unos.Set("led", "1")
	unos.Set("otvoren", "radnja=PREKID&station="+o.letva.ID.String())

	for ime, z := range map[string]struct {
		polje, vrijednost, poruka, oznaceno string
	}{
		"vodostaj nije cijeli broj":     {"vodostaj_rucno", "305,5", "nije cijeli broj centimetara", ""},
		"vodostaj bez vremena":          {"vodostaj_kad", "", "upiši i vrijeme očitanja", ""},
		"vrijedi predaleko":             {"vrijedi", za9dana, "više od 7 dana unaprijed", ""},
		"dionica na kojoj akt ne traje": {"dionica", "P.1.3", "odabrani akt", "P.1.3 P.1.3/3"},
		"dionica bez označenog dijela":  {"dio", "", "označi barem jedan dio", "P.1.2 P.1.3"},
		"nijedna dionica":               {"dionica", "", "označi barem jednu dionicu", "P.1.3/3"},
	} {
		f := maps.Clone(unos)
		f.Set(z.polje, z.vrijednost)
		if z.vrijednost == "" {
			f.Del(z.polje)
		}
		l := o.posalji(f).Header().Get("Location")
		if !strings.HasPrefix(l, "/akti/novi?") || !strings.Contains(mustUnescape(l), z.poruka) {
			t.Errorf("%s: %s", ime, mustUnescape(l))
			continue
		}
		s := o.otvori(l)
		if z.oznaceno == "" {
			z.oznaceno = "P.1.2 P.1.3 P.1.3/3"
		}
		if ima := oznaceno(s); ima != z.oznaceno {
			t.Errorf("%s: označeno %q, želim %q", ime, ima, z.oznaceno)
		}
		for _, d := range []string{`name="radnja" value="PREKID" checked`, `value="` + u.ID + `" data-podrucje="1" selected>`, `value="` + models.TendencijaOpadanje + `" selected>`,
			">Voda se povukla u korito</textarea>", `name="vodostaj_rucno" class="form-control" value="` + f.Get("vodostaj_rucno") + `"`,
			`name="vodostaj_kad" class="form-control" value="` + f.Get("vodostaj_kad") + `"`, `name="vrijedi" class="form-control" value="` + f.Get("vrijedi") + `"`,
			`name="led" value="1" checked`, `data-prazan="/akti/novi?radnja=PREKID&amp;station=` + o.letva.ID.String() + `"`} {
			if !strings.Contains(s, d) {
				t.Errorf("%s: vraćeni obrazac nema %q", ime, d)
			}
		}
		if strings.Contains(s, `type="checkbox" name="potvrda_vrijedi"`) {
			t.Errorf("%s: obrazac traži potvrdu vremena koju nacrt nije tražio", ime)
		}
	}
	if l := o.zovi(o.mux, "rukovoditelj", http.MethodPost, "/akti/novi?a=%zz", unos).Header().Get("Location"); !strings.Contains(mustUnescape(l), "Neispravan zahtjev") {
		t.Errorf("zahtjev koji se ne da pročitati: %s", l)
	}
	if s := o.otvori("/akti/novi?station=" + o.letva.ID.String()); !strings.Contains(s, `id="akt-obrazac" data-zadrzi-upisano data-novi-zapis>`) || !strings.Contains(s, `<input type="hidden" name="dionice" value="1">`) {
		t.Error("obrazac ne pamti upisano za slučaj da prijava istekne ili ne kaže da nudi dionice")
	}
}

var poljeOtvoren = regexp.MustCompile(`name="otvoren" value="([^"]*)"`)

// otvoren je skriveno polje po kojem preglednik razlikuje obrasce iste letve
func (o *okolinaObrasca) otvoren(stranica string) string {
	o.t.Helper()
	m := poljeOtvoren.FindStringSubmatch(stranica)
	if m == nil {
		o.t.Fatal("obrazac nema polje otvoren")
	}
	return html.UnescapeString(m[1])
}

// Upisano u obrazac za jedan akt ne smije se vratiti u obrazac za drugi akt
// iste letve, pa svaki nosi ono čime je otvoren. To zadrži i poslije greške, a
// „Odbaci upisano” ponovno otvori isti obrazac, s istim dionicama.
func TestObrazacAktaPamtiCimeJeOtvoren(t *testing.T) {
	o := novaOkolinaObrasca(t)
	u1 := o.ovjeri(o.polja("USPOSTAVA", 10, "P.1.1"))
	u2 := o.ovjeri(o.polja("USPOSTAVA", 9, "P.1.2"))
	letva := "/akti/novi?station=" + o.letva.ID.String()
	umjesto := o.ponisti(o.ovjeri(o.polja("PREKID", 8, "P.1.2")))
	vidjeno := map[string]string{}
	for ime, x := range map[string]struct{ adresa, oznaceno string }{
		"uspostava":     {letva, "P.1.1 P.1.2 P.1.3 P.1.3/1 P.1.3/2"},
		"od leda":       {letva + "&led=1", "P.1.1 P.1.2 P.1.3 P.1.3/1 P.1.3/2"},
		"prekid prvog":  {letva + "&radnja=PREKID&stupanj=PRIPREMNO&podrucje=1&prekida_akt_id=" + u1.ID, "P.1.1 P.1.3/1 P.1.3/2"},
		"prekid drugog": {letva + "&radnja=PREKID&stupanj=PRIPREMNO&podrucje=1&prekida_akt_id=" + u2.ID, "P.1.2 P.1.3/1 P.1.3/2"},
		"novi umjesto":  {umjesto, "P.1.2 P.1.3/1 P.1.3/2"},
	} {
		s := o.otvori(x.adresa)
		otvoren := o.otvoren(s)
		if drugi := vidjeno[otvoren]; drugi != "" {
			t.Errorf("%s i %s ne razlikuju se: %s", ime, drugi, otvoren)
		}
		vidjeno[otvoren] = ime
		if ima := oznaceno(s); ima != x.oznaceno {
			t.Errorf("%s: označeno %q, želim %q", ime, ima, x.oznaceno)
		}

		f := o.polja("PREKID", 2, "P.1.3")
		f.Set("otvoren", otvoren)
		f.Set("vodostaj_rucno", "305,5")
		vraceno := o.otvori(o.posalji(f).Header().Get("Location"))
		if ima := o.otvoren(vraceno); ima != otvoren {
			t.Errorf("%s: poslije greške %q, a otvoren je s %q", ime, ima, otvoren)
		}
		m := regexp.MustCompile(`data-prazan="([^"]+)"`).FindStringSubmatch(vraceno)
		if m == nil {
			t.Fatalf("%s: vraćen obrazac nema adresu praznog", ime)
		}
		if prazan := o.otvori(html.UnescapeString(m[1])); oznaceno(prazan) != x.oznaceno || o.otvoren(prazan) != otvoren {
			t.Errorf("%s: poslije „Odbaci upisano” označeno je %q", ime, oznaceno(prazan))
		}
	}
	// ono što je osoba sama upisala ne kaže za što je obrazac otvoren
	if ima := o.otvoren(o.otvori(letva + "&napomena=Voda+raste&prognoza=600+cm&error=x")); ima != "station="+o.letva.ID.String() {
		t.Errorf("otvoren: %q", ima)
	}
}

// „Prekini” uz akt koji više ne traje kaže zašto i ne označi nijednu dionicu
func TestPrekiniAktKojiViseNeTraje(t *testing.T) {
	o := novaOkolinaObrasca(t)
	prekini := func(id string) string {
		return o.otvori("/akti/novi?station=" + o.letva.ID.String() + "&radnja=PREKID&stupanj=PRIPREMNO&podrucje=1&prekida_akt_id=" + id)
	}
	ocekuj := func(ime, stranica, zeli, poruka string) {
		t.Helper()
		if ima := oznaceno(stranica); ima != zeli+"P.1.3/1 P.1.3/2" {
			t.Errorf("%s: označeno %q", ime, ima)
		}
		if poruka != "" && !strings.Contains(stranica, poruka+", pa nijedna dionica nije označena. Ako prekidaš drugi akt, označi njegove dionice.") {
			t.Errorf("%s: nema poruke %q", ime, poruka)
		}
	}
	u := o.ovjeri(o.polja("USPOSTAVA", 10, "P.1.1", "P.1.2"))
	p1 := o.ovjeri(o.polja("PREKID", 9, "P.1.1"))
	ocekuj("dio još traje", prekini(u.ID), "P.1.2 ", "")
	p2 := o.ovjeri(o.polja("PREKID", 8, "P.1.2"))
	ocekuj("prekinut dvama aktima", prekini(u.ID), "", "Akt "+u.Oznaka()+" već je prekinut aktima "+p1.Oznaka()+" i "+p2.Oznaka())

	novi := o.ponisti(p2)
	p3 := o.ovjeri(o.polja("PREKID", 7, "P.1.2"))
	ocekuj("umjesto poništenog prekida akta koji je drugi prekid već prekinuo", o.otvori(novi), "", "Akt "+u.Oznaka()+" već je prekinut aktima "+p1.Oznaka()+" i "+p3.Oznaka())

	u2 := o.ovjeri(o.polja("USPOSTAVA", 6, "P.1.2"))
	ocekuj("stari akt, a na dionici traje novi", prekini(u.ID), "", "Akt "+u.Oznaka()+" već je prekinut aktima "+p1.Oznaka()+" i "+p3.Oznaka())
	o.ponisti(u2)
	ocekuj("poništen akt", prekini(u2.ID), "", "Akt "+u2.Oznaka()+" je poništen")
	ocekuj("nepoznat akt", prekini("nema-ga"), "", "Odabrani akt nije među ovjerenim aktima")
}
