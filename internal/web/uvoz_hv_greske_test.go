package web

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Povijest s HydroViewa preko HTTP posla (lokalni httptest, bez stvarnih
// adresa): djelomičan kvar javlja koje veličine nisu preuzete uz očuvan upis,
// potpuni kvar završava padom posla bez tvrdnje da vrijednosti nema i bez
// curenja podataka za prijavu, a prazno razdoblje bez kvara radi kao dosad.
func TestPovijestSHydroViewaGreskeVelicina(t *testing.T) {
	kljuc, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	pubBytes, err := x509.MarshalPKIXPublicKey(&kljuc.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubBytes}))

	var padVodostaja, padProtoka, bezPodataka bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "login/get_rsa_key"):
			_, _ = fmt.Fprintf(w, `{"rsa_key":%q}`, pubPEM)
		case strings.HasSuffix(r.URL.Path, "login/get_token"):
			_, _ = fmt.Fprint(w, `{"status":"ok","token":"probni-token"}`)
		case strings.HasSuffix(r.URL.Path, "sites/get_verbose"):
			_, _ = fmt.Fprint(w, `{"status":"ok","sites_get":{"groups_sites":[{"group":{"name":"Primjerica"},"sites":[
				{"site_id":"s1","logger_id":"L1","last_timestamp":0,"site":{"name":"PRIMJEROVO","scan_interval_min":60,"station_id":"P1"}}]}]}}`)
		case strings.HasSuffix(r.URL.Path, "installed_equipment/get"):
			_, _ = fmt.Fprint(w, `{"status":"ok","installed_equipment":{"instruments":[{"name":"LX-80 radar","measurements":[
				{"msr_id":"m1","qty_id":"#hydro-$7"},
				{"msr_id":"q1","qty_id":"#hydro--$$$$25"}
			]}]}}`)
		case strings.HasSuffix(r.URL.Path, "data/get"):
			id := r.URL.Query().Get("id0")
			if (id == "m1" && padVodostaja) || (id == "q1" && padProtoka) {
				http.Error(w, "kvar", http.StatusInternalServerError)
				return
			}
			_, _ = fmt.Fprintf(w, "timestamp,%s\n", id)
			if !bezPodataka && id == "m1" {
				t1 := time.Date(2001, 3, 1, 6, 0, 0, 0, time.UTC).Unix()
				_, _ = fmt.Fprintf(w, "%d,1.20\n", t1)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	o, g, _ := okolinaUpisa(t)
	o.saHydroViewom(t, srv.URL)
	preuzmi := func(forma url.Values) string {
		w := odgovor(o.h.PreuzmiHidroView, obicniObrazac("/administracija/uvoz-izvora/hidroview", forma.Encode()), o.pero, o.peroOvl)
		return htmlUTekst(w.Body.String())
	}
	osnova := url.Values{"letva": {"primjerovo"}, "od": {"2001-03-01"}, "do": {"2001-03-01"}}

	// 1. Djelomičan kvar pri stvarnom preuzimanju: vodostaj upisan i izgrađen,
	//    završna poruka navodi neuspjeli protok i da se posao može ponoviti.
	padVodostaja, padProtoka, bezPodataka = false, true, false
	pDio := posaoSaStranice(t, o.h.poslovi, preuzmi(osnova), o.pero)
	if pDio.Greska() != "" {
		t.Fatalf("djelomičan kvar ne smije pasti cijeli posao: %q", pDio.Greska())
	}
	sazetakDio := pDio.Stanje().Sazetak
	if !strings.Contains(sazetakDio, "Upisano i ponovno izgrađeno: primjerovo.") ||
		!strings.Contains(sazetakDio, "Nije preuzeta veličina: protok. Posao možeš ponoviti.") {
		t.Errorf("sažetak djelomičnog kvara: %q", sazetakDio)
	}
	niz := procitaj(t, filepath.Join(o.koren, "primjerica", "primjerovo", "primjerovo_geolux-radar_vodostaj_satni_2001.csv"))
	if !strings.Contains(niz, ";120\n") || len(g.letve) != 1 {
		t.Errorf("preuzeti vodostaj nije ostao upisan/izgrađen: %q, %v", niz, g.letve)
	}

	// 2. Djelomičan kvar pri provjeri (probno=1): završna poruka navodi protok
	probno := url.Values{"letva": {"primjerovo"}, "od": {"2001-03-01"}, "do": {"2001-03-01"}, "probno": {"1"}}
	pProb := posaoSaStranice(t, o.h.poslovi, preuzmi(probno), o.pero)
	if pProb.Greska() != "" || !strings.Contains(pProb.Stanje().Sazetak, "Nije preuzeta veličina: protok. Posao možeš ponoviti.") {
		t.Errorf("probno s djelomičnim kvarom: greska=%q sazetak=%q", pProb.Greska(), pProb.Stanje().Sazetak)
	}

	// 3. Sve veličine padnu -> posao pada, NE tvrdi da ima 0 vrijednosti, ne curi prijava
	padVodostaja, padProtoka, bezPodataka = true, true, false
	pSve := posaoSaStranice(t, o.h.poslovi, preuzmi(osnova), o.pero)
	if pSve.Greska() == "" {
		t.Fatalf("kad sve veličine padnu, posao mora pasti; sažetak=%q", pSve.Stanje().Sazetak)
	}
	if !strings.Contains(pSve.Greska(), "vodostaj, protok") || !strings.Contains(pSve.Greska(), "posao možeš ponoviti") {
		t.Errorf("greška kad sve veličine padnu: %q", pSve.Greska())
	}
	if strings.Contains(pSve.Stanje().Sazetak, "0 vrijednosti") {
		t.Errorf("ne smije tvrditi 0 vrijednosti pri padu svih veličina: %q", pSve.Stanje().Sazetak)
	}
	for _, tajna := range []string{"lozinka-letve", "lozinka-cvora", "password=", srv.URL} {
		if strings.Contains(pSve.Greska(), tajna) || strings.Contains(pSve.Stanje().Sazetak, tajna) {
			t.Errorf("poruka sadrži osjetljiv podatak %q", tajna)
		}
	}

	// 4. Sve veličine uspiju, ali stvarno nema vrijednosti -> čista poruka bez greške
	padVodostaja, padProtoka, bezPodataka = false, false, true
	pPrazno := posaoSaStranice(t, o.h.poslovi, preuzmi(osnova), o.pero)
	if pPrazno.Greska() != "" || pPrazno.Stanje().Sazetak != "Na HydroViewu za primjerovo ima 0 vrijednosti u razdoblju; ništa nije zapisano." {
		t.Errorf("prazno bez kvara: greska=%q sazetak=%q", pPrazno.Greska(), pPrazno.Stanje().Sazetak)
	}
}
