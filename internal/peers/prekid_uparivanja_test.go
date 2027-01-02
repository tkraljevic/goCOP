package peers

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"testing"
	"time"

	"gocop/internal/razmjena"
)

// probniTLSKlijent slaže jednostavan TLS certifikat s Ed25519 ključem za
// izmišljeni uređaj koji se spoji na port uparivanja i stane prije dogovora.
func probniTLSKlijent(t *testing.T) *tls.Config {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{
		Certificates:       []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
		InsecureSkipVerify: true, //nolint:gosec // testni samo-potpisani certifikat na loopbacku
		NextProtos:         []string{"gocop-pair"},
	}
}

// spojiNaPortUparivanja spaja se TLS-om na čvor koji upravo pokreće slušanje,
// bez sleep-a, do isteka konteksta.
func spojiNaPortUparivanja(t *testing.T, ctx context.Context, adresa string, cfg *tls.Config) *tls.Conn {
	t.Helper()
	tiker := time.NewTicker(10 * time.Millisecond)
	defer tiker.Stop()
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 2 * time.Second}, Config: cfg}
	for {
		c, err := d.DialContext(ctx, "tcp", adresa)
		if err == nil {
			return c.(*tls.Conn)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("čvor na %s nije otvorio port uparivanja: %v", adresa, err)
		case <-tiker.C:
		}
	}
}

// Kad se čekanje prekine dok je druga strana već spojena i dogovor koda još
// traje, StopListening odmah zatvara započetu vezu i oslobađa port, pa novo
// čekanje kreće odmah i uspješno upari sljedeće računalo.
func TestPrekidCekanjaOdmahDopustaNovoCekanje(t *testing.T) {
	a, b := rubniCvor(t, "ured-proba"), rubniCvor(t, "laptop-proba")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	a.ports.Pair = port
	adresa := fmt.Sprintf("127.0.0.1:%d", port)

	if err := a.StartListening(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.StopListening)

	rok, krajRoka := context.WithTimeout(context.Background(), 20*time.Second)
	defer krajRoka()

	// Druga strana se spoji i pročita Hello, a zatim stane prije dogovora koda.
	veza := spojiNaPortUparivanja(t, rok, adresa, probniTLSKlijent(t))
	defer veza.Close()
	var hello razmjena.Hello
	if err := json.NewDecoder(veza).Decode(&hello); err != nil {
		t.Fatalf("čitanje Hello čvora: %v", err)
	}

	// Prekid čekanja mora završiti odmah i zatvoriti započetu vezu.
	prekinuto := make(chan struct{})
	go func() {
		a.StopListening()
		close(prekinuto)
	}()
	select {
	case <-prekinuto:
	case <-rok.Done():
		t.Fatal("StopListening nije završio na vrijeme")
	}

	zatvorena := make(chan error, 1)
	go func() {
		buf := make([]byte, 1)
		_, err := veza.Read(buf)
		zatvorena <- err
	}()
	select {
	case err := <-zatvorena:
		if err == nil {
			t.Fatal("započeta veza ostala je otvorena")
		}
	case <-rok.Done():
		t.Fatal("započeta veza nije odmah zatvorena nakon StopListening")
	}

	// Novo čekanje odmah kreće bez greške i uspješno upari drugo računalo.
	if err := a.StartListening(); err != nil {
		t.Fatalf("novo čekanje odmah nakon prekida: %v", err)
	}

	tiker := time.NewTicker(10 * time.Millisecond)
	defer tiker.Stop()
	for {
		err = b.DialPair(rok, adresa)
		if err == nil {
			break
		}
		if st := a.PairStatus(); st.Error != "" {
			t.Fatalf("novo čekanje javilo je grešku: %s", st.Error)
		}
		select {
		case <-rok.Done():
			t.Fatalf("nazivanje novog čekanja: %v (stanje: %+v)", err, a.PairStatus())
		case <-tiker.C:
		}
	}

	// Čekaj da i slušalica primi poziv (Pending) pa obje strane potvrde.
	for !a.PairStatus().Pending {
		select {
		case <-rok.Done():
			t.Fatalf("slušalica nije dobila poziv: %+v", a.PairStatus())
		case <-tiker.C:
		}
	}

	ishodB := make(chan PairOutcome, 1)
	greskaB := make(chan error, 1)
	go func() {
		out, err := b.ConfirmPair(rok, b.PairStatus().SAS, true, false)
		greskaB <- err
		ishodB <- out
	}()
	outA, err := a.ConfirmPair(rok, a.PairStatus().SAS, true, false)
	if err != nil || !outA.Paired {
		t.Fatalf("potvrda na slušalici: out=%+v err=%v", outA, err)
	}
	select {
	case err := <-greskaB:
		outB := <-ishodB
		if err != nil || !outB.Paired {
			t.Fatalf("potvrda na pozivatelju: out=%+v err=%v", outB, err)
		}
	case <-rok.Done():
		t.Fatal("potvrda na pozivatelju nije završila")
	}
}

