package web

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// zamijeniOcitanja briše očitanja Primjerske Luke i upisuje rds; zadnje je
// posljednje u rds.
func (p *postavaStadija) zamijeniOcitanja(t *testing.T, rds []models.Reading) {
	t.Helper()
	if _, err := p.baza.Exec(`DELETE FROM readings WHERE station_id = ?`, p.luka.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ocitanja.ImportBatch(context.Background(), rds); err != nil {
		t.Fatal(err)
	}
	p.zadnje = rds[len(rds)-1]
}

// rucnoU je ručno očitanje Primjerske Luke od cm u t.
func (p *postavaStadija) rucnoU(t time.Time, cm int) models.Reading {
	return models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: t, LevelCm: &cm,
		Source: models.ReadingSourceManual, Observer: "Ivo Ivić"}
}

// uredjajU je očitanje mjernog uređaja Primjerske Luke od cm u t.
func (p *postavaStadija) uredjajU(t time.Time, cm int) models.Reading {
	return models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: t, LevelCm: &cm,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
}

// Odluke (23. 12. 2026.): stadij skida samo ručna oznaka kvara. Operater
// upiše 398 cm, a uređaj zatim javlja nisku vrijednost i čeka ručno
// očitanje ili je u kvaru koji je prepoznao program. U B je stadij viši od
// dvaju, iz zadnjeg očitanja i iz zadnjeg dobrog, uz sat i broj tog
// očitanja i „nije potvrđeno”, na naslovnoj, popisu i vrhu stranice. Novo
// ručno očitanje to odmah razriješi, u oba smjera.
func TestStadijUBIzZadnjegDobrog(t *testing.T) {
	for _, tc := range []struct {
		ime     string
		uredjaj int
		kvar    func(p *postavaStadija, kv *kvaroviZadani)
	}{
		{"čeka ručno", 120, func(p *postavaStadija, kv *kvaroviZadani) { p.cekaRucno(kv) }},
		{"prepoznat kvar", 120, func(p *postavaStadija, kv *kvaroviZadani) {
			kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 120, Traje: true}}
		}},
		{"prepoznat kvar iznad praga", 310, func(p *postavaStadija, kv *kvaroviZadani) {
			kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 310, Traje: true}}
		}},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			kv := &kvaroviZadani{}
			p := novaPostavaStadija(t, kv)
			rucno := p.sat.Add(-3*time.Hour + 10*time.Minute)
			p.zamijeniOcitanja(t, []models.Reading{p.rucnoU(rucno, 398),
				p.uredjajU(p.sat.Add(-2*time.Hour), tc.uredjaj), p.uredjajU(p.sat.Add(-time.Hour), tc.uredjaj)})
			tc.kvar(p, kv)

			v := p.prikaz(t)
			want := "Redovna obrana (iz očitanja " + satDobrog(rucno, time.Now()) + ", 398 cm) · nije potvrđeno"
			for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
				if r == nil || r.Oznaka == nil || r.Oznaka.Tekst != want || r.Vrijednost != fmt.Sprintf("%d cm", tc.uredjaj) || !r.Hitno {
					t.Errorf("%s: %+v", ime, r)
				}
			}
			if v.popis != want || v.vrh != want {
				t.Errorf("popis %q, vrh %q; treba %q", v.popis, v.vrh, want)
			}

			// novo ručno očitanje ispod praga skida stadij
			p.zamijeniOcitanja(t, append(p.ocitanjaLuke(t), p.rucnoU(p.sad.Add(-10*time.Minute), 290)))
			v = p.prikaz(t)
			if v.naslovna != nil || v.popis != "" || v.vrh != "" {
				t.Errorf("uz ručno 290 cm: naslovna %+v, popis %q, vrh %q", v.naslovna, v.popis, v.vrh)
			}

			// a ono iznad diže stadij, bez „nije potvrđeno”
			p.zamijeniOcitanja(t, append(p.ocitanjaLuke(t), p.rucnoU(p.sad.Add(-5*time.Minute), 412)))
			bezKvara(t, p.prikaz(t), "412 cm")
		})
	}
}

// ocitanjaLuke su sva očitanja Primjerske Luke, s novim oznakama, za
// zamijeniOcitanja.
func (p *postavaStadija) ocitanjaLuke(t *testing.T) []models.Reading {
	t.Helper()
	rds, err := p.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: p.luka.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	for i := range rds {
		rds[i].ID = uuid.New()
	}
	return rds
}

// brojacStanja broji za koje letve se čita stanje mjernog uređaja.
type brojacStanja struct {
	*kvaroviZadani
	mu      sync.Mutex
	pozvane map[string]int
}

