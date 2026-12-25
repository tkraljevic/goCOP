package web

import (
	"context"
	"errors"
	"fmt"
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

// oznaciOd stavlja otvorenu ručnu oznaku kvara Primjerske Luke od od.
func (p *postavaStadija) oznaciOd(t *testing.T, od time.Time) {
	t.Helper()
	k := &models.KvarUredjaja{Letva: p.luka.Code, Od: od, Oznacio: "Ana Anić", Razlog: "uređaj ne šalje"}
	if err := p.oznake.Oznaci(context.Background(), k, p.sad); err != nil {
		t.Fatal(err)
	}
}

// unatrag pomiče očitanja Primjerske Luke za d u prošlost: uređaj od tada
// šuti.
func (p *postavaStadija) unatrag(t *testing.T, d time.Duration) {
	t.Helper()
	ctx := context.Background()
	rds, err := p.ocitanja.List(ctx, repository.ReadingFilter{StationID: p.luka.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.baza.Exec(`DELETE FROM readings WHERE station_id = ?`, p.luka.ID.String()); err != nil {
		t.Fatal(err)
	}
	for i := range rds {
		rds[i].ID, rds[i].MeasuredAt = uuid.New(), rds[i].MeasuredAt.Add(-d)
		if rds[i].MeasuredAt.Equal(p.zadnje.MeasuredAt.Add(-d)) {
			p.zadnje = rds[i]
		}
	}
	if _, err := p.ocitanja.ImportBatch(ctx, rds); err != nil {
		t.Fatal(err)
	}
}

// cekanjeZadano: vrijednosti uređaja čekaju ručno očitanje od od.
type cekanjeZadano struct{ od time.Time }

func (c cekanjeZadano) CekanjeRucnog(context.Context, string, time.Time) (models.CekanjeRucnog, error) {
	return models.CekanjeRucnog{Od: c.od}, nil
}

// cekaRucno: vrijednosti uređaja Primjerske Luke čekaju ručno očitanje od
// prije 2 h.
func (p *postavaStadija) cekaRucno(kv *kvaroviZadani) {
	p.prov = service.NovaProvjeraKvara(kv, p.oznake.ZaLetvu, cekanjeZadano{od: p.sat.Add(-2 * time.Hour)}).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return p.prov })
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
	okvir              bool   // okvir prepoznatog kvara na vrhu stranice
	izvjesce           [2]string
	stranica           string                 // cijela stranica letve
	izvjesceLetve      IzvjesceLetve          // izvješće letve (Excel), za stadij svakog očitanja
	dokument           service.StanjeOcitanja // slučaj zadnjeg očitanja u dokumentima
	trenutak           service.StanjeOcitanja // slučaj dokumenta sada, i bez očitanja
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
	out.stranica = stranica
	out.okvir = strings.Contains(stranica, "data-kvar-mjerila")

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
	out.izvjesceLetve = iz
	for _, o := range data.Svi {
		if o.ID == p.zadnje.ID {
			out.izvjesce = [2]string{iz.stadijOcitanja(o), iz.napomenaOcitanja(o)}
		}
	}
	zadnje := data.Svi[0]
	// dokumenti gledaju kvarove svog razdoblja, ovdje zadnja 24 sata
	k := p.prov.Letve(ctx, p.luka, sad.Add(-24*time.Hour), sad)
	out.dokument, out.trenutak = k.Za(zadnje), k.UTrenutku(sad)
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
	t.Run("A: čekanje ručnog iz baze, pa oznaka od zadnjeg sata", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		ctx := context.Background()
		if _, err := p.baza.Exec(`UPDATE stations SET javni_uvoz = 1, javni_url = 'https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=1' WHERE id = ?`, p.luka.ID.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := p.baza.Exec(`DELETE FROM readings WHERE station_id = ?`, p.luka.ID.String()); err != nil {
			t.Fatal(err)
		}
		rucno, uredjaj := 398, 120
		rds := []models.Reading{{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-4*time.Hour + 10*time.Minute), LevelCm: &rucno,
			Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}}
		for h := 4; h >= 1; h-- {
			rds = append(rds, models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-time.Duration(h) * time.Hour),
				LevelCm: &uredjaj, Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"})
		}
		if _, err := p.ocitanja.ImportBatch(ctx, rds); err != nil {
			t.Fatal(err)
		}
		if c, err := p.ocitanja.CekanjeRucnog(ctx, p.luka.Code, time.Now()); err != nil || !c.Ceka() {
			t.Fatalf("uređaj ne čeka ručno očitanje (%+v, %v); test ne bi ništa dokazao", c, err)
		}
		p.zadnje = rds[len(rds)-1]
		p.oznaciOd(t, p.sat.Add(-time.Hour))
		// vrijednosti uređaja između ručnog i oznake čekaju ručno (B), pa
		// zadnje dobro je ručnih 398 cm
		zadnjeDobro(t, p.prikaz(t), "Redovna obrana", "398 cm", "")
	})
	t.Run("A: prepoznat kvar, pa oznaka", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		stoji := 412
		var rds []models.Reading
		for h := 4; h >= 2; h-- {
			rds = append(rds, models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-time.Duration(h) * time.Hour),
				LevelCm: &stoji, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
		}
		if _, err := p.ocitanja.ImportBatch(context.Background(), rds); err != nil {
			t.Fatal(err)
		}
		// uređaj stoji od prije 4 h; oznaka od prije 1 h kvar prekida, pa
		// ga prepoznavanje daje samo za razdoblje
		kv.prestali = map[string][]plato.Kvar{p.luka.Code: {{Vrsta: plato.Zaglavljen, Od: p.sat.Add(-4 * time.Hour), Do: p.sat.Add(-time.Hour), Cm: 412}}}
		p.oznaciOd(t, p.sat.Add(-time.Hour))
		zadnjeDobro(t, p.prikaz(t), "Redovna obrana", "398 cm", "")
	})
	t.Run("A: provjera ne radi, stadij ostaje", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		p.oznaci(t)
		zadnjeDobro(t, p.prikaz(t), "Redovna obrana", "398 cm", " · nije provjereno")
	})
	t.Run("A: zadnje dobro se ne da pročitati", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.prov.UzPopise(p.oznake.PoLetvama, dobraSGreskom{})
		p.oznaci(t)
		v := p.prikaz(t)
		// letva ne nestane bez riječi, a stadij se ne zna
		for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
			if r == nil || r.Oznaka != nil || r.Vrijednost != "—" || r.Sporedno != "nije provjereno · mjerni uređaj je u kvaru" {
				t.Errorf("%s: %+v", ime, r)
			}
		}
	})
	t.Run("A: stanje kvara ne stigne na vrijeme", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		spori := &sporaMjerila{kvaroviZadani: kv, pusti: make(chan struct{})}
		defer close(spori.pusti)
		p.prov = service.NovaProvjeraKvara(spori, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
		p.oznaci(t)
		rok := service.RokUredjaja
		service.RokUredjaja = 50 * time.Millisecond
		t.Cleanup(func() { service.RokUredjaja = rok })
		pregled, err := p.h.readingService.Overview(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		pocetak := time.Now()
		letve := p.h.readingService.UzKvar(context.Background(), p.prov, pregled, nil)
		if d := time.Since(pocetak); d > time.Second {
			t.Errorf("popis je čekao %v", d)
		}
		r := redakLuke(karticaVodostaja(letve, bezPrije, time.Now()), p.luka)
		if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Redovna obrana · nije provjereno" || r.Vrijednost != "398 cm" {
			t.Errorf("naslovna: %+v", r)
		}
	})
	t.Run("B: prepoznat kvar, nije potvrđeno", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 412, Traje: true}}
		v := p.prikaz(t)
		// isto piše u okviru prepoznatog kvara, pa rečenice ispod stadija nema
		provjeriDodatak(t, v, "nije potvrđeno", "", service.KvarNepotvrden)
		if !v.okvir {
			t.Error("stranica letve nema okvir prepoznatog kvara")
		}
	})
	t.Run("B: izuzeta letva čeka ručno očitanje", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.izuzete = map[string]bool{p.luka.Code: true}
		p.cekaRucno(kv)
		v := p.prikaz(t)
		// okvira prepoznatog kvara nema, pa rečenica ostaje
		provjeriDodatak(t, v, "nije potvrđeno", "Mjerni uređaj čeka ručno očitanje.", service.KvarNepotvrden)
		if v.okvir || v.dokument.Razlog != service.RazlogCekanjaRucnog || v.trenutak.Slucaj != service.KvarNepotvrden {
			t.Errorf("okvir %v, dokumenti %+v, trenutak %+v", v.okvir, v.dokument, v.trenutak)
		}
	})
	t.Run("B: ranije dobro očitanje se ne uzima", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 412, Traje: true}}
		v := p.prikaz(t)
		// stadij ostaje stadij zadnjeg očitanja, a ne onaj od 398 cm prije kvara
		provjeriDodatak(t, v, "nije potvrđeno", "", service.KvarNepotvrden)
		// ni akt ne uzima sam ranije očitanje
		akt := service.NewAktService(repository.NewAktiRepository(p.baza, p.rec), p.stanice, nil, nil, p.ocitanja, nil, nil, "test")
		akt.SetProvjeraKvara(p.prov)
		izbor, err := akt.IzborOcitanja(context.Background(), p.luka, 0)
		if err != nil || izbor.Zadano != -1 || izbor.BezZadanog.Slucaj != service.KvarNepotvrden {
			t.Errorf("akt: zadano %d uz %+v, %v", izbor.Zadano, izbor.BezZadanog, err)
		}
	})
	t.Run("0: kvar koji je prestao", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.prestali = map[string][]plato.Kvar{p.luka.Code: {{Vrsta: plato.Zaglavljen, Od: p.sat.Add(-4 * time.Hour), Do: p.sat.Add(-2 * time.Hour), Cm: 398}}}
		stoji := 398
		lazni := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-3 * time.Hour), LevelCm: &stoji,
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
		if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{lazni}); err != nil {
			t.Fatal(err)
		}
		v := p.prikaz(t)
		bezKvara(t, v, "412 cm")
		// sat iz kvara koji je prestao ostaje nepotvrđen u tablici i u Excelu
		if n := strings.Count(v.stranica, "Redovna obrana · nije potvrđeno"); n != 1 {
			t.Errorf("tablica: %d sati „nije potvrđeno”", n)
		}
		for _, o := range v.izvjesceLetve.Ocitanja {
			if s := v.izvjesceLetve.stadijOcitanja(o); (o.ID == lazni.ID) != (s == "Redovna obrana · nije potvrđeno") {
				t.Errorf("Excel, očitanje u %v: %q", o.MeasuredAt, s)
			}
		}
	})
	t.Run("A: označeni uređaj koji šuti", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaciOd(t, p.sat)
		v := p.prikaz(t)
		// zadnje očitanje je prije oznake, pa je ono zadnje dobro, ali
		// svako mjesto zna da je uređaj u kvaru
		for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
			if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Izvanredna obrana" || r.Vrijednost != "412 cm" ||
				!strings.HasSuffix(r.Sporedno, " · mjerni uređaj je u kvaru") || !r.Hitno {
				t.Errorf("%s: %+v", ime, r)
			}
		}
		if !strings.HasPrefix(v.popis, "Izvanredna obrana (iz očitanja ") || v.vrh != "Izvanredna obrana" || v.vrhKvara != "Mjerni uređaj je u kvaru." {
			t.Errorf("popis %q, vrh %q, rečenica %q", v.popis, v.vrh, v.vrhKvara)
		}
		if v.uKvaru != 0 || v.dokument.Slucaj != service.BezKvara || v.trenutak.Slucaj != service.KvarOznacen {
			t.Errorf("tablica %d, dokument %+v, trenutak %+v", v.uKvaru, v.dokument, v.trenutak)
		}
	})
	t.Run("A: označeni uređaj šuti 4 dana, 13 dana, pa 15 dana", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.unatrag(t, 4*24*time.Hour)
		p.oznaciOd(t, p.sat.Add(-4*24*time.Hour))
		// stadij iz zadnjeg dobrog vrijedi 14 dana, isto kao na popisu i na
		// stranici letve, a uz vodostaj piše datum
		for _, dana := range []int{4, 13} {
			if dana == 13 {
				p.unatrag(t, 9*24*time.Hour)
			}
			v := p.prikaz(t)
			for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
				if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Izvanredna obrana" || r.Vrijednost != "412 cm" || !r.Hitno || !r.Staro ||
					!strings.HasSuffix(r.Sporedno, " · mjerni uređaj je u kvaru") {
					t.Errorf("%d dana, %s: %+v", dana, ime, r)
				}
			}
			if !strings.HasPrefix(v.popis, "Izvanredna obrana (iz očitanja ") || v.vrh != "Izvanredna obrana" {
				t.Errorf("%d dana: popis %q, vrh %q", dana, v.popis, v.vrh)
			}
		}
		p.unatrag(t, 2*24*time.Hour)
		if v := p.prikaz(t); v.naslovna != nil || v.podrucje != nil {
			t.Errorf("15 dana: naslovna %+v, područje %+v", v.naslovna, v.podrucje)
		}
	})
	t.Run("0: ručno očitanje poslije oznake uređaja koji šuti", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaciOd(t, p.sat)
		cm := 405
		o := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad, LevelCm: &cm,
			Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
		if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{o}); err != nil {
			t.Fatal(err)
		}
		bezKvara(t, p.prikaz(t), "405 cm")
	})
	t.Run("0: ručno očitanje kad provjera ne radi", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		p.rucno(t)
		bezKvara(t, p.prikaz(t), "405 cm")
	})
	t.Run("C: provjera ne radi, nije provjereno", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		provjeriDodatak(t, p.prikaz(t), "nije provjereno", "Kvar mjernog uređaja nije provjeren.", service.KvarNeprovjeren)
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

// Kad se ručne oznake ne daju pročitati, letva iznad praga je slučaj C:
// stadij ostaje uz „nije provjereno” na popisu, naslovnoj i stranici letve.
func TestGreskaOznakaDajeC(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	sve := func(context.Context) (map[string][]models.KvarUredjaja, error) {
		return nil, errors.New("baza je zaključana")
	}
	oznake := func(context.Context, string) ([]models.KvarUredjaja, error) {
		return nil, errors.New("baza je zaključana")
	}
	prov := service.NovaProvjeraKvara(&kvaroviZadani{}, oznake, p.ocitanja).UzPopise(sve, p.ocitanja)
	p.prov = prov
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
	v := p.prikaz(t)
	if v.popis != "Izvanredna obrana · nije provjereno" || v.vrh != "Izvanredna obrana · nije provjereno" {
		t.Errorf("popis %q, vrh %q", v.popis, v.vrh)
	}
	if v.naslovna == nil || v.naslovna.Oznaka == nil || v.naslovna.Oznaka.Tekst != "Izvanredna obrana · nije provjereno" {
		t.Errorf("naslovna: %+v", v.naslovna)
	}
}

// zadnjeDobro: u A svako mjesto pokazuje stadij i broj zadnjeg dobrog
// očitanja, uz isti dodatak.
func zadnjeDobro(t *testing.T, v prikazStadija, stadij, broj, dodatak string) {
	t.Helper()
	for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
		if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != stadij+dodatak || r.Vrijednost != broj ||
			!strings.HasSuffix(r.Sporedno, " · mjerni uređaj je u kvaru") || !r.Hitno {
			t.Errorf("%s: %+v", ime, r)
		}
	}
	if !strings.HasPrefix(v.popis, stadij+" (iz očitanja ") || !strings.HasSuffix(v.popis, ", "+broj+")"+dodatak) {
		t.Errorf("popis: %q", v.popis)
	}
	if v.vrh != stadij+dodatak || v.vrhKvara != "Mjerni uređaj je u kvaru." {
		t.Errorf("stranica letve: vrh %q, rečenica %q", v.vrh, v.vrhKvara)
	}
}

