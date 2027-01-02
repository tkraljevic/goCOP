package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/propisi"
)

// Pročišćeni tekst od slaganja do čitanja (crtež 15g, 2b, 2c, 6b i 7), na
// izmišljenom Zakonu o čuvanju nasipa: prva izmjena mijenja riječ u članku
// 2. i briše članak 3., druga opet mijenja članak 2.

func prvaIzmjenaNasipa(p *models.Propis) *models.IzmjenaPropisa {
	return &models.IzmjenaPropisa{
		ID: p.ID + "-izmjena-" + nnIzmjene.ID(), PropisID: p.ID, Naziv: "Zakon o izmjeni Zakona o čuvanju nasipa", NN: nnIzmjene,
		DatumObjave: "2026-06-01", StupaNaSnagu: "2026-06-09", Izvor: models.IzvorPropisaNN,
		Upute: []models.UputaIzmjene{
			{Redni: 1, IzClanka: "clanak-1", Vrsta: models.UputaZamjenaRijeci, Cilj: models.CiljUpute{Clanci: []string{"clanak-2"}},
				Stari: "vodočuvar", Novi: "čuvar", Tekst: "U članku 2. riječ »vodočuvar« zamjenjuje se riječju »čuvar«."},
			{Redni: 2, IzClanka: "clanak-2", Vrsta: models.UputaBrisanjeDijela, Cilj: models.CiljUpute{Clanci: []string{"clanak-3"}}, Tekst: "Članak 3. briše se."},
			{Redni: 3, IzClanka: "clanak-2", Vrsta: models.UputaDodavanjeDijela, Cilj: models.CiljUpute{Clanci: []string{"clanak-2"}}, Iza: "iza članka 2.",
				NoveOznake: []string{"2.a"}, Blok: []string{"»Članak 2.a", "Čuvar piše izvješće.«"}, Tekst: "Iza članka 2. dodaje se članak 2.a koji glasi:"},
		},
	}
}

func drugaIzmjenaNasipa(p *models.Propis) *models.IzmjenaPropisa {
	iz := drugaIzmjena(p)
	iz.StupaNaSnagu = "2027-01-18"
	iz.Upute[0].Stari, iz.Upute[0].Novi = "čuva", "štiti"
	return iz
}