func (b *brojacStanja) Stanje(ctx context.Context, sifra string) (*plato.Kvar, error) {
	b.mu.Lock()
	b.pozvane[sifra]++
	b.mu.Unlock()
	return b.kvaroviZadani.Stanje(ctx, sifra)
}

func (b *brojacStanja) broj(sifra string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pozvane[sifra]
}

// Stanje mjernog uređaja letve ispod praga čita se samo kad je letva u
// zadnjih 14 dana bila iznad najnižeg praga; letve koje nisu, ne čitaju se
// (Primjerski Gaj, uvijek 120 cm).
func TestUredjajSamoZaLetveIznadPragaUProzoru(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	ctx := context.Background()
	gaj := &models.Station{ID: uuid.New(), Code: "primjerski-gaj", Name: "Primjerski Gaj", Prep: models.Threshold{Cm: cmPtr(300)}}
	if err := p.stanice.CreateStation(ctx, gaj); err != nil {
		t.Fatal(err)
	}
	nisko := 120
	if _, err := p.ocitanja.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: gaj.ID.String(), MeasuredAt: p.sat.Add(-time.Hour),
		LevelCm: &nisko, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sad.Add(-10*24*time.Hour), 398), p.uredjajU(p.sat.Add(-time.Hour), 120)})
	b := &brojacStanja{kvaroviZadani: kv, pozvane: map[string]int{}}
	prov := service.NovaProvjeraKvara(b, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	pregled, err := p.h.readingService.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prov.UredjajiLetava(ctx, pregled)
	if b.broj(p.luka.Code) != 1 || b.broj(gaj.Code) != 0 {
		t.Errorf("stanje uređaja: Primjerska Luka %d puta, Primjerski Gaj %d puta; treba 1 i 0", b.broj(p.luka.Code), b.broj(gaj.Code))
	}
	// ni izvan prozora od 14 dana
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(p.sad.Add(-15*24*time.Hour), 398), p.uredjajU(p.sat.Add(-time.Hour), 120)})
	if pregled, err = p.h.readingService.Overview(ctx); err != nil {
		t.Fatal(err)
	}
	prov.UredjajiLetava(ctx, pregled)
	if b.broj(p.luka.Code) != 1 {
		t.Errorf("letva iznad praga prije 15 dana: stanje uređaja pročitano %d puta", b.broj(p.luka.Code))
	}
}

// Letva pod ručnom oznakom ne nestaje s naslovne kad se njezini pragovi ne
// daju pročitati: ostaje s brojem zadnjeg dobrog i „nije provjereno”.
func TestOznacenaLetvaBezPragovaOstaje(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	p.oznaci(t)
	ctx := context.Background()
	pregled, err := p.h.readingService.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	prazna, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "prazna.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer prazna.Close()
	rs := service.NewReadingService(p.ocitanja, repository.NewStationRepository(prazna, p.rec), nil, nil, nil)
	letve := rs.UzKvar(ctx, p.prov, pregled, nil)
	r := redakLuke(karticaVodostaja(letve, bezPrije, time.Now()), p.luka)
	if r == nil || r.Vrijednost != "398 cm" || r.Oznaka != nil || r.Hitno ||
		r.Sporedno != satOcitanja(p.sat.Add(-5*time.Hour), time.Now())+" · nije provjereno · mjerni uređaj je u kvaru" {
		t.Errorf("naslovna: %+v", r)
	}
	for _, g := range letve {
		if g.StationID == p.luka.ID.String() && (g.Kvar == nil || !g.Kvar.Neprovjereno) {
			t.Errorf("kvar Primjerske Luke: %+v", g.Kvar)
		}
	}
}

// Ručno očitanje je provjereno i kad provjera kvara ne radi: stadij iz
// njega nema „nije provjereno”.
func TestRucnoDobroJeProvjereno(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	kv.greska = errors.New("baza je zaključana")
	p.oznaci(t)
	rucno := p.sat.Add(-90 * time.Minute)
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{p.rucnoU(rucno, 405)}); err != nil {
		t.Fatal(err)
	}
	v := p.prikaz(t)
	want := "Izvanredna obrana (iz očitanja " + satDobrog(rucno, time.Now()) + ", 405 cm)"
	if v.popis != want {
		t.Errorf("popis %q; treba %q", v.popis, want)
	}
	if v.naslovna == nil || v.naslovna.Oznaka == nil || v.naslovna.Oznaka.Tekst != "Izvanredna obrana" {
		t.Errorf("naslovna: %+v", v.naslovna)
	}
}