// redakLuke je redak Primjerske Luke na kartici; nil kad ga nema.
func redakLuke(k KarticaNaslovne, luka *models.Station) *RedakKartice {
	for i := range k.Redovi {
		if k.Redovi[i].Letva == luka.ID.String() {
			return &k.Redovi[i]
		}
	}
	return nil
}

// dobraSGreskom: zadnje dobro očitanje se ne da pročitati.
type dobraSGreskom struct{}

func (dobraSGreskom) ZadnjeZaStadijGdje(context.Context, string, time.Time, func(models.Reading) bool) (*models.Reading, error) {
	return nil, errors.New("baza je zaključana")
}

func (dobraSGreskom) LetveIznadPragaOd(context.Context, time.Time) (map[string]bool, error) {
	return nil, errors.New("baza je zaključana")
}

// sporaMjerila: kvarovi razdoblja stignu tek kad test pusti; uz samo
// samo za tu letvu.
type sporaMjerila struct {
	*kvaroviZadani
	pusti chan struct{}
	samo  string
}

func (s *sporaMjerila) KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]plato.Kvar, error) {
	if s.samo != "" && sifra != s.samo {
		return s.kvaroviZadani.KvaroviRazdoblja(ctx, sifra, od, do)
	}
	select {
	case <-s.pusti:
	case <-ctx.Done():
	}
	return s.kvaroviZadani.KvaroviRazdoblja(ctx, sifra, od, do)
}

