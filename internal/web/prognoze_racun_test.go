package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Letve, vodotoci i osobe u ovim testovima su izmišljeni.

// probniUrednik pamti što mu je stranica predala.
type probniUrednik struct {
	izdaje     bool
	spremljeni []prognoza.NacrtLetve
	obrisani   []string
	greska     error
	// pripremljeni prima letvu čiju je pripremu posao pokrenuo
	pripremljeni chan string
	primijenjeni []string
	uklonjeni    []string
	vraceni      []string
}

func (u *probniUrednik) Izdaje() bool { return u.izdaje }
func (u *probniUrednik) SpremiNacrt(n prognoza.NacrtLetve) error {
	u.spremljeni = append(u.spremljeni, n)
	return u.greska
}
func (u *probniUrednik) ObrisiNacrt(letva string) error {
	u.obrisani = append(u.obrisani, letva)
	return u.greska
}
func (u *probniUrednik) PripremiNacrt(letva string, p *poslovi.Posao) error {
	u.pripremljeni <- letva
	p.Zavrsi("Račun je pripremljen.", nil)
	return nil
}
func (u *probniUrednik) PrimijeniNacrt(letva, tko, razlog string) error {
	u.primijenjeni = append(u.primijenjeni, letva+"|"+tko+"|"+razlog)
	return u.greska
}
func (u *probniUrednik) UkloniModel(letva string) error {
	u.uklonjeni = append(u.uklonjeni, letva)
	return u.greska
}
func (u *probniUrednik) VratiPrethodni(letva, tko, razlog string) error {
	u.vraceni = append(u.vraceni, letva+"|"+tko+"|"+razlog)
	return u.greska
}
func (u *probniUrednik) ProbajNacrt(letva string, p *poslovi.Posao) error {
	u.pripremljeni <- "proba " + letva
	p.Zavrsi("Proba je gotova.", nil)
	return nil
}

// rukovateljRacuna ima potok s tri letve u sektoru B i bazu prognoza u kojoj je
// donja letva u glavnom lancu, a srednja ima nacrt.
func rukovateljRacuna(t *testing.T) (*PrognozeHandler, *probniUrednik) {
	t.Helper()
	h := rukovateljSektora(t)
	ctx := context.Background()
	for _, l := range []struct{ kod, ime, rkm string }{
		{"potok-gornji", "Gornji Lug", "rkm 9+000"}, {"potok-srednji", "Srednji Lug", "rkm 5+000"}, {"potok-donji", "Donji Lug", "rkm 1+000"}} {
		st := &models.Station{ID: uuid.New(), Code: l.kod, Name: l.ime, Watercourse: "Potok Lug", Stationing: l.rkm, PrateSektori: []string{"B"}}
		if err := h.stations.CreateStation(ctx, &models.UserPermissions{IsGlobalAdmin: true}, st, ""); err != nil {
			t.Fatal(err)
		}
	}
	put := filepath.Join(t.TempDir(), "prognoze.db")
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.Spremi(pb, []prognoza.Pojas{{Letva: "potok-donji", Velicina: "vodostaj", Od: -1000, Do: 1000, Sati: 5000,
		Ulazi: []prognoza.Ulaz{{Letva: "donji-miholjac", Velicina: "vodostaj", PomakH: 3, Sirina: 1, Nagib: 1}}}}, "proba"); err != nil {
		t.Fatal(err)
	}
	nacrt := prognoza.NacrtLetve{Tko: "Iva Proba", Kad: "21. 11. 2026. 20:00", Zapis: prognoza.ZapisLetve{Oblik: prognoza.OblikModelaLetve,
		Letva: "potok-srednji", Metoda: prognoza.MetodaLanac, Velicina: "vodostaj", Racun: prognoza.RacunLetve{Ulazi: []string{"potok-gornji"},
			Rezerve: [][]string{{"donji-miholjac"}}, Razine: prognoza.RazineLetve{Postoci: []float64{0, 40, 80, 100}}}}}
	if err := prognoza.SpremiNacrt(pb, nacrt, prognoza.OkvirModela{}); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	h.citac = func() *CitacPrognoza { return c }
	u := &probniUrednik{izdaje: true, pripremljeni: make(chan string, 4)}
	h.SetUrednikModela(u, predlozakStranice(t, "prognoze_racun.html"))
	return h, u
}

func stranicaRacuna(t *testing.T, h *PrognozeHandler, upit string, perms *models.UserPermissions) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ShowRacun(w, zahtjevOsobe(http.MethodGet, "/prognoze/model/racun"+upit, "", perms))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: status %d", upit, w.Code)
	}
	return w.Body.String()
}

// Stranica po crtežu: letve redom kako voda teče, uz svaku što je složeno, i
// obrazac odabrane letve. Nacrt se vidi s imenom i vremenom, letva glavnog lanca
// nema obrazac, a letva bez računa ima prazan.
func TestStranicaSlaganjaRacuna(t *testing.T) {
	h, _ := rukovateljRacuna(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	vodotok := "?sektor=B&vodotok=" + oznakaImena("Potok Lug")

	html := stranicaRacuna(t, h, vodotok+"&letva=potok-srednji", admin)
	redom(t, html, "← Model prognoze · Sektor B", "Model · Potok Lug", "Letve redom",
		"<span>Gornji Lug</span>", `<span class="rac-cip">Još nema račun</span>`,
		"<span>Srednji Lug</span>", "vodostaj · ulaz: Gornji Lug · rezerva: Donji Brod", `<span class="rac-cip pozor">Nacrt</span>`,
		"<span>Donji Lug</span>", "račun stoji u programu", `<span class="rac-cip">Glavni lanac</span>`,
		`<h2 id="rac-obrazac-naslov">Srednji Lug</h2>`, "nacrt spremljen 21. 11. 2026. 20:00, Iva Proba",
		`name="letva" value="potok-srednji"`, `<optgroup label="Potok Lug">`,
		`<option value="potok-gornji" selected>Gornji Lug</option>`, `<optgroup label="Brodska rijeka">`, "Drugi ulaz", "— bez drugog ulaza —",
		`<option value="donji-miholjac" selected>Donji Brod</option>`,
		`name="razine_nacin" value="postoci" checked`, `name="razine" class="form-control" value="40, 80"`,
		`value="spremi" class="btn btn-primary">Spremi nacrt`, `value="odbaci"`)
	if strings.Contains(html, `<option value="potok-srednji"`) || strings.Contains(html, "disabled") {
		t.Error("letva je sama sebi u izboru ili je obrazac administratoru zaključan")
	}

	html = stranicaRacuna(t, h, vodotok+"&letva=potok-donji", admin)
	if !strings.Contains(html, porukaULancu) || strings.Contains(html, `class="rac-obrazac"`) {
		t.Error("letva čiji račun stoji u programu ne smije imati obrazac")
	}

	html = stranicaRacuna(t, h, vodotok, admin)
	redom(t, html, `<h2 id="rac-obrazac-naslov">Gornji Lug</h2>`, `name="velicina" value="vodostaj" checked`,
		`name="razine_nacin" value="zadano" checked`, "Spremi nacrt")
	if strings.Contains(html, `value="odbaci"`) {
		t.Error("bez nacrta nema što odbaciti")
	}
}

// Tko ne smije slagati vidi isto, ali bez gumba i sa zaključanim poljima, uz
// razlog: nije administrator, gleda tuđim očima ili računalo ne izdaje.
func TestSlaganjeRacunaSamoCitanje(t *testing.T) {
	h, u := rukovateljRacuna(t)
	upit := "?sektor=B&vodotok=" + oznakaImena("Potok Lug") + "&letva=potok-srednji"
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	provjeri := func(ime, html, razlog string) {
		t.Helper()
		if !strings.Contains(html, razlog) || !strings.Contains(html, "disabled") || strings.Contains(html, "Spremi nacrt") {
			t.Errorf("%s: stranica mora biti samo za čitanje, uz razlog", ime)
		}
	}
	provjeri("korisnik", stranicaRacuna(t, h, upit, &models.UserPermissions{}), porukaNijeAdmin)
	u.izdaje = false
	provjeri("ne izdaje", stranicaRacuna(t, h, upit, admin), porukaNeIzdaje)
	u.izdaje = true
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun"+upit, "", admin)
	w := httptest.NewRecorder()
	h.ShowRacun(w, r.WithContext(context.WithValue(r.Context(), contextKeyViewing, true)))
	provjeri("tuđim očima", w.Body.String(), porukaTudjeOci)
}

// Bez predloška stranice nema, a nepoznat vodotok vodi na izbor vodotoka.
func TestSlaganjeRacunaBezVodotoka(t *testing.T) {
	w := httptest.NewRecorder()
	(&PrognozeHandler{}).ShowRacun(w, zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{}))
	if w.Code != http.StatusNotFound {
		t.Errorf("bez predloška: %d", w.Code)
	}
	h, _ := rukovateljRacuna(t)
	for _, upit := range []string{"", "?sektor=B&vodotok=nema-ga", "?sektor=Z&vodotok=" + oznakaImena("Potok Lug")} {
		w := httptest.NewRecorder()
		h.ShowRacun(w, zahtjevOsobe(http.MethodGet, "/prognoze/model/racun"+upit, "", &models.UserPermissions{}))
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/prognoze/model" {
			t.Errorf("%q: %d %s", upit, w.Code, w.Header().Get("Location"))
		}
	}
}

