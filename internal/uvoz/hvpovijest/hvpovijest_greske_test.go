package hvpovijest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gocop/internal/hidroview"
)

// TestPreuzmiKvaroviVelicina provjerava tri stanja i prekid korisnika nad
// lokalnim httptest poslužiteljem: sve veličine uspiju, sve veličine padnu
// (posao ne uspijeva), te prekid koji je zatražila osoba (nije greška izvora).
func TestPreuzmiKvaroviVelicina(t *testing.T) {
	const postaja = `{"status":"ok","sites_get":{"groups_sites":[{"group":{"name":"Primjerica"},"sites":[
		{"site_id":"s1","logger_id":"L1","last_timestamp":2000,"site":{"name":"Primjerovo","scan_interval_min":15,"station_id":"P1"}}
	]}]}}`
	oprema := fmt.Sprintf(`{"status":"ok","installed_equipment":{"instruments":[{"name":"LX-80","measurements":[
		{"msr_id":"v1","qty_id":%q},
		{"msr_id":"t1","qty_id":%q},
		{"msr_id":"q1","qty_id":%q}
	]}]}}`, hidroview.VelicinaSrednjiVodostaj, hidroview.VelicinaTempVode, hidroview.VelicinaProtok)

	// 1. Kad sve veličine padnu, Preuzmi vraća grešku (ne „0 vrijednosti”)
	srvSvePad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "sites/get_verbose"):
			_, _ = fmt.Fprint(w, postaja)
		case strings.HasSuffix(r.URL.Path, "installed_equipment/get"):
			_, _ = fmt.Fprint(w, oprema)
		case strings.HasSuffix(r.URL.Path, "data/get"):
			http.Error(w, "privremeni kvar", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srvSvePad.Close)
	kSvePad := &hidroview.Klijent{Adresa: srvSvePad.URL, HTTP: srvSvePad.Client()}
	z := Zadatak{Koren: t.TempDir(), Sliv: "primjerica", Letva: "primjerovo", Naziv: "Primjerovo",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour), Komad: 30}
	if _, err := Preuzmi(context.Background(), kSvePad, z); err == nil {
		t.Fatal("kad sve veličine padnu, Preuzmi mora vratiti grešku")
	} else {
		for _, v := range []string{"vodostaj", "temperatura", "protok"} {
			if !strings.Contains(err.Error(), v) {
				t.Errorf("greška ne navodi neuspjelu veličinu %q: %v", v, err)
			}
		}
		if strings.Contains(err.Error(), "http://") || strings.Contains(err.Error(), "password") {
			t.Errorf("greška ne smije sadržavati adresu ili podatke za prijavu: %v", err)
		}
	}

	// 2. Prekid koji je zatražila osoba (context.Canceled) odmah zaustavlja
	//    preuzimanje i vraća context.Canceled (nije greška izvora).
	ctx, otkazi := context.WithCancel(context.Background())
	var poziva atomic.Int32
	srvPrekid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "sites/get_verbose"):
			_, _ = fmt.Fprint(w, postaja)
		case strings.HasSuffix(r.URL.Path, "installed_equipment/get"):
			_, _ = fmt.Fprint(w, oprema)
		case strings.HasSuffix(r.URL.Path, "data/get"):
			poziva.Add(1)
			otkazi()
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srvPrekid.Close)
	kPrekid := &hidroview.Klijent{Adresa: srvPrekid.URL, HTTP: srvPrekid.Client()}
	if _, err := Preuzmi(ctx, kPrekid, z); !errors.Is(err, context.Canceled) {
		t.Fatalf("prekid korisnika mora vratiti context.Canceled, dobiveno: %v", err)
	}
	if n := poziva.Load(); n != 1 {
		t.Errorf("nakon prekida ne smiju se zvati ostale veličine; poziva data/get = %d", n)
	}

	// 3. Djelomičan uspjeh: vodostaj uspije i zapiše se, temperatura i protok padnu.
	//    Što je preuzeto ostaje zapisano, a Neuspjele nosi samo neuspjele (bez ponavljanja).
	srvDio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "sites/get_verbose"):
			_, _ = fmt.Fprint(w, postaja)
		case strings.HasSuffix(r.URL.Path, "installed_equipment/get"):
			_, _ = fmt.Fprint(w, oprema)
		case strings.HasSuffix(r.URL.Path, "data/get"):
			if r.URL.Query().Get("id0") == "v1" {
				_, _ = fmt.Fprintf(w, "timestamp,v1\n%d,1.35\n", pocetak.Add(time.Hour).Unix())
				return
			}
			http.Error(w, "kvar izvora", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srvDio.Close)
	kDio := &hidroview.Klijent{Adresa: srvDio.URL, HTTP: srvDio.Client()}
	zDio := Zadatak{Koren: t.TempDir(), Sliv: "primjerica", Letva: "primjerovo", Naziv: "Primjerovo",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour), Komad: 30}
	ishodDio, err := Preuzmi(context.Background(), kDio, zDio)
	if err != nil {
		t.Fatalf("djelomičan uspjeh ne smije vratiti grešku: %v", err)
	}
	if len(ishodDio.Zapisano) != 1 || ishodDio.Vrijednosti != 1 || ishodDio.Uspjele != 1 {
		t.Errorf("zapisano/uspjele: %+v", ishodDio)
	}
	if strings.Join(ishodDio.Neuspjele, ",") != "temperatura,protok" {
		t.Errorf("neuspjele veličine: %v", ishodDio.Neuspjele)
	}
	dodajNeuspjelu(&ishodDio, "protok")
	if len(ishodDio.Neuspjele) != 2 {
		t.Errorf("neuspjela veličina se ne smije ponavljati: %v", ishodDio.Neuspjele)
	}

	// 4. Sve veličine uspiju, ali u razdoblju stvarno nema vrijednosti -> bez greške i prazne Neuspjele
	srvPrazno := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "sites/get_verbose"):
			_, _ = fmt.Fprint(w, postaja)
		case strings.HasSuffix(r.URL.Path, "installed_equipment/get"):
			_, _ = fmt.Fprint(w, oprema)
		case strings.HasSuffix(r.URL.Path, "data/get"):
			_, _ = fmt.Fprintf(w, "timestamp,%s\n", r.URL.Query().Get("id0"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srvPrazno.Close)
	kPrazno := &hidroview.Klijent{Adresa: srvPrazno.URL, HTTP: srvPrazno.Client()}
	ishodPrazno, err := Preuzmi(context.Background(), kPrazno, zDio)
	if err != nil || len(ishodPrazno.Neuspjele) != 0 || ishodPrazno.Uspjele != 3 || ishodPrazno.Vrijednosti != 0 {
		t.Errorf("prazno bez kvara: %+v, %v", ishodPrazno, err)
	}
}
