package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
)

// Stadij letava na popisima uz kvar mjernog uređaja, s pravom bazom
// očitanja. Pragovi letve primjerovo su 300, 500, 650 i 800 cm; letve i
// brojke su izmišljene.

// mjerilaPopisa daju svakoj letvi zadan kvar koji traje i zadane ranije
// kvarove, po potrebi tek nakon čekanja.
type mjerilaPopisa struct {
	traje        map[string]*plato.Kvar
	raniji       map[string][]plato.Kvar
	cekaTraje    map[string]time.Duration
	cekaRaniji   map[string]time.Duration
	greskaRanije error
	naucenost    plato.Naucenost
	izuzeta      bool
}

func (m *mjerilaPopisa) Stanje(ctx context.Context, sifra string) (*plato.Kvar, error) {
	cekajDo(ctx, m.cekaTraje[sifra])
	return m.traje[sifra], nil
}

func (m *mjerilaPopisa) KvaroviRazdoblja(ctx context.Context, sifra string, _, _ time.Time) ([]plato.Kvar, error) {
	cekajDo(ctx, m.cekaRaniji[sifra])
	return m.raniji[sifra], m.greskaRanije
}

func (m *mjerilaPopisa) Izuzeta(context.Context, string) bool              { return m.izuzeta }
func (m *mjerilaPopisa) Naucenost(context.Context, string) plato.Naucenost { return m.naucenost }

func cekajDo(ctx context.Context, d time.Duration) {
	if d == 0 {
		return
	}
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}

// dobraUzGreske je čitanje dobrih očitanja koje broji upite i po potrebi
// vraća grešku.
type dobraUzGreske struct {
	DobraOcitanja
	greskaIznad, greskaDobrog error
	iznad                     int
}

func (d *dobraUzGreske) LetveIznadPragaOd(ctx context.Context, od time.Time) (map[string]bool, error) {
	d.iznad++
	if d.greskaIznad != nil {
		return nil, d.greskaIznad
	}
	return d.DobraOcitanja.LetveIznadPragaOd(ctx, od)
}

func (d *dobraUzGreske) ZadnjeZaStadijGdje(ctx context.Context, id string, od time.Time, dobro func(models.Reading) bool) (*models.Reading, error) {
	if d.greskaDobrog != nil {
		return nil, d.greskaDobrog
	}
	return d.DobraOcitanja.ZadnjeZaStadijGdje(ctx, id, od, dobro)
}

func kratkiRokUredjaja(t *testing.T, d time.Duration) {
	t.Helper()
	stari := RokUredjaja
	RokUredjaja = d
	t.Cleanup(func() { RokUredjaja = stari })
}

// popisStanja je pregled letava uz kvar iz okoline o i zadanih izvora.
type popisStanja struct {
	*okolinaCitanja
	sada    time.Time
	mjerila *mjerilaPopisa
	dobra   *dobraUzGreske
	ceka    models.CekanjeRucnog
	oznake  map[string][]models.KvarUredjaja
	greska  error // greška čitanja ručnih oznaka
}

func noviPopisStanja(t *testing.T) *popisStanja {
	o := novaOkolinaCitanja(t)
	return &popisStanja{okolinaCitanja: o, sada: time.Now().Truncate(time.Hour),
		mjerila: &mjerilaPopisa{naucenost: plato.Naucena}, dobra: &dobraUzGreske{DobraOcitanja: o.readings}}
}

func (p *popisStanja) CekanjeRucnog(_ context.Context, sifra string, _ time.Time) (models.CekanjeRucnog, error) {
	if sifra == p.primjerovo.Code {
		return p.ceka, nil
	}
	return models.CekanjeRucnog{}, nil
}

func (p *popisStanja) provjera() *ProvjeraKvara {
	return NovaProvjeraKvara(p.mjerila, func(_ context.Context, s string) ([]models.KvarUredjaja, error) { return p.oznake[s], p.greska }, p).
		UzPopise(func(context.Context) (map[string][]models.KvarUredjaja, error) { return p.oznake, p.greska }, p.dobra)
}

// uredjaj upisuje vrijednost mjernog uređaja letve st prije zadanih sati.
func (p *popisStanja) uredjaj(t *testing.T, st *models.Station, prijeSati, cm int) {
	t.Helper()
	p.upisi(t, models.Reading{StationID: st.ID.String(), MeasuredAt: p.sada.Add(-time.Duration(prijeSati) * time.Hour), LevelCm: &cm, Source: models.ReadingSourceAutomatic})
}

