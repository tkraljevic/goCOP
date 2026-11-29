package peers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
	"gocop/internal/sadrzaj"
)

// probniKorak je korak razgovora bez ijedne riječi karte koji u razgovoru
// nikad ne počne
type probniKorak struct{}

func (*probniKorak) Zapocni(context.Context, VezaKoraka) TijekKoraka { return nil }
func (*probniKorak) Odbaci([]StavkaKoraka)                           {}

// probnaPrijava je ispravna prijava probnog koraka
func probnaPrijava() PrijavaKoraka {
	return PrijavaKoraka{Oznaka: "probni-korak/1", Vrsta: "probna-stavka", NajviseDodatnih: 3, Korak: &probniKorak{}}
}

// bezPrijave je čvor bez prijavljenog koraka. NewService ne prijavljuje
// nijedan korak, pa se tu samo provjeri da ga nema.
func bezPrijave(t *testing.T, id string) *Service {
	t.Helper()
	s := rubniCvor(t, id)
	if p := s.korak.Load(); p != nil {
		t.Fatalf("NewService je prijavio korak: %+v", p)
	}
	return s
}

// Iznimka vrijedi samo za oznaku iz razmjena.NaseMogucnosti. Tuđa oznaka
// pada po pravilu iz TestPrijaviKorakImeProtokolaKaoDio (ime protokola kao
// cijeli dio imena, broj iza '/' se ne gleda), i kad joj je ime ono iz
// NaseMogucnosti, a broj drugi: dijelovi-karte/21 pada uz karte, dijelovi
// i dijelovi-karte, a uz e i 1 prolazi, jer ni e ni 1 nije cijeli dio
// imena dijelovi-karte (Odluke (28. 11. 2026.)). Oznaka s imenom
// protokola kao prvim dijelom pada uz svako ime. Oznaka iz NaseMogucnosti
// prolazi i uz probni korak, bez karte.
func TestPrijaviKorakImeProtokolaUTudjojOznaci(t *testing.T) {
	for _, k := range []struct {
		ime       string
		tudjaPada bool // pada li dijelovi-karte/21
	}{
		{"karte", true}, {"dijelovi", true}, {"e", false}, {"1", false}, {"dijelovi-karte", true},
	} {
		ime := k.ime
		for _, c := range []struct {
			oznaka string
			pada   bool
		}{
			{ime + "-korak/1", true},
			{"dijelovi-karte/21", k.tudjaPada},
		} {
			s := bezPrijave(t, "cop-osijek")
			s.PostaviProtokol(ime)
			p := probnaPrijava()
			p.Oznaka = c.oznaka
			err := s.PrijaviKorak(p)
			if c.pada && !errors.Is(err, ErrOznakaSProtokolom) || !c.pada && err != nil {
				t.Errorf("%s, %s: %v, pada %v", ime, c.oznaka, err, c.pada)
			}
			if prijavljeno := s.korak.Load() != nil; prijavljeno == c.pada {
				t.Fatalf("%s, %s: prijavljeno %v", ime, c.oznaka, prijavljeno)
			}
		}
		s := bezPrijave(t, "cop-osijek")
		s.PostaviProtokol(ime)
		// ostale provjere vrijede i za oznaku iz NaseMogucnosti
		p := probnaPrijava()
		p.Oznaka, p.Vrsta = razmjena.OznakaDijeloviKarte, ""
		if err := s.PrijaviKorak(p); !errors.Is(err, ErrNeispravanKorak) {
			t.Errorf("%s: oznaka biblioteke bez vrste: %v", ime, err)
		}
		// a ispravna prijava s oznakom iz NaseMogucnosti prolazi i bez
		// karte, uz probni korak
		p = probnaPrijava()
		p.Oznaka = razmjena.OznakaDijeloviKarte
		if err := s.PrijaviKorak(p); err != nil {
			t.Errorf("%s: probni korak s oznakom iz NaseMogucnosti: %v", ime, err)
		}
		if k := s.korak.Load(); k == nil || k.Oznaka != p.Oznaka || k.Korak != p.Korak {
			t.Errorf("%s: prijavljeno %+v", ime, k)
		}
	}
}