func posaljiRacun(h *PrognozeHandler, f url.Values, perms *models.UserPermissions, tudjimOcima bool) string {
	r := zahtjevOsobe(http.MethodPost, "/prognoze/model/racun", f.Encode(), perms)
	if tudjimOcima {
		r = r.WithContext(context.WithValue(r.Context(), contextKeyViewing, true))
	}
	w := httptest.NewRecorder()
	h.SpremiRacun(w, r)
	lokacija, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		return "adresa se ne da pročitati: " + err.Error()
	}
	return lokacija
}

// Spremanje slaže zapis iz obrasca i predaje ga uredniku s imenom osobe. Ručne
// vrijednosti staroga nacrta ostaju samo dok se razine ne promijene.
func TestSpremiNacrtRacuna(t *testing.T) {
	h, u := rukovateljRacuna(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	f := url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Potok Lug")}, "letva": {"potok-gornji"}, "radnja": {"spremi"},
		"velicina": {"protok"}, "ulaz": {" donji-miholjac ", "", "potok-donji"}, "rezerva": {"", "belisce"}, "razine_nacin": {"granice"}, "razine": {"40; 90 150"}}
	lok := posaljiRacun(h, f, admin, false)
	if !strings.Contains(lok, "letva=potok-gornji") || !strings.Contains(lok, "Nacrt za letvu Gornji Lug je spremljen") {
		t.Errorf("odgovor %q", lok)
	}
	if len(u.spremljeni) != 1 {
		t.Fatalf("spremljeno %d nacrta", len(u.spremljeni))
	}
	n := u.spremljeni[0]
	z := n.Zapis
	if n.Tko != "Ana Anić" || n.Kad == "" || z.Letva != "potok-gornji" || z.Oblik != prognoza.OblikModelaLetve || z.Metoda != prognoza.MetodaLanac ||
		z.Velicina != "protok" || !slices.Equal(z.Racun.Ulazi, []string{"donji-miholjac", "potok-donji"}) || len(z.Racun.Rezerve) != 1 ||
		z.Racun.Rezerve[0][0] != "belisce" || !slices.Equal(z.Racun.Razine.Granice, []float64{40, 90, 150}) || z.Racun.Razine.Postoci != nil {
		t.Errorf("zapis iz obrasca %+v", n)
	}

	stari := prognoza.ZapisLetve{Racun: prognoza.RacunLetve{Razine: prognoza.RazineLetve{Postoci: []float64{0, 40, 80, 100}, Iskljucene: []int{2}},
		Rucno: prognoza.RucnoLetve{Kasnjenje: []prognoza.RucnoKasnjenje{{Razina: 1, Sati: 6}}}}}
	isti, err := zapisIzObrasca(url.Values{"razine_nacin": {"postoci"}, "razine": {"40, 80"}}, "potok-srednji", stari)
	if err != nil || !slices.Equal(isti.Racun.Razine.Iskljucene, []int{2}) || len(isti.Racun.Rucno.Kasnjenje) != 1 {
		t.Errorf("iste razine moraju zadržati ručno i isključeno: %+v, %v", isti.Racun, err)
	}
	drugi, err := zapisIzObrasca(url.Values{"razine_nacin": {"postoci"}, "razine": {"50"}}, "potok-srednji", stari)
	if err != nil || drugi.Racun.Razine.Iskljucene != nil || len(drugi.Racun.Rucno.Kasnjenje) != 0 ||
		!slices.Equal(drugi.Racun.Razine.Postoci, []float64{0, 50, 100}) {
		t.Errorf("nove razine brišu ručno i isključeno: %+v, %v", drugi.Racun, err)
	}
}

