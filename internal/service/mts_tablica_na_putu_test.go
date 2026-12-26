package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

type okolinaTablice struct {
	s       *MtsService
	ctx     context.Context
	u       *models.User
	uprava  *models.UserPermissions
	svi     *models.UserPermissions
	osijek  *models.Skladiste
	draz    *models.Skladiste
	belisce *models.Skladiste
	metk    *models.Skladiste
}

func pripremiOkolinuTablice(t *testing.T) *okolinaTablice {
	t.Helper()
	s, osijek, ctx, u, uprava, baza := pripremiMtsIBazu(t)
	sviNaPut(s)
	svi := &models.UserPermissions{IsGlobalAdmin: true}
	for _, q := range []string{
		`INSERT OR IGNORE INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Split', 'COP Split')`,
		`INSERT OR IGNORE INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (40, 'F', 'Neretva', 'VGI', 'Metković')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	o := &okolinaTablice{
		s: s, ctx: ctx, u: u, uprava: uprava, svi: svi, osijek: osijek,
		draz:    &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Draž", Aktivno: true},
		belisce: &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Belišće", Aktivno: true},
		metk:    &models.Skladiste{Sektor: "F", AreaID: 40, Naziv: "Skladište Metković", Aktivno: true},
	}
	for _, sk := range []*models.Skladiste{o.draz, o.belisce, o.metk} {
		if err := s.SpremiSkladiste(ctx, svi, sk); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func (o *okolinaTablice) provedi(t *testing.T, z Zahvat) string {
	t.Helper()
	redci, err := o.s.Provedi(o.ctx, o.u, o.uprava, z)
	if err != nil {
		t.Fatal(err)
	}
	return redci[0].VezaID
}

func (o *okolinaTablice) zaprimi(t *testing.T, veza string, kol float64, dan time.Time) {
	t.Helper()
	if _, err := o.s.Zaprimi(o.ctx, o.u, o.svi, Zaprimanje{VezaID: veza, Kolicina: kol, Datum: dan}); err != nil {
		t.Fatal(err)
	}
}

func (o *okolinaTablice) upisiScenarij(t *testing.T) {
	t.Helper()
	d28 := time.Date(2025, 12, 28, 10, 0, 0, 0, models.Zagreb)
	d29 := time.Date(2025, 12, 29, 10, 0, 0, 0, models.Zagreb)
	d30 := time.Date(2025, 12, 30, 10, 0, 0, 0, models.Zagreb)
	d31 := time.Date(2025, 12, 31, 10, 0, 0, 0, models.Zagreb)
	d02 := time.Date(2026, 1, 2, 10, 0, 0, 0, models.Zagreb)

	o.provedi(t, Zahvat{Vrsta: models.PrometPrimka, Datum: d28, SkladisteID: o.osijek.ID, VrstaID: "lopata", Kolicina: 200})
	o.provedi(t, Zahvat{Vrsta: models.PrometPrimka, Datum: d28, SkladisteID: o.osijek.ID, VrstaID: "vrece-50x80", Oblik: models.OblikPrazno, Kolicina: 500})

	// 1) poslano 30.12., zaprimljeno 2.1. (međusektorski B -> F)
	v1 := o.provedi(t, Zahvat{Vrsta: models.PrometPrijenos, Datum: d30, SkladisteID: o.osijek.ID, NaSkladisteID: o.metk.ID, VrstaID: "lopata", Kolicina: 30})
	o.zaprimi(t, v1, 30, d02)

	// 2) poslano 29.12. (40 kom), djelomično zaprimljeno 30.12. (15), ostatak 2.1. (25)
	v2 := o.provedi(t, Zahvat{Vrsta: models.PrometPrijenos, Datum: d29, SkladisteID: o.osijek.ID, NaSkladisteID: o.draz.ID, VrstaID: "lopata", Kolicina: 40})
	o.zaprimi(t, v2, 15, d30)
	o.zaprimi(t, v2, 25, d02)

	// 3) poslano 31.12., još nezaprimljeno
	o.provedi(t, Zahvat{Vrsta: models.PrometPrijenos, Datum: d31, SkladisteID: o.osijek.ID, NaSkladisteID: o.belisce.ID, VrstaID: "vrece-50x80", Oblik: models.OblikPrazno, Kolicina: 100})

	// 4) poslano 29.12., zaprimljeno u cijelosti 31.12. -> nije na putu 31.12.
	v4 := o.provedi(t, Zahvat{Vrsta: models.PrometPrijenos, Datum: d29, SkladisteID: o.osijek.ID, NaSkladisteID: o.draz.ID, VrstaID: "lopata", Kolicina: 10})
	o.zaprimi(t, v4, 10, d31)

	// 5) poslano 29.12., poništeno/otpisano manjak 30.12. -> nije na putu 31.12.
	v5 := o.provedi(t, Zahvat{Vrsta: models.PrometPrijenos, Datum: d29, SkladisteID: o.osijek.ID, NaSkladisteID: o.draz.ID, VrstaID: "lopata", Kolicina: 5})
	if err := o.s.repo.SaveDolazak(o.ctx, []models.Promet{
		{Datum: d30, VrstaID: "lopata", Kolicina: 5, Vrsta: models.PrometPrijenos, Sektor: "B", SkladisteID: o.draz.ID, VezaID: v5, UserID: o.u.ID.String(), UserName: o.u.FullName, Napomena: "manjak pri prijevozu"},
		{Datum: d30, VrstaID: "lopata", Kolicina: -5, Vrsta: models.PrometOtpis, Sektor: "B", SkladisteID: o.draz.ID, VezaID: v5, UserID: o.u.ID.String(), UserName: o.u.FullName, Napomena: "manjak pri prijevozu: poništeno"},
	}); err != nil {
		t.Fatal(err)
	}

	// 6) poslano tek 2.1. -> nije na putu 31.12.
	o.provedi(t, Zahvat{Vrsta: models.PrometPrijenos, Datum: d02, SkladisteID: o.osijek.ID, NaSkladisteID: o.draz.ID, VrstaID: "lopata", Kolicina: 7})
}

func provjeriPosiljkuTablice(t *testing.T, p models.Posiljka, kol float64, premaID string) {
	t.Helper()
	if p.NaPutu() != kol || p.Slanje.PremaSkladisteID != premaID {
		t.Errorf("pošiljka: naPutu=%v prema=%s, očekivano %v %s", p.NaPutu(), p.Slanje.PremaSkladisteID, kol, premaID)
	}
}

// Tablica za Glavni centar na zadani dan: roba poslana najkasnije na taj dan
// koja je zaprimljena poslije njega ili još nije zaprimljena stoji u zasebnom
// popisu NaPutu i ne mijenja količine u skladištima ni zbroj. Poništeni ili
// zaprimljeni prijenosi do tog dana ne ulaze, međusektorski prijenos vide oba
// sektora, a dan se računa u našem vremenu.
func TestTablicaNaPutuNaDan(t *testing.T) {
	o := pripremiOkolinuTablice(t)
	o.upisiScenarij(t)

	// UTC 30.12. 23:30 = 31.12. 00:30 u Zagrebu
	danUTC := time.Date(2025, 12, 30, 23, 30, 0, 0, time.UTC)
	tabB, err := o.s.Tablica(o.ctx, "B", danUTC)
	if err != nil {
		t.Fatal(err)
	}
	if tabB.NaPutuGreska != "" || tabB.StanjeU(o.osijek.ID, "lopata") != 115 || tabB.StanjeU(o.draz.ID, "lopata") != 25 || tabB.UkupnoStanje("lopata") != 140 {
		t.Fatalf("stanje sektora B: greska=%q osijek=%v draz=%v ukupno=%v", tabB.NaPutuGreska, tabB.StanjeU(o.osijek.ID, "lopata"), tabB.StanjeU(o.draz.ID, "lopata"), tabB.UkupnoStanje("lopata"))
	}
	if len(tabB.NaPutu) != 3 {
		t.Fatalf("sektor B na putu ima %d pošiljaka, treba 3", len(tabB.NaPutu))
	}
	provjeriPosiljkuTablice(t, tabB.NaPutu[0], 25, o.draz.ID)
	provjeriPosiljkuTablice(t, tabB.NaPutu[1], 30, o.metk.ID)
	provjeriPosiljkuTablice(t, tabB.NaPutu[2], 100, o.belisce.ID)

	o.provjeriSektorF(t)
	o.provjeriDrazIPrazno(t)
}

func (o *okolinaTablice) provjeriSektorF(t *testing.T) {
	t.Helper()
	d31 := time.Date(2025, 12, 31, 10, 0, 0, 0, models.Zagreb)
	tabF, err := o.s.Tablica(o.ctx, "F", d31)
	if err != nil {
		t.Fatal(err)
	}
	if tabF.StanjeU(o.metk.ID, "lopata") != 0 || len(tabF.NaPutu) != 1 || tabF.NaPutu[0].NaPutu() != 30 {
		t.Fatalf("sektor F: stanje=%v naPutu=%+v", tabF.StanjeU(o.metk.ID, "lopata"), tabF.NaPutu)
	}
}

func (o *okolinaTablice) provjeriDrazIPrazno(t *testing.T) {
	t.Helper()
	d28 := time.Date(2025, 12, 28, 10, 0, 0, 0, models.Zagreb)
	d31 := time.Date(2025, 12, 31, 10, 0, 0, 0, models.Zagreb)
	tabDraz, err := o.s.TablicaSkladista(o.ctx, o.draz.ID, d31)
	if err != nil || len(tabDraz.NaPutu) != 1 || tabDraz.NaPutu[0].NaPutu() != 25 {
		t.Fatalf("TablicaSkladista Draž: %+v %v", tabDraz, err)
	}
	tabPrazno, err := o.s.Tablica(o.ctx, "B", d28)
	if err != nil || len(tabPrazno.NaPutu) != 0 || tabPrazno.NaPutuGreska != "" {
		t.Fatalf("28.12. ne smije biti ništa na putu: %+v %v", tabPrazno, err)
	}
}

// Kad se pošiljke na dan ne daju pročitati, tablica ostaje sa stanjima, a uz
// nju stoji kratka poruka bez teksta greške baze.
func TestTablicaKadSePosiljkeNeDajuProcitat(t *testing.T) {
	s, osijek, ctx, u, uprava, baza := pripremiMtsIBazu(t)
	dan := time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)
	if _, err := s.Provedi(ctx, u, uprava, Zahvat{Vrsta: models.PrometPrimka, Datum: dan, SkladisteID: osijek.ID, VrstaID: "lopata", Kolicina: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`ALTER TABLE mts_promet RENAME COLUMN prema_mjesto TO prema_mjesto_staro`); err != nil {
		t.Fatal(err)
	}
	tab, err := s.Tablica(ctx, "B", dan)
	if err != nil || tab.StanjeU(osijek.ID, "lopata") != 50 {
		t.Fatalf("tablica bez pošiljaka: %+v %v", tab, err)
	}
	if tab.NaPutuGreska == "" || strings.Contains(tab.NaPutuGreska, "no such column") {
		t.Errorf("poruka o grešci pošiljaka: %q", tab.NaPutuGreska)
	}
	if _, err := s.NaPutuNaDan(ctx, "B", dan); err == nil {
		t.Error("NaPutuNaDan mora vratiti grešku")
	}
}

// Tablica i TablicaSkladista javljaju grešku kad se skladišta ne daju pročitati.
func TestTablicaBezTabliceSkladista(t *testing.T) {
	s, osijek, ctx, _, _, baza := pripremiMtsIBazu(t)
	dan := time.Date(2025, 12, 31, 0, 0, 0, 0, models.Zagreb)
	if _, err := baza.Exec(`ALTER TABLE mts_skladista RENAME TO mts_skladista_nema`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Tablica(ctx, "B", dan); err == nil {
		t.Error("Tablica bez mts_skladista mora vratiti grešku")
	}
	if _, err := s.TablicaSkladista(ctx, osijek.ID, dan); err == nil {
		t.Error("TablicaSkladista bez mts_skladista mora vratiti grešku")
	}
}
