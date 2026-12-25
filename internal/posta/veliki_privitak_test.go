package posta

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

// Privitak do 50 MB stigne cijeli, i kad ga poslužitelj prelomi u retke, a za
// veći piše da je prevelik
func TestVelikiPrivitak(t *testing.T) {
	var sadrzaj string
	p, r := zadaniEWS(t, func(string) (int, string) {
		return 200, omot(`<m:GetAttachmentResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:GetAttachmentResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Attachments>` +
			`<t:FileAttachment><t:Name>sken.pdf</t:Name><t:Content>` + sadrzaj + `</t:Content></t:FileAttachment></m:Attachments></m:GetAttachmentResponseMessage></m:ResponseMessages></m:GetAttachmentResponse>`)
	})
	preuzmi := func(bajtova int, prelomi bool) ([]byte, error) {
		sadrzaj = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'x'}, bajtova))
		if prelomi {
			var b strings.Builder
			for s := sadrzaj; s != ""; {
				n := min(76, len(s))
				b.WriteString(s[:n] + "\r\n")
				s = s[n:]
			}
			sadrzaj = b.String()
		}
		_, podaci, err := PreuzmiPrivitak(context.Background(), p, r, "a1")
		return podaci, err
	}
	for _, c := range []struct {
		bajtova int
		prelomi bool
	}{{5 << 20, false}, {najvecaDatoteka << 20, false}, {najvecaDatoteka << 20, true}} {
		if b, err := preuzmi(c.bajtova, c.prelomi); err != nil || len(b) != c.bajtova {
			t.Errorf("%d bajtova, prijelomi %v: stiglo %d, %v", c.bajtova, c.prelomi, len(b), err)
		}
	}
	for _, n := range []int{najvecaDatoteka<<20 + 1, 60 << 20} {
		if _, err := preuzmi(n, false); err == nil || !strings.Contains(err.Error(), "prevelik") || !strings.Contains(err.Error(), "50 MB") {
			t.Errorf("%d bajtova: %v", n, err)
		}
	}
}