// Odbijanja: tko ne smije, obrazac koji se ne da pročitati, granice koje nisu
// brojevi i greška provjere iz urednika. Odbaci predaje letvu uredniku.
func TestSpremiNacrtRacunaOdbijanja(t *testing.T) {
	h, u := rukovateljRacuna(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	f := url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Potok Lug")}, "letva": {"potok-gornji"}, "radnja": {"spremi"},
		"velicina": {"vodostaj"}, "ulaz": {"donji-miholjac"}}
	if lok := posaljiRacun(h, f, &models.UserPermissions{}, false); !strings.Contains(lok, porukaNijeAdmin) {
		t.Errorf("korisnik: %q", lok)
	}
	if lok := posaljiRacun(h, f, admin, true); !strings.Contains(lok, porukaTudjeOci) {
		t.Errorf("tuđim očima: %q", lok)
	}
	u.izdaje = false
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, porukaNeIzdaje) {
		t.Errorf("ne izdaje: %q", lok)
	}
	u.izdaje = true
	if len(u.spremljeni) != 0 {
		t.Fatalf("odbijeni zahtjevi su spremili nacrt: %v", u.spremljeni)
	}
	for nacin, ocekujem := range map[string]string{"granice": "nije broj", "postoci": "nije broj"} {
		f.Set("razine_nacin", nacin)
		f.Set("razine", "40, visoko")
		if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, ocekujem) {
			t.Errorf("%s: %q", nacin, lok)
		}
	}
	f.Set("razine", "")
	f.Set("razine_nacin", "granice")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "Upiši barem jednu granicu") {
		t.Errorf("granice bez brojeva: %q", lok)
	}
	f.Set("razine_nacin", "zadano")
	u.greska = errors.New("letva nema sektor; upiši ga u obrascu letve")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "error=Letva nema sektor; upiši ga u obrascu letve.") {
		t.Errorf("greška provjere: %q", lok)
	}
	u.greska = nil
	f.Set("radnja", "odbaci")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "Nacrt za letvu Gornji Lug je odbačen.") || !slices.Equal(u.obrisani, []string{"potok-gornji"}) {
		t.Errorf("odbaci: %q, %v", lok, u.obrisani)
	}
	r := httptest.NewRequest(http.MethodPost, "/prognoze/model/racun", strings.NewReader("%zz"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.SpremiRacun(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("pokvaren obrazac: %d", w.Code)
	}
}

// Razine u obrascu i u zapisu: postoci u zapisu nose krajeve 0 i 100, a u
// obrascu se vide samo granice između razina.
func TestRazineObrasca(t *testing.T) {
	for _, c := range []struct {
		razine         prognoza.RazineLetve
		nacin, granice string
	}{
		{prognoza.RazineLetve{}, razineZadane, ""},
		{prognoza.RazineLetve{Granice: []float64{40, 90.5}}, razineGranice, "40, 90.5"},
		{prognoza.RazineLetve{Postoci: []float64{0, 50, 100}}, razinePostoci, "50"},
		{prognoza.RazineLetve{Postoci: []float64{0, 100}}, razinePostoci, ""},
	} {
		nacin, granice := razineUObrascu(c.razine)
		if nacin != c.nacin || granice != c.granice {
			t.Errorf("%+v: %q %q", c.razine, nacin, granice)
		}
		natrag, err := razineIzObrasca(nacin, granice)
		if err != nil || !slices.Equal(natrag.Postoci, c.razine.Postoci) || !slices.Equal(natrag.Granice, c.razine.Granice) {
			t.Errorf("%+v natrag: %+v, %v", c.razine, natrag, err)
		}
	}
	if velikoPrvo("") != "" || velikoPrvo("čvor") != "Čvor" {
		t.Error("prvo slovo")
	}
}

// Sitnice stranice: odabrana letva, ime letve koje nema u registru, opis i
// obrazac primijenjenog modela, izbor bez letvi i urednik bez baze prognoza.
func TestSitniceSlaganjaRacuna(t *testing.T) {
	if odabranaLetva(nil, "x") != "" || odabranaLetva([]string{"a", "b"}, "b") != "b" || odabranaLetva([]string{"a", "b"}, "x") != "a" {
		t.Error("odabrana letva")
	}
	if imeLetve(nil, "potok-x") != "potok-x" {
		t.Error("letva izvan registra nosi šifru")
	}
	rm := racuniModela{zapisi: map[string]prognoza.ZapisLetve{"a": {Velicina: "protok", Racun: prognoza.RacunLetve{Ulazi: []string{"b"},
		Rezerve: [][]string{{"c"}, {"d"}, {"e"}}, Razine: prognoza.RazineLetve{Granice: []float64{10}}}}}, glavni: map[string]bool{}}
	if s := rm.stanje("a"); s != oznakaModel {
		t.Errorf("stanje %v", s)
	}
	if opis := rm.opis("a", nil); opis != "protok · ulaz: b · rezerva: c · rezerva: d · rezerva: e" {
		t.Errorf("opis %q", opis)
	}
	if o := rm.obrazac("a", "A"); o.Velicina != "protok" || !slices.Equal(o.Ulazi, []string{"b", ""}) || !slices.Equal(o.Rezerve, []RezervaObrasca{{Prvi: "c"}, {Prvi: "d"}}) ||
		o.NacinRazina != razineGranice || o.Razine != "10" || o.Kad != "" {
		t.Errorf("obrazac %+v", o)
	}
	if rm.opis("nema", nil) != "" {
		t.Error("letva bez računa nema opis")
	}
	if rm := (&PrognozeHandler{}).racuniModela(); len(rm.glavni)+len(rm.nacrti)+len(rm.zapisi) != 0 {
		t.Errorf("bez baze prognoza: %+v", rm)
	}
	if n, err := (*CitacPrognoza)(nil).NacrtiModela(); n != nil || err != nil {
		t.Error("bez čitača nema nacrta")
	}
	if len(izborUlaza(nil, "a", "Potok")) != 0 {
		t.Error("izbor bez registra")
	}
	u := urednikIliNista(&Server{})
	if u.Izdaje() || u.SpremiNacrt(prognoza.NacrtLetve{}) != errBezUrednika || u.ObrisiNacrt("a") != errBezUrednika ||
		u.PripremiNacrt("a", nil) != errBezUrednika || u.ProbajNacrt("a", nil) != errBezUrednika ||
		u.PrimijeniNacrt("a", "", "") != errBezUrednika || u.UkloniModel("a") != errBezUrednika || u.VratiPrethodni("a", "", "") != errBezUrednika {
		t.Error("poslužitelj bez urednika ne izdaje i ne sprema")
	}
	p := &probniUrednik{izdaje: true, pripremljeni: make(chan string, 1)}
	s := &Server{}
	s.SetUrednikModela(p)
	u = urednikIliNista(s)
	posao := poslovi.NoviRegistar().Pokreni("proba", "", "/", func(*poslovi.Posao) error { return nil })
	if !u.Izdaje() || u.SpremiNacrt(prognoza.NacrtLetve{}) != nil || u.ObrisiNacrt("a") != nil || len(p.spremljeni) != 1 || len(p.obrisani) != 1 ||
		u.PripremiNacrt("a", posao) != nil || <-p.pripremljeni != "a" || u.ProbajNacrt("a", posao) != nil || <-p.pripremljeni != "proba a" ||
		u.PrimijeniNacrt("a", "Iva", "razlog") != nil || u.UkloniModel("a") != nil || len(p.primijenjeni) != 1 || len(p.uklonjeni) != 1 ||
		u.VratiPrethodni("a", "Iva", "razlog") != nil || len(p.vraceni) != 1 {
		t.Error("poslužitelj s urednikom predaje dalje")
	}
}

// Zatvorena baza prognoza: čitanje nacrta vraća grešku, a otvorena praznu mapu.
func TestNacrtiIzZatvoreneBaze(t *testing.T) {
	put := bazaPrognoza(t, 1)
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := c.NacrtiModela(); n == nil || err != nil {
		t.Errorf("otvorena baza bez nacrta daje praznu mapu: %v, %v", n, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if n, err := c.NacrtiModela(); n != nil || err == nil {
		t.Errorf("zatvorena baza prognoza mora vratiti grešku: %v, %v", n, err)
	}
}

// Pripremi sprema nacrt iz obrasca i pokreće pripremu kao posao, uz stranicu koja
// ga prati i vraća na račun letve. Nacrt koji ne prođe provjeru ne pokreće posao.
func TestPripremiNacrtRacuna(t *testing.T) {
	h, u := rukovateljRacuna(t)
	h.SetPripremaModela(nil, nil, poslovi.NoviRegistar(), predlozakStranice(t, "posao.html"))
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	f := url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Potok Lug")}, "letva": {"potok-gornji"}, "radnja": {"pripremi"},
		"velicina": {"vodostaj"}, "ulaz": {"donji-miholjac"}}
	w := httptest.NewRecorder()
	h.SpremiRacun(w, zahtjevOsobe(http.MethodPost, "/prognoze/model/racun", f.Encode(), admin))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Priprema računa: Gornji Lug") ||
		!strings.Contains(w.Body.String(), "letva=potok-gornji") {
		t.Fatalf("stranica posla: %d", w.Code)
	}
	select {
	case letva := <-u.pripremljeni:
		if letva != "potok-gornji" || len(u.spremljeni) != 1 {
			t.Errorf("priprema letve %q, spremljeno %d nacrta", letva, len(u.spremljeni))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("posao pripreme nije pokrenut")
	}
	u.greska = errors.New("letva nema sektor; upiši ga u obrascu letve")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "Letva nema sektor") {
		t.Errorf("nacrt koji ne prolazi provjeru: %q", lok)
	}
	select {
	case letva := <-u.pripremljeni:
		t.Errorf("odbijen nacrt je pokrenuo pripremu letve %q", letva)
	default:
	}
}

// Tablica razina iz pripremljenog nacrta: granice, kašnjenje po ulazu, ručno,
// prozor, slaganje i sati. Razina bez pojasa nije dobila račun, a model bez
// granica pokazuje same pojase.
func TestTablicaRazinaRacuna(t *testing.T) {
	pojas := func(od, do float64, sati int, nepovezan bool) prognoza.Pojas {
		return prognoza.Pojas{Od: od, Do: do, Sati: sati, R: 0.876, Nepovezan: nepovezan, Ulazi: []prognoza.Ulaz{
			{Letva: "a", PomakH: 9, Sirina: 3}, {Letva: "b", PomakH: 30, Sirina: 1}}}
	}
	z := prognoza.ZapisLetve{Velicina: "vodostaj", Racun: prognoza.RacunLetve{Ulazi: []string{"a", "b"}, Doseg: 9,
		Rucno: prognoza.RucnoLetve{Kasnjenje: []prognoza.RucnoKasnjenje{{Razina: 1, Sati: 6}}}},
		Brojevi: prognoza.BrojeviLetve{Inacice: [][]prognoza.Pojas{{pojas(10, 40, 3100, false), pojas(40, 90, 2700, true), pojas(150, 300, 900, false)}}}}
	redci := razineRacuna(z, []float64{10, 40, 90, 150, 300})
	if len(redci) != 4 {
		t.Fatalf("redaka %d", len(redci))
	}
	if r := redci[0]; r.Broj != 1 || r.Granica != "do 40 cm" || r.Kasnjenje != "9 h + 30 h" || r.Prozor != "3 h + 1 h" || r.Slaganje != "0,88" ||
		r.Sati != 3100 || !r.Racuna || r.BezRacuna || r.Rucno != "" {
		t.Errorf("prva razina %+v", r)
	}
	if r := redci[1]; r.Granica != "40–90 cm" || r.Racuna || r.Rucno != "6" {
		t.Errorf("isključena razina s ručnim kašnjenjem %+v", r)
	}
	if r := redci[2]; !r.BezRacuna || r.Granica != "90–150 cm" || r.Kasnjenje != "" {
		t.Errorf("razina bez računa %+v", r)
	}
	if r := redci[3]; r.Granica != "iznad 150 cm" || r.Sati != 900 {
		t.Errorf("najviša razina %+v", r)
	}
	// razine se mjere na ulazu: ulaz u protoku daje granice u m³/s i kad letva računa u vodostaju
	for i := range z.Brojevi.Inacice[0] {
		z.Brojevi.Inacice[0][i].Ulazi[0].Velicina = "protok"
	}
	if redci := razineRacuna(z, nil); len(redci) != 3 || redci[0].Granica != "do 40 m³/s" || redci[2].Granica != "iznad 150 m³/s" {
		t.Errorf("model bez granica pripreme: %+v", redci)
	}
	z.Brojevi.Inacice = [][]prognoza.Pojas{{pojas(-1000, 1000, 400, false)}}
	if redci := razineRacuna(z, nil); len(redci) != 1 || redci[0].Granica != "sva voda" {
		t.Errorf("jedna razina: %+v", redci)
	}
	if velicinaUlaza(nil, "protok") != "protok" || velicinaUlaza([]prognoza.Pojas{{}}, "vodostaj") != "vodostaj" {
		t.Error("bez pojasa ili ulaza vrijedi veličina računa")
	}
	z.Brojevi.Inacice = [][]prognoza.Pojas{{}}
	if razineRacuna(z, nil) != nil || razineRacuna(prognoza.ZapisLetve{}, nil) != nil {
		t.Error("račun bez razina nema tablicu")
	}
	if opisUcenja(prognoza.UcenjeRacuna{}, "vodostaj") != "" ||
		opisUcenja(prognoza.UcenjeRacuna{Sati: 26100, Od: 35, Do: 337}, "vodostaj") != "Račun je učio na 26.100 sati, na vodi od 35 do 337 cm." {
		t.Error("opis učenja")
	}
}

// Tablica u obrascu: razina bez kvačice je isključena, upisani sati su ručno
// kašnjenje, a razina koja nema račun ne može se isključiti. Bez tablice na
// stranici ostaje što je bilo.
func TestRazineIzTabliceObrasca(t *testing.T) {
	stari := prognoza.ZapisLetve{Racun: prognoza.RacunLetve{Razine: prognoza.RazineLetve{Iskljucene: []int{0}},
		Rucno: prognoza.RucnoLetve{Kasnjenje: []prognoza.RucnoKasnjenje{{Razina: 0, Sati: 2}}}}}
	bez, err := zapisIzObrasca(url.Values{"razine_nacin": {"zadano"}}, "potok-srednji", stari)
	if err != nil || !slices.Equal(bez.Racun.Razine.Iskljucene, []int{0}) || len(bez.Racun.Rucno.Kasnjenje) != 1 {
		t.Errorf("bez tablice ostaje staro: %+v, %v", bez.Racun, err)
	}
	f := url.Values{"razine_nacin": {"zadano"}, "razina": {"4"}, "racuna": {"0", "3"},
		"ima_racun_0": {"1"}, "ima_racun_1": {"1"}, "ima_racun_3": {"1"}, "rucno_1": {" 6 "}, "rucno_3": {"0"}}
	z, err := zapisIzObrasca(f, "potok-srednji", stari)
	if err != nil || !slices.Equal(z.Racun.Razine.Iskljucene, []int{1}) ||
		!slices.Equal(z.Racun.Rucno.Kasnjenje, []prognoza.RucnoKasnjenje{{Razina: 1, Sati: 6}, {Razina: 3, Sati: 0}}) {
		t.Errorf("iz tablice: %+v, %v", z.Racun, err)
	}
	for _, los := range []string{"šest", "-2", "1.5"} {
		f.Set("rucno_1", los)
		if _, err := zapisIzObrasca(f, "potok-srednji", stari); err == nil || !strings.Contains(err.Error(), "razine 2") {
			t.Errorf("%q: %v", los, err)
		}
	}
	f.Set("razina", "mnogo")
	if z, err := zapisIzObrasca(f, "potok-srednji", stari); err != nil || !slices.Equal(z.Racun.Razine.Iskljucene, []int{0}) {
		t.Errorf("neispravan broj redaka: %+v, %v", z.Racun, err)
	}
}

// Pripremljen nacrt na stranici: tablica razina s poljem za ručno kašnjenje i
// kvačicom, napomene pripreme i gumb „Pripremi ponovno”.
func TestStranicaPripremljenogRacuna(t *testing.T) {
	h, _ := rukovateljRacuna(t)
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{IsGlobalAdmin: true})
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: SektorPrognoze{ID: "B", Ime: "Dunav i donja Drava"},
		Vodotok: VodotokPrognoze{Oznaka: "potok-lug", Ime: "Potok Lug"}, SmijeUrediti: true,
		Obrazac: &ObrazacRacuna{Kod: "potok-srednji", Ime: "Srednji Lug", Stanje: oznakaNacrt, Velicina: "vodostaj",
			Ulazi: []string{"potok-gornji", ""}, Rezerve: []RezervaObrasca{{}, {}}, NacinRazina: razineZadane, Kad: "22. 11. 2026. 08:00",
			Pripremljen: "22. 11. 2026. 08:01", Doseg: 9, Ucenje: "Račun je učio na 9.000 sati, na vodi od 10 do 300 cm.",
			Napomene: []string{"Razina od 90 do 150 nema račun."},
			Redci: []RazinaRacuna{{Broj: 1, Granica: "do 40 cm", Kasnjenje: "9 h", Prozor: "3 h", Slaganje: "0,88", Sati: 3100, Racuna: true},
				{Broj: 2, Granica: "40–90 cm", Kasnjenje: "7 h", Rucno: "6", Prozor: "3 h", Slaganje: "0,91", Sati: 2700},
				{Broj: 3, Granica: "iznad 90 cm", BezRacuna: true}}}}
	w := httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	html := w.Body.String()
	redom(t, html, "Razine i vrijeme propagacije", `name="razina" value="3"`, "Razina (voda na ulazu)", "1. do 40 cm", `name="rucno_0" value=""`,
		"3.100", `name="racuna" value="0" checked`, "2. 40–90 cm", `name="rucno_1" value="6"`, `name="racuna" value="1" aria-label`,
		"3. iznad 90 cm", "Nema račun: premalo sati", "Račun računa do 9 h unaprijed.", "Pripremljeno 22. 11. 2026. 08:01.",
		"Razina od 90 do 150 nema račun.", "Pripremi ponovno")
	if strings.Contains(html, `name="rucno_2"`) || strings.Contains(html, `name="ima_racun_2"`) {
		t.Error("razina bez računa nema polja")
	}
}

