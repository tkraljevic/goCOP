package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Nacrt čiji je vodostaj dao uređaj koji je operater poslije označio kao
// pokvaren: stranica to kaže svakome tko nacrt otvori, ovjera bez kvačice ne
// prolazi, a vodostaj može zamijeniti samo osoba koja je nacrt sastavila.
// Ostalima piše tko je to i, ako smiju, da mogu sastaviti nov nacrt. Letva, osobe i brojevi su izmišljeni.

// okolinaKvaraNacrta je nacrt dežurnog operatera s vodostajem uređaja od
// prije sat vremena i oznakama kvara koje test mijenja.
type okolinaKvaraNacrta struct {
	*okolinaSastavljaca
	mux    *http.ServeMux
	oznake []models.KvarUredjaja
	greska error
	kad    time.Time
	id     string
}

func novaOkolinaKvaraNacrta(t *testing.T) *okolinaKvaraNacrta {
	t.Helper()
	o := &okolinaKvaraNacrta{okolinaSastavljaca: novaOkolinaSastavljaca(t), mux: http.NewServeMux(),
		kad: time.Now().Truncate(time.Minute).Add(-time.Hour)}
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(nil, func(context.Context, string) ([]models.KvarUredjaja, error) { return o.oznake, o.greska }, nil))
	h := NewAktiHandler(func() *service.AktService { return o.akti }, o.users, o.stations,
		o.tmpl("akti.html"), o.tmpl("akt_form.html"), o.tmpl("akt.html"), o.tmpl("primatelji.html"))
	h.SetOcitanja(o.readings)
	o.mux.HandleFunc("GET /akti/{id}", h.ShowAkt)
	o.mux.HandleFunc("POST /akti/{id}/ovjeri", h.HandleOvjeri)
	o.mux.HandleFunc("POST /akti/{id}/tekst", h.HandleTekst)
	o.mux.HandleFunc("POST /akti/{id}/vodostaj", h.HandleVodostaj)

	uprava := ovlastiOsobe(o.osobe["uprava"])
	for kad, x := range map[time.Time]struct {
		cm    int
		izvor string
	}{o.kad: {420, models.ReadingSourceAutomatic}, o.kad.Add(-2 * time.Hour): {318, models.ReadingSourceManual}} {
		cm := x.cm
		if err := o.readings.Create(context.Background(), uprava, &models.Reading{StationID: o.letva.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &cm, Source: x.izvor}); err != nil {
			t.Fatal(err)
		}
	}
	dez := o.osobe["dežurni"]
	a, err := o.akti.Pripremi(context.Background(), ovlastiOsobe(dez), dez, service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktUspostava,
		Stupanj: models.PhasePrep, Vrijedi: o.kad})
	if err == nil {
		err = o.akti.Spremi(context.Background(), ovlastiOsobe(dez), a)
	}
	if err != nil || a.VodostajCm == nil || *a.VodostajCm != 420 {
		t.Fatalf("nacrt s vodostajem uređaja: %+v %v", a, err)
	}
	o.id = a.ID
	return o
}

func (o *okolinaKvaraNacrta) oznaci() {
	o.oznake = []models.KvarUredjaja{{Letva: o.letva.Code, Od: o.kad.Add(-10 * time.Minute)}}
}

func (o *okolinaKvaraNacrta) stranica(tko string) string {
	return o.zovi(o.mux, tko, http.MethodGet, "/akti/"+o.id, nil).Body.String()
}

// posalji šalje obrazac stranice akta i vraća adresu s porukom.
func (o *okolinaKvaraNacrta) posalji(tko, radnja string, f url.Values) string {
	return mustUnescape(o.zovi(o.mux, tko, http.MethodPost, "/akti/"+o.id+"/"+radnja, f).Header().Get("Location"))
}

const pitanjeKvaraNacrta = "Vodostaj 420 cm u aktu dao je mjerni uređaj letve Primjerovo, a on je za to vrijeme označen kao pokvaren."

