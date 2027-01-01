package web

import (
	"crypto/ed25519"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// ishodSpremanja je poruka spremanja lista: s adrese na koju spremljen list
// vodi ili s vraćenog obrasca
func ishodSpremanja(w *httptest.ResponseRecorder) string {
	if kamo := w.Header().Get("Location"); kamo != "" {
		return mustUnescape(kamo)
	}
	_, poruka, _ := strings.Cut(w.Body.String(), `<div class="alert alert-danger">`)
	poruka, _, _ = strings.Cut(poruka, "</div>")
	return html.UnescapeString(poruka)
}

var poljaLista = regexp.MustCompile(`(?s)<(?:input|textarea)[^>]* name="([^"]+)"([^>]*)>(?:([^<]*)</textarea>)?`)

// obrazacLista čita polja obrasca lista onako kako bi ih preglednik poslao
func obrazacLista(stranica string) url.Values {
	_, obrazac, _ := strings.Cut(stranica, `action="/vodocuvar/spremi"`)
	obrazac, _, _ = strings.Cut(obrazac, "</form>")
	out := url.Values{}
	for _, m := range poljaLista.FindAllStringSubmatch(obrazac, -1) {
		if strings.Contains(m[0], `type="radio"`) && !strings.Contains(m[2], "checked") {
			continue
		}
		v := m[3]
		if _, x, ima := strings.Cut(m[0], ` value="`); ima {
			v, _, _ = strings.Cut(x, `"`)
		}
		out.Set(m[1], html.UnescapeString(v))
	}
	return out
}

// upisanList je obrazac sa svime što vodočuvar na njemu upisuje
func upisanList(dan time.Time, zadatak string) url.Values {
	return url.Values{"datum": {dan.Format("2006-01-02")}, "od": {"07:15"}, "do": {"16:45"}, "prilike": {"magla <do podneva>"}, "naredbe": {"pregledati ustavu"},
		"opis": {"- obilazak nasipa\n- košnja \"krune\""}, "zapazanja": {"tragovi vozila"}, "zadatak_status_" + zadatak: {models.ZadatakObavljen},
		"zadatak_obavljeno_" + zadatak: {"brava zamijenjena"}}
}

func provjeriVraceno(t *testing.T, w *httptest.ResponseRecorder, poslano url.Values, poruka string) {
	t.Helper()
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("odgovor %d %s, želim vraćen obrazac", w.Code, mustUnescape(w.Header().Get("Location")))
	}
	if got := ishodSpremanja(w); got != poruka {
		t.Errorf("poruka:\n%s\nželim:\n%s", got, poruka)
	}
	vraceno := obrazacLista(w.Body.String())
	for polje := range poslano {
		if polje == "radnja" || polje == "lozinka" {
			continue
		}
		if vraceno.Get(polje) != poslano.Get(polje) {
			t.Errorf("polje %s: vraćeno %q, upisano %q", polje, vraceno.Get(polje), poslano.Get(polje))
		}
	}
	if l := poslano.Get("lozinka"); vraceno.Get("lozinka") != "" || l != "" && strings.Contains(w.Body.String(), l) {
		t.Error("vraćena je lozinka")
	}
}

func (o *okolinaDnevnika) zadatakPeri(t *testing.T, dan time.Time) string {
	t.Helper()
	z := &models.Zadatak{ID: uuid.NewString(), UserID: o.vodocuvar.ID.String(), Sektor: "P", AreaID: 1, Tekst: "Zamijeni bravu na rampi", ZadaoID: o.rukovodi.ID.String(),
		Zadao: "Ana Anić", ZadanoAt: dan.Add(6 * time.Hour), Status: models.ZadatakOtvoren}
	if err := o.repo.SaveZadatak(t.Context(), z); err != nil {
		t.Fatal(err)
	}
	return z.ID
}