// Odgovor koji nije stigao do kraja i onaj preko granice su greška
func TestProcitajOdgovor(t *testing.T) {
	if b, err := procitajOdgovor(strings.NewReader("cijelo"), 6); err != nil || string(b) != "cijelo" {
		t.Errorf("točno do granice: %q %v", b, err)
	}
	if _, err := procitajOdgovor(strings.NewReader("previše"), 3); !errors.Is(err, errPrevelikOdgovor) {
		t.Errorf("preko granice: %v", err)
	}
	prekid := io.MultiReader(strings.NewReader("pola"), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := procitajOdgovor(prekid, 100); err == nil || !strings.Contains(err.Error(), "nije stigao do kraja") {
		t.Errorf("prekid: %v", err)
	}
}

// Kad poslužitelj ne primi preveliko pismo, poruka to i kaže
func TestPrevelikoPismo(t *testing.T) {
	p, r := zadaniEWS(t, func(string) (int, string) { return 413, "" })
	if _, err := ProcitajPismo(context.Background(), p, r, "a1"); err == nil || !strings.Contains(err.Error(), "ne prima tako veliko pismo") {
		t.Errorf("413: %v", err)
	}
}

// Veliki privitci (iznad 10 MB) i oni nepoznate veličine preuzimaju se jedan po
// jedan u cijelom programu, dok mali (do 10 MB) prolaze istodobno bez čekanja.
// Prekid konteksta (odustajanje) i pad preuzimanja oslobađaju mjesto.
func TestRedVelikihPrivitaka(t *testing.T) {
	const (
		idVeliki1   = "veliki-1"
		idVeliki2   = "veliki-2"
		idNepoznat  = "nepoznat-1"
		idMali1     = "mali-1"
		idMali2     = "mali-2"
		idPad       = "pad-1"
		idLaznoMali = "lazno-1"
	)
	velikiSadrzaj := base64.StdEncoding.EncodeToString([]byte("veliki"))
	maliSadrzaj := base64.StdEncoding.EncodeToString([]byte("mali"))
	laznoMaliSadrzaj := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'z'}, 11<<20))

	krenuoVeliki1 := make(chan struct{}, 1)
	pustiVeliki1 := make(chan struct{})
	var once1, onceMale sync.Once
	oslobodiVeliki1 := func() { once1.Do(func() { close(pustiVeliki1) }) }
	defer oslobodiVeliki1()
	krenuoVeliki2 := make(chan struct{}, 1)
	krenuoNepoznat := make(chan struct{}, 1)
	krenuoMali1 := make(chan struct{}, 1)
	krenuoMali2 := make(chan struct{}, 1)
	pustiMale := make(chan struct{})
	oslobodiMale := func() { onceMale.Do(func() { close(pustiMale) }) }
	defer oslobodiMale()
	javi := func(ch chan struct{}) {
		select {
		case ch <- struct{}{}:
		default:
		}
	}

	var aktivnihVelikih atomic.Int32
	var maxVelikih atomic.Int32
	var uMalima atomic.Int32
	var maxMalih atomic.Int32
	zabiljeziMax := func(trenutno, najvece *atomic.Int32) func() {
		n := trenutno.Add(1)
		for {
			cur := najvece.Load()
			if n <= cur || najvece.CompareAndSwap(cur, n) {
				break
			}
		}
		return func() { trenutno.Add(-1) }
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		body := string(raw)
		if strings.Contains(body, "GetItem") {
			w.WriteHeader(200)
			_, _ = io.WriteString(w, omot(`<m:GetItemResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:GetItemResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Items><t:Message>`+
				`<t:ItemId Id="p1" ChangeKey="ck1"/><t:Subject>Test</t:Subject><t:Attachments>`+
				`<t:FileAttachment><t:AttachmentId Id="`+idVeliki1+`"/><t:Name>v1.bin</t:Name><t:Size>15728640</t:Size></t:FileAttachment>`+
				`<t:FileAttachment><t:AttachmentId Id="`+idVeliki2+`"/><t:Name>v2.bin</t:Name><t:Size>12582912</t:Size></t:FileAttachment>`+
				`<t:FileAttachment><t:AttachmentId Id="`+idMali1+`"/><t:Name>m1.bin</t:Name><t:Size>1024</t:Size></t:FileAttachment>`+
				`<t:FileAttachment><t:AttachmentId Id="`+idMali2+`"/><t:Name>m2.bin</t:Name><t:Size>10485760</t:Size></t:FileAttachment>`+
				`<t:FileAttachment><t:AttachmentId Id="`+idPad+`"/><t:Name>pad.bin</t:Name><t:Size>20971520</t:Size></t:FileAttachment>`+
				`<t:FileAttachment><t:AttachmentId Id="`+idLaznoMali+`"/><t:Name>lm.bin</t:Name><t:Size>100</t:Size></t:FileAttachment>`+
				`</t:Attachments></t:Message></m:Items></m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse>`))
			return
		}
		odgovor := func(ime, sadrzaj string) {
			w.WriteHeader(200)
			_, _ = io.WriteString(w, omot(`<m:GetAttachmentResponse xmlns:m="m" xmlns:t="t"><m:ResponseMessages><m:GetAttachmentResponseMessage ResponseClass="Success"><m:ResponseCode>NoError</m:ResponseCode><m:Attachments>`+
				`<t:FileAttachment><t:Name>`+ime+`</t:Name><t:Content>`+sadrzaj+`</t:Content></t:FileAttachment></m:Attachments></m:GetAttachmentResponseMessage></m:ResponseMessages></m:GetAttachmentResponse>`))
		}
		switch {
		case strings.Contains(body, idVeliki1):
			defer zabiljeziMax(&aktivnihVelikih, &maxVelikih)()
			javi(krenuoVeliki1)
			select {
			case <-pustiVeliki1:
			case <-req.Context().Done():
				return
			}
			odgovor("v1.bin", velikiSadrzaj)
		case strings.Contains(body, idVeliki2):
			defer zabiljeziMax(&aktivnihVelikih, &maxVelikih)()
			javi(krenuoVeliki2)
			odgovor("v2.bin", velikiSadrzaj)
		case strings.Contains(body, idNepoznat):
			defer zabiljeziMax(&aktivnihVelikih, &maxVelikih)()
			javi(krenuoNepoznat)
			odgovor("n1.bin", velikiSadrzaj)
		case strings.Contains(body, idMali1):
			defer zabiljeziMax(&uMalima, &maxMalih)()
			javi(krenuoMali1)
			<-pustiMale
			odgovor("m1.bin", maliSadrzaj)
		case strings.Contains(body, idMali2):
			defer zabiljeziMax(&uMalima, &maxMalih)()
			javi(krenuoMali2)
			<-pustiMale
			odgovor("m2.bin", maliSadrzaj)
		case strings.Contains(body, idPad):
			defer zabiljeziMax(&aktivnihVelikih, &maxVelikih)()
			w.WriteHeader(500)
		case strings.Contains(body, idLaznoMali):
			odgovor("lm.bin", laznoMaliSadrzaj)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	p := Postavke{Nacin: NacinEWS, Posluzitelj: srv.URL, DopustiBasic: true, TLS: srv.Client().Transport.(*http.Transport).TLSClientConfig}
	r1 := Racun{Korisnik: "osoba1", Lozinka: "loz1"}
	r2 := Racun{Korisnik: "osoba2", Lozinka: "loz2"}
	r3 := Racun{Korisnik: "osoba3", Lozinka: "loz3"}
	r4 := Racun{Korisnik: "osoba4", Lozinka: "loz4"}
	r5 := Racun{Korisnik: "osoba5", Lozinka: "loz5"}

	if _, err := ProcitajPismo(context.Background(), p, r1, "p1"); err != nil {
		t.Fatalf("ProcitajPismo: %v", err)
	}

	// 1. Prvi veliki privitak zauzme jedino mjesto
	var wg sync.WaitGroup
	var errV1, errV2, errNep error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, errV1 = PreuzmiPrivitak(context.Background(), p, r1, idVeliki1)
	}()
	<-krenuoVeliki1

	// 2. Drugi veliki privitak i privitak nepoznate veličine drugih osoba čekaju, dok dva mala prolaze istodobno
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _, errV2 = PreuzmiPrivitak(context.Background(), p, r2, idVeliki2)
	}()
	go func() {
		defer wg.Done()
		_, _, errNep = PreuzmiPrivitak(context.Background(), p, r3, idNepoznat)
	}()

	var wgMali sync.WaitGroup
	var errM1, errM2 error
	wgMali.Add(2)
	go func() {
		defer wgMali.Done()
		_, _, errM1 = PreuzmiPrivitak(context.Background(), p, r4, idMali1)
	}()
	go func() {
		defer wgMali.Done()
		_, _, errM2 = PreuzmiPrivitak(context.Background(), p, r5, idMali2)
	}()
	<-krenuoMali1
	<-krenuoMali2
	oslobodiMale()
	wgMali.Wait()
	if errM1 != nil || errM2 != nil || maxMalih.Load() != 2 {
		t.Fatalf("mali privitci: err1=%v err2=%v maxMalih=%d", errM1, errM2, maxMalih.Load())
	}

	// 3. Odustajanje prije i za vrijeme čekanja u redu odmah vraća grešku konteksta
	ctxOdustani, odustani := context.WithCancel(context.Background())
	odustani()
	if _, _, err := PreuzmiPrivitak(ctxOdustani, p, r2, idVeliki2); !errors.Is(err, context.Canceled) {
		t.Errorf("odustajanje prije reda: %v, želim context.Canceled", err)
	}
	ctxCeka, prekiniCekanje := context.WithCancel(context.Background())
	cekacErr := make(chan error, 1)
	go func() {
		_, _, err := PreuzmiPrivitak(ctxCeka, p, r2, idVeliki2)
		cekacErr <- err
	}()
	prekiniCekanje()
	if err := <-cekacErr; !errors.Is(err, context.Canceled) {
		t.Errorf("odustajanje za vrijeme čekanja: %v, želim context.Canceled", err)
	}

	// 4. Dok prvi veliki još traje, ni drugi veliki ni nepoznati nisu smjeli krenuti
	select {
	case <-krenuoVeliki2:
		t.Fatal("drugi veliki privitak krenuo je dok prvi još traje")
	case <-krenuoNepoznat:
		t.Fatal("privitak nepoznate veličine krenuo je dok prvi veliki još traje")
	default:
	}

	// 5. Puštanjem prvog velikog prolaze i drugi veliki i nepoznati, jedan po jedan
	oslobodiVeliki1()
	<-krenuoVeliki2
	<-krenuoNepoznat
	wg.Wait()
	if errV1 != nil || errV2 != nil || errNep != nil {
		t.Fatalf("veliki privitci: v1=%v v2=%v nep=%v", errV1, errV2, errNep)
	}
	if maxVelikih.Load() != 1 {
		t.Errorf("istodobnih velikih privitaka bilo je %d, smije biti najviše 1", maxVelikih.Load())
	}

	// 6. Prekid prvog velikog (zatvorena stranica) oslobađa mjesto čekaocu
	pustiVeliki1 = make(chan struct{})
	ctxPrvi, prekiniPrvi := context.WithCancel(context.Background())
	var wgPrekid sync.WaitGroup
	wgPrekid.Add(1)
	var errPrvi error
	go func() {
		defer wgPrekid.Done()
		_, _, errPrvi = PreuzmiPrivitak(ctxPrvi, p, r1, idVeliki1)
	}()
	<-krenuoVeliki1
	gotovCekac := make(chan error, 1)
	go func() {
		_, _, err := PreuzmiPrivitak(context.Background(), p, r2, idVeliki2)
		gotovCekac <- err
	}()
	prekiniPrvi()
	wgPrekid.Wait()
	if errPrvi == nil {
		t.Error("prekinuto preuzimanje moralo je vratiti grešku")
	}
	if err := <-gotovCekac; err != nil {
		t.Errorf("čekaocu nakon prekida prvog: %v", err)
	}

	// 7. Pad preuzimanja oslobađa mjesto za sljedeći veliki privitak
	if _, _, err := PreuzmiPrivitak(context.Background(), p, r1, idPad); err == nil {
		t.Fatal("neuspjelo preuzimanje moralo je vratiti grešku")
	}
	if _, _, err := PreuzmiPrivitak(context.Background(), p, r2, idNepoznat); err != nil {
		t.Errorf("poslije pada mjesto nije oslobođeno: %v", err)
	}

	// 8. Privitak najavljen kao mali, a stvarno veći od 10 MB, ipak se preuzme kroz red velikih
	if _, b, err := PreuzmiPrivitak(context.Background(), p, r4, idLaznoMali); err != nil || len(b) != 11<<20 {
		t.Errorf("lažno mali privitak: len=%d err=%v", len(b), err)
	}
}

