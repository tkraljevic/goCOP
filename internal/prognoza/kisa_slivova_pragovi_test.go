package prognoza

import (
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPragoviKiseIma(t *testing.T) {
	if (PragoviKise{}).Ima() {
		t.Error("prazni pragovi kažu da ih ima")
	}
	if !(PragoviKise{Dan1: [3]float64{20, 40, 60}}).Ima() {
		t.Error("pragovi za 1 dan nisu prepoznati")
	}
	if !(PragoviKise{Dan3: [3]float64{0, 50, 80}}).Ima() {
		t.Error("pragovi za 3 dana nisu prepoznati")
	}
}

func dugiNizKise() map[string]DnevniNiz {
	n := DnevniNiz{}
	for d := int64(0); d < 11*365; d++ {
		n[d] = float64(d%17) + 1
	}
	return map[string]DnevniNiz{OborinaKljuc("A"): n}
}

// Prazan rezultat PragoviSlivova pamti se samo kratko, a ne do kraja dana:
// unutar roka ne čita arhivu iznova, a poslije roka pokuša ponovno i kad
// pragovi stignu zapamti ih do kraja dana.
func TestPragoviSlivovaPraznoSePonavlja(t *testing.T) {
	ocistiPragove(t)
	stariSat, stariCitac := sadaPragova, citajDnevneOborine
	t.Cleanup(func() { sadaPragova, citajDnevneOborine = stariSat, stariCitac })

	sad := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	sadaPragova = func() time.Time { return sad }

	var poziva int
	vrati := map[string]DnevniNiz{}
	citajDnevneOborine = func(*sql.DB, []OborinskaTocka) (map[string]DnevniNiz, error) {
		poziva++
		return vrati, nil
	}

	p, err := PragoviSlivova(nil, nil)
	if err != nil || len(p) != 0 || poziva != 1 {
		t.Fatalf("prvi prazan poziv: %+v, %v, poziva=%d", p, err, poziva)
	}

	// Unutar roka za prazan rezultat ne smije ponovno čitati arhivu.
	sad = sad.Add(2 * time.Minute)
	p, err = PragoviSlivova(nil, nil)
	if err != nil || len(p) != 0 || poziva != 1 {
		t.Fatalf("unutar roka čitao je ponovno: %+v, %v, poziva=%d", p, err, poziva)
	}

	// Nakon isteka roka ponovno čita arhivu i nalazi pragove.
	sad = sad.Add(rokPraznihPragova)
	vrati = dugiNizKise()
	p, err = PragoviSlivova(nil, nil)
	if err != nil || len(p) != 1 || !p["A"].Ima() || poziva != 2 {
		t.Fatalf("poslije roka nije našao pragove: %+v, %v, poziva=%d", p, err, poziva)
	}

	// Ne-prazan rezultat ostaje zapamćen istog dana.
	sad = sad.Add(2 * time.Hour)
	p, err = PragoviSlivova(nil, nil)
	if err != nil || len(p) != 1 || poziva != 2 {
		t.Fatalf("ne-prazan rezultat istog dana: %+v, %v, poziva=%d", p, err, poziva)
	}

	// Idućeg dana ponovno čita.
	sad = sad.Add(24 * time.Hour)
	if _, err := PragoviSlivova(nil, nil); err != nil || poziva != 3 {
		t.Fatalf("idući dan: err=%v, poziva=%d", err, poziva)
	}
}

// Tri istodobna zahtjeva dijele jedno čitanje arhive, i kad čitanje uspije
// i kad zakaže: drugi i treći čekaju samo to jedno čitanje, nikad redom.
func TestPragoviSlivovaIstodobniZahtjevi(t *testing.T) {
	ocistiPragove(t)
	stariSat, stariCitac := sadaPragova, citajDnevneOborine
	t.Cleanup(func() { sadaPragova, citajDnevneOborine = stariSat, stariCitac })

	sad := time.Date(2026, 6, 15, 11, 0, 0, 0, time.UTC)
	sadaPragova = func() time.Time { return sad }

	pokreni := func(greska error) int32 {
		ocistiPragove(t)
		var poziva atomic.Int32
		poceo := make(chan struct{}, 3)
		pusti := make(chan struct{})
		citajDnevneOborine = func(*sql.DB, []OborinskaTocka) (map[string]DnevniNiz, error) {
			poziva.Add(1)
			poceo <- struct{}{}
			<-pusti
			if greska != nil {
				return nil, greska
			}
			return dugiNizKise(), nil
		}
		var wg sync.WaitGroup
		errs := make([]error, 3)
		duz := make([]int, 3)
		for i := range 3 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				p, err := PragoviSlivova(nil, nil)
				errs[idx], duz[idx] = err, len(p)
			}(i)
		}
		<-poceo
		time.Sleep(25 * time.Millisecond)
		close(pusti)
		wg.Wait()
		for i := range 3 {
			if greska != nil && !errors.Is(errs[i], greska) {
				t.Errorf("zahtjev %d: err=%v, želi %v", i, errs[i], greska)
			}
			if greska == nil && (errs[i] != nil || duz[i] != 1) {
				t.Errorf("zahtjev %d: err=%v, len=%d", i, errs[i], duz[i])
			}
		}
		return poziva.Load()
	}

	if n := pokreni(nil); n != 1 {
		t.Errorf("uspjeh: tri istodobna zahtjeva čitala su arhivu %d puta, žele 1", n)
	}
	if n := pokreni(errors.New("arhiva zauzeta")); n != 1 {
		t.Errorf("greška: tri istodobna zahtjeva čitala su arhivu %d puta, žele 1", n)
	}
}
