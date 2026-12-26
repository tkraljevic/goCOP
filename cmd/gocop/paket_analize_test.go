package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/analiza"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/svjeza"
	"gocop/internal/ulogecvora"
)

// Svi podaci u ovim provjerama su izmišljeni.

// probniPaket je posao paketa s podmetnutim funkcijama; brojač broji
// slaganja, a polja se mijenjaju između poziva.
type probniPaket struct {
	p        *paketAnalize
	slaganja int
	obrana   bool
	tjedna   bool
	slobodno uint64
	mjera    error
	popis    error
	ulaz     error
	slozi    error
	zatvoren int
}

func noviProbniPaket(t *testing.T) *probniPaket {
	t.Helper()
	pp := &probniPaket{slobodno: 2 << 30}
	pp.p = &paketAnalize{
		mapa:     filepath.Join(t.TempDir(), "analiza"),
		obrana:   func(context.Context) (string, bool) { return "BP 16", pp.obrana },
		slobodno: func(string) (uint64, error) { return pp.slobodno, pp.mjera },
		radi:     func(posao string) bool { return posao == potrosnja.TjednaPriprema && pp.tjedna },
		osvjezi:  func(time.Time) error { return pp.popis },
		ulaz: func(context.Context) (analiza.Ulaz, func(), error) {
			return analiza.Ulaz{}, func() { pp.zatvoren++ }, pp.ulaz
		},
		slozi: func(_ context.Context, _ analiza.Ulaz, _ string, n analiza.Nocni) (analiza.Sazetak, error) {
			pp.slaganja++
			if n.Verzija != "0.0.0-proba" || n.Sada.IsZero() {
				t.Errorf("noćni posao bez verzije ili vremena: %+v", n)
			}
			return analiza.Sazetak{analiza.KljucDijelova: 2}, pp.slozi
		},
		nocni: analiza.Nocni{Verzija: "0.0.0-proba"},
	}
	return pp
}

// noc je trenutak u prozoru slaganja zadanog dana prosinca 2026.
func noc(dan, sat, minuta int) time.Time {
	return time.Date(2026, 12, dan, sat, minuta, 0, 0, models.Zagreb)
}

// Paket se slaže jednom dnevno, samo u prozoru i ne dok radi tjedna
// priprema; neuspjelo slaganje ponovi se idući otkucaj.
func TestPaketAnalizeJednomDnevno(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	pp := noviProbniPaket(t)
	p := pp.p

	for _, sad := range []time.Time{noc(21, 0, 44), noc(21, 2, 0), noc(21, 3, 10), noc(21, 23, 0)} {
		p.jednomDnevno(ctx, sad)
	}
	pp.tjedna = true
	p.jednomDnevno(ctx, noc(21, 1, 0))
	p.mu.Lock()
	pp.tjedna = false
	p.jednomDnevno(ctx, noc(21, 1, 0)) // drugo slaganje upravo traje
	p.mu.Unlock()
	if pp.slaganja != 0 || p.dan != "" {
		t.Fatalf("izvan prozora: %d slaganja, dan %q", pp.slaganja, p.dan)
	}

	pp.slozi = errors.New("disk pun")
	p.jednomDnevno(ctx, noc(21, 0, 45))
	if pp.slaganja != 1 || p.dan != "" || pp.zatvoren != 1 || !strings.Contains(dnevnik.String(), "nije složen, ponovit će se") {
		t.Fatalf("neuspjelo slaganje: %d slaganja, dan %q, zatvoreno %d", pp.slaganja, p.dan, pp.zatvoren)
	}
	pp.slozi = nil
	p.jednomDnevno(ctx, noc(21, 0, 55))
	p.jednomDnevno(ctx, noc(21, 1, 5))
	if pp.slaganja != 2 || p.dan != "2026-12-21" || !strings.Contains(dnevnik.String(), "složeno 2 dijelova") {
		t.Fatalf("isti dan: %d slaganja, dan %q", pp.slaganja, p.dan)
	}

	pp.ulaz = errors.New("arhive nema")
	p.jednomDnevno(ctx, noc(22, 1, 0))
	if pp.slaganja != 2 || p.dan != "2026-12-21" || !strings.Contains(dnevnik.String(), "arhive nema") {
		t.Fatalf("bez ulaza: %d slaganja, dan %q", pp.slaganja, p.dan)
	}
}