// Probaj sprema nacrt i pokreće probu kao posao.
func TestProbajNacrtRacuna(t *testing.T) {
	h, u := rukovateljRacuna(t)
	h.SetPripremaModela(nil, nil, poslovi.NoviRegistar(), predlozakStranice(t, "posao.html"))
	f := url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Potok Lug")}, "letva": {"potok-gornji"}, "radnja": {"probaj"},
		"velicina": {"vodostaj"}, "ulaz": {"donji-miholjac"}}
	w := httptest.NewRecorder()
	h.SpremiRacun(w, zahtjevOsobe(http.MethodPost, "/prognoze/model/racun", f.Encode(), &models.UserPermissions{IsGlobalAdmin: true}))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Proba računa: Gornji Lug") {
		t.Fatalf("stranica posla: %d", w.Code)
	}
	select {
	case sto := <-u.pripremljeni:
		if sto != "proba potok-gornji" || len(u.spremljeni) != 1 {
			t.Errorf("pokrenuto %q, spremljeno %d nacrta", sto, len(u.spremljeni))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("posao probe nije pokrenut")
	}
}

// Ishod probe na stranici: po dosegu promašaj računa i bez modela, broj slučajeva
// i ocjena. Doseg koji nije provjeren nema brojeve.
func TestProbaNaStraniciRacuna(t *testing.T) {
	if probaRacuna(nil, "vodostaj") != nil {
		t.Error("račun koji nije proban nema probu")
	}
	p := probaRacuna(&prognoza.ProbaNacrta{Kad: "22. 11. 2026. 09:00", Razdoblje: []string{"2023-05-31", "2026-05-31"},
		Natpisi: []string{prognoza.NatpisPremaloNajvisa}, Dosezi: []prognoza.MjeraDosega{
			{Doseg: 6, Promasaj: 3.04, BezModela: 2.96, Slucaja: 1916, Stanje: prognoza.MjeraIsto},
			{Doseg: 24, Promasaj: 5.2, BezModela: 6.44, Slucaja: 1914, Stanje: prognoza.MjeraBolje},
			{Doseg: 48, Promasaj: 9, BezModela: 7, Slucaja: 1910, Stanje: prognoza.MjeraLosije},
			{Doseg: 72, Slucaja: 40, Stanje: prognoza.MjeraNijeProvjereno}}}, "protok")
	if p.Razdoblje != "31. 5. 2023. – 31. 5. 2026." || p.Jedinica != "m³/s" || len(p.Dosezi) != 4 {
		t.Fatalf("proba %+v", p)
	}
	for i, zelim := range []DosegProbe{
		{0, 6, "3,0", "3,0", 1916, StanjeModela{"Kao zadnje mjerenje", ""}, ""},
		{0, 24, "5,2", "6,4", 1914, StanjeModela{"Pouzdanije od zadnjeg mjerenja", "dobro"}, ""},
		{0, 48, "9,0", "7,0", 1910, StanjeModela{"Zadnje mjerenje je pouzdanije", "pozor"}, ""},
		{0, 72, "—", "—", 40, StanjeModela{"Nije provjereno", ""}, ""},
	} {
		if p.Dosezi[i] != zelim {
			t.Errorf("doseg %d: %+v, želim %+v", i, p.Dosezi[i], zelim)
		}
	}
	if bez := probaRacuna(&prognoza.ProbaNacrta{}, "vodostaj"); bez.Razdoblje != "" || bez.Jedinica != "cm" {
		t.Errorf("proba bez razdoblja: %+v", bez)
	}

	h, _ := rukovateljRacuna(t)
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{IsGlobalAdmin: true})
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: SektorPrognoze{ID: "B"}, Vodotok: VodotokPrognoze{Ime: "Potok Lug"},
		SmijeUrediti: true, Obrazac: &ObrazacRacuna{Kod: "potok-srednji", Ime: "Srednji Lug", Velicina: "vodostaj", Ulazi: []string{"a", ""},
			Rezerve: []RezervaObrasca{{}, {}}, NacinRazina: razineZadane, Kad: "08:00", Pripremljen: "08:01", Proba: p,
			Redci: []RazinaRacuna{{Broj: 1, Granica: "sva voda", Kasnjenje: "9 h", Racuna: true}}}}
	w := httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	redom(t, w.Body.String(), `id="rac-proba-naslov">Proba</h3>`, "Račun (m³/s)", "Zadnje mjerenje (m³/s)", "+6 h", "3,0", "1.916",
		`<span class="rac-cip">Kao zadnje mjerenje</span>`, "+24 h", `<span class="rac-cip dobro">Pouzdanije od zadnjeg mjerenja</span>`,
		`<span class="rac-cip pozor">Zadnje mjerenje je pouzdanije</span>`, "Nije provjereno", "31. 5. 2023. – 31. 5. 2026.",
		"Probano 22. 11. 2026. 09:00.", "Premalo slučajeva za najvišu vodu.", `value="probaj" class="btn prog-obrub rac-samo-satni">Probaj ponovno`)
}

