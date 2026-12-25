package posta

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

const potvrdaSlanja = `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><m:CreateItemResponse xmlns:m="m"><m:ResponseMessages><m:CreateItemResponseMessage ResponseClass="Success"/></m:ResponseMessages></m:CreateItemResponse></s:Body></s:Envelope>`

// Poslužitelj primi pismo, a veza pukne prije odgovora ili usred njega: ne zna
// se je li otišlo, pa se ne kaže „Pokušaj ponovno”. Ostala pisma idu dalje.
func TestSlanjeBezPotvrdePosluzitelja(t *testing.T) {
	for ime, prekid := range map[string]func(http.ResponseWriter){
		"usred odgovora": func(w http.ResponseWriter) {
			w.Header().Set("Content-Length", "5000")
			_, _ = w.Write([]byte(potvrdaSlanja))
		},
		"prije odgovora": func(http.ResponseWriter) { panic(http.ErrAbortHandler) },
	} {
		for _, puklo := range []int{1, 2} {
			primljeno := 0
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.ReadAll(r.Body); err != nil {
					t.Error(err)
				}
				if primljeno++; primljeno == puklo {
					prekid(w)
					return
				}
				_, _ = w.Write([]byte(potvrdaSlanja))
			}))
			p := Postavke{Nacin: NacinEWS, Posluzitelj: srv.URL + "/EWS/Exchange.asmx", DopustiBasic: true, SvjezaVeza: true, Istek: 10 * time.Second, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}
			m := Poruka{Od: mail.Address{Address: "ana@primjer.hr"}, Za: mail.Address{Address: "ivo@primjer.hr"}, Predmet: "P", Tekst: "t"}
			greske, err := Posalji(context.Background(), p, Racun{Korisnik: "a", Lozinka: "b"}, []Poruka{m, m, m})
			if err != nil || len(greske) != 3 || primljeno != 3 {
				t.Fatalf("%s, pismo %d: primljeno %d, %v %v", ime, puklo, primljeno, greske, err)
			}
			for i, g := range greske {
				if treba := i+1 == puklo; errors.Is(g, ErrNeZnaSeJeLiPoslano) != treba || !treba && g != nil {
					t.Errorf("%s, puklo %d, pismo %d: %v", ime, puklo, i+1, g)
				}
			}
			srv.Close()
			if _, err := Posalji(context.Background(), p, Racun{Korisnik: "a", Lozinka: "b"}, []Poruka{m}); err == nil || errors.Is(err, ErrNeZnaSeJeLiPoslano) {
				t.Errorf("poslužitelj nedostupan: %v", err)
			}
		}
	}
	if strings.Contains(ErrNeZnaSeJeLiPoslano.Error(), "Pokušaj ponovno") {
		t.Error("poruka nagovara na ponovno slanje")
	}
}

// Isto SMTP-om: odbijanje je odgovor poslužitelja, a prekid nije
func TestPotvrdaPrimitka(t *testing.T) {
	odbijeno := &textproto.Error{Code: 552, Msg: "preveliko"}
	if err := potvrdaPrimitka(odbijeno); !errors.Is(err, odbijeno) {
		t.Error(err)
	}
	if err := potvrdaPrimitka(io.EOF); !errors.Is(err, ErrNeZnaSeJeLiPoslano) {
		t.Error(err)
	}
	if err := potvrdaPrimitka(nil); err != nil {
		t.Error(err)
	}
}

// Veza pukne usred prijave, prije nego je pismo predano: nije poslano ništa
func TestPrekidPrijavePrijePisma(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			t.Error(err)
		}
		if r.Header.Get("Authorization") != "" {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Www-Authenticate", "NTLM")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	p := Postavke{Nacin: NacinEWS, Posluzitelj: srv.URL + "/EWS/Exchange.asmx", SvjezaVeza: true, Istek: 10 * time.Second, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}
	m := Poruka{Od: mail.Address{Address: "ana@primjer.hr"}, Za: mail.Address{Address: "ivo@primjer.hr"}, Predmet: "P", Tekst: "t"}
	if greske, err := Posalji(context.Background(), p, Racun{Korisnik: "a", Lozinka: "b"}, []Poruka{m}); err == nil || greske != nil || errors.Is(err, ErrNeZnaSeJeLiPoslano) {
		t.Errorf("prekid prijave: %v %v", greske, err)
	}
}