// Ako je dogovor koda upravo uspio u trenutku kad se zove StopListening (bez
// novog StartListening), poziv se odbija i nijedna strana ne sprema uparivanje,
// a novo čekanje može odmah početi.
func TestPrekidCekanjaNeOstavljaUparivanjeUpola(t *testing.T) {
	a, b := rubniCvor(t, "ured-proba"), rubniCvor(t, "laptop-proba")
	port, prihvati := slusalicaUparivanja(t, a)
	primio, pusti := make(chan struct{}), make(chan struct{})
	prvi := make(chan struct{}, 1)
	prvi <- struct{}{}
	a.slusaj = func(ctx context.Context) (*razmjena.PairResult, error) {
		select {
		case <-prvi:
			res, err := prihvati(context.Background())
			close(primio)
			<-pusti
			return res, err
		default:
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}

	if err := a.StartListening(); err != nil {
		t.Fatal(err)
	}
	rok, krajRoka := context.WithTimeout(context.Background(), 20*time.Second)
	defer krajRoka()

	if err := b.DialPair(rok, fmt.Sprintf("127.0.0.1:%d", port)); err != nil {
		t.Fatalf("nazivanje: %v", err)
	}
	select {
	case <-primio:
	case <-rok.Done():
		t.Fatal("slušalica nije primila vezu")
	}

	// Prekid čekanja bez novog StartListening: poziv koji tek ulazi u zavrsiCekanje
	// mora biti odbijen, a ne ostavljen u s.pending.
	a.StopListening()
	close(pusti)

	ishodB := make(chan PairOutcome, 1)
	go func() {
		out, err := b.ConfirmPair(rok, b.PairStatus().SAS, true, false)
		if err != nil {
			out = PairOutcome{Ishod: IshodGreska, Greska: err}
		}
		ishodB <- out
	}()

	select {
	case out := <-ishodB:
		if out.Paired || out.Ishod != IshodOdbijeno {
			t.Fatalf("druga strana mora dobiti odbijanje, dobiveno %+v", out)
		}
	case <-rok.Done():
		t.Fatal("druga strana nije dobila odbijanje")
	}

	if st := a.PairStatus(); st.Waiting || st.Pending {
		t.Errorf("nakon prekida čvor ne smije držati poziv: %+v", st)
	}
	if err := a.StartListening(); err != nil {
		t.Fatalf("novo čekanje nakon prekida: %v", err)
	}
	a.StopListening()

	for _, par := range []struct {
		cvor  *Service
		drugi string
	}{{a, b.node.ID}, {b, a.node.ID}} {
		popis, err := par.cvor.ListPeers(rok)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range popis {
			if p.NodeID == par.drugi {
				t.Errorf("čvor %s ima spremljeno uparivanje s %s nakon prekida", par.cvor.node.ID, par.drugi)
			}
		}
	}
}

// Novo čekanje koje čeka oslobađanje porta od prethodnog sluša i svoj prekid
// konteksta pa ne ostaje blokirano ako se prekine prije nego što port bude slobodan.
func TestSlusajPortPrekidDokCekaPrethodno(t *testing.T) {
	s := rubniCvor(t, "ured-proba")
	prethodno := make(chan struct{})
	ctx, otkazi := context.WithCancel(context.Background())
	otkazi()
	res, err := s.slusajPort(ctx, prethodno)
	if res != nil || err != context.Canceled {
		t.Fatalf("očekivano context.Canceled, dobiveno res=%v err=%v", res, err)
	}
}
