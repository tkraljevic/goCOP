package web

import (
	"context"
	"errors"
	"fmt"
	stdhtml "html"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/weather"
	webassets "gocop/web"
)

// listProba je dnevnik usluge s letvom Primjerovo na naslovnici, listom od
// 9. 10. 2026. i Open-Meteom koji test može pokvariti. Rute lista idu kroz
// pravi predložak. Letve, osobe i brojevi su izmišljeni.
type listProba struct {
	*uslugeProba
	ocitanja *repository.ReadingRepository
	stanice  *repository.StationRepository
	letva    *models.Station
	meteoNe  atomic.Bool
	osoba    *models.User
	j        *models.Journal
	put      string // adresa lista
}

func novaListProba(t *testing.T) *listProba {
	t.Helper()
	p := &listProba{uslugeProba: novaUslugeProba(t)}
	rec := ledger.New(p.baza, "test")
	p.stanice = repository.NewStationRepository(p.baza, rec)
	p.ocitanja = repository.NewReadingRepository(p.baza, rec)
	js := service.NewJournalService(p.journalRepo, p.stanice, p.ocitanja)
	js.SetImaoUlogu(p.users.ImaoUlogu)
	js.SetPovijestZaduzenja(p.users.PovijestZaduzenja)
	var poziva atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.meteoNe.Load() {
			http.Error(w, "nema", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"hourly":{"time":["%sT12:00"],"temperature_2m":[%d],"wind_speed_10m":[18],"surface_pressure":[1015],"precipitation":[0],"weather_code":[3]}}`,
			r.URL.Query().Get("start_date"), poziva.Add(1))
	}))
	t.Cleanup(srv.Close)
	js.SetWeather(&weather.Client{BaseURL: srv.URL, Archive: srv.URL})
	templatesFS, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	list, err := template.New("base.html").Funcs(templateFuncs()).ParseFS(templatesFS, DijeloviPredloska("dnevnik_list.html")...)
	if err != nil {
		t.Fatal(err)
	}
	odrzavanje := service.NewMaintenanceService(repository.NewMaintenanceRepository(p.baza, rec),
		repository.NewWatercourseRepository(p.baza, rec), repository.NewStructureRepository(p.baza, rec))
	h := NewJournalsHandler(js, p.users, odrzavanje, nil, nil, nil, nil, nil, nil, nil, nil, list, nil, nil, nil, nil)
	p.mux = http.NewServeMux()
	p.mux.HandleFunc("POST /dnevnici/{id}/listovi", h.HandleOpenSheet)
	p.mux.HandleFunc("GET /dnevnici/{id}/listovi/{sheet}", h.ShowSheet)
	p.mux.HandleFunc("POST /dnevnici/{id}/listovi/{sheet}/uvjeti", h.HandleSheetConditions)
	p.mux.HandleFunc("POST /dnevnici/{id}/listovi/{sheet}/vrijeme", h.HandleSheetWeather)

	p.letva = &models.Station{ID: uuid.New(), Code: "PRIMJER", Name: "Primjerovo"}
	if err := p.stanice.CreateStation(context.Background(), p.letva); err != nil {
		t.Fatal(err)
	}
	p.ocitaj(t, 7, 321)
	p.osoba = p.poslovodja(t, "mmarkic", "Marko Markić", "Primjer d.o.o.")
	p.j = p.dnevnik(t, 1, models.JournalKindMaintenanceA02, "A.02 Primjer d.o.o.", "Primjer d.o.o.", "", p.osoba)
	lat, lon := 45.5, 18.5
	p.j.Latitude, p.j.Longitude, p.j.Gauges = &lat, &lon, "PRIMJER"
	if err := p.journalRepo.SaveJournal(context.Background(), p.j); err != nil {
		t.Fatal(err)
	}
	w := p.posalji(t, "/dnevnici/"+p.j.ID+"/listovi", url.Values{"date": {"2026-10-09"}})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "/listovi/") {
		t.Fatalf("novi list: %d %s", w.Code, w.Header().Get("Location"))
	}
	p.put = w.Header().Get("Location")
	if got := p.obrazac(t).Get("water_levels"); got != "Primjerovo: 321 cm" {
		t.Fatalf("novi list: vodostaji %q", got)
	}
	return p
}

// ocitaj upisuje očitanje Primjerova 9. 10. 2026. u zadani sat
func (p *listProba) ocitaj(t *testing.T, sat, cm int) {
	t.Helper()
	if err := p.ocitanja.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: p.letva.ID.String(),
		MeasuredAt: time.Date(2026, 10, 9, sat, 0, 0, 0, models.Zagreb), LevelCm: &cm}); err != nil {
		t.Fatal(err)
	}
}

// posalji šalje obrazac u ime poslovođe
func (p *listProba) posalji(t *testing.T, put string, obrazac url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, put, strings.NewReader(obrazac.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return p.posluzi(t, r)
}

func (p *listProba) posluzi(t *testing.T, r *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	u, err := p.users.GetUserByID(p.osoba.ID)
	if err != nil || u == nil {
		t.Fatal(err)
	}
	c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, u), contextKeyPerms, models.NewUserPermissions(*u))
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r.WithContext(c))
	return w
}

var poljeListaVodostaji = regexp.MustCompile(`<input type="(?:text|hidden)"[^>]*name="(water_levels|vodostaji_prije|label)"[^>]*value="([^"]*)"`)