// Spora označena letva potroši rok u prvom prolazu popisa Očitanja, a
// drugi prolaz ipak dobije svoje vrijeme: ispravna letva iznad praga ne
// dobije „nije provjereno”, a letva u B dobije „nije potvrđeno”.
func TestSporaOznacenaNeKvariOstaleNaPopisu(t *testing.T) {
	for _, tc := range []struct {
		ime, want string
		kvar      bool
	}{
		{"ispravna", "Redovna obrana", false},
		{"u B", "Redovna obrana · nije potvrđeno", true},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			kv := &kvaroviZadani{}
			p := novaPostavaStadija(t, kv)
			ctx := context.Background()
			brod := &models.Station{ID: uuid.New(), Code: "primjerski-brod", Name: "Primjerski Brod",
				Prep: models.Threshold{Cm: cmPtr(300)}, Regular: models.Threshold{Cm: cmPtr(350)}, Emergency: models.Threshold{Cm: cmPtr(400)}}
			if err := p.stanice.CreateStation(ctx, brod); err != nil {
				t.Fatal(err)
			}
			cm := 380
			if _, err := p.ocitanja.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: brod.ID.String(), MeasuredAt: p.sat.Add(-time.Hour),
				LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
				t.Fatal(err)
			}
			if tc.kvar {
				kv.stanje = map[string]*plato.Kvar{brod.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 380, Traje: true}}
			}
			spori := &sporaMjerila{kvaroviZadani: kv, pusti: make(chan struct{}), samo: p.luka.Code}
			defer close(spori.pusti)
			prov := service.NovaProvjeraKvara(spori, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
			p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
			p.oznaci(t)
			rok := service.RokUredjaja
			service.RokUredjaja = 200 * time.Millisecond
			t.Cleanup(func() { service.RokUredjaja = rok })
			_, poslije, _ := strings.Cut(zoviKao(t, p.mux, "/readings"), "Primjerski Brod")
			if z := znackaPopisaRe.FindStringSubmatch(poslije); z == nil || z[1] != tc.want {
				t.Errorf("Primjerski Brod: %q; treba %q", z, tc.want)
			}
		})
	}
}

// U A redak popisa Očitanja pokazuje broj zadnjeg dobrog očitanja, a ne
// broj i protok uređaja u kvaru.
func TestPopisUABrojIzDobrog(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	cm, q := 415, 1234.0
	o := models.Reading{ID: uuid.New(), StationID: p.luka.ID.String(), MeasuredAt: p.sad.Add(-5 * time.Minute), LevelCm: &cm, FlowM3s: &q,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	if _, err := p.ocitanja.ImportBatch(context.Background(), []models.Reading{o}); err != nil {
		t.Fatal(err)
	}
	p.oznaci(t)
	redak := strings.Join(strings.Fields(redakLetveUPopisu(zoviKao(t, p.mux, "/readings"), "Primjerska Luka")), " ")
	if !strings.Contains(redak, ">398 cm<") || strings.Contains(redak, "415 cm") || strings.Contains(redak, "1.234") ||
		!strings.Contains(redak, kadOcitano(p.sat.Add(-5*time.Hour), time.Now())+" · ") {
		t.Errorf("redak popisa: %s", redak)
	}
}

// Na stranici letve u A rečenica „Mjerni uređaj je u kvaru.” ne ponavlja
// okvir ručne oznake; bez dobrog ostaje rečenica o tome, a kad provjera
// kvara ne radi, ona kaže to, kao značka „nije provjereno” na popisu.
func TestVrhUABezPonavljanja(t *testing.T) {
	for _, tc := range []struct {
		ime, recenica string
		dobro, okvir  bool
		greska        error
	}{
		{ime: "s dobrim, uz okvir", recenica: "", dobro: true, okvir: true},
		{ime: "s dobrim, bez okvira", recenica: "Mjerni uređaj je u kvaru.", dobro: true},
		{ime: "bez dobrog, uz okvir", recenica: "Nema dobrog očitanja u zadnjih 14 dana.", okvir: true},
		{ime: "bez dobrog, provjera ne radi", recenica: "Mjerni uređaj je u kvaru. Kvar mjernog uređaja nije provjeren.", greska: errors.New("baza je zaključana")},
	} {
		t.Run(tc.ime, func(t *testing.T) {
			kv := &kvaroviZadani{greska: tc.greska}
			p := novaPostavaStadija(t, kv)
			od := p.sat.Add(-3 * time.Hour)
			if !tc.dobro {
				od = p.sat.Add(-6 * time.Hour)
			}
			p.oznaciOd(t, od)
			if tc.okvir {
				kv.stanje = map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: od, Traje: true, Oznaka: &plato.Oznaka{ID: "o1", Od: od}}}
			}
			if v := p.prikaz(t); v.vrhKvara != tc.recenica {
				t.Errorf("rečenica %q; treba %q", v.vrhKvara, tc.recenica)
			}
		})
	}
}