// List otvoren prije ponoći, spremljen poslije nje s greškom: obrazac se vrati
// s upisanim i istom oznakom otvaranja, pa ispravljen ode na svoj dan. Isto
// vrijedi za Staru godinu i za svaki drugi dan.
func TestGreskaSpremanjaPoslijePonociVracaUpisano(t *testing.T) {
	for _, dan := range []time.Time{silvestrovo24, time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)} {
		t.Run(dan.Format("2006-01-02"), func(t *testing.T) {
			o := novaOkolinaDnevnika(t)
			o.vod.SetSat(func() time.Time { return dan.Add(24*time.Hour + 20*time.Minute) })
			forma := upisanList(dan, o.zadatakPeri(t, dan))
			forma.Set("otvoreno", o.vodH.otvaranje.oznaka(o.vodocuvar.ID.String(), dan, dan.Add(23*time.Hour+50*time.Minute)))
			forma.Set("od", "")
			w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)
			provjeriVraceno(t, w, forma, "List nije spremljen: radno vrijeme upiši kao sate i minute, npr. 08:00. Upisano je ostalo na stranici.")

			ispravljeno := obrazacLista(w.Body.String())
			ispravljeno.Set("od", "07:15")
			ispravljeno.Set("radnja", "predaj")
			if s := ishodSpremanja(o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", ispravljeno)); !strings.Contains(s, "je potpisan i predan") {
				t.Fatalf("ispravljen obrazac: %s", s)
			}
			l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan)
			if err != nil || l == nil || !l.Predan() || l.Opis != forma.Get("opis") || l.Zadaci[0].Obavljeno != "brava zamijenjena" {
				t.Fatalf("predan list: %+v %v", l, err)
			}
		})
	}
}

// Svaka druga greška spremanja vraća upisano, i kad se list za taj dan ne
// može spremiti
func TestGreskaSpremanjaVracaUpisano(t *testing.T) {
	dan := time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)
	const naStranici = " Upisano je ostalo na stranici."
	for ime, c := range map[string]struct {
		dan      time.Time
		sada     time.Time
		pripremi func(o *okolinaDnevnika, forma url.Values)
		poruka   string
		ima      []string
		nema     []string
	}{
		"predaja bez opisa ostaje kao nacrt": {dan, dan.Add(16 * time.Hour), func(o *okolinaDnevnika, forma url.Values) { forma.Set("opis", "") },
			"List nije predan: prije predaje upiši opis radnih aktivnosti; upisano je spremljeno kao nacrt.", []string{gumbSpremi, gumbPredaj, gumbObrisi}, nil},
		"nepoznato stanje zadatka": {dan, dan.Add(16 * time.Hour), func(o *okolinaDnevnika, forma url.Values) {
			for k := range forma {
				if strings.HasPrefix(k, "zadatak_obavljeno_") {
					forma.Set(k, "")
				}
			}
		}, "List nije spremljen: uz zadatak „Zamijeni bravu na rampi” upiši što je napravljeno ili zašto nije." + naStranici, []string{gumbSpremi, gumbPredaj}, []string{gumbObrisi}},
		"dan je prošao": {dan, dan.Add(40 * time.Hour), func(*okolinaDnevnika, url.Values) {},
			"List nije spremljen: za 11.06.2025. nema dnevnog lista, a list za dan koji je prošao više se ne otvara: dnevni list otvara se na svoj dan." + naStranici, []string{gumbSpremi}, nil},
		"zaključena knjiga": {silvestrovo24, poslijeRoka, func(o *okolinaDnevnika, forma url.Values) { o.nacrtLista(t, silvestrovo24) },
			"List nije spremljen: knjiga za 2024. zaključena je nakon 15. siječnja 2025. i u nju se više ne upisuje." + naStranici, []string{prosaoRok, `value="spremi" disabled`}, []string{gumbSpremi, gumbPredaj}},
		"predan u drugoj kartici": {silvestrovo24, uRoku, func(o *okolinaDnevnika, forma url.Values) {
			l, kad := o.nacrtLista(t, silvestrovo24), uRoku
			l.PredanoAt = &kad
			if err := o.repo.Save(t.Context(), l); err != nil {
				t.Fatal(err)
			}
		}, "List nije spremljen: list od 31.12.2024. je predan i više se ne mijenja." + naStranici, []string{">Otvori spremljeni list</a>"}, []string{gumbSpremi, gumbPredaj, gumbObrisi, rokNaListu}},
	} {
		t.Run(ime, func(t *testing.T) {
			o := novaOkolinaDnevnika(t)
			o.vod.SetSat(func() time.Time { return c.sada })
			forma := upisanList(c.dan, o.zadatakPeri(t, c.dan))
			forma.Set("radnja", "predaj")
			c.pripremi(o, forma)
			w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)
			provjeriVraceno(t, w, forma, c.poruka)
			ocekuj(t, ime, w.Body.String(), c.ima, c.nema)
		})
	}
}