func (p *popisStanja) pregled(t *testing.T) []models.GaugeSummary {
	t.Helper()
	letve, err := p.rs.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return letve
}

func letvaPopisa(t *testing.T, letve []models.GaugeSummary, st *models.Station) models.GaugeSummary {
	t.Helper()
	for _, g := range letve {
		if g.StationID == st.ID.String() && g.StructureID == "" {
			return g
		}
	}
	t.Fatalf("letve %s nema u pregledu", st.Name)
	return models.GaugeSummary{}
}

// stadij je kvar letve primjerovo na popisu; nil bez kvara.
func (p *popisStanja) stadij(t *testing.T) *models.StadijUzKvar {
	t.Helper()
	return letvaPopisa(t, p.rs.UzKvar(context.Background(), p.provjera(), p.pregled(t), nil), p.primjerovo).Kvar
}

// iz provjerava stadij, dodatak i očitanje iz kojeg je stadij (0: iz
// zadnjeg).
func (p *popisStanja) iz(t *testing.T, ime string, faza models.DefensePhase, dodatak string, dobro int) {
	t.Helper()
	k := p.stadij(t)
	if k == nil || k.Faza != faza || k.Dodatak != dodatak || (k.Dobro != nil) != (dobro != 0) || (dobro != 0 && *k.Dobro.LevelCm != dobro) {
		t.Errorf("%s: %+v; treba stadij %s, „%s”, dobro %d", ime, k, faza.Label(), dodatak, dobro)
	}
}

func zaglavljenOd(od time.Time, cm float64) *plato.Kvar {
	return &plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Cm: cm, Traje: true}
}

// Letva čeka ručno očitanje, uređaj joj je pao na 120 cm, a zadnje dobro je
// u redovnoj obrani. I kad provjera kvara ne stigne u roku, stadij ostaje
// uz „nije potvrđeno”.
func TestCekaRucnoAProvjeraKasni(t *testing.T) {
	kratkiRokUredjaja(t, 60*time.Millisecond)
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 6, 520)
	p.uredjaj(t, p.primjerovo, 1, 120)
	p.ceka = models.CekanjeRucnog{Od: p.sada.Add(-2 * time.Hour)}
	p.mjerila.cekaTraje = map[string]time.Duration{p.primjerovo.Code: 5 * time.Second}
	p.iz(t, "provjera kasni", models.PhaseRegular, "nije potvrđeno", 520)

	u := p.provjera().UredjajiLetava(context.Background(), p.pregled(t))[p.primjerovo.Code]
	if !u.Neprovjereno() {
		t.Error("stanje koje nije stiglo do kraja smije se pamtiti samo kratko")
	}
	// vrijednost od prije čekanja nije provjerena
	if s := KvarIz(nil, false, u).Za(uredjaja(520, p.sada.Add(-6*time.Hour))); s.Slucaj != KvarNeprovjeren {
		t.Errorf("očitanje prije čekanja: %+v", s)
	}
}

// Uz kvar koji traje vrijedi i kad raniji kvarovi ne stignu u roku ili se ne
// daju pročitati; takvo se stanje pamti samo kratko.
func TestRanijiKvaroviNisuStigli(t *testing.T) {
	kratkiRokUredjaja(t, 60*time.Millisecond)
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 6, 520)
	p.uredjaj(t, p.primjerovo, 1, 120)
	p.mjerila.traje = map[string]*plato.Kvar{p.primjerovo.Code: zaglavljenOd(p.sada.Add(-2*time.Hour), 120)}
	stanje := func() UredjajLetve {
		return p.provjera().UredjajiLetava(context.Background(), p.pregled(t))[p.primjerovo.Code]
	}
	if stanje().Neprovjereno() {
		t.Error("sve je pročitano, a stanje vrijedi kao neprovjereno")
	}
	p.mjerila.greskaRanije = errors.New("arhiva je zaključana")
	if !stanje().Neprovjereno() {
		t.Error("raniji kvarovi se ne daju pročitati")
	}
	p.iz(t, "raniji kvarovi s greškom", models.PhaseRegular, "nije potvrđeno", 520)
	p.mjerila.greskaRanije, p.mjerila.cekaRaniji = nil, map[string]time.Duration{p.primjerovo.Code: 5 * time.Second}
	if !stanje().Neprovjereno() {
		t.Error("raniji kvarovi nisu stigli u roku")
	}
	p.iz(t, "raniji kvarovi kasne", models.PhaseRegular, "nije potvrđeno", 520)
}

