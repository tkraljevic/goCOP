package web

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Stadij iz zadnjeg dobrog očitanja kad je mjerni uređaj u kvaru koji je
// prepoznao program ili čeka ručno očitanje (B): poredak popisa, zadnje
// dobro koje se ne da pročitati i raniji kvar istog uređaja. Letve i
// brojevi su izmišljeni.

// spustena je Primjerska Luka kojoj je operater upisao 398 cm prije 3 h, a
// uređaj od prije 2 h stoji na 120 cm.
func (p *postavaStadija) spustena(t *testing.T) {
	t.Helper()
	p.spustenaNa(t, 120)
}

// spustenaNa je spustena s uređajem koji stoji na cm.
func (p *postavaStadija) spustenaNa(t *testing.T, cm int) {
	t.Helper()
	p.zamijeniOcitanja(t, []models.Reading{p.rucnoU(p.sat.Add(-3*time.Hour), 398),
		p.uredjajU(p.sat.Add(-2*time.Hour), cm), p.uredjajU(p.sat.Add(-time.Hour), cm)})
}

// zaglavljena je kvar Primjerske Luke koji traje od prije 2 h.
func (p *postavaStadija) zaglavljena() map[string]*plato.Kvar {
	return map[string]*plato.Kvar{p.luka.Code: {Vrsta: plato.Zaglavljen, Od: p.sat.Add(-2 * time.Hour), Do: p.sat, Cm: 120, Traje: true}}
}