// Kriva lozinka: vrati se sve osim lozinke, a list nije ni spremljen
func TestKrivaLozinkaVracaUpisano(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	dan := time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)
	o.vod.SetSat(func() time.Time { return dan.Add(16 * time.Hour) })
	_, kljucCvora, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	potpisi := service.NewPotpisService(repository.NewPotpisRepository(o.baza, o.rec), o.users, "cop-primjer", kljucCvora, nil)
	if err := potpisi.Pokreni(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := potpisi.Novi(t.Context(), o.vodocuvar, "probnalozinka"); err != nil {
		t.Fatal(err)
	}
	o.vodH.SetPotpis(func() *service.PotpisService { return potpisi })
	ponovnaLozinka = newLoginLimiter()
	t.Cleanup(func() { ponovnaLozinka = newLoginLimiter() })
	forma := upisanList(dan, o.zadatakPeri(t, dan))
	forma.Set("radnja", "predaj")
	forma.Set("lozinka", "krivalozinka7")
	w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)
	provjeriVraceno(t, w, forma, "List nije spremljen: lozinka ne otključava tvoj potpisni ključ; ako ti je administrator poništio lozinku, napravi novi ključ u profilu. Upisano je ostalo na stranici.")
	ocekuj(t, "obrazac", w.Body.String(), []string{`id="lozinka" name="lozinka"`, `name="otvoreno"`}, []string{gumbObrisi})
	if l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan); err != nil || l != nil {
		t.Errorf("list je upisan: %+v %v", l, err)
	}
}

// Predaja poslana dvaput, npr. osvježavanjem stranice, otvara predani list s
// porukom da je već predan i ništa ne mijenja. Kad je na obrascu nešto drugo,
// ili kad se list samo sprema, vodočuvar i dalje dobiva upozorenje i upisano.
func TestPonovljenaPredaja(t *testing.T) {
	dan := time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)
	o := novaOkolinaDnevnika(t)
	o.vod.SetSat(func() time.Time { return dan.Add(16 * time.Hour) })
	zadatak := o.zadatakPeri(t, dan)
	forma := upisanList(dan, zadatak)
	forma.Set("radnja", "predaj")
	forma.Set("od", "7:15")
	forma.Set("opis", forma.Get("opis")+"\n")
	posalji := func(f url.Values) *httptest.ResponseRecorder {
		return o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", f)
	}
	if s := ishodSpremanja(posalji(forma)); !strings.Contains(s, "je potpisan i predan") {
		t.Fatalf("predaja: %s", s)
	}
	predan, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan)
	if err != nil || predan == nil {
		t.Fatalf("predan list: %v", err)
	}
	if w := posalji(forma); w.Code != http.StatusSeeOther || ishodSpremanja(w) != "/vodocuvar/"+predan.ID+"?success=List 1 je već predan." {
		t.Errorf("ponovljena predaja: %d %s", w.Code, ishodSpremanja(w))
	}
	const upozorenje = "List nije spremljen: list od 11.06.2025. je predan i više se ne mijenja. Upisano je ostalo na stranici."
	for polje, v := range map[string]string{"opis": "dopunjen opis", "od": "08:00", "do": "", "zapazanja": "", "radnja": "spremi",
		"zadatak_status_" + zadatak: models.ZadatakOdbacen, "zadatak_obavljeno_" + zadatak: "brava popravljena", "zadatak_status_drugi": models.ZadatakOtvoren} {
		drukcija := url.Values{}
		for k := range forma {
			drukcija.Set(k, forma.Get(k))
		}
		drukcija.Set(polje, v)
		if w := posalji(drukcija); w.Code != http.StatusUnprocessableEntity || ishodSpremanja(w) != upozorenje {
			t.Errorf("drukčije polje %s: %d %s", polje, w.Code, ishodSpremanja(w))
		}
	}
	poslije, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan)
	if err != nil || !poslije.UpdatedAt.Equal(predan.UpdatedAt) || poslije.Opis != predan.Opis {
		t.Errorf("predani list je promijenjen: %+v %v", poslije, err)
	}
}