// Kad traje obrana ili nema mjesta, toga dana se ne slaže i to ide u
// dnevnik jednom.
func TestPaketAnalizeZapreke(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	pp := noviProbniPaket(t)
	p := pp.p
	for i, slucaj := range []struct {
		postavi func()
		poruka  string
	}{
		{func() { pp.obrana = true }, "traje obrana (BP 16)"},
		{func() { pp.obrana, pp.slobodno = false, 100<<20 }, "slobodno je 100 MB, a treba barem 1024 MB"},
		{func() { pp.mjera = errors.New("nema diska") }, "ne da se izmjeriti (nema diska)"},
	} {
		slucaj.postavi()
		p.jednomDnevno(ctx, noc(10+i, 1, 0))
		p.jednomDnevno(ctx, noc(10+i, 1, 30))
		if strings.Count(dnevnik.String(), slucaj.poruka) != 1 || pp.slaganja != 0 {
			t.Errorf("%s: %d slaganja, dnevnik %s", slucaj.poruka, pp.slaganja, dnevnik)
		}
	}
	pp.mjera = nil
	pp.slobodno = 2 << 30
	p.jednomDnevno(ctx, noc(13, 1, 0))
	if pp.slaganja != 1 {
		t.Errorf("nakon zapreka: %d slaganja", pp.slaganja)
	}
}

