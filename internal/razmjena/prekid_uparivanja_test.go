package razmjena

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"syscall"
	"testing"
	"time"
)

// spojiTLS spaja se na poslužitelj koji upravo otvara port, bez sleep-a, do roka.
func spojiTLS(t *testing.T, ctx context.Context, adresa string, cfg *tls.Config, gotovo <-chan ishodCekanja) (*tls.Conn, bool) {
	t.Helper()
	tiker := time.NewTicker(10 * time.Millisecond)
	defer tiker.Stop()
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 2 * time.Second}, Config: cfg}
	for {
		c, err := d.DialContext(ctx, "tcp", adresa)
		if err == nil {
			return c.(*tls.Conn), true
		}
		select {
		case r := <-gotovo:
			if errors.Is(r.err, syscall.EADDRINUSE) {
				return nil, false
			}
			t.Fatalf("Listen je stao prije spajanja: %v", r.err)
		case <-ctx.Done():
			t.Fatalf("port %s nije primio TLS vezu: %v", adresa, err)
		case <-tiker.C:
		}
	}
}

// Prekid čekanja uparivanja (Listen) dok je druga strana već spojena i
// dogovor koda nije završen mora odmah zatvoriti započetu vezu, vratiti
// context.Canceled i osloboditi port za novo čekanje bez čekanja roka od 30 s.
func TestPrekidCekanjaZatvaraZapocetuVezu(t *testing.T) {
	a, b := newKey(t), newKey(t)
	idA := Identity{Protocol: "testproto", DeviceID: "ured-proba"}
	idB := Identity{Protocol: "testproto", DeviceID: "laptop-proba"}
	cfgB, err := tlsConfig(b, idB.Protocol)
	if err != nil {
		t.Fatal(err)
	}

	rok, krajRoka := context.WithTimeout(context.Background(), 20*time.Second)
	defer krajRoka()

	var (
		port   int
		adresa string
		ch     chan ishodCekanja
		otkazi context.CancelFunc
		veza   *tls.Conn
	)
	for range 5 {
		port = slobodanPort(t)
		adresa = fmt.Sprintf("127.0.0.1:%d", port)
		ctx, cancel := context.WithCancel(rok)
		ch = make(chan ishodCekanja, 1)
		go func() {
			res, err := Listen(ctx, a, idA, port)
			ch <- ishodCekanja{res, err}
		}()
		c, ok := spojiTLS(t, rok, adresa, cfgB, ch)
		if !ok {
			cancel()
			continue
		}
		otkazi = cancel
		veza = c
		break
	}
	if veza == nil {
		t.Fatal("pet slobodnih portova zaredom bilo je zauzeto")
	}
	defer veza.Close()

	// Pročitaj Hello slušalice: tada slušalica sigurno čeka naš Hello / dogovor koda.
	var hello Hello
	if err := json.NewDecoder(veza).Decode(&hello); err != nil {
		t.Fatalf("čitanje Hello slušalice: %v", err)
	}

	// Prekini čekanje: i Listen i započeta veza moraju stati odmah.
	otkazi()

	select {
	case r := <-ch:
		if !errors.Is(r.err, context.Canceled) || r.res != nil {
			t.Fatalf("nakon prekida čekanja: res=%v err=%v, očekivano context.Canceled", r.res, r.err)
		}
	case <-rok.Done():
		t.Fatal("Listen nije stao nakon prekida čekanja (zadržao je započetu vezu)")
	}

	// Započeta veza mora biti odmah zatvorena s druge strane.
	zatvorena := make(chan error, 1)
	go func() {
		buf := make([]byte, 1)
		_, err := veza.Read(buf)
		zatvorena <- err
	}()
	select {
	case err := <-zatvorena:
		if err == nil {
			t.Fatal("očekivano zatvaranje veze nakon prekida čekanja")
		}
	case <-rok.Done():
		t.Fatal("započeta veza nije zatvorena nakon prekida čekanja")
	}

	// Novo čekanje na istom portu kreće odmah i uspješno upari drugi uređaj.
	ch2 := make(chan ishodCekanja, 1)
	go func() {
		res, err := Listen(rok, a, idA, port)
		ch2 <- ishodCekanja{res, err}
	}()

	tiker := time.NewTicker(10 * time.Millisecond)
	defer tiker.Stop()
	var pozvao *PairResult
	for {
		pozvao, err = Dial(rok, b, idB, adresa)
		if err == nil {
			break
		}
		select {
		case r := <-ch2:
			t.Fatalf("novo čekanje na istom portu nije uspjelo: %v", r.err)
		case <-rok.Done():
			t.Fatalf("nazivanje novog čekanja nije uspjelo: %v", err)
		case <-tiker.C:
		}
	}

	var slusao ishodCekanja
	select {
	case slusao = <-ch2:
	case <-rok.Done():
		t.Fatal("novo čekanje nije dovršilo dogovor koda")
	}
	if slusao.err != nil {
		t.Fatalf("novo čekanje: %v", slusao.err)
	}
	if pozvao.SAS != slusao.res.SAS {
		t.Fatalf("kodovi se ne slažu: %s != %s", pozvao.SAS, slusao.res.SAS)
	}

	gotovoB := make(chan error, 1)
	go func() {
		ok, _, err := pozvao.Finish(true, nil)
		if err == nil && !ok {
			err = errors.New("druga strana nije potvrdila")
		}
		gotovoB <- err
	}()
	ok, _, err := slusao.res.Finish(true, nil)
	if err != nil || !ok {
		t.Fatalf("potvrda na slušalici: ok=%v err=%v", ok, err)
	}
	select {
	case err := <-gotovoB:
		if err != nil {
			t.Fatalf("potvrda na pozivatelju: %v", err)
		}
	case <-rok.Done():
		t.Fatal("potvrda na pozivatelju nije završila")
	}
}

