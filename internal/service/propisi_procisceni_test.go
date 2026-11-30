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
	if ss, _ := s.Stanja(ctx, p.Adresa, "2001-01-01"); ss.DanStanje != nil || !strings.Contains(ss.DanPoruka, "još nije vrijedio") {
		t.Errorf("dan prije propisa: %+v", ss)
	}
	if ss, _ := s.Stanja(ctx, p.Adresa, "krivo"); ss.DanStanje != nil || !strings.HasPrefix(ss.DanPoruka, "Dan nije") {
		t.Errorf("krivi dan: %+v", ss)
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