// Kad se ne zna koje su letve u zadnjih 14 dana bile iznad praga, čita se
// stanje svih letava s pragovima. Letva u B dobije stadij zadnjeg dobrog, a
// ona kojoj ni stanje uređaja nije stiglo ostaje na popisu uz „nije
// provjereno”. Letva bez kvara i letva bez pragova ostaju kakve jesu.
func TestIznadPragaSeNeDaProcitati(t *testing.T) {
	kratkiRokUredjaja(t, 100*time.Millisecond)
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 6, 520)
	p.uredjaj(t, p.primjerovo, 1, 120)
	p.uredjaj(t, p.probno, 1, 140) // bez pragova
	p.dobra.greskaIznad = errors.New("baza je zaključana")
	if k := p.stadij(t); k != nil {
		t.Errorf("uređaj bez kvara: %+v", k)
	}
	letve := p.pregled(t)
	if u := p.provjera().UredjajiLetava(context.Background(), letve); len(u) != 1 || !u[p.primjerovo.Code].Neprovjereno() {
		t.Errorf("pročitano je %d letava: %+v; treba samo Primjerovo, s kratkim pamćenjem", len(u), u)
	}
	p.mjerila.traje = map[string]*plato.Kvar{p.primjerovo.Code: zaglavljenOd(p.sada.Add(-2*time.Hour), 120)}
	p.iz(t, "u kvaru", models.PhaseRegular, "nije potvrđeno", 520)
	p.mjerila.cekaTraje = map[string]time.Duration{p.primjerovo.Code: 5 * time.Second}
	if k := p.stadij(t); k == nil || !k.StadijNepoznat || k.Dodatak != "nije provjereno" || k.Faza.InForce() {
		t.Errorf("ni stanje uređaja nije stiglo: %+v", k)
	}
	// uz vodostaj iznad praga stadij se zna i u C
	p.uredjaj(t, p.primjerovo, 0, 530)
	if k := p.stadij(t); k == nil || k.StadijNepoznat || k.Faza != models.PhaseRegular || k.Dodatak != "nije provjereno" {
		t.Errorf("uređaj iznad praga: %+v", k)
	}
}

// Kad je letva u C ispod praga, a zna se da prije nije bila iznad njega
// ili da jest, bez kvara se ništa ne dodaje.
func TestNeprovjerenoIspodPraga(t *testing.T) {
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 6, 520)
	p.uredjaj(t, p.primjerovo, 1, 120)
	p.mjerila.naucenost = plato.Nenaucena
	if k := p.stadij(t); k != nil {
		t.Errorf("C ispod praga: %+v", k)
	}
	p.mjerila.naucenost, p.mjerila.traje = plato.BezArhive, map[string]*plato.Kvar{p.primjerovo.Code: zaglavljenOd(p.sada.Add(-2*time.Hour), 120)}
	if k := p.stadij(t); k != nil {
		t.Errorf("računalo bez arhive kvar ne prepoznaje: %+v", k)
	}
}

// U B je stadij viši od dvaju, iz zadnjeg i iz zadnjeg dobrog očitanja.
func TestStadijUBViseOdDvaju(t *testing.T) {
	kvar := func(p *popisStanja, cm float64) {
		p.mjerila.traje = map[string]*plato.Kvar{p.primjerovo.Code: zaglavljenOd(p.sada.Add(-2*time.Hour), cm)}
	}
	t.Run("zadnje dobro samo u pripremnom stanju", func(t *testing.T) {
		p := noviPopisStanja(t)
		p.uredjaj(t, p.primjerovo, 9, 345)
		p.uredjaj(t, p.primjerovo, 1, 120)
		kvar(p, 120)
		p.iz(t, "pripremno", models.PhasePrep, "nije potvrđeno", 345)
	})
	t.Run("oba u istom stadiju", func(t *testing.T) {
		p := noviPopisStanja(t)
		p.uredjaj(t, p.primjerovo, 9, 540)
		p.uredjaj(t, p.primjerovo, 1, 520)
		kvar(p, 520)
		p.iz(t, "isti stadij je iz zadnjeg", models.PhaseRegular, "nije potvrđeno", 0)
	})
	t.Run("raniji kvar kad letva čeka ručno", func(t *testing.T) {
		p := noviPopisStanja(t)
		p.uredjaj(t, p.primjerovo, 30, 520)
		p.uredjaj(t, p.primjerovo, 20, 700) // u ranijem kvaru
		p.uredjaj(t, p.primjerovo, 1, 120)
		p.ceka = models.CekanjeRucnog{Od: p.sada.Add(-2 * time.Hour)}
		p.mjerila.raniji = map[string][]plato.Kvar{p.primjerovo.Code: {{Vrsta: plato.Zaglavljen, Od: p.sada.Add(-21 * time.Hour), Do: p.sada.Add(-19 * time.Hour), Cm: 700}}}
		p.iz(t, "dobro je prije ranijeg kvara", models.PhaseRegular, "nije potvrđeno", 520)
	})
	t.Run("zadnje dobro se ne da pročitati", func(t *testing.T) {
		p := noviPopisStanja(t)
		p.uredjaj(t, p.primjerovo, 9, 540)
		p.uredjaj(t, p.primjerovo, 1, 120)
		kvar(p, 120)
		p.dobra.greskaDobrog = errors.New("baza je zaključana")
		if k := p.stadij(t); k == nil || !k.StadijNepoznat || !k.Neprovjereno || k.Dodatak != "nije provjereno" {
			t.Errorf("uređaj ispod praga: %+v", k)
		}
		p.uredjaj(t, p.primjerovo, 0, 660)
		p.iz(t, "uređaj iznad praga", models.PhaseEmergency, "nije potvrđeno", 0)
	})
}