// Neispravna prijava se odbije i ne ostavlja trag
func TestPrijaviKorakOdbija(t *testing.T) {
	s := bezPrijave(t, "cop-osijek")
	s.PostaviProtokol("proba-n04")
	for _, k := range []struct {
		ime     string
		izmjena func(*PrijavaKoraka)
		greska  error
	}{
		{"bez broja", func(p *PrijavaKoraka) { p.Oznaka = "probni-korak" }, razmjena.ErrNeispravnaOznaka},
		{"nula", func(p *PrijavaKoraka) { p.Oznaka = "probni-korak/0" }, razmjena.ErrNeispravnaOznaka},
		{"velika slova", func(p *PrijavaKoraka) { p.Oznaka = "Probni/1" }, razmjena.ErrNeispravnaOznaka},
		{"prazna", func(p *PrijavaKoraka) { p.Oznaka = "" }, razmjena.ErrNeispravnaOznaka},
		{"razmjena", func(p *PrijavaKoraka) { p.Oznaka = "razmjena/2" }, ErrOznakaBiblioteke},
		{"granica odbijenih", func(p *PrijavaKoraka) { p.Oznaka = razmjena.OznakaGranicaOdbijenih }, ErrOznakaBiblioteke},
		{"rupe", func(p *PrijavaKoraka) { p.Oznaka = "rupe/2" }, ErrOznakaBiblioteke},
		{"potpis verzije", func(p *PrijavaKoraka) { p.Oznaka = razmjena.OznakaPotpisVerzije }, ErrOznakaBiblioteke},
		{"web", func(p *PrijavaKoraka) { p.Oznaka = razmjena.OznakaWeb }, ErrOznakaBiblioteke},
		{"sadrzaj", func(p *PrijavaKoraka) { p.Oznaka = "sadrzaj/1" }, ErrOznakaBiblioteke},
		{"ime protokola", func(p *PrijavaKoraka) { p.Oznaka = "proba-n04-korak/1" }, ErrOznakaSProtokolom},
		{"bez vrste", func(p *PrijavaKoraka) { p.Vrsta = "" }, ErrNeispravanKorak},
		{"manje od nule", func(p *PrijavaKoraka) { p.NajviseDodatnih = -1 }, ErrNeispravanKorak},
		{"bez koraka", func(p *PrijavaKoraka) { p.Korak = nil }, ErrNeispravanKorak},
	} {
		p := probnaPrijava()
		k.izmjena(&p)
		if err := s.PrijaviKorak(p); !errors.Is(err, k.greska) {
			t.Errorf("%s: %v", k.ime, err)
		}
		if s.korak.Load() != nil {
			t.Fatalf("%s: prijava je ostala", k.ime)
		}
	}
	// ime protokola gleda se u trenutku prijave
	s.PostaviProtokol(Protocol)
	p := probnaPrijava()
	p.Oznaka = "proba-n04-korak/1"
	if err := s.PrijaviKorak(p); err != nil {
		t.Errorf("uz drugo ime protokola: %v", err)
	}
	// PRIJELAZNO do N05c: bez PostaviProtokol vrijedi zadano ime gocop
	if err := bezPrijave(t, "laptop-baranja").PrijaviKorak(PrijavaKoraka{Oznaka: "gocop-korak/1", Vrsta: "x", Korak: &probniKorak{}}); !errors.Is(err, ErrOznakaSProtokolom) {
		t.Errorf("uz zadano ime protokola: %v", err)
	}
}

// Ime protokola odbija oznaku samo kad je cijeli dio imena oznake, ne kad
// se nađe bilo gdje u oznaci (Odluke (28. 11. 2026.)); prazno ime protokola
// je čvor bez PostaviProtokol, uz zadano ime gocop
func TestPrijaviKorakImeProtokolaKaoDio(t *testing.T) {
	for _, k := range []struct {
		protokol, oznaka string
		greska           error
	}{
		{"karte", "probni-korak/1", nil},
		{"karte", "kartesko-korak/1", nil},
		{"karte", "karte/1", ErrOznakaSProtokolom},
		{"karte", "x-karte/1", ErrOznakaSProtokolom},
		{"karte", "karte-x/1", ErrOznakaSProtokolom},
		{"karte", "x-karte-y/1", ErrOznakaSProtokolom},
		{"1", "x/1", nil},
		{"1", "x-1/1", ErrOznakaSProtokolom},
		{"proba-n04", "proba-korak/1", nil},
		{"proba-n04", "x-proba-n04/1", ErrOznakaSProtokolom},
		{"gocop-sim", "gocop-korak/1", nil},
		{"gocop", "gocop-korak/1", ErrOznakaSProtokolom},
		{"", "gocop-korak/1", ErrOznakaSProtokolom},
		{"", "probni-korak/1", nil},
	} {
		s := bezPrijave(t, "cop-osijek")
		if k.protokol != "" {
			s.PostaviProtokol(k.protokol)
		}
		p := probnaPrijava()
		p.Oznaka = k.oznaka
		err := s.PrijaviKorak(p)
		if k.greska == nil && err != nil || k.greska != nil && !errors.Is(err, k.greska) {
			t.Errorf("protokol %q, oznaka %s: %v, treba %v", k.protokol, k.oznaka, err, k.greska)
		}
		if prijavljeno := s.korak.Load() != nil; prijavljeno != (k.greska == nil) {
			t.Errorf("protokol %q, oznaka %s: prijavljeno %v", k.protokol, k.oznaka, prijavljeno)
		}
	}
}