// Stanje označene letve koje je stiglo u prvom prolazu popisa ostaje i u
// drugom, iako je rok potrošila druga označena letva.
func TestPopisPamtiStanjeOznacenih(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	ctx := context.Background()
	brod := &models.Station{ID: uuid.New(), Code: "primjerski-brod", Name: "Primjerski Brod",
		Prep: models.Threshold{Cm: cmPtr(300)}, Regular: models.Threshold{Cm: cmPtr(350)}, Emergency: models.Threshold{Cm: cmPtr(400)}}
	if err := p.stanice.CreateStation(ctx, brod); err != nil {
		t.Fatal(err)
	}
	dobro, uKvaru := 360, 380
	if _, err := p.ocitanja.ImportBatch(ctx, []models.Reading{
		{ID: uuid.New(), StationID: brod.ID.String(), MeasuredAt: p.sat.Add(-5 * time.Hour), LevelCm: &dobro, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
		{ID: uuid.New(), StationID: brod.ID.String(), MeasuredAt: p.sat.Add(-time.Hour), LevelCm: &uKvaru, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := p.oznake.Oznaci(ctx, &models.KvarUredjaja{Letva: brod.Code, Od: p.sat.Add(-3 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}, p.sad); err != nil {
		t.Fatal(err)
	}
	spori := &sporaMjerila{kvaroviZadani: kv, pusti: make(chan struct{}), samo: p.luka.Code}
	defer close(spori.pusti)
	prov := service.NovaProvjeraKvara(spori, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
	p.oznaci(t)
	rok := service.RokUredjaja
	service.RokUredjaja = 200 * time.Millisecond
	t.Cleanup(func() { service.RokUredjaja = rok })
	popis := zoviKao(t, p.mux, "/readings")
	_, poslije, _ := strings.Cut(popis, "Primjerski Brod")
	z := znackaPopisaRe.FindStringSubmatch(poslije)
	if z == nil || !strings.HasPrefix(z[1], "Redovna obrana (iz očitanja ") || strings.Contains(z[1], "nije provjereno") {
		t.Errorf("Primjerski Brod: %q", z)
	}
}

// sporaSvaMjerila: ni stanje uređaja ne stigne dok test ne pusti.
type sporaSvaMjerila struct{ sporaMjerila }

func (s *sporaSvaMjerila) Stanje(ctx context.Context, sifra string) (*plato.Kvar, error) {
	select {
	case <-s.pusti:
	case <-ctx.Done():
	}
	return s.kvaroviZadani.Stanje(ctx, sifra)
}

// bezKvara: zadnje očitanje je dobro i svako mjesto pokazuje njegov stadij
// (izvanredna obrana) bez dodatka i bez rečenice.
func bezKvara(t *testing.T, v prikazStadija, vrijednost string) {
	t.Helper()
	for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
		if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != "Izvanredna obrana" || r.Vrijednost != vrijednost || strings.Contains(r.Sporedno, "kvar") {
			t.Errorf("%s: %+v", ime, r)
		}
	}
	if v.popis != "Izvanredna obrana" || v.vrh != "Izvanredna obrana" || v.vrhKvara != "" {
		t.Errorf("popis %q, vrh %q, rečenica %q", v.popis, v.vrh, v.vrhKvara)
	}
	if v.izvjesce[1] != "" || v.dokument.Slucaj != service.BezKvara {
		t.Errorf("izvješće %q, dokumenti %+v", v.izvjesce, v.dokument)
	}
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

// Naslovna u A: odlučuje samo zadnje dobro očitanje. Kad je iznad praga,
// letva je na kartici sa stadijem iz njega i broji se, i kad je staro
// nekoliko dana (tada uz sat piše i datum); dobro ispod praga ili bez
// dobrog letve nema.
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
	staro, novo := k.Redovi[0], k.Redovi[1]
	if novo.Glavno != "Letva B" || novo.Vrijednost != "398 cm" || !novo.Hitno || novo.Oznaka == nil || novo.Oznaka.Tekst != "Redovna obrana" ||
		novo.Sporedno != "07:00 · mjerni uređaj je u kvaru" {
		t.Errorf("dobro u 72 h: %+v", novo)
	}
	if staro.Glavno != "Letva A" || !staro.Hitno || !staro.Staro || staro.Oznaka == nil || staro.Oznaka.Tekst != "Redovna obrana" ||
		staro.Vrijednost != "398 cm" || staro.Sporedno != "19. 12. 12:00 · mjerni uređaj je u kvaru" {
		t.Errorf("dobro staro 4 dana: %+v", staro)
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
// kad je na popisu izuzeta letva iznad praga; navodi samo takve. Uz njihov
// stadij nikad ne piše „nije provjereno”.
func TestRecenicaIzuzetihIspodPopisa(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	if popis := zoviKao(t, p.mux, "/readings"); strings.Contains(popis, "data-bez-provjere") {
		t.Error("popis bez izuzetih letava ima rečenicu")
	}
	// Donji i Srednji Brod nemaju pragove, pa ih rečenica ne navodi
	kv.izuzete = map[string]bool{"primjerska-luka": true, "donji-brod": true, "srednji-brod": true}
	kv.greska = errors.New("baza je zaključana")
	popis := zoviKao(t, p.mux, "/readings")
	want := "Kvar mjernog uređaja ne provjerava se za 1 letvu na ovom popisu: Primjerska Luka."
	if strings.Count(popis, "data-bez-provjere") != 1 || !strings.Contains(popis, want) || strings.Contains(popis, "nije provjereno") {
		t.Errorf("popis s izuzetom letvom: rečenica %d", strings.Count(popis, "data-bez-provjere"))
	}
	imena := []string{"A", "B", "C", "D", "E", "F", "G"}
	if r := recenicaIzuzetih(imena); r != "Kvar mjernog uređaja ne provjerava se za 7 letava na ovom popisu: A, B, C, D, E i još 2." {
		t.Errorf("sedam izuzetih: %q", r)
	}
	if r := recenicaIzuzetih(imena[:3]); !strings.Contains(r, "za 3 letve ") {
		t.Errorf("tri izuzete: %q", r)
	}
}

// Bez kvara i bez obrane popis letava ostaje znak po znak isti kao bez
// provjere kvara: ni uz izuzete letve, ni na računalu bez provjere, ni kad
// provjera ne radi. Donji i Srednji Brod nemaju pragove.
func TestBezObraneIstiPopis(t *testing.T) {
	for ime, kv := range map[string]*kvaroviZadani{
		"izuzete letve":         {izuzete: map[string]bool{"donji-brod": true, "srednji-brod": true}},
		"provjera ne radi":      {greska: errors.New("baza je zaključana")},
		"računalo bez provjere": nil,
	} {
		var mjerila service.MjerilaKvara
		if kv != nil {
			mjerila = kv
		} else {
			kv = &kvaroviZadani{}
		}
		p := novaPostavaKvara(t, kv)
		bez := zoviKao(t, p.mux, "/readings")
		oznake := repository.NewKvarUredjajaRepository(p.baza, p.rec)
		prov := service.NovaProvjeraKvara(mjerila, oznake.ZaLetvu, p.ocitanja).UzPopise(oznake.PoLetvama, p.ocitanja)
		p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
		if sa := zoviKao(t, p.mux, "/readings"); sa != bez {
			t.Errorf("%s: popis bez obrane se promijenio uz provjeru kvara", ime)
		}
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

// Kartica Vodostaji područja, sektora i dionice: označena letva ostaje i
// kad je zadnje dobro ispod praga ili ga nema, dok je zadnje dobro ili
// zadnje očitanje uređaja svježe; uređaj koji šuti dulje od 3 dana nema
// retka. Državna kartica ostaje kakva je. Letva i brojevi su izmišljeni.
func TestKarticaMjestaOznacenaIspodPraga(t *testing.T) {
	sad := time.Date(2026, 3, 10, 12, 0, 0, 0, models.Zagreb)
	cm := func(v int) *int { return &v }
	letva := func(zadnje time.Time, dobro *models.Reading) models.GaugeSummary {
		return models.GaugeSummary{StationID: "l1", Sifra: "primjer", Name: "Primjerska Luka", URL: "/readings/station/l1",
			Latest: &models.Reading{MeasuredAt: zadnje, LevelCm: cm(20)},
			Kvar:   &models.StadijUzKvar{Oznacen: true, Razlog: "mjerni uređaj je u kvaru", Faza: models.PhaseNormal, Dobro: dobro}}
	}
	slucajevi := []struct {
		ime                  string
		g                    models.GaugeSummary
		vrijednost, sporedno string
	}{
		{"dobro ispod praga prije 5 h", letva(sad.Add(-time.Hour), &models.Reading{MeasuredAt: sad.Add(-5 * time.Hour), LevelCm: cm(210)}),
			"210 cm", "07:00 · mjerni uređaj je u kvaru"},
		{"dobro ispod praga prije 5 dana", letva(sad.Add(-time.Hour), &models.Reading{MeasuredAt: sad.Add(-5 * 24 * time.Hour), LevelCm: cm(205)}),
			"205 cm", "5. 3. 12:00 · mjerni uređaj je u kvaru"},
		{"dobro ispod praga i uređaj šuti 5 dana", letva(sad.Add(-5*24*time.Hour), &models.Reading{MeasuredAt: sad.Add(-5 * 24 * time.Hour), LevelCm: cm(205)}), "", ""},
		{"bez dobrog", letva(sad.Add(-time.Hour), nil), "—", "nema dobrog očitanja · mjerni uređaj je u kvaru"},
		{"uređaj šuti 4 dana", letva(sad.Add(-4*24*time.Hour), nil), "", ""},
	}
	for _, s := range slucajevi {
		k := karticaVodostajaMjesta([]models.GaugeSummary{s.g}, bezPrije, nil, "prazno", sad)
		if s.vrijednost == "" {
			if len(k.Redovi) != 0 || k.Prazno == nil {
				t.Errorf("%s: %+v", s.ime, k.Redovi)
			}
			continue
		}
		if len(k.Redovi) != 1 || k.Redovi[0].Vrijednost != s.vrijednost || k.Redovi[0].Sporedno != s.sporedno ||
			k.Redovi[0].Oznaka != nil || k.Redovi[0].Hitno {
			t.Errorf("%s: %+v", s.ime, k.Redovi)
		}
		if d := karticaVodostaja([]models.GaugeSummary{s.g}, bezPrije, sad); len(d.Redovi) != 0 {
			t.Errorf("%s: državna kartica %+v", s.ime, d.Redovi)
		}
	}
}

// Popis Očitanja: označena letva ide po stadiju zadnjeg dobrog već pri
// dijeljenju na stranice, pa letva čiji uređaj u kvaru javlja 20 cm, a
// zadnje dobro je u obrani, stoji na prvoj stranici. Kad prvo čitanje
// oznaka padne, a drugo uspije, na stranici ne ostane „nije provjereno”.
// Letve i brojevi su izmišljeni.
func TestPopisOznacenaNaPrvojStranici(t *testing.T) {
	postava := func(t *testing.T) *postavaStadija {
		t.Helper()
		p := novaPostavaStadija(t, &kvaroviZadani{})
		ctx := context.Background()
		var rds []models.Reading
		for i := range registryPerPage + 10 {
			st := &models.Station{ID: uuid.New(), Code: fmt.Sprintf("aletva-%02d", i), Name: fmt.Sprintf("Aletva %02d", i),
				Prep: models.Threshold{Cm: cmPtr(100)}, Regular: models.Threshold{Cm: cmPtr(200)}, Emergency: models.Threshold{Cm: cmPtr(300)}}
			if err := p.stanice.CreateStation(ctx, st); err != nil {
				t.Fatal(err)
			}
			cm := 150
			rds = append(rds, models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: p.sat.Add(-time.Hour), LevelCm: &cm,
				Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
		}
		nisko := 20
		rds = append(rds, models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad.Add(-time.Minute), LevelCm: &nisko,
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
		if _, err := p.ocitanja.ImportBatch(ctx, rds); err != nil {
			t.Fatal(err)
		}
		p.oznaci(t)
		return p
	}
	t.Run("na prvoj stranici", func(t *testing.T) {
		p := postava(t)
		popis := zoviKao(t, p.mux, "/readings")
		if !strings.Contains(popis, "Primjerska Luka") {
			t.Fatal("označena letva u obrani nije na prvoj stranici")
		}
		if z := znackaPopisaRe.FindStringSubmatch(popis); z == nil || !strings.HasPrefix(z[1], "Redovna obrana (iz očitanja ") {
			t.Errorf("prva značka popisa: %q", z)
		}
	})
	t.Run("prvo čitanje oznaka padne", func(t *testing.T) {
		p := postava(t)
		poziva := 0
		sve := func(ctx context.Context) (map[string][]models.KvarUredjaja, error) {
			if poziva++; poziva == 1 {
				return nil, errors.New("baza je zaključana")
			}
			return p.oznake.PoLetvama(ctx)
		}
		prov := service.NovaProvjeraKvara(&kvaroviZadani{}, p.oznake.ZaLetvu, p.ocitanja).UzPopise(sve, p.ocitanja)
		p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
		if popis := zoviKao(t, p.mux, "/readings"); strings.Contains(popis, "nije provjereno") || strings.Contains(popis, "data-znak-provjere") {
			t.Error("na stranici ostalo „nije provjereno” iz prvog čitanja")
		}
		if poziva < 2 {
			t.Errorf("oznake pročitane %d puta", poziva)
		}
	})
}

// Popis čita stanje kvara dvaput, prije i poslije dijeljenja na stranice,
// ali uređaj koji ne odgovara čeka se najviše jedan rok za cijeli prikaz i
// kratko čekanje drugog prolaza (150 ms): stanje označene letve čita prvi
// prolaz, a uređaj letve iznad praga drugi.
func TestPopisCekaJedanRok(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	brod := &models.Station{ID: uuid.New(), Code: "primjerski-brod", Name: "Primjerski Brod",
		Prep: models.Threshold{Cm: cmPtr(300)}, Regular: models.Threshold{Cm: cmPtr(350)}, Emergency: models.Threshold{Cm: cmPtr(400)}}
	if err := p.stanice.CreateStation(context.Background(), brod); err != nil {
		t.Fatal(err)
	}
	cm := 380
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{{ID: uuid.New(), StationID: brod.ID.String(),
		MeasuredAt: p.sat.Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	spori := &sporaSvaMjerila{sporaMjerila{kvaroviZadani: kv, pusti: make(chan struct{})}}
	defer close(spori.pusti)
	prov := service.NovaProvjeraKvara(spori, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
	p.oznaci(t)
	rok := service.RokUredjaja
	service.RokUredjaja = 200 * time.Millisecond
	t.Cleanup(func() { service.RokUredjaja = rok })
	pocetak := time.Now()
	popis := zoviKao(t, p.mux, "/readings")
	if d := time.Since(pocetak); d > 500*time.Millisecond {
		t.Errorf("popis je čekao %v, a rok je %v i 150 ms", d, service.RokUredjaja)
	}
	if z := znackaPopisaRe.FindStringSubmatch(popis); z == nil || !strings.HasPrefix(z[1], "Redovna obrana (iz očitanja ") || !strings.HasSuffix(z[1], " · nije provjereno") {
		t.Errorf("letva čiji kvar nije stigao nije neprovjerena: %q", znackaPopisaRe.FindStringSubmatch(popis))
	}
}

// Ručni upis usred kvara nije s uređaja: ni sumnjivo ručno očitanje ni
// upis samo temperature vode ne dobiju „u kvaru” u tablici ni napomenu u
// izvješću letve; vrijednost uređaja pod oznakom dobije oboje. Letva i
// brojevi su izmišljeni.
func TestRucniUpisUsredKvaraBezUKvaru(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	p.oznaci(t)
	sumnjivo, temp := 405, 4.5
	rucna := []models.Reading{
		{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-2 * time.Hour), LevelCm: &sumnjivo,
			VrstaBiljeske: models.BiljeskaNepouzdano, Source: models.ReadingSourceManual, Observer: "Ivo Ivić"},
		{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sat.Add(-90 * time.Minute), TempC: &temp,
			Source: models.ReadingSourceManual, Observer: "Ivo Ivić"},
	}
	if _, err := p.ocitanja.ImportBatch(context.Background(), rucna); err != nil {
		t.Fatal(err)
	}
	v := p.prikaz(t)
	if v.uKvaru != 1 {
		t.Errorf("tablica: %d redaka „u kvaru”, a uređaj ima jedan", v.uKvaru)
	}
	for _, o := range v.izvjesceLetve.Ocitanja {
		uKvaru := strings.Contains(v.izvjesceLetve.napomenaOcitanja(o), "mjerni uređaj je u kvaru")
		if uKvaru != (o.ID == p.zadnje.ID) {
			t.Errorf("izvješće, %s u %v: napomena %q", o.Source, o.MeasuredAt, v.izvjesceLetve.napomenaOcitanja(o))
		}
	}
}

// redakLetveUPopisu je redak letve ime u popisu Očitanja.
func redakLetveUPopisu(popis, ime string) string {
	_, poslije, _ := strings.Cut(popis, `<span class="ocitanja-ime">`+ime+`</span>`)
	redak, _, _ := strings.Cut(poslije, "</a>")
	return redak
}

// A bez dobrog očitanja u 14 dana: broj uređaja u kvaru ne stoji kao
// vodostaj ni na popisu ni na vrhu stranice, a kota i protok se iz njega ne
// računaju. U tablici očitanja vrijednost ostaje uz „u kvaru”. Letva i
// kota nule su izmišljene.
func TestOznacenBezDobrog(t *testing.T) {
	postava := func(t *testing.T, oznakaOd time.Duration) *postavaStadija {
		t.Helper()
		p := novaPostavaStadija(t, &kvaroviZadani{})
		kota := 85.0
		p.luka.ZeroDatum = &kota
		if err := p.stanice.UpdateStation(context.Background(), p.luka); err != nil {
			t.Fatal(err)
		}
		p.oznaciOd(t, p.sat.Add(-oznakaOd))
		return p
	}
	t.Run("ima dobro: kota stoji", func(t *testing.T) {
		p := postava(t, 3*time.Hour)
		if v := p.prikaz(t); !strings.Contains(v.stranica, "Kota vode") || strings.Contains(v.stranica, "data-vrh-bez-dobrog") {
			t.Error("uz dobro očitanje vrh nema kotu vode ili piše „—”")
		}
	})
	p := postava(t, 6*time.Hour)
	redak := redakLetveUPopisu(zoviKao(t, p.mux, "/readings"), "Primjerska Luka")
	if !strings.Contains(redak, `<span class="ocitanja-vrijednost">—</span>`) || strings.Contains(redak, "412 cm") {
		t.Errorf("popis: broj uređaja u kvaru stoji kao vodostaj: %s", redak)
	}
	if !strings.Contains(redak, `data-bez-dobrog>nema dobrog očitanja u zadnjih 14 dana</span>`) {
		t.Errorf("popis bez značke: %s", redak)
	}
	v := p.prikaz(t)
	vrh := vrhStraniceRe.FindString(v.stranica)
	if !strings.Contains(vrh, "data-vrh-bez-dobrog>—<") || strings.Contains(vrh, "412 cm") || !strings.Contains(v.stranica, "zadnje očitanje uređaja ") {
		t.Errorf("vrh stranice: %s", vrh)
	}
	if v.vrhKvara != "Mjerni uređaj je u kvaru. Nema dobrog očitanja u zadnjih 14 dana." {
		t.Errorf("rečenica: %q", v.vrhKvara)
	}
	if strings.Contains(v.stranica, "Kota vode") {
		t.Error("kota vode iz vrijednosti uređaja u kvaru")
	}
	if v.uKvaru == 0 {
		t.Error("u tablici vrijednost uređaja nema „u kvaru”")
	}
}

func TestBezDobrogURetku(t *testing.T) {
	dobro := &models.Reading{}
	for _, c := range []struct {
		k    *models.StadijUzKvar
		want string
	}{
		{nil, ""},
		{&models.StadijUzKvar{Dodatak: "nije potvrđeno"}, ""},
		{&models.StadijUzKvar{Oznacen: true, Dobro: dobro}, ""},
		{&models.StadijUzKvar{Oznacen: true}, "nema dobrog očitanja u zadnjih 14 dana"},
		{&models.StadijUzKvar{Oznacen: true, Neprovjereno: true}, "nije provjereno"},
	} {
		if got := bezDobrogURetku(c.k); got != c.want {
			t.Errorf("%+v: %q, treba %q", c.k, got, c.want)
		}
	}
}

// Ispod svih pragova rečenica o kvaru na vrhu stranice ostaje u B (uređaj
// koji stoji prenisko ili čeka ručno očitanje može skrivati visoku vodu),
// ali se ne ponavlja uz okvir prepoznatog kvara; u C je nema, jer „nije
// provjereno” govori o stadiju. Stadij je u B iz zadnjeg dobrog (398 cm).
func TestRecenicaIspodPragova(t *testing.T) {
	izDobrog := func(p *postavaStadija) string {
		return "Redovna obrana (iz očitanja " + satDobrog(p.sat.Add(-5*time.Hour), time.Now()) + ", 398 cm) · nije potvrđeno"
	}
	nisko := func(t *testing.T, p *postavaStadija) {
		t.Helper()
		cm := 250
		o := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad.Add(-10 * time.Minute), LevelCm: &cm,
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
		if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{o}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("B bez okvira: rečenica stoji", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		nisko(t, p)
		p.cekaRucno(kv)
		if v := p.prikaz(t); v.vrh != izDobrog(p) || v.okvir || v.vrhKvara != "Mjerni uređaj čeka ručno očitanje." {
			t.Errorf("vrh %q, okvir %v, rečenica %q", v.vrh, v.okvir, v.vrhKvara)
		}
	})
	t.Run("B s okvirom: ne ponavlja se", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		nisko(t, p)
		kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Cm: 250, Traje: true}}
		if v := p.prikaz(t); v.vrh != izDobrog(p) || !v.okvir || v.vrhKvara != "" {
			t.Errorf("vrh %q, okvir %v, rečenica %q", v.vrh, v.okvir, v.vrhKvara)
		}
	})
	t.Run("C: rečenice nema", func(t *testing.T) {
		kv := &kvaroviZadani{greska: errors.New("baza je zaključana")}
		p := novaPostavaStadija(t, kv)
		nisko(t, p)
		if v := p.prikaz(t); v.vrh != "" || v.vrhKvara != "" {
			t.Errorf("vrh %q, rečenica %q", v.vrh, v.vrhKvara)
		}
	})
}