// potvrdiSve potvrđuje prijedlog programa za svaki članak izmjene koji čeka
func potvrdiSve(t *testing.T, s *PropisiService, adresa string, nn models.IzdanjeNN) {
	t.Helper()
	ctx := context.Background()
	sl, err := s.Slaganje(ctx, adresa, nn.ID(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range sl.Clanci {
		if c.Potvrden() {
			continue
		}
		if err := s.PotvrdiClanak(ctx, adminPropisa, upisivac, adresa, nn.ID(), c.Oznaka, c.OtisakIzmjene, c.OtisakPrije); err != nil {
			t.Fatalf("%s: %v", c.Oznaka, err)
		}
	}
}

func dioStranice(st *StranicaPropisa, oznaka string) *DioNaStranici {
	for i := range st.Dijelovi {
		if st.Dijelovi[i].Oznaka == oznaka {
			return &st.Dijelovi[i]
		}
	}
	return nil
}

// komadi spaja komade promjena jedne vrste u dijelu
func komadi(pd *PromjeneDijela, vrsta string) string {
	var out []string
	if pd == nil {
		return ""
	}
	for _, r := range append(pd.Retci, func() []RedakPromjena {
		if pd.Naslov != nil {
			return []RedakPromjena{*pd.Naslov}
		}
		return nil
	}()...) {
		for _, k := range r.Komadi {
			if k.Vrsta == vrsta {
				out = append(out, strings.TrimSpace(k.Tekst))
			}
		}
	}
	return strings.Join(out, "|")
}

func TestSlaganjeIPotvrdaClanaka(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	s.sada = func() time.Time { return time.Date(2027, 6, 1, 10, 0, 0, 0, time.UTC) }
	ctx := context.Background()
	p := zakonNasipa()
	spremiPropise(t, repo, p)
	spremiIzmjene(t, repo, drugaIzmjenaNasipa(p), prvaIzmjenaNasipa(p))

	// bez potvrda stranica je izvorni tekst, a administrator ima što složiti
	st, err := s.Propis(ctx, p.Adresa)
	if err != nil || st.Stanje == nil || st.Stanje.Procisceno || !st.Stanje.ImaSlaganja || st.Stanje.ImaStanja {
		t.Fatalf("bez potvrda: %v %+v", err, st.Stanje)
	}

	// slaganje počinje prvom izmjenom po stupanju, a ne po upisu
	sl, err := s.Slaganje(ctx, p.Adresa, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if sl.Izmjena.NN != nnIzmjene || sl.Stanje != "NN 12/26, 47/26" || sl.Prethodno != "NN 12/26" || len(sl.Clanci) != 3 ||
		sl.Clanci[0].Oznaka != "clanak-2" || sl.Clanci[1].Vrsta != ClanakNov || sl.Clanci[2].Vrsta != ClanakBrisan ||
		sl.Opis != "1 izmijenjen, 1 nov i 1 brisan" || sl.Gotovo() {
		t.Fatalf("slaganje: %+v", sl)
	}
	if sl.Odabran == nil || sl.Odabran.Oznaka != "clanak-2" || komadi(&sl.Odabran.Promjene, propisi.OdsjecakDodan) != "čuvar" ||
		komadi(&sl.Odabran.Promjene, propisi.OdsjecakIzbrisan) != "vodočuvar" || len(sl.Odabran.Odredbe) != 2 || sl.Sljedeci == "" {
		t.Fatalf("odabran: %+v", sl.Odabran)
	}

	// stara stranica, tuđe pravo i članak koji izmjena ne dira se odbijaju
	c := sl.Clanci[0]
	if err := s.PotvrdiClanak(ctx, adminPropisa, upisivac, p.Adresa, nnIzmjene.ID(), "clanak-2", "staro", c.OtisakPrije); !errors.Is(err, ErrClanakPromijenjen) {
		t.Errorf("stari otisak: %v", err)
	}
	if err := s.PotvrdiClanak(ctx, &models.UserPermissions{}, upisivac, p.Adresa, nnIzmjene.ID(), "clanak-2", c.OtisakIzmjene, c.OtisakPrije); err == nil {
		t.Error("potvrda bez prava")
	}
	if err := s.PotvrdiClanak(ctx, adminPropisa, upisivac, p.Adresa, nnIzmjene.ID(), "clanak-1", "", ""); !errors.Is(err, ErrClanakNeCeka) {
		t.Errorf("članak koji ne čeka: %v", err)
	}
	if err := s.PotvrdiClanak(ctx, adminPropisa, upisivac, p.Adresa, "nn-1-1-1", "clanak-2", "", ""); !errors.Is(err, ErrNemaIzmjene) {
		t.Errorf("izmjene nema: %v", err)
	}
	potvrdiSve(t, s, p.Adresa, nnIzmjene)

	// zadano je potvrđeno stanje prve izmjene; druga čeka i nije u tekstu
	st, err = s.Propis(ctx, p.Adresa)
	if err != nil || !st.Stanje.Procisceno || st.Stanje.Odabrano.Kljuc != nnIzmjene.ID() || len(st.Stanje.NeUnesene) != 1 || st.Stanje.Upit != "" {
		t.Fatalf("zadano stanje: %v %+v", err, st.Stanje)
	}
	if d := dioStranice(st, "clanak-2"); d == nil || d.Stavci[0].Tekst != "Nasip čuva čuvar." || len(d.Oznake) != 1 {
		t.Fatalf("članak 2.: %+v", d)
	}
	if d := dioStranice(st, "clanak-3"); d == nil || d.BrisanU != "brisan NN 47/26" || !d.Brisan() {
		t.Fatalf("članak 3.: %+v", d)
	}

	// stalna adresa dijela čita pročišćeni tekst: brisan članak je redak
	// „brisan”, a članak iza njega je i dalje svoj
	sd, err := s.Dio(ctx, p.Adresa, "clanak-3")
	if err != nil || sd.Dio.Oznaka != "clanak-3" || sd.Dio.BrisanU == "" || sd.Sljedeci == nil || sd.Sljedeci.Oznaka != "clanak-4" {
		t.Fatalf("stalna adresa brisanog: %v %+v", err, sd)
	}
	sd, err = s.Dio(ctx, p.Adresa, sl.Clanci[1].Oznaka)
	if err != nil || sd.Dio.Broj != "2.a" || sd.Prethodni == nil || sd.Prethodni.Oznaka != "clanak-2" {
		t.Fatalf("stalna adresa novog članka: %v %+v", err, sd)
	}

	// promjene od izvornog teksta: dodano i izbrisano u boji prve izmjene,
	// brisan članak s prekriženim tekstom
	st, err = s.PropisUStanju(ctx, p.Adresa, IzborStanja{Promjene: PromjeneSve})
	if err != nil || st.Stanje.Promjene != PromjeneSve || len(st.Stanje.Legenda) != 1 || !strings.Contains(st.Stanje.Upit, "promjene=sve") {
		t.Fatalf("promjene: %v %+v", err, st.Stanje)
	}
	d2 := dioStranice(st, "clanak-2")
	if komadi(d2.Promjene, propisi.OdsjecakDodan) != "čuvar" || !strings.HasSuffix(d2.Poveznica, "?promjene=sve") {
		t.Fatalf("promjene članka 2.: %+v %s", d2.Promjene, d2.Poveznica)
	}
	if d3 := dioStranice(st, "clanak-3"); d3.Promjene == nil || d3.Promjene.Brisan != "brisan NN 47/26" || komadi(d3.Promjene, propisi.OdsjecakIzbrisan) == "" {
		t.Fatalf("brisan članak: %+v", d3.Promjene)
	}
	if d1 := dioStranice(st, "clanak-1"); d1.Promjene != nil {
		t.Errorf("nepromijenjen članak ima promjene: %+v", d1.Promjene)
	}

	// ispravak druge izmjene: bez razloga se ne sprema, s razlogom je potvrda
	sl, err = s.Slaganje(ctx, p.Adresa, "", "")
	if err != nil || sl.Izmjena.NN != nnDruge || !sl.PrethodnoOK || len(sl.Clanci) != 1 {
		t.Fatalf("druga izmjena: %v %+v", err, sl)
	}
	c = sl.Clanci[0]
	isp := IspravakClanka{Tekst: "(1) Nasip štiti čuvar.", OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije}
	if err := s.IspraviClanak(ctx, adminPropisa, upisivac, p.Adresa, nnDruge.ID(), "clanak-2", isp); !errors.Is(err, ErrRazlogIspravka) {
		t.Errorf("bez razloga: %v", err)
	}
	u, err := s.Uredjivanje(ctx, p.Adresa, nnDruge.ID(), "clanak-2", &isp)
	if err != nil || u.Greska != "" || komadi(&u.Promjene, propisi.OdsjecakDodan) == "" || u.Tekst != isp.Tekst || !u.Clanak {
		t.Fatalf("pregled ispravka: %v %+v", err, u)
	}
	isp.Razlog = "  primjer razloga  "
	if err := s.IspraviClanak(ctx, adminPropisa, upisivac, p.Adresa, nnDruge.ID(), "clanak-2", isp); err != nil {
		t.Fatal(err)
	}
	pt, err := repo.Potvrda(ctx, models.IDPotvrde(p.ID+"-izmjena-"+nnDruge.ID(), "clanak-2"))
	if err != nil || pt == nil || !pt.Ispravljeno || pt.Razlog != "primjer razloga" || pt.Potvrdio != upisivac.FullName {
		t.Fatalf("potvrda ispravka: %v %+v", err, pt)
	}

	// sada je zadano stanje druge izmjene, a stanje na dan vraća prvu
	st, err = s.Propis(ctx, p.Adresa)
	if err != nil || st.Stanje.Odabrano.Kljuc != nnDruge.ID() || dioStranice(st, "clanak-2").Stavci[0].Oznaka != "(1)" {
		t.Fatalf("zadano nakon druge: %v %+v", err, st.Stanje.Odabrano)
	}
	st, err = s.PropisUStanju(ctx, p.Adresa, IzborStanja{Dan: "2026-12-01"})
	if err != nil || st.Stanje.Odabrano.Kljuc != nnIzmjene.ID() || !strings.Contains(st.Stanje.DanPoruka, "Na dan 1. 12. 2026. vrijedilo je stanje NN 12/26, 47/26") {
		t.Fatalf("stanje na dan: %v %+v", err, st.Stanje)
	}
	st, err = s.PropisUStanju(ctx, p.Adresa, IzborStanja{Stanje: StanjeIzvorni})
	if err != nil || st.Stanje.Procisceno || !strings.Contains(st.Stanje.Upit, "stanje=izvorni") || dioStranice(st, "clanak-3").BrisanU != "" {
		t.Fatalf("izvorni tekst: %v %+v", err, st.Stanje)
	}

	// stranica stanja: datumi, broj potvrđenih i stanje na dan
	ss, err := s.Stanja(ctx, p.Adresa, "2027-02-01")
	if err != nil || len(ss.Akti) != 3 || len(ss.Stanja) != 3 || ss.Stanja[1].Do != "17. 1. 2027." || ss.Stanja[1].Potvrdjeno != 3 ||
		ss.Stanja[1].Ukupno != 3 || ss.Akti[1].Opis != "mijenja 1 članak, dodaje 1, briše 1" || ss.Akti[0].Od != "2. 3. 2026." || !ss.Stanja[2].Zadano || ss.DanStanje == nil || ss.DanStanje.Kljuc != nnDruge.ID() {
		t.Fatalf("stanja: %v %+v", err, ss)
	}
	if ss, err := s.Stanja(ctx, p.Adresa, "2001-01-01"); err != nil || ss.DanStanje != nil || !strings.Contains(ss.DanPoruka, "još nije vrijedio") {
		t.Errorf("dan prije propisa: %v %+v", err, ss)
	}
	if ss, err := s.Stanja(ctx, p.Adresa, "krivo"); err != nil || ss.DanStanje != nil || !strings.HasPrefix(ss.DanPoruka, "Dan nije") {
		t.Errorf("krivi dan: %v %+v", err, ss)
	}
}

func TestOpisClanakaIBrojRijecju(t *testing.T) {
	for n, want := range map[string]string{
		opisClanaka(map[string]int{ClanakIzmijenjen: 13, ClanakNov: 6, ClanakBrisan: 2}): "13 izmijenjenih, 6 novih i 2 brisana",
		opisClanaka(map[string]int{ClanakNov: 1}):                                        "1 nov",
		opisClanaka(map[string]int{ClanakIzmijenjen: 21, ClanakBrisan: 11}):              "21 izmijenjen i 11 brisanih",
		opisClanaka(nil): "",
	} {
		if n != want {
			t.Errorf("%q, a treba %q", n, want)
		}
	}
}

// Rubni slučajevi slaganja i ispravka: nepoznata izmjena, brisan članak,
// tekst koji se ne da pročitati, stari otisci i potvrda bez osobe
func TestSlaganjeRubniSlucajevi(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	ctx := context.Background()
	p := zakonNasipa()
	spremiPropise(t, repo, p, planObrane())
	spremiIzmjene(t, repo, prvaIzmjenaNasipa(p))
	kljuc := nnIzmjene.ID()

	if _, err := s.Slaganje(ctx, "plan-obrane-primjerova", "", ""); !errors.Is(err, ErrNemaIzmjene) {
		t.Errorf("propis bez izmjena: %v", err)
	}
	if _, err := s.Slaganje(ctx, p.Adresa, "nn-1-1-1", ""); !errors.Is(err, ErrNemaIzmjene) {
		t.Errorf("nepoznata izmjena: %v", err)
	}
	if _, err := s.Slaganje(ctx, "nema", "", ""); !errors.Is(err, ErrNemaPropisa) {
		t.Errorf("nepoznat propis: %v", err)
	}
	if _, err := s.Uredjivanje(ctx, p.Adresa, kljuc, "clanak-3", nil); !errors.Is(err, ErrIspravakBrisanog) {
		t.Errorf("uređivač brisanog članka: %v", err)
	}
	if _, err := s.Uredjivanje(ctx, p.Adresa, kljuc, "clanak-1", nil); !errors.Is(err, ErrClanakNeCeka) {
		t.Errorf("uređivač članka koji izmjena ne dira: %v", err)
	}
	u, err := s.Uredjivanje(ctx, p.Adresa, kljuc, "clanak-2", &IspravakClanka{Tekst: " \n "})
	if err != nil || u.Greska == "" {
		t.Errorf("prazan tekst u pregledu: %v %+v", err, u)
	}

	sl, err := s.Slaganje(ctx, p.Adresa, kljuc, "clanak-2")
	if err != nil {
		t.Fatal(err)
	}
	c := sl.Odabran
	isp := IspravakClanka{Tekst: "(1) Nasip čuva čuvar.", Razlog: "primjer", OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije}
	for opis, x := range map[string]struct {
		perms  *models.UserPermissions
		tko    *models.User
		isp    IspravakClanka
		oz     string
		greska func(error) bool
	}{
		"bez osobe":    {adminPropisa, nil, isp, "clanak-2", func(e error) bool { return errors.Is(e, ErrPotvrdaBezPotpisa) }},
		"bez prava":    {&models.UserPermissions{}, upisivac, isp, "clanak-2", func(e error) bool { return e != nil }},
		"prazan tekst": {adminPropisa, upisivac, IspravakClanka{Tekst: "", Razlog: "x", OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije}, "clanak-2", func(e error) bool { var g GreskaPropisa; return errors.As(e, &g) }},
		"stari otisci": {adminPropisa, upisivac, IspravakClanka{Tekst: "x", Razlog: "x"}, "clanak-2", func(e error) bool { return errors.Is(e, ErrClanakPromijenjen) }},
	} {
		if err := s.IspraviClanak(ctx, x.perms, x.tko, p.Adresa, kljuc, x.oz, x.isp); !x.greska(err) {
			t.Errorf("%s: %v", opis, err)
		}
	}
	if err := s.PotvrdiClanak(ctx, adminPropisa, nil, p.Adresa, kljuc, "clanak-2", c.OtisakIzmjene, c.OtisakPrije); !errors.Is(err, ErrPotvrdaBezPotpisa) {
		t.Errorf("potvrda bez osobe: %v", err)
	}
	brisan := sl.Clanci[2]
	if err := s.IspraviClanak(ctx, adminPropisa, upisivac, p.Adresa, kljuc, brisan.Oznaka, IspravakClanka{Tekst: "x", Razlog: "x",
		OtisakIzmjene: brisan.OtisakIzmjene, OtisakPrije: brisan.OtisakPrije}); !errors.Is(err, ErrIspravakBrisanog) {
		t.Errorf("ispravak brisanog: %v", err)
	}

	// sve potvrđeno: bez ključa se otvara zadnja izmjena, a odabran brisan
	// članak pokazuje prekriženi tekst iz potvrde
	potvrdiSve(t, s, p.Adresa, nnIzmjene)
	sl, err = s.Slaganje(ctx, p.Adresa, "", "clanak-3")
	if err != nil || !sl.Gotovo() || sl.Sljedeci != "" || sl.Odabran.Promjene.Brisan == "" || sl.ZadnjaUz == "" {
		t.Fatalf("gotova izmjena: %v %+v", err, sl)
	}
	u, err = s.Uredjivanje(ctx, p.Adresa, kljuc, "clanak-2", nil)
	if err != nil || !strings.Contains(u.Tekst, "čuvar") || u.Odabran.Cjelina != "Glava I. OPĆE ODREDBE" {
		t.Errorf("uređivač potvrđenog članka: %v %+v", err, u)
	}
}

func TestOsnovaIspravkaICjelina(t *testing.T) {
	prije := &models.DioPropisa{Oznaka: "clanak-1", Broj: "1.", Roditelj: "dio-1", Stavci: stavak("prije")}
	prijedlog := &models.DioPropisa{Oznaka: "clanak-1", Broj: "1.", Stavci: stavak("prijedlog")}
	potvrda := &models.PotvrdaClanka{Dio: models.DioPropisa{Stavci: stavak("potvrda")}}
	stara := &models.PotvrdaClanka{Dio: models.DioPropisa{Stavci: stavak("stara")}}
	for opis, x := range map[string]struct {
		c    propisi.ClanakIzmjene
		want string
	}{
		"potvrđen":         {propisi.ClanakIzmjene{Potvrda: potvrda}, "potvrda"},
		"prijedlog":        {propisi.ClanakIzmjene{CekaPotvrdu: propisi.CekaPotvrdu{Prijedlog: prijedlog}}, "prijedlog"},
		"zastarjela":       {propisi.ClanakIzmjene{CekaPotvrdu: propisi.CekaPotvrdu{StaraPotvrda: stara}}, "stara"},
		"potvrđeno brisan": {propisi.ClanakIzmjene{Potvrda: &models.PotvrdaClanka{Brisan: true}}, ""},
		"brisan":           {propisi.ClanakIzmjene{Prije: prije}, ""},
	} {
		d := osnovaIspravka(x.c)
		if got := ""; d != nil {
			got = d.Stavci[0].Tekst
			if got != x.want {
				t.Errorf("%s: %q", opis, got)
			}
		} else if x.want != "" {
			t.Errorf("%s: nema osnove", opis)
		}
	}
	plan := planObrane()
	if got := cjelinaDijela(plan, propisi.ClanakIzmjene{Prije: prije}); got != "UVODNE ODREDBE" {
		t.Errorf("dio Plana: %q", got)
	}
	if cjelinaDijela(plan, propisi.ClanakIzmjene{}) != "" || cjelinaDijela(plan, propisi.ClanakIzmjene{Prije: prijedlog}) != "" {
		t.Error("cjelina bez roditelja")
	}
}

func TestOdredbaDira(t *testing.T) {
	prije := &models.DioPropisa{Oznaka: "clanak-4", Broj: "4."}
	nov := propisi.ClanakIzmjene{CekaPotvrdu: propisi.CekaPotvrdu{Oznaka: "clanak-4a", Prijedlog: &models.DioPropisa{Broj: "4.a"}}}
	izmijenjen := propisi.ClanakIzmjene{CekaPotvrdu: propisi.CekaPotvrdu{Oznaka: "clanak-4", Prijedlog: prije}, Prije: prije}
	cijeli := models.UputaIzmjene{Vrsta: models.UputaCijeliTekst}
	dodaje := models.UputaIzmjene{Vrsta: models.UputaDodavanjeDijela, Cilj: models.CiljUpute{Clanci: []string{"clanak-4"}}, NoveOznake: []string{"4.a"}}
	for opis, x := range map[string]struct {
		u    models.UputaIzmjene
		c    propisi.ClanakIzmjene
		broj string
		want bool
	}{
		"cijeli tekst uz izmijenjen": {cijeli, izmijenjen, "4", true},
		"cijeli tekst uz nov":        {cijeli, nov, "4.a", false},
		"cijeli tekst s napomenom":   {cijeli, propisi.ClanakIzmjene{CekaPotvrdu: propisi.CekaPotvrdu{Napomene: []string{"x"}}}, "", true},
		"dodaje novi članak":         {dodaje, nov, "4.a", true},
		"dodavanje iza članka":       {dodaje, izmijenjen, "4", true},
		"dodavanje drugog članka":    {dodaje, propisi.ClanakIzmjene{CekaPotvrdu: propisi.CekaPotvrdu{Oznaka: "clanak-9"}}, "9", false},
		"cilj":                       {models.UputaIzmjene{Vrsta: models.UputaNoviTekst, Cilj: models.CiljUpute{Clanci: []string{"clanak-4"}}}, izmijenjen, "4", true},
	} {
		if got := odredbaDira(x.u, x.c, x.broj); got != x.want {
			t.Errorf("%s: %v", opis, got)
		}
	}
}

// Kad ista izmjena mijenja i naslov iznad članka i tekst članka, novi naslov
// ostaje u Naslov, a tekst članka u Retci — ne miješaju se ni kad se naslov
// dodaje ili briše.
func TestPromjeneNaslovaITekstaOdvojeno(t *testing.T) {
	boje := map[models.IzdanjeNN]int{nnIzmjene: 1}
	spoji := func(r RedakPromjena) string {
		var b strings.Builder
		for _, k := range r.Komadi {
			b.WriteString(k.Tekst)
		}
		return b.String()
	}
	for _, c := range []struct {
		ime               string
		prije, poslije    models.DioPropisa
		naslovIma         []string
		retciNeSmijuImati []string
	}{
		{
			"promijenjeni i naslov i tekst",
			models.DioPropisa{Naslov: "Predmet uređivanja", Stavci: []models.StavakPropisa{{Tekst: "Stari stavak o vodi."}}},
			models.DioPropisa{Naslov: "Nadzor nad nasipom", Stavci: []models.StavakPropisa{{Tekst: "Novo pravilo o obrani."}}},
			[]string{"Predmet uređivanja", "Nadzor nad nasipom"},
			[]string{"Predmet uređivanja", "Nadzor nad nasipom"},
		},
		{
			"dodan naslov uz novi tekst",
			models.DioPropisa{Stavci: []models.StavakPropisa{{Tekst: "Stari stavak o vodi."}}},
			models.DioPropisa{Naslov: "Nadzor nad nasipom", Stavci: []models.StavakPropisa{{Tekst: "Novo pravilo o obrani."}}},
			[]string{"Nadzor nad nasipom"},
			[]string{"Nadzor nad nasipom"},
		},
		{
			"obrisan naslov uz novi tekst",
			models.DioPropisa{Naslov: "Predmet uređivanja", Stavci: []models.StavakPropisa{{Tekst: "Stari stavak o vodi."}}},
			models.DioPropisa{Stavci: []models.StavakPropisa{{Tekst: "Novo pravilo o obrani."}}},
			[]string{"Predmet uređivanja"},
			[]string{"Predmet uređivanja"},
		},
		{
			"promijenjen samo naslov",
			models.DioPropisa{Naslov: "Predmet uređivanja", Stavci: []models.StavakPropisa{{Tekst: "Isti stavak."}}},
			models.DioPropisa{Naslov: "Nadzor nad nasipom", Stavci: []models.StavakPropisa{{Tekst: "Isti stavak."}}},
			[]string{"Predmet uređivanja", "Nadzor nad nasipom"},
			[]string{"Predmet uređivanja", "Nadzor nad nasipom"},
		},
	} {
		t.Run(c.ime, func(t *testing.T) {
			pd := promjeneDijela([]propisi.StanjeDijela{{Dio: &c.prije}, {Izmjena: nnIzmjene, Dio: &c.poslije}}, boje)
			if !pd.Ima || pd.Naslov == nil {
				t.Fatalf("promjene: Ima=%v Naslov=%+v", pd.Ima, pd.Naslov)
			}
			naslov := spoji(*pd.Naslov)
			for _, zeli := range c.naslovIma {
				if !strings.Contains(naslov, zeli) {
					t.Errorf("naslov %q ne sadrži %q", naslov, zeli)
				}
			}
			if strings.Contains(naslov, "stavak") || strings.Contains(naslov, "pravilo") {
				t.Errorf("tekst članka završio je u naslovu: %q", naslov)
			}
			var sviRetci []string
			for _, r := range pd.Retci {
				sviRetci = append(sviRetci, spoji(r))
			}
			tijelo := strings.Join(sviRetci, "\n")
			for _, nema := range c.retciNeSmijuImati {
				if strings.Contains(tijelo, nema) {
					t.Errorf("naslov %q završio je u tekstu: %q", nema, tijelo)
				}
			}
		})
	}
}

// U prikazu promjena točka „1.” pod podstavkom ima razinu 2 (a ne 1),
// njezina podtočka razinu 3, a retci tablice koji počinju s „1.”, „a)” ili
// „–” ostaju na razini 0 umjesto da budu uvučeni kao nabrajanje.
func TestRazinePromjenaIzPodjele(t *testing.T) {
	prije := models.DioPropisa{
		Oznaka: "prilog-1", Vrsta: models.DioPrilog, Broj: "1.",
		Stavci: []models.StavakPropisa{
			{Oznaka: "(1)", Tekst: "Sektor obuhvaća:", Tocke: []models.TockaPropisa{
				{Vrsta: models.TockaPodstavak, Tekst: "mali sliv koji obuhvaća:", Tocke: []models.TockaPropisa{
					{Vrsta: models.TockaBroj, Oznaka: "1.", Tekst: "Probnu županiju:", Tocke: []models.TockaPropisa{
						{Vrsta: models.TockaPodbroj, Oznaka: "1.1.", Tekst: "grad Primjerovo"},
					}},
				}},
			}},
			{Tablica: &models.TablicaPropisa{Retci: [][]models.CelijaTablice{
				{{Tekst: "Red"}, {Tekst: "Naziv"}},
				{{Tekst: "1."}, {Tekst: "Nasip A"}},
				{{Tekst: "a)"}, {Tekst: "Voda B"}},
				{{Tekst: "–"}, {Tekst: "Sliv C"}},
			}}},
		},
	}
	poslije := prije
	poslije.Stavci = append([]models.StavakPropisa(nil), prije.Stavci...)
	poslije.Stavci[1].Tablica = &models.TablicaPropisa{Retci: [][]models.CelijaTablice{
		{{Tekst: "Red"}, {Tekst: "Naziv"}},
		{{Tekst: "1."}, {Tekst: "Nasip A novi"}},
		{{Tekst: "a)"}, {Tekst: "Voda B"}},
		{{Tekst: "–"}, {Tekst: "Sliv C"}},
	}}
	pd := promjeneDijela([]propisi.StanjeDijela{{Dio: &prije}, {Izmjena: nnIzmjene, Dio: &poslije}}, map[models.IzdanjeNN]int{nnIzmjene: 1})
	zeli := []int{0, 1, 2, 3, 0, 0, 0, 0}
	var got []int
	for _, r := range pd.Retci {
		got = append(got, r.Razina)
	}
	if len(got) != len(zeli) {
		t.Fatalf("broj redaka %d (%v), želi %d (%v)", len(got), got, len(zeli), zeli)
	}
	for i := range zeli {
		if got[i] != zeli[i] {
			t.Errorf("razine %v, želi %v", got, zeli)
			break
		}
	}
}
