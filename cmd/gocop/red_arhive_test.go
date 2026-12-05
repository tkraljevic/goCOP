package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// arhivaPodBravom gradi i izdaje pod pravom bravom arhive, a svaki posao
// malo traje, pa se dva posla koji rade u isto vrijeme bez reda sudare
type arhivaPodBravom struct {
	uz         string
	mu         sync.Mutex
	izgradjene []string
	izdane     int
}

func (a *arhivaPodBravom) posao(sto string) error {
	b, err := arhiva.Uzmi(a.uz, sto, "")
	if err != nil {
		return err
	}
	defer b.Pusti()
	time.Sleep(time.Millisecond)
	return nil
}

func (a *arhivaPodBravom) IzgradiLetvu(letva string, _ io.Writer) (arhiva.Izvjestaj, error) {
	if err := a.posao("gradnja letve " + letva); err != nil {
		return arhiva.Izvjestaj{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.izgradjene = append(a.izgradjene, letva)
	return arhiva.Izvjestaj{}, nil
}

func (a *arhivaPodBravom) IzdajArhivu(letva string, _ bool, _ io.Writer) (arhiva.IzvjestajIzdanja, error) {
	if err := a.posao("izdavanje arhive " + letva); err != nil {
		return arhiva.IzvjestajIzdanja{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.izdane++
	return arhiva.IzvjestajIzdanja{Promijenjenih: 1}, nil
}

// Svježa arhiva i ulaganje kišomjera rade u isto vrijeme, kao u prvom krugu
// dana. U redu arhive čekaju jedno drugo: sve letve svježe arhive izgrade se
// u istom krugu, nijedna ne čeka idući, a kišomjeri se izgrade i izdaju.
func TestRedArhiveSvjezaIKisomjeriUIstomKrugu(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(uz, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &arhivaPodBravom{uz: uz}
	red := uRedArhive(a, &sync.Mutex{})
	var svjeze, kisomjeri []string
	for i := range 20 {
		svjeze = append(svjeze, fmt.Sprintf("letva-%02d", i))
		kisomjeri = append(kisomjeri, fmt.Sprintf("kisomjer-%02d", i))
	}
	dnevnik := zapisDnevnika(t)
	s := &svjezaArhiva{arh: red}
	s.naGradnju(svjeze)

	var wg sync.WaitGroup
	var izdano int
	wg.Go(s.izgradi)
	wg.Go(func() { izdano = izgradiIIzdaj(red, kisomjeri, "stvarni kišomjeri") })
	wg.Wait()

	if len(s.zaGradnju) != 0 || len(s.izgradjene) != 20 {
		t.Errorf("svježa arhiva: čeka %d, izgrađeno %d", len(s.zaGradnju), len(s.izgradjene))
	}
	if len(a.izgradjene) != 40 || izdano != 20 || a.izdane != 20 {
		t.Errorf("izgrađeno %d, izdano %d (%d)", len(a.izgradjene), izdano, a.izdane)
	}
	if strings.Contains(dnevnik.String(), "zauzeta") {
		t.Errorf("posao je naišao na zauzetu arhivu:\n%s", dnevnik)
	}
}

// Bez reda arhiva ostaje kakva jest, pa brava i dalje javlja zauzeto.
func TestBezRedaArhivaOstaje(t *testing.T) {
	a := &arhivaPodBravom{uz: filepath.Join(t.TempDir(), "vodostaji.db")}
	if uRedArhive(a, nil) != arhivaKisomjera(a) {
		t.Error("bez reda arhiva je zamotana")
	}
}
