package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/vektorskakarta"
	"gocop/internal/web"
)

// posluziteljBezServisa je web poslužitelj bez ijednog servisa
func posluziteljBezServisa(t *testing.T) *web.Server {
	t.Helper()
	s, err := web.NewServer("", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, web.SupportContact{}, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Pokretanje prijavi prijenos karte razmjeni i preda ga poslužitelju, koji
// iz njega daje stanje karte i ključ karta u stanju razmjene. Kad je korak
// razmjene već prijavljen, karta se ne prijavi ni ne preda, a greška je
// redak koji pokretanje zapiše prije izlaza.
func TestPrijaviKartu(t *testing.T) {
	s, dbPath := servisZaPostavke(t, "pperic-thinkpad", "Probni")
	server := posluziteljBezServisa(t)
	if err := prijaviKartu(server, s, dbPath, nil); err != nil {
		t.Fatal(err)
	}
	p := server.PrijenosKarte()
	if p == nil {
		t.Fatal("poslužitelj nije dobio prijenos karte")
	}
	// prijavljen je baš taj prijenos: ponovna prijava istog prolazi, a
	// drugog ne
	if err := p.Prijavi(s); err != nil {
		t.Errorf("ponovna prijava predanog prijenosa: %v", err)
	}
	drugi := posluziteljBezServisa(t)
	err := prijaviKartu(drugi, s, dbPath, nil)
	redak := fmt.Sprintf("karta bez interneta: dijelovi karte ne idu razmjenom: %v: %s", peers.ErrKorakPrijavljen, vektorskakarta.Oznaka)
	if !errors.Is(err, peers.ErrKorakPrijavljen) || err.Error() != redak {
		t.Errorf("greška: %v, a očekivan redak %q", err, redak)
	}
	if drugi.PrijenosKarte() != nil {
		t.Error("poslužitelj je dobio prijenos koji nije prijavljen")
	}
}

// Kad čitanje opisa karte bez interneta pri pokretanju ne uspije, karta se
// označi nepoznatom, mapa karata se ne posprema i čitanje se ponavlja dok ne
// uspije, dok ga ne postavi razmjena ili dok se program ne zaustavi.
func TestUcitajKartuBezInterneta(t *testing.T) {
	prijeK, bilaNepoznata := models.VektorskaKartaPrograma(), models.VektorskaKartaNepoznata()
	stariRazmak := ponovniPokusajKarte
	ponovniPokusajKarte = 5 * time.Millisecond
	t.Cleanup(func() {
		ponovniPokusajKarte = stariRazmak
		if bilaNepoznata {
			models.SetVektorskaKartaNepoznata()
		} else {
			models.SetVektorskaKarta(prijeK)
		}
	})

	otisak := strings.Repeat("ab", 32)
	karta := &models.VektorskaKarta{
		Naziv: "Baranja", Otisak: otisak, Bajtova: 150,
		Obuhvat: [4]float64{18.3, 45.5, 18.95, 45.95}, NajviseZ: 15,
		Dio: 100, Dijelovi: []string{strings.Repeat("cd", 32), strings.Repeat("ef", 32)},
	}

	// 1. Prvo čitanje uspije odmah
	gotovo := ucitajKartuBezInterneta(context.Background(), func(context.Context) (*models.VektorskaKarta, error) {
		return karta, nil
	})
	<-gotovo
	if models.VektorskaKartaNepoznata() || models.VektorskaKartaPrograma() == nil || models.VektorskaKartaPrograma().Naziv != "Baranja" {
		t.Fatalf("uspješno prvo čitanje: nepoznata=%v karta=%+v", models.VektorskaKartaNepoznata(), models.VektorskaKartaPrograma())
	}

	// 2. Prva dva čitanja padnu, treće uspije; dotad se djelomična karta ne briše
	mapa := t.TempDir()
	djelomicna := filepath.Join(mapa, otisak+".pmtiles.djelomicno")
	if err := os.WriteFile(djelomicna, []byte("dijelovi"), 0o600); err != nil {
		t.Fatal(err)
	}
	var pokusaja atomic.Int32
	pusti := make(chan struct{})
	ctx, prekini := context.WithCancel(context.Background())
	defer prekini()
	gotovo = ucitajKartuBezInterneta(ctx, func(context.Context) (*models.VektorskaKarta, error) {
		n := pokusaja.Add(1)
		if n == 1 {
			return nil, errors.New("baza zauzeta")
		}
		<-pusti
		if n == 2 {
			return nil, errors.New("još zauzeta")
		}
		return karta, nil
	})
	if !models.VektorskaKartaNepoznata() {
		t.Fatal("nakon greške pri pokretanju karta mora biti označena nepoznatom")
	}
	p := vektorskakarta.Novi(mapa, models.VektorskaKartaPrograma, nil)
	if _, err := os.Stat(djelomicna); err != nil {
		t.Fatalf("djelomična karta je obrisana dok je opis nepoznat: %v", err)
	}
	close(pusti)
	select {
	case <-gotovo:
	case <-time.After(2 * time.Second):
		t.Fatal("ponovno čitanje nije završilo")
	}
	if models.VektorskaKartaNepoznata() || models.VektorskaKartaPrograma() == nil || pokusaja.Load() < 3 {
		t.Fatalf("nakon ponovnog čitanja: nepoznata=%v karta=%+v pokusaja=%d", models.VektorskaKartaNepoznata(), models.VektorskaKartaPrograma(), pokusaja.Load())
	}
	if st := p.Stanje(context.Background()); !st.Prenosi {
		t.Errorf("prijenos nije preuzeo naknadno pročitani opis: %+v", st)
	}
	if _, err := os.Stat(djelomicna); err != nil {
		t.Errorf("djelomična karta je nestala nakon naknadnog čitanja: %v", err)
	}

	// 3. Vanjsko postavljanje karte (npr. razmjena) prekida ponovno čitanje
	var poziviVanjski atomic.Int32
	gotovoVanjski := ucitajKartuBezInterneta(ctx, func(context.Context) (*models.VektorskaKarta, error) {
		poziviVanjski.Add(1)
		return nil, errors.New("baza zauzeta")
	})
	models.SetVektorskaKarta(nil)
	select {
	case <-gotovoVanjski:
	case <-time.After(2 * time.Second):
		t.Fatal("vanjsko postavljanje karte nije prekinulo ponavljanje")
	}
	if poziviVanjski.Load() != 1 {
		t.Errorf("ponovno čitanje se ipak pozvalo nakon vanjskog postavljanja: %d", poziviVanjski.Load())
	}

	// 4. Prekid konteksta pri gašenju prekida ponovno čitanje
	ctxKraj, ugasi := context.WithCancel(context.Background())
	ponovniPokusajKarte = time.Hour
	gotovoKraj := ucitajKartuBezInterneta(ctxKraj, func(context.Context) (*models.VektorskaKarta, error) {
		return nil, errors.New("baza zauzeta")
	})
	ugasi()
	select {
	case <-gotovoKraj:
	case <-time.After(2 * time.Second):
		t.Fatal("prekid konteksta nije zaustavio ponavljanje")
	}
}