// Letva pod ručnom oznakom ima stadij zadnjeg dobrog očitanja i ide na
// popisu po njemu.
func TestStadijOznaceneLetve(t *testing.T) {
	novi := func(t *testing.T) *popisStanja {
		p := noviPopisStanja(t)
		p.uredjaj(t, p.primjerovo, 6, 520)
		p.uredjaj(t, p.primjerovo, 1, 810)
		p.oznake = map[string][]models.KvarUredjaja{p.primjerovo.Code: {{Letva: p.primjerovo.Code, Od: p.sada.Add(-2 * time.Hour)}}}
		return p
	}
	t.Run("iz zadnjeg dobrog", func(t *testing.T) {
		p := novi(t)
		p.iz(t, "A", models.PhaseRegular, "", 520)
		if k := p.stadij(t); !k.Oznacen || k.Neprovjereno || k.Razlog != RazlogKvaraOperatera {
			t.Errorf("A: %+v", k)
		}
	})
	t.Run("kvar se ne da provjeriti", func(t *testing.T) {
		p := novi(t)
		p.mjerila.greskaRanije = errors.New("arhiva je zaključana")
		p.iz(t, "A, provjera ne radi", models.PhaseRegular, "nije provjereno", 520)
	})
	t.Run("provjera kasni", func(t *testing.T) {
		kratkiRokUredjaja(t, 60*time.Millisecond)
		p := novi(t)
		p.mjerila.cekaRaniji = map[string]time.Duration{p.primjerovo.Code: 5 * time.Second}
		p.iz(t, "A, provjera kasni", models.PhaseRegular, "nije provjereno", 520)
	})
	t.Run("dobro se ne da pročitati", func(t *testing.T) {
		p := novi(t)
		p.dobra.greskaDobrog = errors.New("baza je zaključana")
		p.iz(t, "A bez dobrog", models.PhaseUnknown, "nije provjereno", 0)
	})
	t.Run("nema dobrog", func(t *testing.T) {
		p := novi(t)
		p.oznake[p.primjerovo.Code][0].Od = p.sada.Add(-20 * time.Hour)
		p.iz(t, "A, sve pod oznakom", models.PhaseUnknown, "", 0)
	})
	t.Run("pragovi se ne daju pročitati", func(t *testing.T) {
		p := novi(t)
		letve := p.pregled(t)
		if _, err := p.baza.Exec(`DROP TABLE stations`); err != nil {
			t.Fatal(err)
		}
		k := letvaPopisa(t, p.rs.UzKvar(context.Background(), p.provjera(), letve, nil), p.primjerovo).Kvar
		if k == nil || !k.StadijNepoznat || k.Dobro == nil || k.Dodatak != "nije provjereno" || k.Faza != models.PhaseUnknown {
			t.Errorf("bez pragova: %+v", k)
		}
	})
	t.Run("poredak", func(t *testing.T) {
		p := novi(t)
		p.uredjaj(t, p.probno, 0, 200)
		letve := p.rs.UzKvar(context.Background(), p.provjera(), p.pregled(t), nil)
		if letve[0].StationID != p.primjerovo.ID.String() || letve[len(letve)-1].Latest != nil {
			t.Errorf("prva letva je %s, zadnja ima očitanje: %v", letve[0].Name, letve[len(letve)-1].Latest != nil)
		}
		p.uredjaj(t, p.probno, 0, 210)
		p.oznake[p.primjerovo.Code][0].Od = p.sada.Add(-20 * time.Hour)
		letve = p.rs.UzKvar(context.Background(), p.provjera(), p.pregled(t), nil)
		if letve[0].FazaUzKvar() == models.PhaseState {
			t.Errorf("letva u kvaru bez dobrog ne smije ići po vrijednosti uređaja: %+v", letve[0])
		}
	})
}

