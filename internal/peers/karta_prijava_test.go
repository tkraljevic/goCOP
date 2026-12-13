package peers_test

// Prijava karte bez interneta kao dodatnog koraka razgovora
// (vektorskakarta.Prijenos.Prijavi): što se prijavi, da se prijavi jednom,
// i istodobno, da nulta vrijednost ne prolazi i da ime protokola iz oznake
// karte ne smeta. Karta je u svom paketu, pa se prijava gleda iz
// peers_test, kroz ono što razmjena o koraku zna (export_test.go).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
	"gocop/internal/vektorskakarta"
)

// bezKarte je opis zadane karte kad karte nema
func bezKarte() *models.VektorskaKarta { return nil }

// bezPrijave je čvor bez prijavljenog koraka. NewService ne prijavljuje
// nijedan korak, pa se tu samo provjeri da ga nema.
func bezPrijave(t *testing.T, id string) *peers.Service {
	t.Helper()
	s := rubniCvor(t, id)
	if p := s.Prijavljeno(); p != nil {
		t.Fatalf("NewService je prijavio korak: %+v", p)
	}
	return s
}

// vezaULAN je veza lokalnom mrežom, za korak bez pravog razgovora
type vezaULAN struct{}

func (vezaULAN) Put() razmjena.Put      { return razmjena.PutLAN }
func (vezaULAN) Pozivatelj() bool       { return true }
func (vezaULAN) LokalnaMreza() bool     { return true }
func (vezaULAN) IstaLokalnaMreza() bool { return true }

// tijekKoraka počne prijavljeni korak čvora na vezi lokalnom mrežom; test
// pada kad korak ne radi
func tijekKoraka(t *testing.T, s *peers.Service) peers.TijekKoraka {
	t.Helper()
	p := s.Prijavljeno()
	if p == nil {
		t.Fatal("korak nije prijavljen")
	}
	tijek := p.Korak.Zapocni(context.Background(), vezaULAN{})
	if tijek == nil {
		t.Fatal("korak u razgovoru ne radi")
	}
	return tijek
}

// prijavljenaKarta: prijavljeni korak čvora je karta opisa k, jer dijelove
// te karte zna (Izdvoji)
func prijavljenaKarta(t *testing.T, s *peers.Service, k models.VektorskaKarta) bool {
	t.Helper()
	tijek := tijekKoraka(t, s)
	defer tijek.Zavrsi()
	moji, ostali := tijek.Izdvoji(k.Dijelovi)
	return slices.Equal(moji, k.Dijelovi) && len(ostali) == 0
}

// prijavaKarte: prijava je karta, s oznakom dijelovi-karte/1 (ista kao u
// 0.0.71), vrstom karta-dio i do osam dodatnih razgovora. Namjerno
// promijenjeno: N04; oznaka se uspoređuje s tekstom, jer je u
// razmjena.NaseMogucnosti više nema.
func prijavaKarte(p *peers.PrijavaKoraka) bool {
	return p != nil && p.Oznaka == vektorskakarta.Oznaka && vektorskakarta.Oznaka == "dijelovi-karte/1" &&
		p.Vrsta == vektorskakarta.VrstaDijela && p.NajviseDodatnih == vektorskakarta.NajviseRazgovora
}

// sKartom su oznake koje čvor objavljuje uz prijavljenu kartu: oznake
// biblioteke i vektorskakarta.Oznaka, poredane. To je popis koji goCOP
// objavljuje, isti kao razmjena.NaseMogucnosti u 0.0.71 i 0.0.72.
func sKartom() []string {
	return slices.Sorted(slices.Values(append(razmjena.NaseMogucnosti(), vektorskakarta.Oznaka)))
}