// obrazac su polja vodostaja i ekipe kakva ih pokazuje stranica lista
func (p *listProba) obrazac(t *testing.T) url.Values {
	t.Helper()
	w := p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("stranica lista: %d", w.Code)
	}
	v := url.Values{}
	for _, m := range poljeListaVodostaji.FindAllStringSubmatch(w.Body.String(), -1) {
		v.Set(m[1], stdhtml.UnescapeString(m[2]))
	}
	if _, ima := v["vodostaji_prije"]; !ima {
		t.Fatal("obrazac nema skriveno polje vodostaji_prije")
	}
	return v
}

// porukaLista je poruka uz preusmjeravanje (success ili error)
func porukaLista(t *testing.T, w *httptest.ResponseRecorder, vrsta string) string {
	t.Helper()
	if w.Code != http.StatusSeeOther {
		t.Fatalf("odgovor %d", w.Code)
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get(vrsta)
}

// Dežurni u polje upiše dojavljeni broj i odmah pritisne „Povuci vrijeme i
// vodostaje”. Broj ostaje, i kad Open-Meteo ne radi.
func TestUpisanBrojOstajeNakonPovuci(t *testing.T) {
	for _, meteoNe := range []bool{false, true} {
		p := novaListProba(t)
		p.ocitaj(t, 8, 340)
		p.meteoNe.Store(meteoNe)
		f := p.obrazac(t)
		f.Set("water_levels", "Primjerovo: 300 cm")
		w := p.posalji(t, p.put+"/vrijeme", f)
		if meteoNe {
			if m := porukaLista(t, w, "error"); !strings.HasPrefix(m, "Vodostaji su spremljeni, ali vremenske prilike nisu povučene") {
				t.Errorf("Open-Meteo ne radi: %q", m)
			}
		} else if m := porukaLista(t, w, "success"); !strings.Contains(m, "Vodostaji nisu mijenjani jer su možda upisani rukom") {
			t.Errorf("poruka: %q", m)
		}
		if got := p.obrazac(t).Get("water_levels"); got != "Primjerovo: 300 cm" {
			t.Errorf("Open-Meteo ne radi %v: na listu %q", meteoNe, got)
		}
	}
}

// Dežurni isprazni polje i pritisne „Povuci”: vodostaji su iz prve nova
// očitanja.
func TestIspraznjenoPoljeIzPrveDajeNovaOcitanja(t *testing.T) {
	p := novaListProba(t)
	f := p.obrazac(t)
	f.Set("water_levels", "Primjerovo: 300 cm")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success")
	p.ocitaj(t, 8, 340)
	f = p.obrazac(t)
	f.Set("water_levels", "")
	if m := porukaLista(t, p.posalji(t, p.put+"/vrijeme", f), "success"); m != "Vremenske prilike i vodostaji su osvježeni." {
		t.Errorf("poruka: %q", m)
	}
	if got := p.obrazac(t).Get("water_levels"); got != "Primjerovo: 340 cm" {
		t.Errorf("na listu %q", got)
	}
}

// Dežurni isprazni polje i pritisne „Povuci”. Kad povlačenje ne uspije ili
// za letve nema očitanja, poruka kaže da je polje prazno, a ne da je nešto
// spremljeno ili ostalo.
func TestIspraznjenoPoljePoruke(t *testing.T) {
	p := novaListProba(t)
	p.meteoNe.Store(true)
	f := p.obrazac(t)
	f.Set("water_levels", "")
	if m := porukaLista(t, p.posalji(t, p.put+"/vrijeme", f), "error"); !strings.HasPrefix(m, "Polje Vodostaji sad je prazno. Vremenske prilike i nova očitanja nisu povučeni: ") {
		t.Errorf("povlačenje ne uspije: %q", m)
	}
	if got := p.obrazac(t).Get("water_levels"); got != "" {
		t.Errorf("na listu %q", got)
	}

	p = novaListProba(t)
	prazna := &models.Station{ID: uuid.New(), Code: "PRAZNA", Name: "Praznovo"}
	if err := p.stanice.CreateStation(context.Background(), prazna); err != nil {
		t.Fatal(err)
	}
	p.j.Gauges = "PRAZNA"
	if err := p.journalRepo.SaveJournal(context.Background(), p.j); err != nil {
		t.Fatal(err)
	}
	f = p.obrazac(t)
	f.Set("water_levels", "")
	if m := porukaLista(t, p.posalji(t, p.put+"/vrijeme", f), "success"); m != "Vremenske prilike su osvježene. Polje Vodostaji sad je prazno jer za letve s naslovnice nema očitanja." {
		t.Errorf("bez očitanja: %q", m)
	}
}

// Obrazac otvoren ranije, u kojem je mijenjana samo ekipa, ne dira
// vodostaje koje je u međuvremenu netko upisao rukom ili povukao.
func TestStariObrazacNeDiraVodostaje(t *testing.T) {
	p := novaListProba(t)
	stari := p.obrazac(t)
	f := p.obrazac(t)
	f.Set("water_levels", "Primjerovo: 300 cm")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success")
	stari.Set("label", "druga ekipa")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", stari), "success")
	if got := p.obrazac(t); got.Get("water_levels") != "Primjerovo: 300 cm" || got.Get("label") != "druga ekipa" {
		t.Errorf("tuđi ručni broj: %v", got)
	}

	p = novaListProba(t)
	stari = p.obrazac(t)
	p.ocitaj(t, 8, 340)
	porukaLista(t, p.posalji(t, p.put+"/vrijeme", p.obrazac(t)), "success")
	stari.Set("label", "druga ekipa")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", stari), "success")
	p.ocitaj(t, 9, 350)
	if m := porukaLista(t, p.posalji(t, p.put+"/vrijeme", p.obrazac(t)), "success"); m != "Vremenske prilike i vodostaji su osvježeni." {
		t.Errorf("povučeni vodostaji ostali programski: %q", m)
	}
	if got := p.obrazac(t).Get("water_levels"); got != "Primjerovo: 350 cm" {
		t.Errorf("na listu %q", got)
	}

	// u starom obrascu rukom upisano 340, a program je 340 već upisao:
	// ostaje ručno
	p = novaListProba(t)
	stari = p.obrazac(t)
	p.ocitaj(t, 8, 340)
	porukaLista(t, p.posalji(t, p.put+"/vrijeme", p.obrazac(t)), "success")
	stari.Set("water_levels", "Primjerovo: 340 cm")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", stari), "success")
	p.ocitaj(t, 9, 350)
	if m := porukaLista(t, p.posalji(t, p.put+"/vrijeme", p.obrazac(t)), "success"); !strings.Contains(m, "Vodostaji nisu mijenjani jer su možda upisani rukom") {
		t.Errorf("rukom isto kao program: %q", m)
	}
	if got := p.obrazac(t).Get("water_levels"); got != "Primjerovo: 340 cm" {
		t.Errorf("rukom isto kao program, na listu %q", got)
	}
}

// Polje se smatra diranim samo kad se tekst, bez razmaka, razlikuje od
// prikazanog; obrazac bez skrivenog polja uspoređuje se s listom, a zahtjev
// bez polja Vodostaji ih nije dirao.
func TestVodostajiObrasca(t *testing.T) {
	for _, s := range []struct {
		obrazac string
		tekst   string
		dirani  bool
	}{
		{"water_levels=+Primjerovo%3A%0D%0A321+++cm+&vodostaji_prije=Primjerovo%3A+321+cm", "Primjerovo:\r\n321   cm", false},
		{"water_levels=Primjerovo%3A+300+cm&vodostaji_prije=Primjerovo%3A+321+cm", "Primjerovo: 300 cm", true},
		{"water_levels=&vodostaji_prije=Primjerovo%3A+321+cm", "", true},
		{"water_levels=Primjerovo%3A+340+cm", "Primjerovo: 340 cm", false},
		{"water_levels=Primjerovo%3A+321+cm", "Primjerovo: 321 cm", true},
		{"label=ekipa", "Primjerovo: 340 cm", false},
		// preglednik iz tekstnog polja izbaci prijelom retka, iz skrivenog ne
		{"water_levels=Primjerovo%3A+321+cm%2CDrugo%3A+5+cm&vodostaji_prije=Primjerovo%3A+321+cm%2C%0D%0ADrugo%3A+5+cm", "Primjerovo: 321 cm,Drugo: 5 cm", false},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(s.obrazac))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if tekst, dirani := vodostajiObrasca(r, "Primjerovo: 340 cm"); tekst != s.tekst || dirani != s.dirani {
			t.Errorf("%s: %q %v", s.obrazac, tekst, dirani)
		}
	}
}