func TestNacrtSVodostajemUredjajaUKvaru(t *testing.T) {
	o := novaOkolinaKvaraNacrta(t)
	if s := o.stranica("rukovoditelj"); strings.Contains(s, "potvrda_kvar") || strings.Contains(s, "Zamijeni vodostaj") {
		t.Error("nacrt bez oznake kvara pita za vodostaj")
	}
	// stranica je otvorena prije oznake: ovjera s nje ne prolazi
	str := o.stranica("rukovoditelj")
	otisak := otisakSaStranice(t, str)
	o.oznaci()
	f := url.Values{"otisak": {otisak}, "otisak_nacrta": {otisakNacrtaSaStranice(t, str)}, "potvrda_primatelja": {"1"}}
	if l := o.posalji("rukovoditelj", "ovjeri", f); !strings.Contains(l, "error=") || !strings.Contains(l, pitanjeKvaraNacrta) {
		t.Errorf("ovjera sa stranice otvorene prije oznake: %s", l)
	}

	for tko, z := range map[string]struct{ mijenja, ovjerava, sastavlja, brise bool }{
		"dežurni": {mijenja: true}, "zamjenik": {sastavlja: true}, "rukovoditelj": {ovjerava: true, sastavlja: true, brise: true}, "uprava": {ovjerava: true},
	} {
		s := o.stranica(tko)
		if !strings.Contains(s, "<strong>"+pitanjeKvaraNacrta+"</strong>") {
			t.Errorf("%s: stranica ne kaže da je uređaj u kvaru", tko)
		}
		for tekst, ocekivano := range map[string]bool{
			`id="vodostaj"`: z.mijenja, `href="#vodostaj"`: z.mijenja, "318 cm": z.mijenja,
			"samo osoba koja je sastavila nacrt: Iva Ivić. Zatraži ispravak od nje.": !z.mijenja,
			"sastaviti nov nacrt</a>":                      z.sastavlja,
			"sastaviti nov nacrt</a> i obrisati ovaj.":     z.brise,
			"/akti/novi?station=" + o.letva.ID.String():    z.sastavlja,
			"Ako ovjeriš s ovim vodostajem, to se bilježi": z.ovjerava,
		} {
			if strings.Contains(s, tekst) != ocekivano {
				t.Errorf("%s: %q, očekivano %v", tko, tekst, ocekivano)
			}
		}
		if n := strings.Count(s, `name="potvrda_kvar"`); n != map[bool]int{true: 2}[z.ovjerava] {
			t.Errorf("%s: kvačica uz ovjeru u goCOP-u i uz sken, a ima ih %d", tko, n)
		}
		if strings.Contains(s, "420 cm · ") {
			t.Errorf("%s: vrijednost u kvaru nudi se za zamjenu", tko)
		}
	}

	f.Set("potvrda_kvar", "1")
	if l := o.posalji("rukovoditelj", "ovjeri", f); !strings.Contains(l, "success=") {
		t.Fatalf("ovjera uz potvrdu: %s", l)
	}
	if s := o.stranica("rukovoditelj"); !strings.Contains(s, pitanjeKvaraNacrta+" Svejedno ovjereno. (Ana Anić") || strings.Contains(s, "potvrda_kvar") {
		t.Error("ovjeren akt mora nositi potvrdu, bez pitanja")
	}
}