// Kartu ne prijavljuje NewService, nego Prijavi prijenosa karte (goCOP,
// main.go): bez nje korak nije prijavljen, a u granici su samo oznake
// biblioteke. Prijava karte doda dijelovi-karte/1, pa je popis isti kao
// prije N04 (sKartom), druga prijava ne prolazi, a ni drugi Prijavi istog prijenosa ni Postavi
// ne prijavljuju ponovno: drugi Prijavi samo prođe, kao prije drugi
// PostaviKarte. Kad je korak već prijavljen, Prijavi kartu ne prijavi i
// vrati grešku; redak koji od nje zapiše pokretanje provjerava
// TestPrijaviKartu (cmd/gocop). Dopune znanja tada nema.
func TestPrijaviKorakKartuPrijaviPostaviKarte(t *testing.T) {
	s := rubniCvor(t, "cop-osijek")
	if p := s.Prijavljeno(); p != nil {
		t.Fatalf("NewService je prijavio korak: %+v", p)
	}
	// namjerno promijenjeno: N04; razmjena.NaseMogucnosti više nema
	// dijelovi-karte/1, pa je bez prijave karte nema ni u granici
	if got := s.MojeMogucnosti(); !slices.Equal(got, razmjena.NaseMogucnosti()) || slices.Contains(got, vektorskakarta.Oznaka) {
		t.Errorf("mogućnosti bez prijave karte: %v", got)
	}
	k, _, _ := kartaUDijelovima(t, 1000, 128, 43)
	kp := vektorskakarta.Novi(t.TempDir(), func() *models.VektorskaKarta { return &k }, nil)
	if err := kp.Prijavi(s); err != nil {
		t.Fatal(err)
	}
	p := s.Prijavljeno()
	if !prijavaKarte(p) {
		t.Fatalf("prijava iz Prijavi: %+v", p)
	}
	if err := s.ProvjeriPrijavu(*p); err != nil {
		t.Errorf("prijava karte ne prolazi provjeru: %v", err)
	}
	if kp.Cekaj(); !prijavljenaKarta(t, s, k) {
		t.Error("prijavljen je korak drugog prijenosa")
	}
	// namjerno promijenjeno: N04; oznaku karte u popis doda prijava, a ne
	// razmjena.NaseMogucnosti, pa je popis sKartom, isti kao prije
	if got := s.MojeMogucnosti(); !slices.Equal(got, sKartom()) {
		t.Errorf("mogućnosti uz prijavu karte: %v", got)
	}
	if got := s.Prednost(); !slices.Equal(got, append(razmjena.NaseMogucnosti(), vektorskakarta.Oznaka)) {
		t.Errorf("prednost: %v", got)
	}
	if got := s.Znam(); !slices.Equal(got, append(razmjena.NaseMogucnosti(), vektorskakarta.Oznaka, razmjena.OznakaWeb)) {
		t.Errorf("znam: %v", got)
	}
	if s.VrstaKoraka() != vektorskakarta.VrstaDijela {
		t.Errorf("vrsta: %q", s.VrstaKoraka())
	}
	err := s.PrijaviKorak(peers.ProbnaPrijava())
	if !errors.Is(err, peers.ErrKorakPrijavljen) || s.Prijavljeno() != p {
		t.Errorf("druga prijava: %v, prijavljeno %+v", err, s.Prijavljeno())
	}
	kp.Postavi(t.TempDir(), bezKarte, nil)
	if err := kp.Prijavi(s); err != nil || s.Prijavljeno() != p {
		t.Errorf("drugi Prijavi je prijavio kartu ponovno: %v", err)
	}
	// kad je korak već prijavljen, Prijavi kartu ne prijavi, nego vrati
	// grešku; prijenos karte ipak postoji
	drugi := bezPrijave(t, "laptop-baranja")
	probni := peers.ProbnaPrijava()
	if err := drugi.PrijaviKorak(probni); err != nil {
		t.Fatal(err)
	}
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	odbijen := vektorskakarta.Novi(t.TempDir(), bezKarte, nil)
	err = odbijen.Prijavi(drugi)
	if drugi.Prijavljeno().Oznaka != probni.Oznaka || odbijen.Znanje() == nil || drugi.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) {
		t.Errorf("Prijavi uz prijavljen korak: %+v", drugi.Prijavljeno())
	}
	if zeli := fmt.Sprintf("%v: %s", peers.ErrKorakPrijavljen, probni.Oznaka); err == nil || err.Error() != zeli {
		t.Errorf("greška: %v, a očekivana %q", err, zeli)
	}
	// Odbaci samo zapiše redak u dnevnik
	p.Korak.Odbaci([]peers.StavkaKoraka{{Otisak: "a"}})
	log.SetOutput(stari)
	if strings.Count(dnevnik.String(), "karta: 1 primljenih dijelova karte nije upisano") != 1 {
		t.Errorf("dnevnik: %q", dnevnik.String())
	}
}

