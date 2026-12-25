package kisomjeri

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const tablicaPostajeA = `<table><tr><td>15.03.2026. 06</td><td>1,20</td><td>1,20</td></tr></table>`
const tablicaPostajeB = `<table><tr><td>15.03.2026. 06</td><td>2,30</td><td>2,30</td></tr></table>`

func letvaZaTest(srv *httptest.Server) *Letva {
	return &Letva{Adresa: srv.URL, HTTP: srv.Client(), Racun: func() (string, string, bool) { return "k", "l", true },
		Sada: func() time.Time { return time.Date(2026, 3, 15, 7, 0, 0, 0, Zagreb) }}
}

func posluziteljGreskePostaje(t *testing.T, preveliko string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("čitanje obrasca: %v", err)
			return
		}
		odgovoriNaPostaju(t, w, r.PostForm.Get("postaje"), preveliko)
	}))
}

func odgovoriNaPostaju(t *testing.T, w http.ResponseWriter, sifra, preveliko string) {
	t.Helper()
	switch sifra {
	case "p1":
		w.WriteHeader(http.StatusInternalServerError)
	case "p2":
		_, _ = w.Write([]byte(tablicaPostajeA))
	case "p3":
		pisiPrekinutuStranicu(t, w)
	case "p4":
		_, _ = w.Write([]byte(preveliko))
	case "p5":
		_, _ = w.Write([]byte(tablicaPostajeB))
	case "p6":
		w.WriteHeader(http.StatusNotFound)
	}
}

func pisiPrekinutuStranicu(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	conn, b, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Errorf("preuzimanje veze: %v", err)
		return
	}
	if _, err := fmt.Fprintf(b, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(tablicaPostajeA)+50, tablicaPostajeA); err != nil {
		t.Errorf("pisanje odgovora: %v", err)
	}
	if err := b.Flush(); err != nil {
		t.Errorf("slanje odgovora: %v", err)
	}
	conn.Close()
}

func provjeriPorukuNeprocitanih(t *testing.T, poruka string) {
	t.Helper()
	for _, ht := range []string{
		"letva.voda.hr: nisu pročitane postaje: ",
		"Nepostojeca (stranica javlja 500 Internal Server Error)",
		"Napola (stranica je pročitana samo dijelom)",
		"Ogromna (stranica je veća od 8 MB)",
		"Zabranjena (stranica javlja 404 Not Found)",
	} {
		if !strings.Contains(poruka, ht) {
			t.Errorf("poruka ne sadrži %q: %s", ht, poruka)
		}
	}
	for _, ime := range []string{"Dobra", "Druga"} {
		if strings.Contains(poruka, ime) {
			t.Errorf("poruka imenuje pročitanu postaju %s: %s", ime, poruka)
		}
	}
}

// Greška jedne postaje (status, prekinuta stranica ili prevelika stranica)
// ne zaustavlja čitanje ostalih; na kraju se vrate pročitana mjerenja i
// poruka koja imenuje nepročitane postaje.
func TestLetvaGreskaJednePostajeNeZaustavljaOstale(t *testing.T) {
	srv := posluziteljGreskePostaje(t, strings.Repeat("x", (8<<20)+1))
	defer srv.Close()
	postaje := []Postaja{
		{Code: "k1", Naziv: "Nepostojeca", IzvorSifra: "p1"},
		{Code: "k2", Naziv: "Dobra", IzvorSifra: "p2"},
		{Code: "k3", Naziv: "Napola", IzvorSifra: "p3"},
		{Code: "k4", Naziv: "Ogromna", IzvorSifra: "p4"},
		{Code: "k5", Naziv: "Druga", IzvorSifra: "p5"},
		{Code: "k6", Naziv: "Zabranjena", IzvorSifra: "p6"},
	}
	mjerenja, err := letvaZaTest(srv).Preuzmi(context.Background(), postaje)
	if err == nil {
		t.Fatal("greške postaja nisu javljene")
	}
	provjeriPorukuNeprocitanih(t, err.Error())
	if len(mjerenja) != 2 {
		t.Fatalf("vraćeno %d mjerenja, očekivana 2 (Dobra i Druga): %+v", len(mjerenja), mjerenja)
	}
	if mjerenja[0].Kisomjer != "k2" || mjerenja[0].Oborina != 1.2 || mjerenja[1].Kisomjer != "k5" || mjerenja[1].Oborina != 2.3 {
		t.Errorf("mjerenja %+v", mjerenja)
	}
}

// zahtjevi broji koliko je puta zatražena koja postaja; poslužitelj ih bilježi
// u svojoj dretvi, a test čita u svojoj
type zahtjevi struct {
	mu   sync.Mutex
	broj map[string]int
}

func (z *zahtjevi) zabiljezi(sifra string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.broj == nil {
		z.broj = map[string]int{}
	}
	z.broj[sifra]++
}

func (z *zahtjevi) koliko(sifra string) int {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.broj[sifra]
}

func posluziteljPrijave(t *testing.T, izazovB64 string) (*httptest.Server, *zahtjevi) {
	t.Helper()
	zatrazeno := &zahtjevi{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		odgovoriPrijava(t, w, r, izazovB64, zatrazeno)
	}))
	return srv, zatrazeno
}