// Kad se ručne oznake ne daju pročitati, vrijednost uređaja iznad praga
// nije provjerena.
func TestOznakeSeNeDajuProcitati(t *testing.T) {
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 1, 520)
	p.greska = errors.New("baza je zaključana")
	p.iz(t, "greška oznaka", models.PhaseRegular, "nije provjereno", 0)
}

// Popis koji stanje čita dvaput (najprije za poredak, pa za letve stranice)
// čeka zajedno jedan rok, letve iznad praga čita jednom, a stanje koje je
// stiglo ne čita ponovno.
func TestPopisUJednomRoku(t *testing.T) {
	kratkiRokUredjaja(t, 300*time.Millisecond)
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 6, 520)
	p.uredjaj(t, p.primjerovo, 1, 120)
	p.mjerila.traje = map[string]*plato.Kvar{p.primjerovo.Code: zaglavljenOd(p.sada.Add(-2*time.Hour), 120)}
	prov, letve := p.provjera(), p.pregled(t)
	ctx := SJednimRokom(context.Background())
	for i := range 2 {
		var red []models.GaugeSummary
		if i == 0 {
			red = p.rs.UzKvarZaPoredak(ctx, prov, letve)
		} else {
			// da se čita ponovno, uređaj bi bio bez kvara
			p.mjerila.traje = nil
			red = p.rs.UzKvar(ctx, prov, letve, nil)
		}
		if k := letvaPopisa(t, red, p.primjerovo).Kvar; k == nil || k.Faza != models.PhaseRegular {
			t.Errorf("čitanje %d: %+v", i+1, k)
		}
	}
	if p.dobra.iznad != 1 {
		t.Errorf("letve iznad praga pročitane su %d puta", p.dobra.iznad)
	}
	// i stanje označene letve čita se jednom: drugi put bi kvar razdoblja
	// (700 cm) vrijedio kao dobro očitanje
	p.uredjaj(t, p.primjerovo, 4, 700)
	raniji := map[string][]plato.Kvar{p.primjerovo.Code: {{Vrsta: plato.Zaglavljen, Od: p.sada.Add(-5 * time.Hour), Do: p.sada.Add(-3 * time.Hour), Cm: 700}}}
	p.mjerila.raniji = raniji
	p.oznake = map[string][]models.KvarUredjaja{p.primjerovo.Code: {{Letva: p.primjerovo.Code, Od: p.sada.Add(-2 * time.Hour)}}}
	ctx, letve = SJednimRokom(context.Background()), p.pregled(t)
	for i := range 2 {
		k := letvaPopisa(t, p.rs.UzKvar(ctx, prov, letve, nil), p.primjerovo).Kvar
		if k == nil || k.Dobro == nil || *k.Dobro.LevelCm != 520 {
			t.Errorf("označena letva, čitanje %d: %+v", i+1, k)
		}
		p.mjerila.raniji = nil
	}
	// stanje kojem raniji kvarovi nisu pročitani drugi poziv čita ponovno
	p.oznake, p.mjerila.raniji, p.mjerila.greskaRanije = nil, raniji, errors.New("arhiva je zaključana")
	p.mjerila.traje = map[string]*plato.Kvar{p.primjerovo.Code: zaglavljenOd(p.sada.Add(-2*time.Hour), 120)}
	ctx = SJednimRokom(context.Background())
	for i, want := range []int{700, 520} {
		k := letvaPopisa(t, p.rs.UzKvar(ctx, prov, letve, nil), p.primjerovo).Kvar
		if k == nil || k.Dobro == nil || *k.Dobro.LevelCm != want {
			t.Errorf("raniji kvarovi, čitanje %d: %+v; treba dobro od %d cm", i+1, k, want)
		}
		p.mjerila.greskaRanije = nil
	}
	// potrošeni rok se zbraja kroz pozive
	spora := &mjerilaPopisa{naucenost: plato.Naucena, cekaTraje: map[string]time.Duration{p.primjerovo.Code: 5 * time.Second}}
	prov = NovaProvjeraKvara(spora, nil, nil).UzPopise(nil, p.dobra)
	ctx = SJednimRokom(context.Background())
	pocetak := time.Now()
	for range 3 {
		prov.UredjajiLetava(ctx, letve)
	}
	if d := time.Since(pocetak); d < RokUredjaja || d > RokUredjaja+2*najmanjeCekanje+200*time.Millisecond {
		t.Errorf("tri čitanja čekala su %v; treba jedan rok i dva puta po %v", d, najmanjeCekanje)
	}
}