// Nulta vrijednost Prijenos nema ograda po putu ni stanja: nema stanja ni
// znanja, a Prijavi je odbije, i kad joj je Postavi dao mapu i opis. Inače
// bi oznaka i polje karta išli u granicu, a nijedan dio ne bi išao ni u
// jednom smjeru.
func TestPrijenosKarteNultaVrijednost(t *testing.T) {
	prazan := &vektorskakarta.Prijenos{}
	if st, z := prazan.Stanje(ctxRub), prazan.Znanje(); st != (vektorskakarta.Stanje{}) || z != nil {
		t.Errorf("prijenos bez stanja: %+v, znanje %+v", st, z)
	}
	prazan.Cekaj()
	if err := prazan.SmanjiOgrade(1, 1, 1); !errors.Is(err, vektorskakarta.ErrNijeNoviPrijenos) {
		t.Errorf("SmanjiOgrade nulte vrijednosti: %v", err)
	}
	s := bezPrijave(t, "cop-osijek")
	if err := prazan.Prijavi(s); !errors.Is(err, vektorskakarta.ErrNijeNoviPrijenos) {
		t.Errorf("Prijavi nulte vrijednosti: %v", err)
	}
	prazan.Postavi(t.TempDir(), bezKarte, nil)
	if err := prazan.Prijavi(s); !errors.Is(err, vektorskakarta.ErrNijeNoviPrijenos) {
		t.Errorf("Prijavi nulte vrijednosti uz Postavi: %v", err)
	}
	if s.Prijavljeno() != nil || s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) {
		t.Errorf("odbijena prijava je ostavila korak %+v ili polje karta", s.Prijavljeno())
	}
	if err := vektorskakarta.Novi(t.TempDir(), bezKarte, nil).Prijavi(s); err != nil {
		t.Errorf("Prijavi prijenosa iz Novi: %v", err)
	}
}

// probneKarte su karte u dijelovima, svaka u svojoj mapi, s opisima
func probneKarte(t *testing.T, n int, sjeme uint32) (karte []models.VektorskaKarta, mape []string) {
	t.Helper()
	for i := range n {
		k, _, mapa := kartaUDijelovima(t, 1000, 128, sjeme+uint32(i))
		karte, mape = append(karte, k), append(mape, mapa)
	}
	return karte, mape
}

// istodobnoPodBravom zove f iz n goroutina dok je brava razmjene čvora
// zaključana; test pada kad f na nju čeka
func istodobnoPodBravom(t *testing.T, s *peers.Service, n int, f func(i int)) {
	t.Helper()
	s.ZakljucajServis()
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { f(i) })
	}
	gotovo := make(chan struct{})
	go func() { wg.Wait(); close(gotovo) }()
	select {
	case <-gotovo:
	case <-time.After(10 * time.Second):
		s.OtkljucajServis()
		t.Fatal("Prijavi čeka na s.mu")
	}
	s.OtkljucajServis()
}