// Popis imena biblioteke ne zaostaje za NaseMogucnosti: ima svako ime iz
// nje osim dijelova karte, koje prijavljuje aplikacija, i uz to web i
// sadrzaj
func TestImenaBibliotekeUzNaseMogucnosti(t *testing.T) {
	treba := []string{razmjena.ImeWeb, "sadrzaj"}
	for _, o := range razmjena.NaseMogucnosti() {
		ime, _, err := razmjena.ProvjeriOznaku(o)
		if err != nil {
			t.Fatal(err)
		}
		if ime != razmjena.ImeDijeloviKarte {
			treba = append(treba, ime)
		}
	}
	got := slices.Clone(imenaBiblioteke)
	slices.Sort(got)
	slices.Sort(treba)
	if !slices.Equal(got, treba) {
		t.Errorf("imenaBiblioteke: %v, treba %v", got, treba)
	}
}

// Prijavljena oznaka ide u granicu poredana, bez ponavljanja, a uz WEB sync
// i web/1; bez prijave popis je onaj biblioteke
func TestPrijaviKorakMogucnosti(t *testing.T) {
	s := bezPrijave(t, "cop-osijek")
	if got := s.mojeMogucnosti(); !slices.Equal(got, razmjena.NaseMogucnosti()) {
		t.Errorf("bez prijave: %v", got)
	}
	if s.vrstaKoraka() != "" {
		t.Errorf("vrsta bez prijave: %q", s.vrstaKoraka())
	}
	if err := s.PrijaviKorak(probnaPrijava()); err != nil {
		t.Fatal(err)
	}
	ocekivano := append(razmjena.NaseMogucnosti(), "probni-korak/1")
	slices.Sort(ocekivano)
	if got := s.mojeMogucnosti(); !slices.Equal(got, ocekivano) {
		t.Errorf("uz prijavu: %v", got)
	}
	if got := s.mojeZnanje(ctxRub).Mogucnosti; !slices.Equal(got, ocekivano) {
		t.Errorf("u granici: %v", got)
	}
	s.web.Store(&webSyncServisa{ctx: ctxRub, ukljucen: true})
	uzWeb := append(slices.Clone(ocekivano), razmjena.OznakaWeb)
	slices.Sort(uzWeb)
	if got := s.mojeMogucnosti(); !slices.Equal(got, uzWeb) {
		t.Errorf("uz WEB sync: %v", got)
	}
	if got := s.prednost(); !slices.Equal(got, append(razmjena.NaseMogucnosti(), "probni-korak/1")) {
		t.Errorf("prednost: %v", got)
	}
}

// Prijavljena oznaka druge strane nije nepoznata i ne ispada iz ograde od
// 32 oznake, ni u ishodu razmjene ni u spremljenom znanju
func TestPrijaviKorakZnanjeDrugeStrane(t *testing.T) {
	s := bezPrijave(t, "cop-osijek")
	if err := s.PrijaviKorak(probnaPrijava()); err != nil {
		t.Fatal(err)
	}
	mnogo := []string{"probni-korak/1"}
	for i := range 40 {
		mnogo = append(mnogo, fmt.Sprintf("a%02d/1", i))
	}
	o := ishodRazmjene(0, 0, frontierMsg{Program: "x", Znanje: razmjena.Znanje{Mogucnosti: mnogo}}, s.prednost(), 0, nil)
	if !slices.Contains(o.znanje.Mogucnosti, "probni-korak/1") || len(o.znanje.Mogucnosti) != 32 {
		t.Errorf("u ishodu: %v", o.znanje.Mogucnosti)
	}
	if err := s.SavePeer(ctxRub, Peer{NodeID: "ured-vukovar", PublicKey: javniKljuc(t)}); err != nil {
		t.Fatal(err)
	}
	s.zapamtiZnanje(ctxRub, "ured-vukovar", o)
	st, err := s.syncStates(ctxRub)
	if err != nil || !slices.Contains(st["ured-vukovar"].Mogucnosti, "probni-korak/1") {
		t.Errorf("spremljeno: %+v %v", st["ured-vukovar"], err)
	}

	// i neočišćeno znanje spremi se uz prijavljenu oznaku
	s.zapamtiZnanje(ctxRub, "ured-vukovar", syncOutcome{program: "x", znanje: razmjena.Znanje{Mogucnosti: mnogo}})
	st, err = s.syncStates(ctxRub)
	if m := st["ured-vukovar"].Mogucnosti; err != nil || len(m) != 32 || !slices.Contains(m, "probni-korak/1") {
		t.Errorf("spremljeno neočišćeno: %v %v", m, err)
	}

	p := &Peer{NodeID: "ured-vukovar"}
	s.zabiljeziIshod(ctxRub, p, syncOutcome{program: "x", znanje: razmjena.Znanje{Mogucnosti: []string{razmjena.OznakaRazmjena, "probni-korak/1", "stranice/2"}}})
	zapis, err := s.Odbijeno(ctxRub, 10)
	if err != nil || len(zapis) != 1 || zapis[0].Razlog != RazlogOznaka+" stranice/2" {
		t.Errorf("nepoznate oznake: %+v %v", zapis, err)
	}
}