// Novi paket treba dvostruko od zadnjeg, a barem gigabajt.
func TestPaketAnalizeMjesto(t *testing.T) {
	pp := noviProbniPaket(t)
	p := pp.p
	stari := filepath.Join(p.mapa, analiza.MapaNocnog)
	if err := os.MkdirAll(filepath.Join(stari, "podmapa"), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(stari, "analiza_2026-12-20_01.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(f.Truncate(600<<20), f.Close()); err != nil { // rijetka datoteka, ne zauzima disk
		t.Fatal(err)
	}
	pp.slobodno = 1100 << 20
	if r := p.premaloMjesta(); !strings.Contains(r, "treba barem 1200 MB") {
		t.Errorf("uz zadnji paket od 600 MB: %q", r)
	}
	pp.slobodno = 1300 << 20
	if r := p.premaloMjesta(); r != "" {
		t.Errorf("dovoljno mjesta: %q", r)
	}
	if n := velicinaMape(filepath.Join(p.mapa, "nema")); n != 0 {
		t.Errorf("mapa koje nema: %d", n)
	}
}

// Disk se mjeri na najbližoj mapi koja postoji.
func TestPostojeciRoditelj(t *testing.T) {
	m := t.TempDir()
	for put, want := range map[string]string{
		filepath.Join(m, "a", "b"):               m,
		m:                                        m,
		string(filepath.Separator):               string(filepath.Separator),
		filepath.Join("nema-je-ovdje", "ni-ove"): ".",
	} {
		if got := postojeciRoditelj(put); got != want {
			t.Errorf("%s: %s, želim %s", put, got, want)
		}
	}
}

// Popis kvarova programa: kad ga ovo računalo ne piše, danas se ne slaže;
// kad nije napisan, slaže se idući put; ostale greške samo idu u dnevnik.
func TestPaketAnalizePopisKvarova(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	pp := noviProbniPaket(t)
	p := pp.p

	pp.popis = errBezSvjeze
	p.jednomDnevno(ctx, noc(5, 1, 0))
	p.jednomDnevno(ctx, noc(5, 1, 10))
	if pp.slaganja != 0 || p.dan != "2026-12-05" || strings.Count(dnevnik.String(), "ne piše popis kvarova programa") != 1 {
		t.Fatalf("računalo bez svježe arhive: %d slaganja, dan %q", pp.slaganja, p.dan)
	}
	pp.popis = errors.Join(svjeza.ErrPopisNijeNapisan, errors.New("stablo"))
	p.jednomDnevno(ctx, noc(6, 1, 0))
	if pp.slaganja != 0 || p.dan != "2026-12-05" || !strings.Contains(dnevnik.String(), "čeka, popis kvarova programa") {
		t.Fatalf("popis nije napisan: %d slaganja, dan %q", pp.slaganja, p.dan)
	}
	pp.popis = errors.New("redak letve proba se ne da napisati")
	p.jednomDnevno(ctx, noc(6, 1, 10))
	if pp.slaganja != 1 || p.dan != "2026-12-06" || !strings.Contains(dnevnik.String(), "redak letve proba") {
		t.Fatalf("greška retka: %d slaganja, dan %q", pp.slaganja, p.dan)
	}
}

// Dan slaganja pamti se u bazi, pa ponovno pokretanje isti dan ne slaže
// opet.
func TestPaketAnalizePamtiDan(t *testing.T) {
	ctx := context.Background()
	baza, _, _ := cvorZaTest(t, "kucni-server")
	pp := noviProbniPaket(t)
	pp.p.pamti = novoPamcenjeDana(baza, posaoPaketAnalize)
	pp.p.jednomDnevno(ctx, noc(21, 1, 0))
	novi := noviProbniPaket(t)
	novi.p.pamti = novoPamcenjeDana(baza, posaoPaketAnalize)
	novi.p.jednomDnevno(ctx, noc(21, 1, 20))
	if pp.slaganja != 1 || novi.slaganja != 0 {
		t.Errorf("slaganja prije i nakon ponovnog pokretanja: %d, %d", pp.slaganja, novi.slaganja)
	}
}

// Posao u pozadini staje s gašenjem programa, i prije prvog pregleda.
func TestPokreniPaketAnalize(t *testing.T) {
	odgoda, razmak := odgodaPaketa, razmakPaketa
	t.Cleanup(func() { odgodaPaketa, razmakPaketa = odgoda, razmak })
	pokreniPaketAnalize(context.Background(), nil)

	odgodaPaketa = time.Hour
	ugasen, ugasi := context.WithCancel(context.Background())
	ugasi()
	pokreniPaketAnalize(ugasen, noviProbniPaket(t).p)

	odgodaPaketa, razmakPaketa = time.Millisecond, time.Millisecond
	ctx, gotovo := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer gotovo()
	pokreniPaketAnalize(ctx, noviProbniPaket(t).p)
}

// Postavka: prazna isključuje posao, a relativna mapa i mapa u stablu se
// odbijaju i to ide u dnevnik.
func TestNoviPaketAnalize(t *testing.T) {
	dnevnik := zapisDnevnika(t)
	stablo := t.TempDir()
	o := ovisnostiPrognoze{podaci: stablo, dbPath: filepath.Join(t.TempDir(), "gocop.db"),
		obrana: func(context.Context) (string, bool) { return "", false }}
	for _, mapa := range []string{"", "paket-analize", filepath.Join(stablo, "paket")} {
		if p := noviPaketAnalize(mapa, o, nil); p != nil {
			t.Errorf("%q: posao složen", mapa)
		}
	}
	if !strings.Contains(dnevnik.String(), "nije puna staza") || !strings.Contains(dnevnik.String(), "je u mapi podataka") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
	mapa := filepath.Join(t.TempDir(), "paket-analize")
	p := noviPaketAnalize(mapa, o, nil)
	if p == nil || p.mapa != mapa || p.nocni.RSkripte != filepath.Dir(o.dbPath) || p.nocni.Verzija == "" {
		t.Fatalf("posao: %+v", p)
	}
	if ima, err := p.slobodno(t.TempDir()); err != nil || ima == 0 {
		t.Errorf("slobodno: %d %v", ima, err)
	}
	if err := p.osvjezi(noc(21, 1, 0)); !errors.Is(err, errBezSvjeze) {
		t.Errorf("bez svježe arhive: %v", err)
	}
}

// Ulaz paketa: letve i kišomjeri iz registra, baze samo za čitanje;
// baze koje nema nisu ulaz.
func TestUlazPaketa(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	baza, _, _ := cvorZaTest(t, "kucni-server")
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, watercourse, stationing, created_at, updated_at) VALUES
		('0193e000-0000-7000-8000-00000000000a', 'alfa', 'Alfa', 'Drava', 'rkm 1+000', datetime('now'), datetime('now')),
		('0193e000-0000-7000-8000-00000000000b', 'beta', 'Beta (Mađarska)', 'Dunav', '', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	m := t.TempDir()
	iz := izvoriPaketa{registar: baza, arhivaPut: filepath.Join(m, "vodostaji.db"), prognozePut: filepath.Join(m, "prognoze.db"), stablo: m}
	if _, _, err := iz.ulaz(ctx); err == nil {
		t.Fatal("ulaz bez arhive i baze prognoza")
	}
	for _, put := range []string{iz.arhivaPut, iz.prognozePut} {
		if err := os.WriteFile(put, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u, zatvori, err := iz.ulaz(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer zatvori()
	if len(u.Letve) != 2 || u.Letve[0] != (analiza.Letva{Sifra: "alfa", Naziv: "Alfa", Rijeka: "Drava", Stacionaza: "rkm 1+000", Drzava: "HR"}) ||
		u.Letve[1].Drzava != "HU" || u.Snijeg == nil || u.Stablo != m || u.Arhiva == nil || u.Prognoze == nil {
		t.Errorf("ulaz: %+v", u)
	}
	if u.ImaSektor("alfa") {
		t.Error("letva bez sektora ima sektor")
	}
	if _, err := u.Dnevnik.Write([]byte("prvi redak\n\ndrugi redak\n")); err != nil || strings.Count(dnevnik.String(), "paket za analizu: ") != 2 {
		t.Errorf("dnevnik slaganja: %v %s", err, dnevnik)
	}

	_ = os.Remove(iz.arhivaPut) // prognoze postoje, pa se otvore i zatvore
	if _, _, err := iz.ulaz(ctx); err == nil {
		t.Error("ulaz bez arhive")
	}
	zatvorena, err := sql.Open("sqlite", filepath.Join(m, "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = zatvorena.Close() // zatvoren registar je slučaj koji se provjerava
	iz.registar = zatvorena
	if _, _, err := iz.ulaz(ctx); err == nil {
		t.Error("ulaz iz zatvorenog registra")
	}
}

// Država ide dvoslovnom oznakom; naziv koji program ne zna ostaje.
func TestOznakaDrzave(t *testing.T) {
	if oznakaDrzave("Srbija") != "RS" || oznakaDrzave("Ruritanija") != "Ruritanija" {
		t.Error("oznaka države")
	}
}

// Svježa arhiva prije paketa napiše popis kvarova programa iznova: nova
// ručna oznaka odmah je u popisu, a letva ide na gradnju i izdavanje u
// idućem satnom krugu. Računalo koje ne ulaže svježu arhivu popis ne piše,
// a pokvaren popis javlja da nije napisan.
func TestSvjezaArhivaOsvjeziKvarove(t *testing.T) {
	var nema *svjezaArhiva
	if err := nema.osvjeziKvarove(noc(1, 1, 0)); !errors.Is(err, errBezSvjeze) {
		t.Errorf("bez svježe arhive: %v", err)
	}
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	dnevnik := zapisDnevnika(t)
	la := &laznaArhiva{}
	s := novaSvjezaArhiva(baza, nil, podaci, nil, nil, nil)
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{} }
	s.arh = la
	if err := s.osvjeziKvarove(noc(1, 1, 0)); !errors.Is(err, errBezSvjeze) {
		t.Errorf("računalo koje ne preuzima: %v", err)
	}
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} }
	dan := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	s.jednomDnevno(dan)
	if err := s.osvjeziKvarove(dan.Add(time.Hour)); err != nil || s.ostalo {
		t.Fatalf("bez promjene: %v, ostalo %v", err, s.ostalo)
	}
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at)
		VALUES ('o-1', 'proba', ?, 'uređaj stoji', datetime('now'), datetime('now'))`, time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	gradnji := la.gradnji
	if err := s.osvjeziKvarove(dan.Add(time.Hour)); err != nil || !s.ostalo || !s.zaGradnju["proba"] ||
		!strings.Contains(dnevnik.String(), "prije paketa za analizu promijenjen popis kvarova programa za 1 letvi: proba") {
		t.Fatalf("nova oznaka: %v, ostalo %v, na gradnji %v", err, s.ostalo, s.zaGradnju)
	}
	s.jednomDnevno(dan.Add(2 * time.Hour))
	if la.gradnji == gradnji || s.ostalo {
		t.Errorf("satni krug nakon osvježavanja: gradnji %d (prije %d), ostalo %v", la.gradnji, gradnji, s.ostalo)
	}

	if err := os.WriteFile(filepath.Join(podaci, "kvarovi-programa.csv"), []byte("glava\nproba;hv-uzivo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.osvjeziKvarove(dan.Add(3 * time.Hour)); !errors.Is(err, svjeza.ErrPopisNijeNapisan) {
		t.Errorf("pokvaren popis: %v", err)
	}

	// prije prvog ulaganja nakon pokretanja popis gradnje još ne postoji
	novi := &svjezaArhiva{}
	novi.naGradnjuPopisa([]string{"proba"})
	if !novi.zaGradnju["proba"] || !novi.ostalo {
		t.Errorf("gradnja nakon pokretanja: %v, ostalo %v", novi.zaGradnju, novi.ostalo)
	}
}