// Broj osoblja 1.5 ili -2 nije prazan redak: spremanje se odbije s
// razlogom, a redak osoblja koji je na listu ostaje. Prazan broj i nula
// redak i dalje miču.
func TestNeispravanBrojOsobljaNeBriseRedak(t *testing.T) {
	p := novaListProba(t)
	f := p.obrazac(t)
	f.Set("staff_name", "STROJAR")
	f.Set("staff_n", "2")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success")
	osoblje := func() string {
		w := p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
		m := regexp.MustCompile(`name="staff_name" value="([^"]*)"[^<]*</div><div class="form-group"><label class="form-label">Broj</label><input type="number" min="0" name="staff_n" value="([^"]*)"`).FindStringSubmatch(w.Body.String())
		if m == nil {
			return ""
		}
		return m[1] + " " + m[2]
	}
	if got := osoblje(); got != "STROJAR 2" {
		t.Fatalf("osoblje nakon spremanja: %q", got)
	}
	for _, broj := range []string{"1.5", "-2", "dva", "1000000", "99999999999999999999999", "-99999999999999999999999"} {
		f.Set("staff_n", broj)
		f.Set("label", "košnja")
		m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "error")
		want := "Uvjeti nisu spremljeni: broj osoba uz „STROJAR” mora biti cijeli broj, 0 ili veći, a upisano je „" + broj + "”. Ispravi broj i spremi ponovno."
		if broj == "1000000" || broj == "99999999999999999999999" {
			want = "Uvjeti nisu spremljeni: broj osoba uz „STROJAR” može biti najviše 999.999, a upisano je „" + broj + "”. Ispravi broj i spremi ponovno."
		}
		if m != want {
			t.Errorf("%s: poruka %q", broj, m)
		}
		if got := osoblje(); got != "STROJAR 2" {
			t.Errorf("%s: osoblje na listu %q", broj, got)
		}
		if got := p.obrazac(t).Get("label"); got != "" {
			t.Errorf("%s: odbijeno spremanje ipak je spremilo naslov %q", broj, got)
		}
	}
	f.Set("machine_name", "TRIMER")
	f.Set("machine_n", "0,5")
	f.Set("staff_n", "2")
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "error"); !strings.Contains(m, "broj komada uz „TRIMER”") {
		t.Errorf("strojevi: %q", m)
	}
	// oprema na komade: 15.000 vreća se sprema
	f.Set("machine_name", "VREĆE")
	f.Set("machine_n", "15000")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success")
	w := p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
	if !regexp.MustCompile(`name="machine_name" value="VREĆE"[^<]*</div><div class="form-group"><label class="form-label">Komada</label><input type="number" min="0" name="machine_n" value="15000" max="999999"`).MatchString(w.Body.String()) {
		t.Error("15.000 vreća nije na listu")
	}
	// dva ista naziva: ni zbroj ne smije prijeći granicu
	f["machine_name"], f["machine_n"] = []string{"VREĆE", "vreće"}, []string{"600000", "500000"}
	if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "error"); m != "Uvjeti nisu spremljeni: broj komada uz „VREĆE” može biti najviše 999.999, a upisano je „1100000”. Ispravi broj i spremi ponovno." {
		t.Errorf("zbroj istih naziva: %q", m)
	}
	// naziv s dvotočkom ostaje na listu
	f["machine_name"], f["machine_n"] = []string{"BAGER: veliki"}, []string{"2"}
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success")
	w = p.posluzi(t, httptest.NewRequest(http.MethodGet, p.put, nil))
	if !strings.Contains(w.Body.String(), `name="machine_name" value="BAGER: veliki"`) {
		t.Error("naziv s dvotočkom nije na listu")
	}
	f.Set("machine_n", "")
	f.Set("staff_n", "")
	porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success")
	if got := osoblje(); got != "" {
		t.Errorf("prazan broj miče redak, a ostalo je %q", got)
	}
}