// Kad „danas 17:00” ili „jučer 17:00” već kaže sat, vrh stranice ga ne
// ponavlja s datumom; „prije 2 d” ima uz sebe datum, a očitanje starije od
// 14 dana samo jedan datum, sa satom.
func TestAgoSaSatom(t *testing.T) {
	sad := time.Now()
	for _, c := range []struct {
		t    time.Time
		want bool
	}{
		{sad.Add(-10 * time.Minute), false},
		{sad.Add(-50 * time.Hour), false},
		{sad.AddDate(0, 0, -1), true},
		{sad.AddDate(0, 0, -20), true},
	} {
		if got := agoSaSatom(c.t); got != c.want {
			t.Errorf("%v (%q): %v", c.t, agoVrh(c.t), got)
		}
	}
	if staro := sad.AddDate(0, 0, -20); agoVrh(staro) != staro.In(models.Zagreb).Format("02.01.2006 15:04") {
		t.Errorf("prije 20 dana: %q", agoVrh(staro))
	}
	if danas := time.Date(sad.Year(), sad.Month(), sad.Day(), 0, 30, 0, 0, models.Zagreb); sad.Sub(danas) > time.Hour && !agoSaSatom(danas) {
		t.Errorf("danas u 00:30: %q", humanAgo(danas))
	}
}

// Naslovna uz novi pregled čeka stanje uređaja letava iznad praga i stanje
// označene letve zajedno jedan rok (i kratko čekanje drugog čitanja), a ne
// dva puna roka.
func TestNaslovnaCekaJedanRok(t *testing.T) {
	h, p, _ := naslovnaSMjerilima(t)
	ctx := context.Background()
	brod := &models.Station{ID: uuid.New(), Code: "primjerski-brod", Name: "Primjerski Brod",
		Prep: models.Threshold{Cm: cmPtr(300)}, Regular: models.Threshold{Cm: cmPtr(350)}, Emergency: models.Threshold{Cm: cmPtr(400)}}
	if err := p.stanice.CreateStation(ctx, brod); err != nil {
		t.Fatal(err)
	}
	cm := 380
	if _, err := p.ocitanja.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: brod.ID.String(), MeasuredAt: p.sat.Add(-time.Hour),
		LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	p.oznaci(t)
	spori := &sporaSvaMjerila{sporaMjerila{kvaroviZadani: &kvaroviZadani{}, pusti: make(chan struct{})}}
	defer close(spori.pusti)
	prov := service.NovaProvjeraKvara(spori, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	iz := h.izvori
	iz.UredjajiLetava = prov.UredjajiLetava
	iz.UzKvar = func(ctx context.Context, l []models.GaugeSummary, u map[string]service.UredjajLetve) []models.GaugeSummary {
		return p.h.readingService.UzKvar(ctx, prov, l, u)
	}
	h.SetIzvori(iz)
	rok := service.RokUredjaja
	service.RokUredjaja = 400 * time.Millisecond
	t.Cleanup(func() { service.RokUredjaja = rok })
	pocetak := time.Now()
	if _, err := h.letveUzKvar(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(pocetak); d > 700*time.Millisecond {
		t.Errorf("naslovna je čekala %v, a rok je %v i 150 ms", d, service.RokUredjaja)
	}
}

// Pregled u kojem letva iznad praga još nije naučena (stanje uređaja se ne
// zna) Naslovna pamti kratko, kao kad stanje nije stiglo u roku, a ne 30 s.
func TestNaslovnaKratkoPamtiNenaucenu(t *testing.T) {
	h, p, _ := naslovnaSMjerilima(t)
	prov := service.NovaProvjeraKvara(nenaucenaMjerila{&kvaroviZadani{}}, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	iz := h.izvori
	iz.UredjajiLetava = prov.UredjajiLetava
	h.SetIzvori(iz)
	if _, _, err := h.pregledLetava(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.pamcenje.traje != PamtiNestiglo {
		t.Errorf("pregled se pamti %v, a treba %v", h.pamcenje.traje, PamtiNestiglo)
	}
}

// Zadnje dobro očitanje traži se točno 14 dana unatrag, i kad lokalno
// vrijeme nije UTC: očitanje od prije 14 dana manje pola sata je dobro.
func TestZadnjeDobroNaRubuProzora(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	dobro := p.sad.Add(-14*24*time.Hour + 30*time.Minute)
	p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(dobro, 398), p.uredjajU(p.sat.Add(-time.Hour), 412)})
	p.oznaciOd(t, p.sat.Add(-2*time.Hour))
	want := "Redovna obrana (iz očitanja " + satDobrog(dobro, time.Now()) + ", 398 cm)"
	if v := p.prikaz(t); v.popis != want {
		t.Errorf("popis %q; treba %q", v.popis, want)
	}
}
