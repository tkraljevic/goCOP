package arhiva

import (
	"sync"
	"testing"
	"time"
)

// Više dopuna istog niza u isto vrijeme (svježa arhiva i uvoz datoteke) ne
// briše jedna drugoj što je dodala. Letva i brojke su izmišljene.
func TestIstodobneDopuneIstogNiza(t *testing.T) {
	koren := t.TempDir()
	const dopuna = 8
	greske := make([]error, dopuna)
	var wg sync.WaitGroup
	for i := range dopuna {
		wg.Go(func() {
			_, greske[i] = Dopuni(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni",
				[]Redak{{Vrijeme: time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC), Vrijednost: float64(i)}})
		})
	}
	wg.Wait()
	for i, err := range greske {
		if err != nil {
			t.Errorf("dopuna %d: %v", i, err)
		}
	}
	r, err := PostojeciRedci(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni")
	if err != nil || len(r) != dopuna {
		t.Errorf("u nizu je %d vrijednosti, očekivano %d: %v", len(r), dopuna, err)
	}
}

// Čitanje niza, npr. pregled prije uvoza, čeka upis u tijeku. Upis koji niz
// produži na novu godinu piše ga pod novim imenom i staru datoteku miče, pa bi
// čitanje usred toga javilo da datoteke nema.
func TestCitanjeNizaCekaUpis(t *testing.T) {
	koren := t.TempDir()
	redak := func(godina int) Redak {
		return Redak{Vrijeme: time.Date(godina, 6, 1, 12, 0, 0, 0, time.UTC), Vrijednost: 100}
	}
	if _, err := Upisi(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", []Redak{redak(2025)}); err != nil {
		t.Fatal(err)
	}
	var r RazlikaUpisa
	var err error
	gotovo := make(chan struct{})
	redUpisa.Lock()
	go func() {
		defer close(gotovo)
		r, err = UsporediUpis(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", []Redak{redak(2025)})
	}()
	select {
	case <-gotovo:
		t.Error("niz je pročitan usred upisa")
	case <-time.After(50 * time.Millisecond):
	}
	_, greskaUpisa := upisi(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", []Redak{redak(2025), redak(2026)})
	redUpisa.Unlock()
	<-gotovo
	if err != nil || greskaUpisa != nil || r.Zateceno != 2 {
		t.Errorf("poslije upisa pročitano %+v: %v, %v", r, err, greskaUpisa)
	}
}

// Svježa arhiva iz niza miče obrisano očitanje dok isti niz dopunjuje netko
// drugi: dopuna čeka, pa ono što je dodala ostaje.
func TestZamjenaRedakaIDopunaIstogNiza(t *testing.T) {
	koren := t.TempDir()
	dan := func(d int, v float64) Redak {
		return Redak{Vrijeme: time.Date(2026, 6, d, 12, 0, 0, 0, time.UTC), Vrijednost: v}
	}
	if _, err := Upisi(koren, "dunav", "primjerovo", "cop-rucno", "vodostaj", "satni", []Redak{dan(1, 100), dan(2, 200)}); err != nil {
		t.Fatal(err)
	}
	var greskaDopune error
	gotovo := make(chan struct{})
	err := zamijeniRetke(koren, "dunav", "primjerovo", "cop-rucno", "vodostaj", "satni", func(stare []Redak) []Redak {
		go func() {
			defer close(gotovo)
			_, greskaDopune = Dopuni(koren, "dunav", "primjerovo", "cop-rucno", "vodostaj", "satni", []Redak{dan(3, 300)})
		}()
		select {
		case <-gotovo:
			t.Error("dopuna je upisala niz usred zamjene")
		case <-time.After(50 * time.Millisecond):
		}
		return stare[:1]
	})
	<-gotovo
	r, greskaCitanja := PostojeciRedci(koren, "dunav", "primjerovo", "cop-rucno", "vodostaj", "satni")
	if err != nil || greskaDopune != nil || greskaCitanja != nil {
		t.Fatal(err, greskaDopune, greskaCitanja)
	}
	if !istiRedci(r, []Redak{dan(1, 100), dan(3, 300)}) {
		t.Errorf("u nizu je %+v", r)
	}
}
