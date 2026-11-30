package led

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"
)

// Sezona je dio postavki leda koji se mijenja u Postavkama prognoze › Led:
// je li procjena uključena i kad sezona počinje i završava. Vrijedi u
// cijeloj mreži: o njoj ovisi kad izdavač preuzima temperature i kad ostala
// računala pokazuju karticu i stranicu leda, pa putuje razmjenom kao opća
// postavka (repository.PostavkaLed). Granice razreda i vjerojatnosti zasad
// ostaju zadane (ZadanePostavke).
type Sezona struct {
	Ukljucen bool      `json:"ukljucen"`
	Od       MjesecDan `json:"od"`
	Do       MjesecDan `json:"do"`
}

// ZadanaSezona vrijedi dok globalni administrator ništa ne spremi.
func ZadanaSezona() Sezona {
	p := ZadanePostavke()
	return Sezona{Ukljucen: p.Ukljucen, Od: p.SezonaOd, Do: p.SezonaDo}
}

// Provjeri javlja jesu li početak i kraj stvarni dani u godini (29. 2. smije).
func (s Sezona) Provjeri() error {
	for _, d := range []struct {
		naziv string
		md    MjesecDan
	}{{"Početak", s.Od}, {"Kraj", s.Do}} {
		if d.md.Mjesec < time.January || d.md.Mjesec > time.December {
			return fmt.Errorf("%s sezone nema mjesec od 1 do 12", d.naziv)
		}
		// prijestupna godina, da 29. 2. prođe
		if d.md.Dan < 1 || d.md.Dan > time.Date(2024, d.md.Mjesec+1, 0, 0, 0, 0, 0, time.UTC).Day() {
			return fmt.Errorf("%s sezone: %d. %d. nije dan u godini", d.naziv, d.md.Dan, d.md.Mjesec)
		}
	}
	if s.Od == s.Do {
		return fmt.Errorf("Početak i kraj sezone su isti dan")
	}
	return nil
}

// CitajSezonu čita zapis postavke; bez zapisa ili s pokvarenim vrijedi
// zadana sezona.
func CitajSezonu(zapis string) Sezona {
	var s Sezona
	if zapis == "" || json.Unmarshal([]byte(zapis), &s) != nil || s.Provjeri() != nil {
		return ZadanaSezona()
	}
	return s
}

// Zapis je sezona kako se sprema u postavku.
func (s Sezona) Zapis() string {
	b, _ := json.Marshal(s) // samo brojevi i prekidač, ne može pasti
	return string(b)
}

// PocetakCitanja je dan od kojeg se čitaju temperature: DanaPrijeSezone
// prije početka sezone, a 29. 2. u neprijestupnoj godini je 1. 3.
func (s Sezona) PocetakCitanja() MjesecDan {
	d := time.Date(2025, s.Od.Mjesec, s.Od.Dan, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -DanaPrijeSezone)
	return MjesecDan{d.Month(), d.Day()}
}

var sezona atomic.Pointer[Sezona]

// SetSezona postavlja sezonu s kojom ovo računalo radi: pri pokretanju iz
// baze, a poslije kad je administrator spremi ili stigne razmjenom.
func SetSezona(s Sezona) { sezona.Store(&s) }

// SezonaURadu je sezona s kojom ovo računalo sada radi.
func SezonaURadu() Sezona {
	if s := sezona.Load(); s != nil {
		return *s
	}
	return ZadanaSezona()
}

// PostavkeURadu su zadane postavke sa sezonom koja sada vrijedi.
func PostavkeURadu() Postavke {
	p, s := ZadanePostavke(), SezonaURadu()
	p.Ukljucen, p.SezonaOd, p.SezonaDo = s.Ukljucen, s.Od, s.Do
	return p
}