// Primijeni predaje uredniku letvu, ime osobe i razlog, a Ukloni letvu. Greška
// urednika vraća se kao poruka.
func TestPrimijeniIUkloniModel(t *testing.T) {
	h, u := rukovateljRacuna(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}
	f := url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Potok Lug")}, "letva": {"potok-srednji"}, "radnja": {"primijeni"},
		"razlog": {"  prvi model potoka  "}}
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "Model letve Srednji Lug je primijenjen. Prva prognoza stiže pri sljedećem računu prognoze.") ||
		!slices.Equal(u.primijenjeni, []string{"potok-srednji|Ana Anić|prvi model potoka"}) {
		t.Errorf("primijeni: %q, %v", lok, u.primijenjeni)
	}
	if len(u.spremljeni) != 0 {
		t.Error("Primijeni ne smije spremati nacrt iz obrasca")
	}
	u.greska = errors.New("upiši razlog; ostaje uz model")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "error=Upiši razlog; ostaje uz model.") {
		t.Errorf("primijeni bez razloga: %q", lok)
	}
	u.greska = nil
	f.Set("radnja", "ukloni")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "Model letve Srednji Lug je uklonjen.") || !slices.Equal(u.uklonjeni, []string{"potok-srednji"}) {
		t.Errorf("ukloni: %q, %v", lok, u.uklonjeni)
	}
	if lok := posaljiRacun(h, f, &models.UserPermissions{}, false); !strings.Contains(lok, porukaNijeAdmin) || len(u.uklonjeni) != 1 {
		t.Errorf("korisnik ne smije ukloniti model: %q", lok)
	}
	f.Set("radnja", "vrati")
	f.Set("razlog", " ručno kašnjenje se pokazalo lošijim ")
	if lok := posaljiRacun(h, f, admin, false); !strings.Contains(lok, "Prethodni model letve Srednji Lug je vraćen.") ||
		!slices.Equal(u.vraceni, []string{"potok-srednji|Ana Anić|ručno kašnjenje se pokazalo lošijim"}) {
		t.Errorf("vrati: %q, %v", lok, u.vraceni)
	}

	// Glavni lanac: uspjeh javlja da je izdana, a greška razmjene da je model
	// primijenjen i prognoza izračunata, ali ostala samo na ovom računalu.
	fg := url.Values{"sektor": {"B"}, "vodotok": {oznakaImena("Potok Lug")}, "letva": {"donji-miholjac"}, "radnja": {"primijeni"},
		"razlog": {"novi račun"}}
	if lok := posaljiRacun(h, fg, admin, false); !strings.Contains(lok, "success=Model letve Donji Brod je primijenjen i prognoza je izdana novim modelom.") {
		t.Errorf("primijeni glavni uspjeh: %q", lok)
	}
	u.greska = ErrIzdanjeNijeZaRazmjenu
	if lok := posaljiRacun(h, fg, admin, false); !strings.Contains(lok, "success=Model letve Donji Brod je primijenjen; prognoza je izračunata novim modelom, ali nije zapisana za razmjenu; ostala je na ovom računalu.") ||
		strings.Contains(lok, "prognoza je izdana") {
		t.Errorf("primijeni glavni bez razmjene: %q", lok)
	}
}