// Spremnik veličina privitaka ograničen je na maxZapamcenihVelicina i
// preskače privitke bez oznake ili veličine.
func TestSpremnikVelicinaPrivitaka(t *testing.T) {
	s := &spremnikVelicina{poID: map[string]int{}}
	s.zapamti([]PrivitakPisma{{ID: "", Velicina: 10}, {ID: "nula", Velicina: 0}, {ID: "prvi", Velicina: 500}})
	if s.velicina("nula") != 0 || s.velicina("prvi") != 500 {
		t.Fatalf("početno: nula=%d prvi=%d", s.velicina("nula"), s.velicina("prvi"))
	}
	for i := 0; i < maxZapamcenihVelicina+5; i++ {
		s.zapamti([]PrivitakPisma{{ID: fmt.Sprintf("id-%d", i), Velicina: i + 1}})
	}
	if s.velicina("prvi") != 0 || len(s.poID) != maxZapamcenihVelicina {
		t.Errorf("izbacivanje najstarijih: prvi=%d len=%d", s.velicina("prvi"), len(s.poID))
	}
}

// zauzmiMjestoPrivitka vraća grešku konteksta kad je kontekst već prekinut ili
// istekne dok čeka zauzeto mjesto, a puštanjem mjesta dopušta sljedećem.
func TestZauzmiMjestoPrivitka(t *testing.T) {
	otpusti, err := zauzmiMjestoPrivitka(context.Background())
	if err != nil || otpusti == nil {
		t.Fatalf("prvo zauzimanje: %v", err)
	}
	defer func() {
		if otpusti != nil {
			otpusti()
		}
	}()

	ctxPrekinut, prekini := context.WithCancel(context.Background())
	prekini()
	if _, err := zauzmiMjestoPrivitka(ctxPrekinut); !errors.Is(err, context.Canceled) {
		t.Errorf("već prekinut kontekst: %v, želim context.Canceled", err)
	}

	ctxRok, gotovo := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer gotovo()
	if _, err := zauzmiMjestoPrivitka(ctxRok); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("istek dok čeka zauzeto mjesto: %v, želim context.DeadlineExceeded", err)
	}

	otpusti()
	otpusti = nil
	drugo, err := zauzmiMjestoPrivitka(context.Background())
	if err != nil || drugo == nil {
		t.Fatalf("nakon oslobađanja: %v", err)
	}
	drugo()
}