// Prekid konteksta usred nazivanja (Dial) odmah zatvara vezu i vraća
// context.Canceled umjesto čekanja 30 s.
func TestPrekidNazivanjaZatvaraVezu(t *testing.T) {
	a, b := newKey(t), newKey(t)
	cfgA, err := tlsConfig(a, "testproto")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfgA)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	rukovalo := make(chan struct{})
	zatvoriPosluzitelj := make(chan struct{})
	defer close(zatvoriPosluzitelj)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		if c.(*tls.Conn).Handshake() != nil {
			return
		}
		close(rukovalo)
		<-zatvoriPosluzitelj
	}()

	rok, krajRoka := context.WithTimeout(context.Background(), 20*time.Second)
	defer krajRoka()
	dialCtx, otkaziDial := context.WithCancel(rok)
	ishod := make(chan error, 1)
	go func() {
		res, err := Dial(dialCtx, b, Identity{Protocol: "testproto", DeviceID: "laptop-proba"}, ln.Addr().String())
		if res != nil {
			_, _, _ = res.Finish(false, nil) // čišćenje ako je Dial neočekivano uspio
		}
		ishod <- err
	}()

	select {
	case <-rukovalo:
	case <-rok.Done():
		t.Fatal("TLS rukovanje na poslužitelju nije završilo")
	}
	otkaziDial()

	select {
	case err := <-ishod:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("očekivano context.Canceled, dobiveno %v", err)
		}
	case <-rok.Done():
		t.Fatal("Dial nije stao nakon prekida konteksta")
	}
}

// signalnaSlusalica javlja kad je prihvatila vezu, bez sleep-a.
type signalnaSlusalica struct {
	net.Listener
	primljeno chan struct{}
}

func (s *signalnaSlusalica) Accept() (net.Conn, error) {
	c, err := s.Listener.Accept()
	if err == nil {
		select {
		case s.primljeno <- struct{}{}:
		default:
		}
	}
	return c, err
}

// Prekid konteksta usred TLS rukovanja (klijent spojio TCP i šuti), prekid
// dok slušalica čeka prvu vezu i zatvorena slušalica bez prekida konteksta.
func TestSlusajNaPrekidUsredRukovanjaIGreskaSlusalice(t *testing.T) {
	a := newKey(t)
	idA := Identity{Protocol: "testproto", DeviceID: "ured-proba"}
	cfgA, err := tlsConfig(a, idA.Protocol)
	if err != nil {
		t.Fatal(err)
	}
	rok, krajRoka := context.WithTimeout(context.Background(), 20*time.Second)
	defer krajRoka()

	t.Run("zatvorena slušalica vraća grešku", func(t *testing.T) {
		ln, err := tls.Listen("tcp", "127.0.0.1:0", cfgA)
		if err != nil {
			t.Fatal(err)
		}
		ln.Close()
		if res, err := slusajNa(rok, ln, a, idA); err == nil || errors.Is(err, context.Canceled) || res != nil {
			t.Fatalf("zatvorena slušalica: res=%v err=%v", res, err)
		}
	})

	t.Run("prekid dok čeka u Accept", func(t *testing.T) {
		ln, err := tls.Listen("tcp", "127.0.0.1:0", cfgA)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		ctx, otkazi := context.WithCancel(rok)
		gotovo := make(chan ishodCekanja, 1)
		go func() {
			res, err := slusajNa(ctx, ln, a, idA)
			gotovo <- ishodCekanja{res, err}
		}()
		otkazi()
		select {
		case r := <-gotovo:
			if !errors.Is(r.err, context.Canceled) || r.res != nil {
				t.Fatalf("prekid u Accept: res=%v err=%v", r.res, r.err)
			}
		case <-rok.Done():
			t.Fatal("slusajNa nije stao na prekid u Accept")
		}
	})

	t.Run("prekid usred TLS rukovanja", func(t *testing.T) {
		ln, err := tls.Listen("tcp", "127.0.0.1:0", cfgA)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		sig := &signalnaSlusalica{Listener: ln, primljeno: make(chan struct{}, 1)}
		ctx, otkazi := context.WithCancel(rok)
		gotovo := make(chan ishodCekanja, 1)
		go func() {
			res, err := slusajNa(ctx, sig, a, idA)
			gotovo <- ishodCekanja{res, err}
		}()
		tcpConn, err := net.DialTimeout("tcp", ln.Addr().String(), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer tcpConn.Close()
		select {
		case <-sig.primljeno:
		case <-rok.Done():
			t.Fatal("slušalica nije prihvatila TCP vezu")
		}
		otkazi()
		select {
		case r := <-gotovo:
			if !errors.Is(r.err, context.Canceled) || r.res != nil {
				t.Fatalf("prekid usred TLS rukovanja: res=%v err=%v", r.res, r.err)
			}
		case <-rok.Done():
			t.Fatal("slusajNa nije odmah stao usred TLS rukovanja")
		}
	})
}