// Čekanje svih poziva istog prikaza zbraja se u jedan rok, a kad je on
// istekao, čitanje se više ne počinje i letva je neprovjerena.
func TestRokSeZbraja(t *testing.T) {
	kratkiRokUredjaja(t, 800*time.Millisecond)
	ctx := SJednimRokom(context.Background())
	for _, d := range []time.Duration{300 * time.Millisecond, 100 * time.Millisecond} {
		cekao(ctx, d)
	}
	if d := cekanjeUredjaja(ctx); d != 400*time.Millisecond {
		t.Errorf("poslije 300 i 100 ms ostaje %v; treba 400 ms", d)
	}
	istekao, prekini := context.WithCancel(ctx)
	prekini()
	poceto := make(chan string, 1)
	u := stanjaURoku(istekao, []string{"primjer"}, func(_ context.Context, sifra string, _ func(UredjajLetve)) UredjajLetve {
		poceto <- sifra
		return UredjajLetve{}
	})
	if !u["primjer"].Neprovjereno() {
		t.Errorf("rok je istekao, a letva je provjerena: %+v", u)
	}
	select {
	case s := <-poceto:
		t.Errorf("rok je istekao, a počelo je čitanje letve %s", s)
	case <-time.After(100 * time.Millisecond):
	}
}

// Četiri letve čije stanje kasni ne smiju zaustaviti petu.
func TestSporeLetveNeZaustaveOstale(t *testing.T) {
	kratkiRokUredjaja(t, 100*time.Millisecond)
	m := &mjerilaPopisa{naucenost: plato.Naucena, cekaTraje: map[string]time.Duration{}}
	sifre := []string{"s1", "s2", "s3", "s4", "brza"}
	for _, s := range sifre[:4] {
		m.cekaTraje[s] = 5 * time.Second
	}
	u := NovaProvjeraKvara(m, nil, nil).UredjajiRazdoblja(context.Background(), sifre)
	if u["brza"].Neprovjereno() || !u["s1"].Neprovjereno() {
		t.Errorf("brza %+v, spora %+v", u["brza"], u["s1"])
	}
}

// Trenutno je stanje za stranicu letve: s kvarovima koji su prestali, a
// letva koja još nije naučena je neprovjerena.
func TestStanjeLetveSada(t *testing.T) {
	p := noviPopisStanja(t)
	od, vrijednost := p.sada.Add(-ProzorDobrog), uredjaja(700, p.sada.Add(-20*time.Hour))
	p.mjerila.raniji = map[string][]plato.Kvar{p.primjerovo.Code: {{Vrsta: plato.Zaglavljen, Od: p.sada.Add(-21 * time.Hour), Do: p.sada.Add(-19 * time.Hour), Cm: 700}}}
	for _, s := range []struct {
		naucenost plato.Naucenost
		slucaj    SlucajKvara
	}{{plato.Naucena, KvarNepotvrden}, {plato.Nenaucena, KvarNeprovjeren}, {plato.BezArhive, BezKvara}} {
		p.mjerila.naucenost = s.naucenost
		if k := p.provjera().Trenutno(context.Background(), p.primjerovo, od); k.Za(vrijednost).Slucaj != s.slucaj || k.Neprovjeren() != (s.slucaj == KvarNeprovjeren) {
			t.Errorf("naučenost %v: %+v", s.naucenost, k.Za(vrijednost))
		}
	}
	var bez *ProvjeraKvara
	if k := bez.Trenutno(context.Background(), p.primjerovo, od); k.Za(vrijednost).Slucaj != BezKvara {
		t.Errorf("bez provjere: %+v", k)
	}
	if k := p.provjera().Trenutno(context.Background(), &models.Station{}, od); k.Za(vrijednost).Slucaj != BezKvara {
		t.Errorf("letva bez šifre: %+v", k)
	}
	k := KvarIz([]models.KvarUredjaja{{Letva: "ravnica", Od: p.sada.Add(-30 * time.Hour)}}, false, UredjajLetve{})
	if !k.PodOznakom(vrijednost) || k.PodOznakom(uredjaja(700, p.sada.Add(-40*time.Hour))) || k.PodOznakom(rucno(700, vrijednost.MeasuredAt)) {
		t.Error("oznaka pokriva samo vrijednosti uređaja, od svog početka")
	}
}