func TestZamjenaVodostajaSaStraniceNacrta(t *testing.T) {
	o := novaOkolinaKvaraNacrta(t)
	o.oznaci()
	kad := o.kad.Add(30 * time.Minute)
	rucno := url.Values{"vodostaj_rucno": {"325"}, "vodostaj_kad": {kad.In(models.Zagreb).Format("2006-01-02T15:04")}}
	for naziv, x := range map[string]struct {
		tko    string
		f      url.Values
		poruka string
	}{
		"bez prava":    {"zamjenik", rucno, service.ErrUnauthorized.Error()},
		"tko ovjerava": {"rukovoditelj", rucno, service.ErrUnauthorized.Error()},
		"uprava":       {"uprava", rucno, service.ErrUnauthorized.Error()},
		"bez izbora":   {"dežurni", url.Values{}, "odaberi očitanje ili upiši vodostaj"},
		"nije broj":    {"dežurni", url.Values{"vodostaj_rucno": {"visoko"}}, "nije cijeli broj"},
		"bez vremena":  {"dežurni", url.Values{"vodostaj_rucno": {"325"}}, "upiši i vrijeme"},
		"kojeg nema":   {"dežurni", url.Values{"ocitanje_id": {"nema-ga"}}, "nije među očitanjima"},
		"nema ga akta": {"dežurni", rucno, ""},
	} {
		if x.poruka == "" {
			if w := o.zovi(o.mux, x.tko, http.MethodPost, "/akti/nema-ga/vodostaj", x.f); w.Code != http.StatusNotFound {
				t.Errorf("%s: %d", naziv, w.Code)
			}
			continue
		}
		if l := o.posalji(x.tko, "vodostaj", x.f); !strings.Contains(l, x.poruka) || !strings.HasSuffix(l, "#vodostaj") {
			t.Errorf("%s: %s", naziv, l)
		}
	}
	// uvod koji je autor napisao po svom slaže se iznova, i to piše u poruci
	if l := o.posalji("dežurni", "tekst", url.Values{"uvod": {"Uvod bez vodostaja."}, "zavrsno": {"Završna rečenica."}}); !strings.Contains(l, "success=") {
		t.Fatal(l)
	}
	l := o.posalji("dežurni", "vodostaj", rucno)
	for _, x := range []string{"Vodostaj u nacrtu je zamijenjen.", "Vodostaj 325 cm upisan je i u Očitanja letve.", "Uvod je bio ručno ispravljen, pa je složen iznova.", "odgovara li stadij"} {
		if !strings.Contains(l, x) {
			t.Errorf("poruka poslije zamjene nema %q: %s", x, l)
		}
	}
	s := o.stranica("rukovoditelj")
	if strings.Contains(s, "potvrda_kvar") || strings.Contains(s, "420 cm") || !strings.Contains(s, "vodostaj od 325 cm") {
		t.Error("nacrt poslije zamjene")
	}
	if l := o.posalji("rukovoditelj", "ovjeri", url.Values{"otisak": {otisakSaStranice(t, s)}, "otisak_nacrta": {otisakNacrtaSaStranice(t, s)}, "potvrda_primatelja": {"1"}}); !strings.Contains(l, "success=") {
		t.Errorf("ovjera poslije zamjene: %s", l)
	}
}

// Kad se oznake ne daju pročitati, stranica to kaže i nudi iste izlaze:
// potvrdu onomu tko ovjerava, a zamjenu autoru. Kad se ni očitanja ne daju
// pročitati, ostaje ručni upis.
func TestNacrtKadSeKvarNeDaProvjeriti(t *testing.T) {
	o := novaOkolinaKvaraNacrta(t)
	o.greska = errors.New("baza je zauzeta")
	for tko, izlaz := range map[string]string{"rukovoditelj": `name="potvrda_kvar"`, "dežurni": `id="vodostaj"`} {
		if s := o.stranica(tko); !strings.Contains(s, "Ne može se provjeriti je li mjerni uređaj") || !strings.Contains(s, izlaz) {
			t.Errorf("%s: stranica ne kaže da se kvar ne da provjeriti ili nema izlaza", tko)
		}
	}
	if _, err := o.baza.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if s := o.stranica("dežurni"); !strings.Contains(s, "Drugih očitanja nema ili se ne daju pročitati. Upiši vodostaj.") || !strings.Contains(s, `name="vodostaj_rucno"`) {
		t.Error("bez očitanja mora ostati ručni upis")
	}
}
