package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// postavaStadija je izmišljena letva Primjerska Luka s pragovima 300, 350 i
// 400 cm: dobro očitanje uređaja prije 5 h (398 cm, redovna obrana) i
// zadnje prije 1 h (412 cm, izvanredna obrana), uz provjeru kvara.
type postavaStadija struct {
	*postavaKvara
	luka     *models.Station
	prov     *service.ProvjeraKvara
	oznake   *repository.KvarUredjajaRepository
	zadnje   models.Reading
	sat, sad time.Time
}

func novaPostavaStadija(t *testing.T, kv *kvaroviZadani) *postavaStadija {
	t.Helper()
	p := novaPostavaKvara(t, kv)
	ctx := context.Background()
	luka := &models.Station{ID: uuid.New(), Code: "primjerska-luka", Name: "Primjerska Luka",
		Prep: models.Threshold{Cm: cmPtr(300)}, Regular: models.Threshold{Cm: cmPtr(350)}, Emergency: models.Threshold{Cm: cmPtr(400)}}
	if err := p.stanice.CreateStation(ctx, luka); err != nil {
		t.Fatal(err)
	}
	sad := time.Now()
	sat := sad.Truncate(time.Hour)
	dobro, zadnje := 398, 412
	ocitanja := []models.Reading{
		{ID: uuid.New(), StationID: luka.ID.String(), MeasuredAt: sat.Add(-5 * time.Hour), LevelCm: &dobro, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
		{ID: uuid.New(), StationID: luka.ID.String(), MeasuredAt: sat.Add(-time.Hour), LevelCm: &zadnje, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
	}
	if _, err := p.ocitanja.ImportBatch(ctx, ocitanja); err != nil {
		t.Fatal(err)
	}
	oznake := repository.NewKvarUredjajaRepository(p.baza, p.rec)
	prov := service.NovaProvjeraKvara(kv, oznake.ZaLetvu, p.ocitanja).UzPopise(oznake.PoLetvama, p.ocitanja)
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
	return &postavaStadija{postavaKvara: p, luka: luka, prov: prov, oznake: oznake, zadnje: ocitanja[1], sat: sat, sad: sad}
}

// oznaci stavlja ručnu oznaku kvara Primjerske Luke od prije 3 h.
func (p *postavaStadija) oznaci(t *testing.T) {
	t.Helper()
	k := &models.KvarUredjaja{Letva: p.luka.Code, Od: p.sat.Add(-3 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}
	if err := p.oznake.Oznaci(context.Background(), k, p.sad); err != nil {
		t.Fatal(err)
	}
}

// rucno upisuje ručno očitanje od prije pola sata (405 cm), usred kvara.
func (p *postavaStadija) rucno(t *testing.T) {
	t.Helper()
	cm := 405
	o := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad.Add(-30 * time.Minute), LevelCm: &cm,
		Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{o}); err != nil {
		t.Fatal(err)
	}
}

// prikazStadija je ono što o stadiju Primjerske Luke kaže svako mjesto u istom
// trenutku: kartica Vodostaji na naslovnoj i ona područja, popis letava,
// vrh i tablica stranice letve, izvješće letve i dokumenti (akt, izvješće
// o stanju, dnevnik), koji slučaj čitaju iz service.ProvjeraKvara.
type prikazStadija struct {
	naslovna, podrucje *RedakKartice
	popis              string // značka stadija u popisu
	vrh, vrhKvara      string // značka i rečenica na vrhu stranice
	uKvaru             int    // sivih značaka „u kvaru” u tablici
	izvjesce           [2]string
	dokument           service.StanjeOcitanja
}

var (
	znackaPopisaRe = regexp.MustCompile(`<span class="badge [^"]*ocitanja-faza">([^<]*)</span>`)
	vrhStraniceRe  = regexp.MustCompile(`(?s)<div class="letva-vrh">.*?letva-kad`)
	znackaRe       = regexp.MustCompile(`<span class="badge badge-[a-z-]+">([^<]*)</span>`)
	vrhKvaraRe     = regexp.MustCompile(`data-vrh-kvara><strong>([^<]*)</strong>`)
)

func (p *postavaStadija) prikaz(t *testing.T) prikazStadija {
	t.Helper()
	ctx := context.Background()
	var out prikazStadija
	pregled, err := p.h.readingService.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	letve := p.h.readingService.UzKvar(ctx, p.prov, pregled, nil)
	sad := time.Now()
	redak := func(k KarticaNaslovne) *RedakKartice {
		for i := range k.Redovi {
			if k.Redovi[i].Letva == p.luka.ID.String() {
				return &k.Redovi[i]
			}
		}
		return nil
	}
	out.naslovna = redak(karticaVodostaja(letve, bezPrije, sad))
	out.podrucje = redak(karticaVodostajaMjesta(letve, bezPrije, nil, "prazno", sad))

	if z := znackaPopisaRe.FindAllStringSubmatch(zoviKao(t, p.mux, "/readings"), -1); len(z) == 1 {
		out.popis = z[0][1]
	} else if len(z) > 1 {
		t.Fatalf("popis ima %d značaka stadija, a stadij ima samo Primjerska Luka", len(z))
	}
	stranica := zoviKao(t, p.mux, "/readings/station/"+p.luka.ID.String())
	if z := znackaRe.FindStringSubmatch(vrhStraniceRe.FindString(stranica)); z != nil {
		out.vrh = z[1]
	}
	if z := vrhKvaraRe.FindStringSubmatch(stranica); z != nil {
		out.vrhKvara = z[1]
	}
	out.uKvaru = strings.Count(stranica, "data-u-kvaru")

	r := httptest.NewRequest(http.MethodGet, "/readings/station/"+p.luka.ID.String(), nil)
	r.SetPathValue("id", p.luka.ID.String())
	admin := &models.User{ID: uuid.New(), Username: "uprava", FullName: "Uprava", IsGlobalAdmin: true, IsActive: true}
	c := context.WithValue(r.Context(), contextKeyUser, admin)
	c = context.WithValue(c, contextKeyPerms, &models.UserPermissions{IsGlobalAdmin: true, User: *admin})
	data, _, ok := p.h.podaciOcitanja(httptest.NewRecorder(), r.WithContext(c))
	if !ok {
		t.Fatal("podaci stranice letve")
	}
	iz := IzvjesceLetve{Ocitanja: data.Svi, KvarOcitanja: data.KvarOcitanja}
	for _, o := range data.Svi {
		if o.ID == p.zadnje.ID {
			out.izvjesce = [2]string{iz.stadijOcitanja(o), iz.napomenaOcitanja(o)}
		}
	}
	zadnje := data.Svi[0]
	// dokumenti gledaju kvarove svog razdoblja, ovdje zadnja 24 sata
	out.dokument = p.prov.Letve(ctx, p.luka, sad.Add(-24*time.Hour), sad).Za(zadnje)
	return out
}

// Odluke (23. 12. 2026.), „Stadij obrane kad je mjerni uređaj u kvaru”,
// uvjet 1: naslovna, popis letava, stranica letve i dokumenti u istom
// trenutku daju isti slučaj za istu letvu, za A, B i C i za ručno
// očitanje usred kvara (slučaj 0).
func TestStadijUzKvarIstiSvuda(t *testing.T) {
	t.Run("A: ručna oznaka, stadij iz zadnjeg dobrog", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaci(t)
		v := p.prikaz(t)
		for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
			if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Redovna obrana" || r.Vrijednost != "398 cm" ||
				!strings.HasSuffix(r.Sporedno, " · mjerni uređaj je u kvaru") || !r.Hitno {
				t.Errorf("%s: %+v", ime, r)
			}
		}
		if !strings.HasPrefix(v.popis, "Redovna obrana (iz očitanja ") || !strings.HasSuffix(v.popis, ", 398 cm)") {
			t.Errorf("popis: %q", v.popis)
		}
		if v.vrh != "Redovna obrana" || v.vrhKvara != "Mjerni uređaj je u kvaru." || v.uKvaru != 1 {
			t.Errorf("stranica letve: vrh %q, rečenica %q, sivih značaka %d", v.vrh, v.vrhKvara, v.uKvaru)
		}
		if v.izvjesce != [2]string{"", "mjerni uređaj je u kvaru"} {
			t.Errorf("izvješće letve: %q", v.izvjesce)
		}
		if v.dokument.Slucaj != service.KvarOznacen {
			t.Errorf("dokumenti: %+v", v.dokument)
		}
	})
	t.Run("B: prepoznat kvar, nije potvrđeno", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 412, Traje: true}}
		provjeriDodatak(t, p.prikaz(t), "nije potvrđeno", "Mjerni uređaj je vjerojatno u kvaru.", service.KvarNepotvrden)
	})
	t.Run("C: provjera ne radi, nije provjereno", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		provjeriDodatak(t, p.prikaz(t), "nije provjereno", "Provjera kvara trenutno ne radi.", service.KvarNeprovjeren)
	})
	t.Run("0: ručno očitanje usred kvara", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaci(t)
		p.rucno(t)
		v := p.prikaz(t)
		for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
			if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Izvanredna obrana" || r.Vrijednost != "405 cm" || strings.Contains(r.Sporedno, "kvar") {
				t.Errorf("%s: %+v", ime, r)
			}
		}
		if v.popis != "Izvanredna obrana" || v.vrh != "Izvanredna obrana" || v.vrhKvara != "" {
			t.Errorf("popis %q, vrh %q, rečenica %q", v.popis, v.vrh, v.vrhKvara)
		}
		// vrijednost uređaja pod oznakom ostaje u kvaru i uz ručno očitanje
		if v.uKvaru != 1 || v.izvjesce[0] != "" || v.dokument.Slucaj != service.BezKvara {
			t.Errorf("tablica %d, izvješće %q, dokumenti %+v", v.uKvaru, v.izvjesce, v.dokument)
		}
	})
}