// Razlog zašto se kvar uređaja letve ne provjerava.
func TestBezProvjereKvara(t *testing.T) {
	var bez *ProvjeraKvara
	for ime, s := range map[string]struct {
		p     *ProvjeraKvara
		treba string
	}{
		"bez provjere":      {bez, RazlogRacunaloBezProvjere},
		"bez mjerila":       {NovaProvjeraKvara(nil, nil, nil), RazlogRacunaloBezProvjere},
		"izuzeta letva":     {NovaProvjeraKvara(&mjerilaPopisa{izuzeta: true}, nil, nil), RazlogIzuzeteLetve},
		"bez arhive":        {NovaProvjeraKvara(&mjerilaPopisa{naucenost: plato.BezArhive}, nil, nil), RazlogRacunaloBezProvjere},
		"provjerava se":     {NovaProvjeraKvara(&mjerilaPopisa{naucenost: plato.Naucena}, nil, nil), ""},
		"još nije učena":    {NovaProvjeraKvara(&mjerilaPopisa{naucenost: plato.Nenaucena}, nil, nil), ""},
		"ne kaže naučenost": {NovaProvjeraKvara(sporaMjerila{}, nil, nil), ""},
	} {
		if r := s.p.BezProvjere(context.Background(), "ravnica"); r != s.treba {
			t.Errorf("%s: %q; treba %q", ime, r, s.treba)
		}
	}
}

// Letvi izuzetoj iz provjere (elektrana) raniji kvarovi se ne čitaju ni za
// zid: nema ni kvara ni greške, pa uz nju ne piše „nije provjereno”.
func TestIzuzetaLetvaNaZidu(t *testing.T) {
	sad := time.Now()
	m := &mjerilaPopisa{naucenost: plato.Naucena, raniji: map[string][]plato.Kvar{"elektrana": {{Vrsta: plato.Zaglavljen, Od: sad.Add(-5 * time.Hour), Do: sad, Cm: 700}}}}
	for _, izuzeta := range []bool{false, true} {
		m.izuzeta = izuzeta
		u := NovaProvjeraKvara(m, nil, nil).UredjajiRazdoblja(context.Background(), []string{"elektrana"})["elektrana"]
		if u.nepotvrden() == izuzeta || u.Neprovjereno() {
			t.Errorf("izuzeta %v: %+v", izuzeta, u)
		}
	}
}

// Bez provjere popis ostaje kakav je bio, a zadnjeg dobrog nema.
func TestPopisBezProvjere(t *testing.T) {
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 1, 520)
	ctx, letve := context.Background(), p.pregled(t)
	var bez *ProvjeraKvara
	if bez.UzPopise(nil, p.dobra) != nil {
		t.Error("UzPopise bez provjere")
	}
	for ime, red := range map[string][]models.GaugeSummary{"UzKvar": p.rs.UzKvar(ctx, bez, letve, nil), "poredak": p.rs.UzKvarZaPoredak(ctx, bez, letve)} {
		if len(red) != len(letve) || letvaPopisa(t, red, p.primjerovo).Kvar != nil {
			t.Errorf("%s bez provjere mijenja popis", ime)
		}
	}
	if len(bez.UredjajiLetava(ctx, letve))+len(bez.UredjajiRazdoblja(ctx, []string{"ravnica"})) != 0 {
		t.Error("stanje uređaja bez provjere")
	}
	if d, err := bez.ZadnjeDobro(ctx, p.primjerovo.ID.String(), KvarLetve{}); d != nil || err != nil {
		t.Errorf("zadnje dobro bez provjere: %v, %v", d, err)
	}
	if oz, greska := bez.Oznake(ctx); oz != nil || greska {
		t.Errorf("oznake bez provjere: %v, %v", oz, greska)
	}
	// provjera bez popisa: letve iznad praga i zadnje dobro se ne čitaju
	samoMjerila := NovaProvjeraKvara(p.mjerila, nil, nil)
	if u := samoMjerila.UredjajiLetava(ctx, letve); len(u) != 1 || u[p.primjerovo.Code].Neprovjereno() {
		t.Errorf("provjera bez dobrih očitanja: %+v", u)
	}
}