// uzMjerila postavlja provjeru kvara nad mjerilima m.
func (p *postavaStadija) uzMjerila(m service.MjerilaKvara) {
	prov := service.NovaProvjeraKvara(m, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	p.prov = prov
	p.h.SetProvjeraKvara(func() *service.ProvjeraKvara { return prov })
}

// kratkiRok skraćuje rok čekanja stanja uređaja za vrijeme testa.
func kratkiRok(t *testing.T, d time.Duration) {
	t.Helper()
	rok := service.RokUredjaja
	service.RokUredjaja = d
	t.Cleanup(func() { service.RokUredjaja = rok })
}

// letveUPripremi upisuje n letava u pripremnom stanju.
func (p *postavaStadija) letveUPripremi(t *testing.T, n int) {
	t.Helper()
	ctx := context.Background()
	var rds []models.Reading
	for i := range n {
		st := &models.Station{ID: uuid.New(), Code: fmt.Sprintf("aletva-%02d", i), Name: fmt.Sprintf("Aletva %02d", i),
			Prep: models.Threshold{Cm: cmPtr(100)}, Regular: models.Threshold{Cm: cmPtr(200)}, Emergency: models.Threshold{Cm: cmPtr(300)}}
		if err := p.stanice.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
		cm := 150
		rds = append(rds, models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: p.sat.Add(-time.Hour), LevelCm: &cm,
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
	}
	if _, err := p.ocitanja.ImportBatch(ctx, rds); err != nil {
		t.Fatal(err)
	}
}

// Letva kojoj je uređaj u kvaru pao ispod praga, a zadnje dobro joj je u
// redovnoj obrani, stoji prva na prvoj stranici popisa Očitanja i prva na
// naslovnoj, a ne iza letava u pripremnom stanju.
func TestLetvaUBPoStadijuZadnjegDobrog(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	p.spustena(t)
	p.letveUPripremi(t, registryPerPage+10)
	kv.stanje = p.zaglavljena()

	z := znackaPopisaRe.FindStringSubmatch(zoviKao(t, p.mux, "/readings"))
	want := "Redovna obrana (iz očitanja " + satDobrog(p.sat.Add(-3*time.Hour), time.Now()) + ", 398 cm) · nije potvrđeno"
	if z == nil || z[1] != want {
		t.Errorf("prva značka popisa %q; treba %q", z, want)
	}
	pregled, err := p.h.readingService.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	k := karticaVodostaja(p.h.readingService.UzKvar(context.Background(), p.prov, pregled, nil), bezPrije, time.Now())
	if len(k.Redovi) == 0 || k.Redovi[0].Letva != p.luka.ID.String() {
		t.Errorf("prvi redak naslovne nije Primjerska Luka: %+v", k.Redovi[:min(len(k.Redovi), 1)])
	}
}

// Uređaj u kvaru koji je letvu spustio samo u niži stadij obrane: zadnje
// dobro joj je u redovnoj obrani, a uređaj stoji u pripremnom stanju. I ona
// ide prije letava u pripremnom stanju, a ne na drugu stranicu.
func TestLetvaUNizemStadijuNaPrvojStranici(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	p.spustenaNa(t, 320)
	p.letveUPripremi(t, registryPerPage+10)
	kv.stanje = p.zaglavljena()

	z := znackaPopisaRe.FindStringSubmatch(zoviKao(t, p.mux, "/readings"))
	want := "Redovna obrana (iz očitanja " + satDobrog(p.sat.Add(-3*time.Hour), time.Now()) + ", 398 cm) · nije potvrđeno"
	if z == nil || z[1] != want {
		t.Errorf("prva značka popisa %q; treba %q", z, want)
	}
}

// dobraBezOcitanja: zna se koje su letve bile iznad praga, a zadnje dobro
// očitanje se ne da pročitati.
type dobraBezOcitanja struct {
	dobraSGreskom
	iznad map[string]bool
}

func (d dobraBezOcitanja) LetveIznadPragaOd(context.Context, time.Time) (map[string]bool, error) {
	return d.iznad, nil
}

// Kad se u B zadnje dobro ne da pročitati, a uređaj javlja vodostaj ispod
// praga, ne zna se je li letva u obrani: ostaje na naslovnoj i na popisu uz
// „nije provjereno”. Kad je i uređaj iznad praga, stadij ostaje iz njega.
func TestUBDobroSeNeDaProcitati(t *testing.T) {
	kv := &kvaroviZadani{}
	p := novaPostavaStadija(t, kv)
	kv.stanje = p.zaglavljena()
	p.prov.UzPopise(p.oznake.PoLetvama, dobraBezOcitanja{iznad: map[string]bool{p.luka.ID.String(): true}})

	v := p.prikaz(t)
	if v.popis != "Izvanredna obrana · nije potvrđeno" || v.naslovna == nil || v.naslovna.Oznaka == nil {
		t.Errorf("uređaj iznad praga: popis %q, naslovna %+v", v.popis, v.naslovna)
	}

	p.spustena(t)
	v = p.prikaz(t)
	sporedno := satOcitanja(p.sat.Add(-time.Hour), time.Now()) + " · nije provjereno · mjerni uređaj je vjerojatno u kvaru"
	for ime, r := range map[string]*RedakKartice{"naslovna": v.naslovna, "područje": v.podrucje} {
		if r == nil || r.Oznaka != nil || r.Hitno || r.Vrijednost != "120 cm" || r.Sporedno != sporedno {
			t.Errorf("%s: %+v; treba sporedno %q", ime, r, sporedno)
		}
	}
	if v.popis != "nije provjereno" {
		t.Errorf("popis %q", v.popis)
	}
}

// Uređaj je bio u kvaru, kratko proradio i opet stao. Zadnje dobro je
// očitanje prije prvog kvara, isto na naslovnoj, popisu i stranici
// letve; vrijednost iz prvog kvara nije dobra.
func TestZadnjeDobroPreskaceRanijiKvar(t *testing.T) {
	postava := func(t *testing.T) (*postavaStadija, *kvaroviZadani, string) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		dobro := p.sat.Add(-7 * time.Hour)
		p.zamijeniOcitanja(t, []models.Reading{p.uredjajU(dobro, 398),
			p.uredjajU(p.sat.Add(-6*time.Hour), 122), p.uredjajU(p.sat.Add(-4*time.Hour), 122),
			p.uredjajU(p.sat.Add(-2*time.Hour), 120), p.uredjajU(p.sat.Add(-time.Hour), 120)})
		kv.stanje = p.zaglavljena()
		kv.prestali = map[string][]plato.Kvar{p.luka.Code: {{Vrsta: plato.Zaglavljen, Od: p.sat.Add(-6 * time.Hour), Do: p.sat.Add(-4 * time.Hour), Cm: 122}}}
		return p, kv, "Redovna obrana (iz očitanja " + satDobrog(dobro, time.Now()) + ", 398 cm) · nije potvrđeno"
	}
	t.Run("isto svugdje", func(t *testing.T) {
		p, _, want := postava(t)
		v := p.prikaz(t)
		if v.naslovna == nil || v.naslovna.Oznaka == nil || v.naslovna.Oznaka.Tekst != want {
			t.Errorf("naslovna: %+v", v.naslovna)
		}
		if v.popis != want || v.vrh != want {
			t.Errorf("popis %q, vrh %q; treba %q", v.popis, v.vrh, want)
		}
	})
	// kvarovi razdoblja ne stignu u roku: letva ostaje u B po kvaru koji
	// traje, a ne „nije provjereno”
	t.Run("raniji kvarovi ne stignu", func(t *testing.T) {
		p, kv, _ := postava(t)
		p.spustena(t)
		kv.prestali = nil
		spori := &sporaMjerila{kvaroviZadani: kv, pusti: make(chan struct{})}
		defer close(spori.pusti)
		p.uzMjerila(spori)
		kratkiRok(t, 100*time.Millisecond)
		want := "Redovna obrana (iz očitanja " + satDobrog(p.sat.Add(-3*time.Hour), time.Now()) + ", 398 cm) · nije potvrđeno"
		if z := znackaPopisaRe.FindStringSubmatch(zoviKao(t, p.mux, "/readings")); z == nil || z[1] != want {
			t.Errorf("popis %q; treba %q", z, want)
		}
	})
}

// brojacDobrih broji koliko se puta traže letve iznad praga.
type brojacDobrih struct {
	service.DobraOcitanja
	pozvano int
}

func (b *brojacDobrih) LetveIznadPragaOd(ctx context.Context, od time.Time) (map[string]bool, error) {
	b.pozvano++
	return b.DobraOcitanja.LetveIznadPragaOd(ctx, od)
}

// Popis Očitanja kvar čita dvaput, a letve koje su bile iznad praga traži
// jednim upitom za cijelu stranicu.
func TestLetveIznadPragaJednomPoStranici(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	b := &brojacDobrih{DobraOcitanja: p.ocitanja}
	p.prov.UzPopise(p.oznake.PoLetvama, b)
	zoviKao(t, p.mux, "/readings")
	if b.pozvano != 1 {
		t.Errorf("letve iznad praga tražene %d puta", b.pozvano)
	}
}

// Kartica Vodostaji rukovoditelja dionice uz novi pregled čeka stanje
// uređaja i stanje označene letve zajedno jedan rok, kao državna kartica.
func TestKarticaDioniceCekaJedanRok(t *testing.T) {
	h, p, _ := naslovnaSMjerilima(t)
	p.letveUPripremi(t, 1)
	p.oznaci(t)
	spori := &sporaSvaMjerila{sporaMjerila{kvaroviZadani: &kvaroviZadani{}, pusti: make(chan struct{})}}
	defer close(spori.pusti)
	prov := service.NovaProvjeraKvara(spori, p.oznake.ZaLetvu, p.ocitanja).UzPopise(p.oznake.PoLetvama, p.ocitanja)
	iz := h.izvori
	iz.UredjajiLetava = prov.UredjajiLetava
	iz.UzKvar = func(ctx context.Context, l []models.GaugeSummary, u map[string]service.UredjajLetve) []models.GaugeSummary {
		return p.h.readingService.UzKvar(ctx, prov, l, u)
	}
	iz.StanjaSektora = func(context.Context, string) (map[string]models.StanjeObrane, []models.Section, error) {
		return nil, []models.Section{dionicaProbe("B.16.2", "potok Primjer", []string{p.luka.ID.String()})}, nil
	}
	h.SetIzvori(iz)
	kratkiRok(t, 400*time.Millisecond)
	ruk := dozvoleNaslovne(false)
	ruk.User.Duties = []models.Duty{duznostDionica(models.RoleSectionLeader, "B.16.2")}
	pocetak := time.Now()
	k := h.karticaRukovoditeljaDionice(zahtjevSDozvolama(ruk), ruk, kVodostaji, time.Now())
	if d := time.Since(pocetak); d > 700*time.Millisecond {
		t.Errorf("kartica je čekala %v, a rok je %v i 150 ms", d, service.RokUredjaja)
	}
	if len(k.Redovi) != 1 || k.Redovi[0].Letva != p.luka.ID.String() {
		t.Errorf("retci: %+v", k.Redovi)
	}
}
