package dhmz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Kad DHMZ stane, pročitana upozorenja vrijede još šest sati. Poslije se ne
// vraćaju, a uz vrijeme zadnjeg čitanja ide greška: prazan popis bez nje
// izgledao bi kao da upozorenja nema. Kad se vrati samo jedna od dvije
// datoteke, njezina se upozorenja vraćaju, a greška ostaje.
func TestUpozorenjaVrijedeSestSati(t *testing.T) {
	pocetak := time.Now().Truncate(time.Second)
	sada := pocetak
	tijelo := strings.ReplaceAll(capXML, "{istek}", pocetak.AddDate(0, 0, 3).In(Zagreb).Format("2006-01-02 15:04:05-07:00"))
	radi := map[string]bool{"/danas": true, "/sutra": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !radi[r.URL.Path] {
			http.Error(w, "održavanje", http.StatusServiceUnavailable)
			return
		}
		if _, err := w.Write([]byte(tijelo)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	k := &Klijent{Sada: func() time.Time { return sada },
		Adrese: map[string]string{AdresaUpozorenjaDanas: srv.URL + "/danas", AdresaUpozorenjaSutra: srv.URL + "/sutra"}}
	provjeri := func(opis string, zelimBroj int, zelimKad time.Time, zelimGresku error) {
		t.Helper()
		u, kad, err := k.Upozorenja(context.Background())
		if len(u) != zelimBroj || !kad.Equal(zelimKad) || !errors.Is(err, zelimGresku) {
			t.Errorf("%s: %d upozorenja, pročitano %v, greška %v; očekivano %d, %v, %v", opis, len(u), kad, err, zelimBroj, zelimKad, zelimGresku)
		}
	}

	provjeri("DHMZ radi", 4, pocetak, nil)
	radi["/danas"], radi["/sutra"] = false, false
	sada = pocetak.Add(TrajanjeUpozorenja)
	provjeri("DHMZ ne radi šest sati", 4, pocetak, nil)
	sada = pocetak.Add(TrajanjeUpozorenja + time.Minute)
	provjeri("DHMZ ne radi više od šest sati", 0, pocetak, ErrStaraUpozorenja)
	radi["/danas"] = true
	provjeri("vratila se samo današnja datoteka", 2, pocetak, ErrStaraUpozorenja)
	radi["/sutra"] = true
	provjeri("DHMZ opet radi", 4, sada, nil)
}