// Probani nacrt ima obrazac Primijeni s razlogom i, kad je račun negdje lošiji,
// crveno upozorenje. Primijenjeni model pokazuje tko ga je, kad i zašto mijenjao,
// od najnovije promjene, i gumb Ukloni. Tko ne smije uređivati, ne vidi gumbe.
func TestStranicaPrimjeneModela(t *testing.T) {
	h, _ := rukovateljRacuna(t)
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{IsGlobalAdmin: true})
	proba := probaRacuna(&prognoza.ProbaNacrta{Dosezi: []prognoza.MjeraDosega{
		{Doseg: 6, Promasaj: 9, BezModela: 7, Slucaja: 500, Stanje: prognoza.MjeraLosije},
		{Doseg: 12, Promasaj: 5, BezModela: 7, Slucaja: 500, Stanje: prognoza.MjeraBolje}}}, "vodostaj")
	if proba.Losijih != 1 {
		t.Fatalf("lošijih dosega %d", proba.Losijih)
	}
	rm := racuniModela{zapisi: map[string]prognoza.ZapisLetve{"a": {Velicina: "vodostaj", Racun: prognoza.RacunLetve{Ulazi: []string{"b"}},
		Promjene: []prognoza.PromjenaLetve{{Kad: "21. 11. 2026. 09:00", Tko: "Iva Proba", Razlog: "početni račun"},
			{Kad: "22. 11. 2026. 10:00", Tko: "Marko Primjer", Razlog: "ručno kašnjenje"}}}}, glavni: map[string]bool{}}
	o := rm.obrazac("a", "Srednji Lug")
	if !o.ImaModel || o.ImaPrethodni || len(o.Promjene) != 2 || o.Promjene[0].Tko != "Marko Primjer" || rm.zapisi["a"].Promjene[0].Tko != "Iva Proba" {
		t.Fatalf("povijest modela %+v", o.Promjene)
	}
	if strings.Contains(func() string {
		w := httptest.NewRecorder()
		d := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), SmijeUrediti: true, Obrazac: &o}
		if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", d); err != nil {
			t.Fatal(err)
		}
		return w.Body.String()
	}(), `value="vrati"`) {
		t.Error("model bez prethodne inačice nema gumb za povratak")
	}
	sPrethodnim := rm.zapisi["a"]
	sPrethodnim.Prethodni = []byte(`{"letva":"a"}`)
	rm.zapisi["a"] = sPrethodnim
	o = rm.obrazac("a", "Srednji Lug")
	if !o.ImaPrethodni {
		t.Fatal("model s prethodnom inačicom")
	}
	o.Kad, o.Pripremljen, o.Proba = "08:00", "08:01", proba
	o.Redci = []RazinaRacuna{{Broj: 1, Granica: "sva voda", Kasnjenje: "9 h", Racuna: true}}
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: SektorPrognoze{ID: "B"}, Vodotok: VodotokPrognoze{Ime: "Potok Lug"},
		SmijeUrediti: true, Obrazac: &o}
	w := httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	redom(t, w.Body.String(), "Na 1 dosegu zadnje mjerenje je pouzdanije od računa.", `name="razlog" class="form-control" required`,
		`value="primijeni" class="btn btn-primary">Primijeni model`, "Primijenjeni model", "22. 11. 2026. 10:00 · Marko Primjer", "ručno kašnjenje",
		"21. 11. 2026. 09:00 · Iva Proba", "početni račun", "Razlog povratka", `value="vrati" class="btn prog-obrub">Vrati prethodni model`, `value="ukloni"`)
	data.SmijeUrediti = false
	w = httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	if html := w.Body.String(); strings.Contains(html, `value="primijeni"`) || strings.Contains(html, `value="ukloni"`) || strings.Contains(html, `value="vrati"`) ||
		!strings.Contains(html, "22. 11. 2026. 10:00 · Marko Primjer") {
		t.Error("tko ne smije uređivati vidi povijest, ali ne i gumbe")
	}
}

