package vektorskakarta

// Korak karte između dva prijenosa na istom računalu, bez razmjene:
// razmjena koraku daje samo opis veze (peers.VezaKoraka) i ostatak ograde,
// pa ih test podmeće sam. Razgovor dvaju čvorova kroz razmjenu je u
// internal/peers (karta_*_test.go, peers_test).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// vezaKoraka je podmetnuta veza razgovora
type vezaKoraka struct {
	put           razmjena.Put
	lokalna, ista bool
}

func (v vezaKoraka) Put() razmjena.Put      { return v.put }
func (v vezaKoraka) Pozivatelj() bool       { return true }
func (v vezaKoraka) LokalnaMreza() bool     { return v.lokalna }
func (v vezaKoraka) IstaLokalnaMreza() bool { return v.ista }

// dnevnikTesta skuplja dnevnik za trajanje testa
func dnevnikTesta(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(stari) })
	return &b
}

// noviCvor je čvor razmjene s vlastitom bazom, kao goCOP pri pokretanju
func noviCvor(t *testing.T, id string) *peers.Service {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "gocop.db")
	baza, err := db.BazaIzPredloska(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	n, err := peers.LoadNode(dbPath, id, id, "test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := peers.NewService(baza, ledger.New(baza, id), n, peers.Ports{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Ograda dijelova po putu: lokalna mreža, Tailscale i javna adresa, a sve
// drugo (tunel, probijanje, nepoznat put) dobiva ogradu tunela. Točne
// vrijednosti u bajtovima čuva ovaj test; TestOgradaDijelovaPoPutu
// (peers_test) gleda isto kroz pravu vezu razgovora, na dijelove od 1 MiB.
func TestOgradeKartePoPutu(t *testing.T) {
	for _, c := range []struct {
		v      vezaKoraka
		ograda int64
	}{
		{vezaKoraka{put: razmjena.PutLAN, lokalna: true}, 48 << 20},
		{vezaKoraka{put: razmjena.PutAdresa, lokalna: true}, 48 << 20},
		{vezaKoraka{put: razmjena.PutAdresa}, 16 << 20},
		{vezaKoraka{put: razmjena.PutTailscale}, 16 << 20},
		{vezaKoraka{put: razmjena.PutKrozTunel}, 8 << 20},
		{vezaKoraka{put: razmjena.PutProbijeno}, 8 << 20},
		{vezaKoraka{}, 8 << 20}, // nepoznat put
	} {
		if got := zadaneOgrade.poPutu(c.v); got != c.ograda {
			t.Errorf("%+v: ograda %d, a treba %d", c.v, got, c.ograda)
		}
	}
}

// Karta ide od prijenosa koji je ima prijenosu koji je nema, kroz korak
// kakav dobije razmjena: traženi dijelovi do ograde puta, daju se samo
// traženi i samo dijelovi ove karte, a upisuju se samo traženi i ispravni.
// Dok traje obrana, korak preko interneta ne radi. Odbijeni dijelovi daju
// jedan redak dnevnika po razgovoru.
func TestKorakKarteIzmedjuPrijenosa(t *testing.T) {
	dnevnik := dnevnikTesta(t)
	k, b, izvor := kartaUDijelovima(t, 1000, 128, 81)
	opis := func() *models.VektorskaKarta { return &k }
	var obrana atomic.Bool
	daje := Novi(izvor, opis, nil)
	prima := Novi(t.TempDir(), opis, func(context.Context) bool { return obrana.Load() })
	if err := prima.SmanjiOgrade(3*128, 2*128, 128); err != nil {
		t.Fatal(err)
	}
	daje.Cekaj()
	prima.Cekaj()
	lan := vezaKoraka{put: razmjena.PutLAN, lokalna: true, ista: true}
	puno := peers.Ostatak{Bajtova: 1 << 20, Stavki: 200}

	tp := korakKarte{prima}.Zapocni(ctxRub, lan)
	trazi := tp.Trazi(puno)
	if !slices.Equal(trazi, k.Dijelovi[:3]) {
		t.Fatalf("u lokalnoj mreži traži %v", trazi)
	}
	td := korakKarte{daje}.Zapocni(ctxRub, lan)
	if td.ImaJos() {
		t.Error("prije razgovora ima još")
	}
	moji, ostali := td.Izdvoji(append(slices.Clone(trazi), "tudji"))
	if !slices.Equal(moji, trazi) || !slices.Equal(ostali, []string{"tudji"}) {
		t.Errorf("izdvojeno %v, ostalo %v", moji, ostali)
	}
	dano := td.Daj(moji, puno)
	if len(dano) != 3 || !td.ImaJos() {
		t.Fatalf("dano %d dijelova", len(dano))
	}
	td.Zavrsi()
	kriv := slices.Clone(dio(k, b, 4))
	kriv[0] ^= 1
	tp.Primi(append(dano,
		peers.StavkaKoraka{Otisak: k.Dijelovi[3], Podaci: dio(k, b, 3)}, // nije tražen
		peers.StavkaKoraka{Otisak: k.Dijelovi[0], Podaci: kriv}))
	if st := prima.Stanje(ctxRub); st.Dijelova != 3 || !tp.ImaJos() {
		t.Errorf("primljeno %d dijelova", st.Dijelova)
	}
	tp.Zavrsi()
	if strings.Count(dnevnik.String(), "karta: 2 primljenih dijelova karte nije upisano") != 1 {
		t.Errorf("dnevnik: %q", dnevnik.String())
	}

	// tunel: ograda tunela; ispravni dijelovi bez retka u dnevniku
	dnevnik.Reset()
	tunel := korakKarte{prima}.Zapocni(ctxRub, vezaKoraka{put: razmjena.PutKrozTunel})
	if trazi = tunel.Trazi(puno); len(trazi) != 1 {
		t.Fatalf("kroz tunel traži %v", trazi)
	}
	i := slices.Index(k.Dijelovi, trazi[0])
	tunel.Primi([]peers.StavkaKoraka{{Otisak: trazi[0], Podaci: dio(k, b, i)}})
	tunel.Zavrsi()
	if prima.Stanje(ctxRub).Dijelova != 4 || dnevnik.Len() != 0 {
		t.Errorf("kroz tunel: %d dijelova, dnevnik %q", prima.Stanje(ctxRub).Dijelova, dnevnik.String())
	}
	// dalje daje samo dijelove koje ima
	dalje := korakKarte{prima}.Zapocni(ctxRub, lan)
	if dano := dalje.Daj([]string{k.Dijelovi[7], k.Dijelovi[0]}, puno); len(dano) != 1 || dano[0].Otisak != k.Dijelovi[0] {
		t.Errorf("dalje dano %d dijelova, a ovdje je samo prvi", len(dano))
	}
	dalje.Zavrsi()

	// u obrani samo u istoj lokalnoj mreži
	obrana.Store(true)
	if (korakKarte{prima}).Zapocni(ctxRub, vezaKoraka{put: razmjena.PutAdresa, lokalna: true}) != nil {
		t.Error("u obrani korak radi izvan iste lokalne mreže")
	}
	if u := (korakKarte{prima}).Zapocni(ctxRub, lan); u == nil {
		t.Error("u obrani korak ne radi u istoj lokalnoj mreži")
	} else {
		u.Zavrsi()
	}

	// razgovor u kojem karta ne ide
	korakKarte{prima}.Odbaci([]peers.StavkaKoraka{{Otisak: "a"}, {Otisak: "b"}})
	if !strings.Contains(dnevnik.String(), "karta: 2 primljenih dijelova karte nije upisano (zadnji: dio nije tražen)") {
		t.Errorf("dnevnik nakon Odbaci: %q", dnevnik.String())
	}
}

// Znanje i Stanje prijenosa: bez prijenosa nil i prazno, bez karte prazan
// otisak, a opis čiji dijelovi ne daju kartu (odbačen) također prazan
// otisak, uz Los u stanju. Cekaj i SmanjiOgrade na prijenosu bez stanja ne
// rade ništa; SmanjiOgrade vrati ErrNijeNoviPrijenos.
func TestZnanjePrijenosa(t *testing.T) {
	var bez *Prijenos
	if bez.Znanje() != nil || bez.Stanje(ctxRub) != (Stanje{}) {
		t.Error("bez prijenosa")
	}
	prazan := &Prijenos{}
	prazan.Cekaj()
	if err := prazan.SmanjiOgrade(1, 1, 1); !errors.Is(err, ErrNijeNoviPrijenos) {
		t.Errorf("SmanjiOgrade bez stanja: %v", err)
	}
	if prazan.Znanje() != nil || prazan.Stanje(ctxRub) != (Stanje{}) || prazan.ograde != (ogradeKarte{}) {
		t.Errorf("prijenos bez stanja: %+v, ograde %+v", prazan.Znanje(), prazan.ograde)
	}
	bezKarte := Novi(t.TempDir(), func() *models.VektorskaKarta { return nil }, nil)
	if z := bezKarte.Znanje(); z == nil || *z != (ZnanjeKarte{}) {
		t.Errorf("bez karte: %+v", z)
	}

	k, b, _ := kartaUDijelovima(t, 1000, 128, 82)
	kriv := k
	kriv.Otisak = strings.Repeat("ef", 32)
	p := Novi(t.TempDir(), func() *models.VektorskaKarta { return &kriv }, nil)
	p.Cekaj()
	tijek := korakKarte{p}.Zapocni(ctxRub, vezaKoraka{put: razmjena.PutLAN, lokalna: true, ista: true})
	tijek.Trazi(peers.Ostatak{Bajtova: 1 << 20, Stavki: 200})
	var stavke []peers.StavkaKoraka
	for i := range kriv.Dijelovi {
		stavke = append(stavke, peers.StavkaKoraka{Otisak: kriv.Dijelovi[i], Podaci: dio(kriv, b, i)})
	}
	tijek.Primi(stavke)
	tijek.Zavrsi()
	p.Cekaj()
	if z, st := p.Znanje(), p.Stanje(ctxRub); z == nil || *z != (ZnanjeKarte{}) || !st.Los {
		t.Errorf("odbačen opis: %+v, stanje %+v", z, st)
	}
}

// Prijavi: nulta vrijednost ne prolazi, ni uz SmanjiOgrade, prvi prijenos
// se prijavi, a ponovna prijava istog prijenosa na istom čvoru samo prođe.
// Drugi prijenos na istom čvoru ne prolazi, a ni prijavljeni prijenos na
// drugom čvoru. Prijavljenom prijenosu SmanjiOgrade ograde ne mijenja.
// Polje karta daje Znanje.
func TestPrijaviKartuCvoru(t *testing.T) {
	s := noviCvor(t, "cop-osijek")
	prazan := &Prijenos{}
	if err := prazan.SmanjiOgrade(1, 1, 1); !errors.Is(err, ErrNijeNoviPrijenos) {
		t.Errorf("SmanjiOgrade nulte vrijednosti: %v", err)
	}
	if err := prazan.Prijavi(s); !errors.Is(err, ErrNijeNoviPrijenos) {
		t.Errorf("nulta vrijednost: %v", err)
	}
	k, _, izvor := kartaUDijelovima(t, 1000, 128, 83)
	p := Novi(izvor, func() *models.VektorskaKarta { return &k }, nil)
	if err := p.Prijavi(s); err != nil {
		t.Fatal(err)
	}
	if err := p.Prijavi(s); err != nil {
		t.Errorf("ponovna prijava istog prijenosa: %v", err)
	}
	if err := Novi(izvor, func() *models.VektorskaKarta { return &k }, nil).Prijavi(s); !errors.Is(err, peers.ErrKorakPrijavljen) {
		t.Errorf("drugi prijenos na istom čvoru: %v", err)
	}
	if err := p.Prijavi(noviCvor(t, "laptop-baranja")); !errors.Is(err, errDrugiCvor) {
		t.Errorf("prijavljeni prijenos na drugom čvoru: %v", err)
	}
	if err := p.SmanjiOgrade(1, 1, 1); !errors.Is(err, errVecPrijavljen) || p.ograde != zadaneOgrade {
		t.Errorf("SmanjiOgrade prijavljenog prijenosa: %v, ograde %+v", err, p.ograde)
	}
	p.Cekaj()
	var z *ZnanjeKarte
	if err := json.Unmarshal(p.dajZnanje(), &z); err != nil || !reflect.DeepEqual(z, p.Znanje()) || z.Otisak != k.Otisak || !z.Slozena {
		t.Errorf("polje karta: %+v (%v)", z, err)
	}
}