// Prijava ne uzima s.mu. Osam istodobnih prijava istog prijenosa (kao
// prije osam istodobnih PostaviKarte) sve prođu, a prijenos se prijavi
// jednom. Od osam istodobnih prijava različitih prijenosa istog čvora
// prođe jedna, a ostale dobiju grešku; korak i polje karta su od istog
// prijenosa. Prijava ništa ne zapiše u dnevnik.
func TestPostaviKarteIstodobno(t *testing.T) {
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	karte, mape := probneKarte(t, 8, 60)

	s := rubniCvor(t, "cop-osijek")
	kp := vektorskakarta.Novi(mape[0], func() *models.VektorskaKarta { return &karte[0] }, nil)
	greske := make([]error, len(karte))
	istodobnoPodBravom(t, s, len(karte), func(i int) { greske[i] = kp.Prijavi(s) })
	for i, err := range greske {
		if err != nil {
			t.Errorf("prijava istog prijenosa %d: %v", i, err)
		}
	}
	if kp.Cekaj(); !prijavaKarte(s.Prijavljeno()) || !prijavljenaKarta(t, s, karte[0]) {
		t.Fatalf("prijava istog prijenosa: %+v", s.Prijavljeno())
	}
	if z := kartaUZnanju(t, s.MojeZnanje(ctxRub)); !s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) || z == nil || z.Otisak != karte[0].Otisak {
		t.Errorf("polje karta istog prijenosa: %+v", z)
	}

	s = rubniCvor(t, "laptop-baranja")
	prijenosi := make([]*vektorskakarta.Prijenos, len(karte))
	istodobnoPodBravom(t, s, len(karte), func(i int) {
		prijenosi[i] = vektorskakarta.Novi(mape[i], func() *models.VektorskaKarta { return &karte[i] }, nil)
		greske[i] = prijenosi[i].Prijavi(s)
	})
	prijavljen := -1
	for i, err := range greske {
		switch {
		case err == nil && prijavljen < 0:
			prijavljen = i
		case !errors.Is(err, peers.ErrKorakPrijavljen):
			t.Errorf("prijava %d: %v", i, err)
		}
	}
	if prijavljen < 0 || !prijavaKarte(s.Prijavljeno()) {
		t.Fatalf("prijavljeno: %d, %+v", prijavljen, s.Prijavljeno())
	}
	k := karte[prijavljen]
	if prijenosi[prijavljen].Cekaj(); !prijavljenaKarta(t, s, k) {
		t.Error("prijavljen je korak drugog prijenosa")
	}
	if z := kartaUZnanju(t, s.MojeZnanje(ctxRub)); !s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) || z == nil || z.Otisak != k.Otisak {
		t.Errorf("polje karta: %+v", z)
	}
	if strings.Contains(dnevnik.String(), "karta") {
		t.Errorf("dnevnik: %s", dnevnik.String())
	}
}

// Dva prva prijenosa, a prvi još slaže svoj prijenos (čita opis) dok drugi
// napravi i prijavi svoj. Prvi se tada ne prijavi, nego dobije grešku:
// prijava i polje karta ostaju od drugog, a njegovu kartu prvi ne dira. U
// dnevniku nema retka o karti.
//
// Namjerno promijenjeno (N04, PR 7): prije je spori prvi PostaviKarte
// završio kao Postavi na prijenosu drugog poziva, pa je mapa bila od prvog.
// Sad svaki poziv ima svoj prijenos (Novi), a razmjena ne drži prijenos na
// koji bi prvi poziv mogao zvati Postavi. goCOP prijenos pravi i prijavljuje
// jednom (main.go), a grešku prijave zapiše i izađe.
func TestPostaviKarteIzgubljeniPrviPoziv(t *testing.T) {
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	s := bezPrijave(t, "cop-osijek")
	karte, mape := probneKarte(t, 2, 70)

	uOpisu, pusti := make(chan struct{}), make(chan struct{})
	var jednom sync.Once
	sporiOpis := func() *models.VektorskaKarta {
		jednom.Do(func() { close(uOpisu); <-pusti })
		return &karte[0]
	}
	var prvaGreska error
	prviGotov := make(chan struct{})
	go func() {
		defer close(prviGotov)
		prvaGreska = vektorskakarta.Novi(mape[0], sporiOpis, nil).Prijavi(s)
	}()
	// prije prekida testa prvi poziv se pusti i pričeka, da ne radi dok
	// se mape i dnevnik čiste
	pricekajPrvi := func() bool {
		close(pusti)
		select {
		case <-prviGotov:
			return true
		case <-time.After(10 * time.Second):
			return false
		}
	}
	<-uOpisu
	if s.Prijavljeno() != nil {
		pricekajPrvi()
		t.Fatal("prvi poziv je prijavio prijenos prije nego što je pročitao opis")
	}

	drugi := vektorskakarta.Novi(mape[1], func() *models.VektorskaKarta { return &karte[1] }, nil)
	if err := drugi.Prijavi(s); err != nil {
		pricekajPrvi()
		t.Fatal(err)
	}
	k := s.Prijavljeno()
	if !prijavaKarte(k) {
		pricekajPrvi()
		t.Fatalf("drugi poziv: prijava %+v", k)
	}
	if drugi.Cekaj(); !prijavljenaKarta(t, s, karte[1]) {
		t.Error("drugi poziv je prijavio drugi prijenos")
	}

	if !pricekajPrvi() {
		t.Fatal("prvi poziv nije završio")
	}
	if !errors.Is(prvaGreska, peers.ErrKorakPrijavljen) {
		t.Errorf("prvi poziv: %v", prvaGreska)
	}
	if s.Prijavljeno() != k || !prijavljenaKarta(t, s, karte[1]) {
		t.Errorf("prvi poziv je promijenio prijavu: %+v", s.Prijavljeno())
	}
	if z := kartaUZnanju(t, s.MojeZnanje(ctxRub)); !s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) || z == nil || z.Otisak != karte[1].Otisak {
		t.Errorf("polje karta: %+v", z)
	}
	if z := drugi.Znanje(); z == nil || z.Otisak != karte[1].Otisak || !z.Slozena {
		t.Errorf("karta drugog prijenosa: %+v", z)
	}
	if strings.Contains(dnevnik.String(), "karta") {
		t.Errorf("dnevnik: %s", dnevnik.String())
	}
}