// Račun bez dosta arhive: nagib i kašnjenje idu zajedno, nagib prima decimalni
// zarez, a prazna polja miču ručni račun i njegovo kašnjenje.
func TestRucniRacunUObrascu(t *testing.T) {
	z, err := zapisIzObrasca(url.Values{"ulaz": {"a"}, "rucni_nagib": {" 0,8 "}, "rucno_kasnjenje": {"6"}}, "b", prognoza.ZapisLetve{})
	if err != nil || z.Racun.Rucno.Nagib == nil || *z.Racun.Rucno.Nagib != 0.8 ||
		!slices.Equal(z.Racun.Rucno.Kasnjenje, []prognoza.RucnoKasnjenje{{Razina: 0, Sati: 6}}) {
		t.Fatalf("ručni račun iz obrasca: %+v, %v", z.Racun.Rucno, err)
	}
	for ime, f := range map[string]url.Values{
		"samo nagib":          {"rucni_nagib": {"0.8"}},
		"samo kašnjenje":      {"rucno_kasnjenje": {"6"}},
		"nagib nije broj":     {"rucni_nagib": {"strmo"}, "rucno_kasnjenje": {"6"}},
		"negativno kašnjenje": {"rucni_nagib": {"0,8"}, "rucno_kasnjenje": {"-1"}},
	} {
		if _, err := zapisIzObrasca(f, "b", prognoza.ZapisLetve{}); err == nil || !strings.Contains(err.Error(), "i nagib (broj) i kašnjenje") {
			t.Errorf("%s: %v", ime, err)
		}
	}
	// stari je bio ručni; prazna polja ga miču zajedno s kašnjenjem
	bez, err := zapisIzObrasca(url.Values{"ulaz": {"a"}}, "b", z)
	if err != nil || bez.Racun.Rucno.Nagib != nil || len(bez.Racun.Rucno.Kasnjenje) != 0 {
		t.Errorf("maknut ručni račun: %+v, %v", bez.Racun.Rucno, err)
	}
	rm := racuniModela{zapisi: map[string]prognoza.ZapisLetve{"b": z}, glavni: map[string]bool{}}
	if o := rm.obrazac("b", "B"); o.RucniNagib != "0,8" || o.RucnoKasnjenje != "6" {
		t.Errorf("ručni račun u obrascu: %q, %q", o.RucniNagib, o.RucnoKasnjenje)
	}
	nagib := 2.0
	rm.zapisi["b"] = prognoza.ZapisLetve{Racun: prognoza.RacunLetve{Ulazi: []string{"a"}, Rucno: prognoza.RucnoLetve{Nagib: &nagib}}}
	if o := rm.obrazac("b", "B"); o.RucniNagib != "2" || o.RucnoKasnjenje != "" {
		t.Errorf("nagib bez kašnjenja: %q, %q", o.RucniNagib, o.RucnoKasnjenje)
	}
}

// Dnevni model u obrascu: način računa, ulazi i slivovi kiše idu u blok „dnevni”
// zapisa, a polja satnog računa se ne čitaju. Letva s dnevnim modelom na popisu
// nosi opis, a obrazac pokazuje što je izabrano.
func TestDnevniModelUObrascu(t *testing.T) {
	f := url.Values{"metoda": {"dnevni"}, "ulaz": {"potok-gornji", "donji-miholjac"}, "sliv": {"Z", ""}, "velicina": {"protok"},
		"rezerva": {"belisce"}, "razine_nacin": {"granice"}, "razine": {"40"}, "rucni_nagib": {"0,8"}, "rucno_kasnjenje": {"6"}}
	z, err := zapisIzObrasca(f, "potok-srednji", prognoza.ZapisLetve{})
	if err != nil || z.Metoda != prognoza.MetodaDnevni || z.Velicina != "vodostaj" || len(z.Racun.Ulazi)+len(z.Racun.Rezerve) != 0 ||
		z.Racun.Rucno.Nagib != nil {
		t.Fatalf("zapis dnevnog modela: %+v, %v", z, err)
	}
	d, err := z.DnevniBlok()
	if err != nil || !slices.Equal(d.Ulazi, []string{"potok-gornji", "donji-miholjac"}) || !slices.Equal(d.Slivovi, []string{"Z"}) {
		t.Errorf("blok dnevnog modela: %+v, %v", d, err)
	}
	if err := z.Provjeri(prognoza.OkvirModela{}); err != nil {
		t.Errorf("zapis iz obrasca mora proći provjeru: %v", err)
	}
	rm := racuniModela{zapisi: map[string]prognoza.ZapisLetve{"potok-srednji": z}, glavni: map[string]bool{}}
	if opis := rm.opis("potok-srednji", nil); opis != "dnevni model · ulaz: potok-gornji + donji-miholjac · kiša sliva Z" {
		t.Errorf("opis %q", opis)
	}
	o := rm.obrazac("potok-srednji", "Srednji Lug")
	if !o.Dnevni || !slices.Equal(o.Ulazi, []string{"potok-gornji", "donji-miholjac"}) || !slices.Equal(o.Slivovi, []string{"Z", ""}) || len(o.Redci) != 0 {
		t.Errorf("obrazac dnevnog modela: %+v", o)
	}
	// samo kiša, bez ulaza: jezero koje puni kiša
	samoKisa, err := zapisIzObrasca(url.Values{"metoda": {"dnevni"}, "sliv": {"Z"}}, "jezero", prognoza.ZapisLetve{})
	if err != nil || samoKisa.Provjeri(prognoza.OkvirModela{}) != nil {
		t.Errorf("dnevni model samo s kišom: %v", err)
	}
	rm.zapisi["jezero"] = samoKisa
	if opis := rm.opis("jezero", nil); opis != "dnevni model · kiša sliva Z" {
		t.Errorf("opis samo s kišom %q", opis)
	}
}