// Upis samo s temperaturom ne miče stadij: letva koja je bila iznad praga
// zadrži zadnji vodostaj, a ona koja nije ostane s novim upisom.
func TestUpisBezVodostajaNeMiceStadij(t *testing.T) {
	temperatura := func(p *popisStanja) {
		c := 4.5
		p.upisi(t, models.Reading{StationID: p.primjerovo.ID.String(), MeasuredAt: p.sada, TempC: &c})
	}
	p := noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 6, 505)
	p.uredjaj(t, p.primjerovo, 3, 520)
	temperatura(p)
	g := letvaPopisa(t, p.pregled(t), p.primjerovo)
	if g.Phase != models.PhaseRegular || g.Latest.LevelCm == nil || *g.Latest.LevelCm != 520 || g.Previous == nil || *g.Previous.LevelCm != 505 ||
		g.BezVodostaja == nil || g.BezVodostaja.TempC == nil {
		t.Errorf("letva u obrani: %+v", g)
	}

	p = noviPopisStanja(t)
	p.uredjaj(t, p.primjerovo, 3, 250)
	temperatura(p)
	if g := letvaPopisa(t, p.pregled(t), p.primjerovo); g.Latest.LevelCm != nil || g.BezVodostaja != nil || g.Phase != models.PhaseUnknown {
		t.Errorf("letva ispod praga: %+v", g)
	}

	// greška čitanja zaustavi pregled, a ne pokaže letvu bez stadija
	prekinut, odustani := context.WithCancel(context.Background())
	odustani()
	bezVodostaja := &models.GaugeSummary{StationID: p.primjerovo.ID.String(), Latest: &models.Reading{MeasuredAt: p.sada}}
	if err := p.rs.postaviStadij(prekinut, bezVodostaja, p.primjerovo); err == nil || bezVodostaja.Phase != models.PhaseUnknown {
		t.Errorf("prekinuto čitanje: %v, %v", err, bezVodostaja.Phase)
	}
}

// Zid: spora letva ne potroši rok ostalima, a vrijednost iz kvara koji je
// prestao nosi „nije potvrđeno” i razlog, i kad uređaj sada radi.
func TestZidSporaLetvaIPrestaliKvar(t *testing.T) {
	kratkiRokUredjaja(t, 200*time.Millisecond)
	p := noviPopisStanja(t)
	druga := &models.Station{ID: uuid.New(), Code: "ravnica-2", Name: "Ravnica", Prep: pragCm(300), Regular: pragCm(500)}
	if err := p.rs.stationRepo.CreateStation(context.Background(), druga); err != nil {
		t.Fatal(err)
	}
	p.uredjaj(t, druga, 5, 520)        // u kvaru koji je prestao
	p.uredjaj(t, druga, 2, 510)        // poslije kvara
	p.uredjaj(t, p.primjerovo, 1, 530) // na zidu prva, a stanje joj kasni
	p.mjerila.cekaTraje = map[string]time.Duration{p.primjerovo.Code: 5 * time.Second}
	p.mjerila.raniji = map[string][]plato.Kvar{druga.Code: {{Vrsta: plato.Zaglavljen, Od: p.sada.Add(-6 * time.Hour), Do: p.sada.Add(-4 * time.Hour), Cm: 520}}}
	redci := func() string {
		t.Helper()
		zid := NewZidService(ledger.New(p.baza, "test"), nil, nil, nil, p.users, p.rs.stationRepo, nil)
		zid.SetProvjeraKvara(p.provjera())
		dog, _, err := zid.Zadnji(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, FiltarZida{Modul: ModulOcitanja, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range dog {
			out = append(out, d.Tekst)
		}
		return strings.Join(out, "\n")
	}
	tekst := redci()
	for _, want := range []string{
		"+530 cm · Redovna obrana · nije provjereno",
		"+510 cm · Redovna obrana · ",
		"+520 cm · Redovna obrana · nije potvrđeno: mjerni uređaj je vjerojatno u kvaru",
	} {
		if !strings.Contains(tekst, want) {
			t.Errorf("na zidu nema %q:\n%s", want, tekst)
		}
	}
	if strings.Count(tekst, "nije") != 2 {
		t.Errorf("očitanje poslije kvara je dobro:\n%s", tekst)
	}
	// kvar koji traje zna se i dok raniji kasne, a ostalo nije provjereno
	p.mjerila.cekaTraje, p.mjerila.raniji = nil, nil
	p.mjerila.traje = map[string]*plato.Kvar{druga.Code: zaglavljenOd(p.sada.Add(-3*time.Hour), 510)}
	p.mjerila.cekaRaniji = map[string]time.Duration{druga.Code: 5 * time.Second}
	tekst = redci()
	if !strings.Contains(tekst, "+510 cm · Redovna obrana · nije potvrđeno: ") || !strings.Contains(tekst, "+520 cm · Redovna obrana · nije provjereno") {
		t.Errorf("raniji kvarovi kasne:\n%s", tekst)
	}
}