// Ime protokola koje je dio oznake dijelovi-karte/1 ne smeta prijavi karte
// (Odluke (28. 11. 2026.)); od N04 ime protokola u oznaci aplikacije ne
// smeta nikad (Odluke (30. 11. 2026.)). Uz svako ime je isto kao uz zadano
// gocop:
// korak i polje karta su prijavljeni, vrsta je karta-dio, granica i pozdrav WEB
// synca nose polje karta, a primljena stavka karta-dio ne ide u spremište,
// ni s otiskom PDF-a.
func TestPrijavaKarteUzImeProtokolaIzOznake(t *testing.T) {
	for _, ime := range []string{peers.Protocol, "karte", "dijelovi", "e", "1", "dijelovi-karte"} {
		k, _, izvor := kartaUDijelovima(t, 1000, 128, 46)
		o := &opisKarte{}
		o.postavi(&k)
		s := rubniCvor(t, "cop-osijek")
		s.PostaviProtokol(ime)
		kp := vektorskakarta.Novi(izvor, o.citaj, nil)
		if err := kp.Prijavi(s); err != nil {
			t.Fatalf("%s: %v", ime, err)
		}
		kp.Cekaj()
		p := s.Prijavljeno()
		if !prijavaKarte(p) {
			t.Fatalf("%s: prijava karte: %+v", ime, p)
		}
		if !prijavljenaKarta(t, s, k) {
			t.Errorf("%s: korak nije ovaj prijenos karte", ime)
		}
		if !s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja) || s.VrstaKoraka() != vektorskakarta.VrstaDijela {
			t.Errorf("%s: polje karta %v, vrsta %q", ime, s.ImaPoljeZnanja(vektorskakarta.ImePoljaZnanja), s.VrstaKoraka())
		}
		// namjerno promijenjeno: N04; oznaku karte doda prijava, pa je
		// popis sKartom, isti kao prije
		if got := s.MojeMogucnosti(); !slices.Equal(got, sKartom()) {
			t.Errorf("%s: mogućnosti: %v", ime, got)
		}
		ocekivano := kp.Znanje()
		if ocekivano == nil || ocekivano.Otisak != k.Otisak || !ocekivano.Slozena {
			t.Fatalf("%s: znanje o karti: %+v", ime, ocekivano)
		}
		if z := kartaUZnanju(t, s.MojeZnanje(ctxRub)); !reflect.DeepEqual(z, ocekivano) {
			t.Errorf("%s: u granici: %+v, a Znanje %+v", ime, z, ocekivano)
		}
		if z := kartaUZnanju(t, *s.ZnanjeZaPozdrav()); !reflect.DeepEqual(z, ocekivano) {
			t.Errorf("%s: u pozdravu WEB synca: %+v, a Znanje %+v", ime, z, ocekivano)
		}
		stavka := stavkaSadrzaja{Otisak: otisakTudji, Vrsta: vektorskakarta.VrstaDijela, Bajtova: len(pdfTudji), Podaci: []byte(pdfTudji)}
		if koraka, ostalo := razdvojiPrimljeno([]stavkaSadrzaja{stavka}, s.VrstaKoraka()); len(koraka) != 1 || len(ostalo) != 0 {
			t.Errorf("%s: karta-dio ide u spremište: %v", ime, ostalo)
		}
	}
}