func odgovoriPrijava(t *testing.T, w http.ResponseWriter, r *http.Request, izazovB64 string, zatrazeno *zahtjevi) {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Errorf("čitanje obrasca: %v", err)
		return
	}
	sifra := r.PostForm.Get("postaje")
	if sifra != "" {
		zatrazeno.zabiljezi(sifra)
	}
	if sifra == "p1" || sifra == "p3" {
		_, _ = w.Write([]byte(tablicaPostajeA))
		return
	}
	auth := r.Header.Get("Authorization")
	if auth == "" {
		w.Header().Set("WWW-Authenticate", "NTLM")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	z, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "NTLM "))
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if len(z) >= 12 && binary.LittleEndian.Uint32(z[8:]) == 1 {
		w.Header().Set("WWW-Authenticate", "NTLM "+izazovB64)
	}
	w.WriteHeader(http.StatusUnauthorized)
}

// Kad prijava ne prođe, preuzimanje staje odmah kao dosad i ne čita
// postaje koje slijede.
func TestLetvaPrijavaZaustavljaPreuzimanje(t *testing.T) {
	izazov := make([]byte, 48)
	copy(izazov, "NTLMSSP\x00")
	binary.LittleEndian.PutUint32(izazov[8:], 2)
	copy(izazov[24:], []byte{1, 2, 3, 4, 5, 6, 7, 8})
	srv, zatrazeno := posluziteljPrijave(t, base64.StdEncoding.EncodeToString(izazov))
	defer srv.Close()
	postaje := []Postaja{
		{Code: "k1", Naziv: "Prva", IzvorSifra: "p1"},
		{Code: "k2", Naziv: "Prijava", IzvorSifra: "p2"},
		{Code: "k3", Naziv: "Treca", IzvorSifra: "p3"},
	}
	mjerenja, err := letvaZaTest(srv).Preuzmi(context.Background(), postaje)
	if err == nil || err.Error() != "letva.voda.hr: prijava računom ovog računala nije prošla" {
		t.Fatalf("greška prijave %v", err)
	}
	if len(mjerenja) != 1 || mjerenja[0].Kisomjer != "k1" {
		t.Errorf("vraćena mjerenja %+v", mjerenja)
	}
	if n := zatrazeno.koliko("p3"); n != 0 {
		t.Errorf("postaja nakon neuspjele prijave ipak je zatražena %d puta", n)
	}
	// preuzmiPostaju za 401 vraća zaustavnaGreska čiji Error nosi poruku prijave.
	_, zerr := letvaZaTest(srv).preuzmiPostaju(context.Background(), srv.URL,
		time.Date(2026, 3, 15, 7, 0, 0, 0, Zagreb), 2, "k", "l", Postaja{Code: "k2", Naziv: "Prijava", IzvorSifra: "p2"})
	var zg zaustavnaGreska
	if !errors.As(zerr, &zg) || zerr.Error() != "letva.voda.hr: prijava računom ovog računala nije prošla" {
		t.Errorf("zaustavna greška prijave: %T %v", zerr, zerr)
	}
}

func posluziteljBezVeze(t *testing.T) (*httptest.Server, *zahtjevi) {
	t.Helper()
	zatrazeno := &zahtjevi{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		odgovoriBezVeze(t, w, r, zatrazeno)
	}))
	return srv, zatrazeno
}

func odgovoriBezVeze(t *testing.T, w http.ResponseWriter, r *http.Request, zatrazeno *zahtjevi) {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Errorf("čitanje obrasca: %v", err)
		return
	}
	sifra := r.PostForm.Get("postaje")
	zatrazeno.zabiljezi(sifra)
	if sifra == "p2" {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
		return
	}
	_, _ = w.Write([]byte(tablicaPostajeA))
}

// Kad veze nema, preuzimanje staje kao dosad i ne čita postaje koje slijede.
func TestLetvaNemaVezeZaustavljaPreuzimanje(t *testing.T) {
	srv, zatrazeno := posluziteljBezVeze(t)
	defer srv.Close()
	postaje := []Postaja{
		{Code: "k1", Naziv: "Prva", IzvorSifra: "p1"},
		{Code: "k2", Naziv: "Bez veze", IzvorSifra: "p2"},
		{Code: "k3", Naziv: "Treca", IzvorSifra: "p3"},
	}
	mjerenja, err := letvaZaTest(srv).Preuzmi(context.Background(), postaje)
	if err == nil || !strings.HasPrefix(err.Error(), "letva.voda.hr: ") {
		t.Fatalf("greška veze %v", err)
	}
	if strings.Contains(err.Error(), "nisu pročitane postaje") {
		t.Errorf("gubitak veze ne smije biti zbroj grešaka postaja: %s", err)
	}
	if len(mjerenja) != 1 || mjerenja[0].Kisomjer != "k1" {
		t.Errorf("vraćena mjerenja %+v", mjerenja)
	}
	if n := zatrazeno.koliko("p3"); n != 0 {
		t.Errorf("postaja nakon gubitka veze ipak je zatražena %d puta", n)
	}
}