// Greška koja nije neispravan broj ide u poruku kakva jest, a neispravan
// broj kao greška kaže uz koji redak je.
func TestPorukaBrojaBezRetka(t *testing.T) {
	if got := porukaBroja("broj osoba", errors.New("obrazac je prazan")); got != "Uvjeti nisu spremljeni: obrazac je prazan" {
		t.Errorf("poruka: %q", got)
	}
	if got := (losBroj{naziv: "STROJAR", broj: "dva"}).Error(); got != "neispravan broj uz STROJAR: dva" {
		t.Errorf("greška: %q", got)
	}
}

// Krivo utipkan broj u temperaturu, vjetar, tlak ili oborine na listu A.02
// ili A.03 ne briše staru vrijednost i ništa ne sprema; poruka kaže koje
// polje ne valja i što je u njemu pisalo. Prazno polje i dalje briše vrijednost.
func TestNeispravnePrilikeNeBrisuStareVrijednosti(t *testing.T) {
	for _, vrsta := range []string{models.JournalKindMaintenanceA02, models.JournalKindMaintenanceA03} {
		t.Run(vrsta, func(t *testing.T) {
			p := novaListProba(t)
			if vrsta == models.JournalKindMaintenanceA03 {
				p.j.Kind = models.JournalKindMaintenanceA03
				if err := p.journalRepo.SaveJournal(context.Background(), p.j); err != nil {
					t.Fatal(err)
				}
			}
			// Početne ispravne vrijednosti svih pet polja prilika
			f := p.obrazac(t)
			f.Set("temperature", "18")
			f.Set("wind_from", "3")
			f.Set("wind_to", "7")
			f.Set("pressure", "1015")
			f.Set("precipitation", "2,5")
			f.Set("weather_edited", "1")
			if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", f), "success"); m == "" {
				t.Fatal("početne prilike nisu spremljene")
			}
			sheetID := p.put[strings.LastIndex(p.put, "/")+1:]
			ucitaj := func() *models.JournalSheet {
				t.Helper()
				sh, err := p.journalRepo.GetSheet(context.Background(), sheetID)
				if err != nil || sh == nil {
					t.Fatalf("učitavanje lista: %v", err)
				}
				return sh
			}

			for _, s := range []struct {
				kljuc, unos, naziv string
			}{
				{"temperature", "18°C", "Temperatura"},
				{"wind_from", "tri", "Vjetar od"},
				{"wind_to", "7 m/s", "Vjetar do"},
				{"pressure", "1015 hPa", "Tlak"},
				{"precipitation", "2,5,1", "Oborine"},
			} {
				krivo := p.obrazac(t)
				krivo.Set("temperature", "18")
				krivo.Set("wind_from", "3")
				krivo.Set("wind_to", "7")
				krivo.Set("pressure", "1015")
				krivo.Set("precipitation", "2,5")
				krivo.Set("label", "ne smije se spremiti")
				krivo.Set(s.kljuc, s.unos)
				m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", krivo), "error")
				want := "Uvjeti nisu spremljeni: u polju „" + s.naziv + "” piše „" + s.unos + "”, a to nije broj. Ispravi to polje i spremi ponovno."
				if m != want {
					t.Errorf("%s=%q: poruka %q, želim %q", s.kljuc, s.unos, m, want)
				}
				sh := ucitaj()
				if sh.Label != "" {
					t.Errorf("%s: odbijeno spremanje je promijenilo ekipu u %q", s.kljuc, sh.Label)
				}
				if sh.Temperature == nil || *sh.Temperature != 18 ||
					sh.WindFrom == nil || *sh.WindFrom != 3 ||
					sh.WindTo == nil || *sh.WindTo != 7 ||
					sh.Pressure == nil || *sh.Pressure != 1015 ||
					sh.Precipitation == nil || *sh.Precipitation != 2.5 {
					t.Errorf("%s: stare vrijednosti su promijenjene: T=%v W=%v..%v P=%v R=%v",
						s.kljuc, sh.Temperature, sh.WindFrom, sh.WindTo, sh.Pressure, sh.Precipitation)
				}
			}

			// Namjerno ispražnjena polja brišu vrijednosti
			prazno := p.obrazac(t)
			prazno.Set("temperature", "")
			prazno.Set("wind_from", "")
			prazno.Set("wind_to", "")
			prazno.Set("pressure", "")
			prazno.Set("precipitation", "")
			if m := porukaLista(t, p.posalji(t, p.put+"/uvjeti", prazno), "success"); m == "" {
				t.Fatal("prazna polja nisu spremljena")
			}
			sh := ucitaj()
			if sh.Temperature != nil || sh.WindFrom != nil || sh.WindTo != nil || sh.Pressure != nil || sh.Precipitation != nil {
				t.Errorf("prazna polja nisu obrisala vrijednosti: T=%v W=%v..%v P=%v R=%v",
					sh.Temperature, sh.WindFrom, sh.WindTo, sh.Pressure, sh.Precipitation)
			}
		})
	}
}

// uvjetiIzObrasca: prazna ili nečitljiva ocjena znači neocijenjeno (0), a
// brojčana se prenosi bez promjene.
func TestUvjetiIzObrascaOcjena(t *testing.T) {
	sh := &models.JournalSheet{Rating: 2}
	for _, s := range []struct {
		unos string
		zeli int
	}{
		{"", 0},
		{"0", 0},
		{"3", 3},
		{"abc", 0},
	} {
		v := url.Values{"rating": {s.unos}}
		r := httptest.NewRequest(http.MethodPost, "/uvjeti", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		ob, err := uvjetiIzObrasca(r, sh)
		if err != nil {
			t.Fatalf("rating=%q: neočekivana greška: %v", s.unos, err)
		}
		if ob.List.Rating != s.zeli {
			t.Errorf("rating=%q: dobiveno %d, želim %d", s.unos, ob.List.Rating, s.zeli)
		}
	}
}