// Od primljenoga se odvajaju samo stavke prijavljene vrste; bez prijave
// nijedna, ni stavka bez vrste
func TestPrijaviKorakRazdvajaPoVrsti(t *testing.T) {
	stavke := []stavkaSadrzaja{{Otisak: "a", Vrsta: "probna-stavka"}, {Otisak: "b", Vrsta: "karta-dio"}, {Otisak: "c", Vrsta: "application/pdf"}, {Otisak: "d"}}
	koraka, ostalo := razdvojiPrimljeno(stavke, "probna-stavka")
	if len(koraka) != 1 || koraka[0].Otisak != "a" || len(ostalo) != 3 {
		t.Errorf("uz probnu vrstu: %v, %v", koraka, ostalo)
	}
	koraka, ostalo = razdvojiPrimljeno(stavke, "")
	if len(koraka) != 0 || len(ostalo) != 4 {
		t.Errorf("bez prijave: %v, %v", koraka, ostalo)
	}
	s := bezPrijave(t, "cop-osijek")
	if err := s.PrijaviKorak(probnaPrijava()); err != nil {
		t.Fatal(err)
	}
	if s.vrstaKoraka() != "probna-stavka" {
		t.Errorf("vrsta: %q", s.vrstaKoraka())
	}
}

// U razgovoru se primljena stavka prijavljene vrste odvoji od sadržaja i
// ne ide u spremište, i kad joj je otisak otisak PDF-a koji čvor traži.
// Za obje uloge. Oznake čvora ostaju one iz ostalih testova tijeka.
func TestPrijaviKorakRazgovorOdvajaPoVrsti(t *testing.T) {
	a, b := cistiPar(t)
	b.korak.Store(nil)
	if err := b.PrijaviKorak(probnaPrijava()); err != nil {
		t.Fatal(err)
	}
	b.mogucnosti = razmjena.NaseMogucnosti
	var sp *sadrzaj.Spremiste
	probna := salje(kindSadrzaj, sadrzajMsg{Stavke: []stavkaSadrzaja{
		{Otisak: otisakTudji, Vrsta: "probna-stavka", Bajtova: len(pdfTudji), Podaci: []byte(pdfTudji)},
	}})
	delta := salje(kindDelta, deltaMsg{Versions: []ledger.Version{dolaznaD1}})
	ishod := append(nakonDelte("nil"), "spremište ima tuđi=false, traži tuđi=true, zatražen=true")
	pripremi := func() { sp = sSadrzajem(t, b) }
	provjeriSlucajeve(t, a, b, true, []slucaj{{ime: "probna stavka", pripremi: pripremi, nakon: stanjeSadrzaja(&sp), ishod: ishod, potezi: []potez{
		cita(granicaV1), salje(kindFrontier, granicaDrugog),
		cita(deltaV1), delta,
		cita(zeljeCvora), salje(kindZelje, zeljeMsg{}),
		cita(sadrzajPrazan), probna,
		cita(krajCvora(1)), salje(kindDone, doneMsg{Applied: 1}),
		cita(krajVeze),
	}}})
	provjeriSlucajeve(t, a, b, false, []slucaj{{ime: "probna stavka", pripremi: pripremi, nakon: stanjeSadrzaja(&sp), ishod: ishod, potezi: []potez{
		salje(kindFrontier, granicaDrugog), cita(granicaV1),
		delta, cita(deltaV1),
		salje(kindZelje, zeljeMsg{}), cita(zeljeCvora),
		probna, cita(sadrzajPrazan),
		salje(kindDone, doneMsg{Applied: 1}), cita(krajCvora(1)),
		cita(krajVeze),
	}}})
}