// provjeriDodatak: u B i C stadij ostaje stadij zadnjeg očitanja
// (izvanredna obrana), s istim dodatkom na svakom mjestu.
func provjeriDodatak(t *testing.T, v prikazStadija, dodatak, recenica string, slucaj service.SlucajKvara) {
	t.Helper()
	want := "Izvanredna obrana · " + dodatak
	for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
		if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != want || r.Vrijednost != "412 cm" || !r.Hitno {
			t.Errorf("%s: %+v", ime, r)
		}
	}
	if v.popis != want || v.vrh != want || v.vrhKvara != recenica || v.uKvaru != 0 {
		t.Errorf("popis %q, vrh %q, rečenica %q, sivih %d", v.popis, v.vrh, v.vrhKvara, v.uKvaru)
	}
	if v.izvjesce != [2]string{want, ""} || v.dokument.Slucaj != slucaj {
		t.Errorf("izvješće %q, dokumenti %+v", v.izvjesce, v.dokument)
	}
}

// Naslovna u A: odlučuje samo zadnje dobro očitanje. Iznad praga i do 72 h
// letva je na kartici sa stadijem iz njega; od 72 h do 14 dana bez stadija
// i ne broji se; dobro ispod praga ili bez dobrog letve nema.
func TestNaslovnaKvarPoZadnjemDobrom(t *testing.T) {
	sad := time.Date(2026, 12, 23, 12, 0, 0, 0, models.Zagreb)
	letva := func(ime string, dobroPrije time.Duration, faza models.DefensePhase, ima bool) models.GaugeSummary {
		cm := 640
		g := models.GaugeSummary{Name: ime, StationID: ime, Phase: models.PhaseEmergency,
			Latest: &models.Reading{LevelCm: &cm, MeasuredAt: sad.Add(-time.Hour)}}
		g.Kvar = &models.StadijUzKvar{Oznacen: true, Razlog: service.RazlogKvaraOperatera, Faza: models.PhaseUnknown}
		if ima {
			d := 398
			g.Kvar.Dobro, g.Kvar.Faza = &models.Reading{LevelCm: &d, MeasuredAt: sad.Add(-dobroPrije)}, faza
		}
		return g
	}
	k := karticaVodostaja([]models.GaugeSummary{
		letva("Letva A", 4*24*time.Hour, models.PhaseRegular, true),
		letva("Letva B", 5*time.Hour, models.PhaseRegular, true),
		letva("Letva C", 5*time.Hour, models.PhaseNormal, true),
		letva("Letva D", 0, models.PhaseUnknown, false),
	}, bezPrije, sad)
	if len(k.Redovi) != 2 {
		t.Fatalf("redaka %d: %+v", len(k.Redovi), k.Redovi)
	}
	novo, staro := k.Redovi[0], k.Redovi[1]
	if novo.Glavno != "Letva B" || novo.Vrijednost != "398 cm" || !novo.Hitno || novo.Oznaka == nil || novo.Oznaka.Tekst != "Redovna obrana" ||
		novo.Sporedno != "07:00 · mjerni uređaj je u kvaru" {
		t.Errorf("dobro u 72 h: %+v", novo)
	}
	if staro.Glavno != "Letva A" || staro.Hitno || staro.Oznaka != nil || staro.Vrijednost != "—" ||
		staro.Sporedno != "nema dobrog očitanja u zadnja 3 dana · mjerni uređaj je u kvaru" {
		t.Errorf("dobro starije od 72 h: %+v", staro)
	}
}