// Na dan prijelaza iz starog programa vodočuvar na „Današnji list” vidi da je
// list za taj dan prenesen iz starog programa, pa se ovdje ne mijenja, i kome
// se javiti. Ako pošalje ranije otvoreni obrazac, upisano ostaje na stranici
// uz istu poruku, a preneseni list ostaje netaknut.
func TestPreneseniListDanISpremanje(t *testing.T) {
	dan := time.Date(2025, 6, 12, 0, 0, 0, 0, models.Zagreb)
	o := novaOkolinaDnevnika(t)
	o.vod.SetSat(func() time.Time { return dan.Add(10 * time.Hour) })
	prenesen := &models.VodocuvarskiList{UserID: o.vodocuvar.ID.String(), Ime: o.vodocuvar.FullName, Sektor: "P", AreaID: 1,
		Datum: dan, Opis: "obilazak iz starog programa", Rekonstrukcija: true, Izvor: "probni-zapis-2"}
	if err := o.repo.Save(t.Context(), prenesen); err != nil {
		t.Fatal(err)
	}

	wDan := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar/dan?datum="+dan.Format("2006-01-02"), nil)
	if wDan.Code != http.StatusOK {
		t.Fatalf("otvaranje dana: status %d", wDan.Code)
	}
	stranica := strings.Join(strings.Fields(wDan.Body.String()), " ")
	const porukaStranice = "Ovjereno prijenosom, bez potpisa vodočuvara. List za ovaj dan prenesen je iz starog programa, pa se ovdje ne mijenja. Ako taj dan trebaš voditi u goCOP-u, javi se rukovoditelju ili administratoru."
	if !strings.Contains(stranica, porukaStranice) {
		t.Errorf("na stranici dana nema poruke %q", porukaStranice)
	}
	if strings.Contains(stranica, `action="/vodocuvar/spremi"`) {
		t.Error("preneseni list nudi obrazac za spremanje")
	}

	zadatak := o.zadatakPeri(t, dan)
	forma := upisanList(dan, zadatak)
	forma.Set("radnja", "spremi")
	const porukaSpremanja = "List nije spremljen: list za 12.06.2025. prenesen je iz starog programa, pa se ovdje ne mijenja. Ako taj dan trebaš voditi u goCOP-u, javi se rukovoditelju ili administratoru. Upisano je ostalo na stranici."
	w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)
	provjeriVraceno(t, w, forma, porukaSpremanja)
	poslije, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan)
	if err != nil || poslije == nil || !poslije.Rekonstrukcija || poslije.Opis != "obilazak iz starog programa" || poslije.Predan() {
		t.Errorf("preneseni list je promijenjen: %+v %v", poslije, err)
	}
}