// Prijava stane prije zahtjeva koji uz nju nosi pismo: nije poslano ništa, pa
// slanje stane na prvom pismu i kaže pravi razlog
func TestPrijavaStalaPrijePisma(t *testing.T) {
	for ime, korak := range map[string]struct {
		prvi, drugi string // što poslužitelj ponudi na prvi i na drugi zahtjev
		gasi        bool   // poslije drugog zahtjeva više ne prima veze
	}{
		"ne nudi NTLM":        {prvi: "Basic"},
		"izazov nečitljiv":    {prvi: "NTLM", drugi: "NTLM AAAA"},
		"ugašen prije trećeg": {prvi: "NTLM", drugi: "NTLM " + probniIzazov, gasi: true},
	} {
		zahtjeva := 0
		var srv *httptest.Server
		srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.ReadAll(r.Body); err != nil {
				t.Error(err)
			}
			zahtjeva++
			ponuda := korak.prvi
			if r.Header.Get("Authorization") != "" {
				ponuda = korak.drugi
				if korak.gasi {
					_ = srv.Listener.Close()
					w.Header().Set("Connection", "close")
				}
			}
			w.Header().Set("Www-Authenticate", ponuda)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		p := Postavke{Nacin: NacinEWS, Posluzitelj: srv.URL + "/EWS/Exchange.asmx", SvjezaVeza: true, Istek: 10 * time.Second, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}
		m := Poruka{Od: mail.Address{Address: "ana@primjer.hr"}, Za: mail.Address{Address: "ivo@primjer.hr"}, Predmet: "P", Tekst: "t"}
		greske, err := Posalji(context.Background(), p, Racun{Korisnik: "a", Lozinka: "b"}, []Poruka{m, m, m})
		if err == nil || greske != nil || errors.Is(err, ErrNeZnaSeJeLiPoslano) || zahtjeva > 2 {
			t.Errorf("%s: %d zahtjeva, %v %v", ime, zahtjeva, greske, err)
		}
		srv.Close()
	}
}

// Poslužitelj odgovori prije nego primi cijelo pismo s velikim privitkom:
// odbijena prijava ostaje odbijena i ne ponavlja se za svako pismo
func TestRaniOdgovorUzVelikoPismo(t *testing.T) {
	zahtjeva := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		zahtjeva++
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	p := Postavke{Nacin: NacinEWS, Posluzitelj: srv.URL + "/EWS/Exchange.asmx", DopustiBasic: true, SvjezaVeza: true, Istek: 10 * time.Second, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}
	m := Poruka{Od: mail.Address{Address: "ana@primjer.hr"}, Za: mail.Address{Address: "ivo@primjer.hr"}, Predmet: "P", Tekst: "t",
		Privitci: []Privitak{{Ime: "akt.pdf", Vrsta: "application/pdf", Podaci: make([]byte, 200<<10)}}}
	if greske, err := Posalji(context.Background(), p, Racun{Korisnik: "a", Lozinka: "b"}, []Poruka{m, m, m}); !errors.Is(err, ErrPrijava) || zahtjeva != 1 {
		t.Errorf("%d zahtjeva, %v %v", zahtjeva, greske, err)
	}
}

func TestBezPotvrde(t *testing.T) {
	posluzitelj := func(status int) error {
		return greskaStatusa(Postavke{Posluzitelj: "p"}, &http.Response{StatusCode: status, Status: "s"})
	}
	for ime, c := range map[string]struct {
		err     error
		predano bool
		zeli    bool
	}{
		"uspjeh":                  {nil, true, false},
		"kriva lozinka":           {ErrPrijava, true, false},
		"prekid poslije predaje":  {errBezOdgovora{io.EOF}, true, true},
		"prekid prije predaje":    {errBezOdgovora{io.EOF}, false, false},
		"prekid u koraku prijave": {errBezOdgovora{errBezTijela{io.EOF}}, true, false},
		"odgovor nije cijel":      {errPrekinutOdgovor, false, true},
		"posrednik 502":           {posluzitelj(502), true, true},
		"posrednik 504":           {posluzitelj(504), true, true},
		"poslužitelj 500":         {posluzitelj(500), true, false},
		"preveliko pismo":         {posluzitelj(413), true, false},
	} {
		if ima := bezPotvrde(c.err, c.predano); ima != c.zeli {
			t.Errorf("%s: %v", ime, ima)
		}
	}
}