// Uvjet 3: naslovna pamti pregled letava 30 s, ali ručnu oznaku i njezino
// brisanje vidi odmah.
func TestOznakaKvaraNaNaslovnojOdmah(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	pregleda := 0
	h := &DashboardHandler{}
	h.SetIzvori(IzvoriNaslovne{
		Letve: func(ctx context.Context) ([]models.GaugeSummary, error) {
			pregleda++
			return p.h.readingService.Overview(ctx)
		},
		UredjajiLetava: p.prov.UredjajiLetava,
		UzKvar: func(ctx context.Context, l []models.GaugeSummary, u map[string]service.UredjajLetve) []models.GaugeSummary {
			return p.h.readingService.UzKvar(ctx, p.prov, l, u)
		},
	})
	oznacena := func() bool {
		t.Helper()
		letve, err := h.letveUzKvar(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range letve {
			if g.StationID == p.luka.ID.String() {
				return g.Kvar != nil && g.Kvar.Oznacen
			}
		}
		t.Fatal("Primjerske Luke nema u pregledu")
		return false
	}
	if oznacena() {
		t.Fatal("letva bez oznake je u kvaru")
	}
	p.oznaci(t)
	if !oznacena() {
		t.Error("oznaka se ne vidi odmah")
	}
	oz, err := p.oznake.ZaLetvu(context.Background(), p.luka.Code)
	if err != nil || len(oz) != 1 {
		t.Fatal(oz, err)
	}
	if _, err := p.oznake.Obrisi(context.Background(), oz[0].ID); err != nil {
		t.Fatal(err)
	}
	if oznacena() {
		t.Error("obrisana oznaka se još vidi")
	}
	if pregleda != 1 {
		t.Errorf("pregled letava složen %d puta, a pamti se", pregleda)
	}
}

// Uvjet 5: rečenica o izuzetim letvama stoji jednom, ispod popisa, i samo
// kad ih na popisu ima; uz njihov stadij nikad ne piše „nije provjereno”.
func TestRecenicaIzuzetihIspodPopisa(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	if popis := zoviKao(t, p.mux, "/readings"); strings.Contains(popis, "data-bez-provjere") {
		t.Error("popis bez izuzetih letava ima rečenicu")
	}
	kv.izuzete = map[string]bool{"primjerska-luka": true}
	kv.greska = errors.New("baza je zaključana")
	popis := zoviKao(t, p.mux, "/readings")
	want := "Kvar mjernog uređaja ne provjerava se za 1 letvu na ovom popisu (elektrane i akumulacije): Primjerska Luka."
	if strings.Count(popis, "data-bez-provjere") != 1 || !strings.Contains(popis, want) || strings.Contains(popis, "nije provjereno") {
		t.Errorf("popis s izuzetom letvom: rečenica %d", strings.Count(popis, "data-bez-provjere"))
	}
	imena := []string{"A", "B", "C", "D", "E", "F", "G"}
	if r := recenicaIzuzetih(imena); r != "Kvar mjernog uređaja ne provjerava se za 7 letava na ovom popisu (elektrane i akumulacije): A, B, C, D, E i još 2." {
		t.Errorf("sedam izuzetih: %q", r)
	}
	if r := recenicaIzuzetih(imena[:3]); !strings.Contains(r, "za 3 letve ") {
		t.Errorf("tri izuzete: %q", r)
	}
}

// Uvjet 4: bez kvara popis, stranica letve i kartica Vodostaji ostaju znak
// po znak isti kao bez provjere kvara.
func TestBezKvaraIstiIzlaz(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	putanje := []string{"/readings", "/readings/station/" + p.luka.ID.String()}
	s := map[string]string{}
	for _, u := range putanje {
		s[u] = zoviKao(t, p.mux, u)
	}
	pregled, err := p.h.readingService.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sad := time.Now()
	uz := karticaVodostaja(p.h.readingService.UzKvar(context.Background(), p.prov, pregled, nil), bezPrije, sad)
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return nil })
	for _, u := range putanje {
		if bez := zoviKao(t, p.mux, u); bez != s[u] {
			t.Errorf("%s se razlikuje bez kvara", u)
		}
	}
	if bez := karticaVodostaja(pregled, bezPrije, sad); !reflect.DeepEqual(bez, uz) {
		t.Errorf("kartica Vodostaji:\n%+v\n%+v", uz.Redovi, bez.Redovi)
	}
}