// Proba dnevnog modela na stranici: redci su dani, uz isto objašnjenje ocjene, a
// obrazac nudi sliv kiše iz registra i gumb Probaj bez pripreme.
func TestStranicaDnevnogModela(t *testing.T) {
	p := probaRacuna(&prognoza.ProbaNacrta{Kad: "22. 11. 2026. 12:00", Razdoblje: []string{"2024-06-01", "2026-05-31"},
		Natpisi: []string{prognoza.NatpisTocnaKisa}, Dani: []prognoza.MjeraDana{
			{Dan: 1, Promasaj: 2.9, BezModela: 4.7, Slucaja: 730, Stanje: prognoza.MjeraBolje},
			{Dan: 2, Promasaj: 9, BezModela: 8.9, Slucaja: 730, Stanje: prognoza.MjeraIsto},
			{Dan: 3, Promasaj: 14, BezModela: 12.7, Slucaja: 730, Stanje: prognoza.MjeraLosije},
			{Dan: 4, Slucaja: 12, Stanje: prognoza.MjeraNijeProvjereno}}}, "vodostaj")
	if !p.Dnevna || len(p.Dosezi) != 4 || p.Losijih != 1 || p.Dosezi[0].Dan != 1 || p.Dosezi[0].Racun != "2,9" ||
		p.Dosezi[3].Racun != "—" || p.Dosezi[3].Ocjena.Natpis != "Nije provjereno" {
		t.Fatalf("proba dnevnog modela: %+v", p)
	}
	h, _ := rukovateljRacuna(t)
	h.SetSlivovi(func(context.Context) []models.Sliv { return []models.Sliv{{Oznaka: "Z", Naziv: "Potok Lug do ušća"}} })
	if izbor := h.sliviIzbora(context.Background()); len(izbor) != 1 || izbor[0].Ime != "Z · Potok Lug do ušća" {
		t.Errorf("slivovi u izboru: %+v", izbor)
	}
	if (&PrognozeHandler{}).sliviIzbora(context.Background()) != nil {
		t.Error("bez registra slivova nema izbora")
	}
	h.SetKisomjeriModela(func(context.Context) []models.Kisomjer {
		return []models.Kisomjer{{Code: "km-lug", Naziv: "Lug", Sliv: "Z", Vrsta: models.KisomjerStvarni, Aktivan: true},
			{Code: "km-brana", Naziv: "Brana", Sliv: "Z", Vrsta: models.KisomjerStvarni, Aktivan: true},
			{Code: "km-ugasen", Naziv: "Ugašen", Sliv: "Z", Vrsta: models.KisomjerStvarni},
			{Code: "km-bez-sliva", Naziv: "Bez sliva", Vrsta: models.KisomjerStvarni, Aktivan: true},
			{Code: "z-1", Naziv: "Z ravnica 1", Sliv: "Z", Vrsta: models.KisomjerIzvedeni, Aktivan: true}}
	})
	kis := h.kisomjeriIzbora(context.Background())
	if len(kis) != 2 || kis[0] != (IzborLetve{Kod: "kisomjer:km-brana", Ime: "Brana · sliv Z"}) || kis[1].Kod != "kisomjer:km-lug" {
		t.Errorf("kišomjeri u izboru: %+v", kis)
	}
	if (&PrognozeHandler{}).kisomjeriIzbora(context.Background()) != nil {
		t.Error("bez registra kišomjera nema izbora")
	}
	if opis := opisDnevnogRacuna(prognoza.DnevniLetve{Ulazi: []string{"a"}, Slivovi: []string{"Z", "kisomjer:km-lug"}},
		func(l []string) string { return strings.Join(l, ", ") }); opis != "dnevni model · ulaz: a · kiša sliva Z · kišomjer km-lug" {
		t.Errorf("opis dnevnog računa: %q", opis)
	}
	r := zahtjevOsobe(http.MethodGet, "/prognoze/model/racun", "", &models.UserPermissions{IsGlobalAdmin: true})
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: SektorPrognoze{ID: "B"}, Vodotok: VodotokPrognoze{Ime: "Potok Lug"},
		SmijeUrediti: true, SliviIzbora: h.sliviIzbora(context.Background()), KisomjeriIzbora: kis,
		Obrazac: &ObrazacRacuna{Kod: "potok-srednji", Ime: "Srednji Lug", Dnevni: true, Velicina: "vodostaj", Ulazi: []string{"a", ""},
			Rezerve: []RezervaObrasca{{}, {}}, Slivovi: []string{"Z", "kisomjer:km-lug"}, NacinRazina: razineZadane, Kad: "11:00", Proba: p}}
	w := httptest.NewRecorder()
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		t.Fatal(err)
	}
	redom(t, w.Body.String(), `name="metoda" value="lanac"> satni račun`, `name="metoda" value="dnevni" checked> dnevni model s kišom`,
		`<option value="Z" selected>Z · Potok Lug do ušća</option>`, `<optgroup label="Kiša jednog kišomjera">`,
		`<option value="kisomjer:km-lug" selected>Lug · sliv Z</option>`, `role="columnheader">Dan</span>`, "1. dan", "2,9", "4,7",
		"Pouzdanije od zadnjeg mjerenja", "3. dan", "Zadnje mjerenje je pouzdanije", "4. dan", "Nije provjereno",
		"Model je naučen na arhivi prije razdoblja probe", "1. 6. 2024. – 31. 5. 2026.", "Mjereno uz kišu koja je stvarno pala",
		`value="probaj" class="btn prog-obrub rac-samo-dnevni">Probaj ponovno`, "Na 1 dosegu zadnje mjerenje je pouzdanije od računa.")
}

// Međuslivovi za izbor kiše čitaju se iz registra kišomjera; bez registra ili kad
// se ne da pročitati izbora nema.
func TestSlivoviZaModel(t *testing.T) {
	if (&Server{}).slivoviZaModel(context.Background()) != nil {
		t.Error("bez registra kišomjera nema slivova")
	}
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "op.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO slivovi (oznaka, naziv) VALUES ('Z', 'Potok Lug do ušća')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	s.SetKisomjeri(service.NewKisomjerService(repository.NewKisomjerRepository(baza, ledger.New(baza, "test"))))
	if _, err := baza.Exec(`INSERT INTO kisomjeri (code, naziv, sliv, latitude, longitude, vrsta, created_at, updated_at)
		VALUES ('km-lug', 'Lug', 'Z', 45.5, 18.7, 'stvarni', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	if (&Server{}).kisomjeriZaModel(context.Background()) != nil {
		t.Error("bez registra kišomjera nema kišomjera")
	}
	if k := s.kisomjeriZaModel(context.Background()); !slices.ContainsFunc(k, func(x models.Kisomjer) bool { return x.Code == "km-lug" && x.JeStvarni() }) {
		t.Errorf("kišomjeri iz registra: %+v", k)
	}
	slivovi := s.slivoviZaModel(context.Background())
	if !slices.ContainsFunc(slivovi, func(x models.Sliv) bool { return x.Oznaka == "Z" && x.Naziv == "Potok Lug do ušća" }) {
		t.Errorf("slivovi iz registra: %+v", slivovi)
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	if s.slivoviZaModel(context.Background()) != nil {
		t.Error("registar koji se ne da pročitati ne daje slivove")
	}
	if s.kisomjeriZaModel(context.Background()) != nil {
		t.Error("registar koji se ne da pročitati ne daje kišomjere")
	}
}

// Obrazac pripremljenog i probanog nacrta nosi što su priprema i proba dale:
// kad je pripremljeno, na čemu je učeno, napomene, granice razina i probu.
func TestObrazacPripremljenogNacrta(t *testing.T) {
	z := prognoza.ZapisLetve{Velicina: "vodostaj", Racun: prognoza.RacunLetve{Ulazi: []string{"a"}, Doseg: 9},
		Brojevi: prognoza.BrojeviLetve{Inacice: [][]prognoza.Pojas{{{Od: 10, Do: 40, Sati: 3100, Ulazi: []prognoza.Ulaz{{Letva: "a", PomakH: 9, Sirina: 3}}}}}}}
	rm := racuniModela{glavni: map[string]bool{}, nacrti: map[string]prognoza.NacrtLetve{"b": {Zapis: z, Tko: "Iva Proba", Kad: "08:00",
		Priprema: &prognoza.PripremaNacrta{Kad: "08:01", Cvorovi: []float64{10, 40, 90}, Napomene: []string{"Razina od 40 do 90 nema račun."},
			Ucenje: prognoza.UcenjeRacuna{Sati: 3100, Od: 12, Do: 250}},
		Proba: &prognoza.ProbaNacrta{Kad: "08:02", Dosezi: []prognoza.MjeraDosega{{Doseg: 6, Slucaja: 500, Stanje: prognoza.MjeraBolje}}}}}}
	o := rm.obrazac("b", "B")
	if o.Tko != "Iva Proba" || o.Kad != "08:00" || o.Pripremljen != "08:01" || len(o.Napomene) != 1 ||
		o.Ucenje != "Račun je učio na 3.100 sati, na vodi od 12 do 250 cm." || o.Proba == nil || o.Proba.Kad != "08:02" {
		t.Errorf("obrazac pripremljenog nacrta: %+v", o)
	}
	if len(o.Redci) != 2 || o.Redci[0].Granica != "do 40 cm" || !o.Redci[1].BezRacuna || o.Doseg != 9 {
		t.Errorf("razine iz pripreme: %+v", o.Redci)
	}
}
