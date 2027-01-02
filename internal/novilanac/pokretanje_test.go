package novilanac

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gocop/internal/odziv"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
)

// dnevnikProbe hvata što račun piše u dnevnik programa.
type dnevnikProbe struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (d *dnevnikProbe) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.b.Write(p)
}

func (d *dnevnikProbe) String() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.b.String()
}

func uhvatiDnevnik(t *testing.T) *dnevnikProbe {
	t.Helper()
	d := &dnevnikProbe{}
	log.SetOutput(d)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return d
}

func docekaj(t *testing.T, p *Proba) {
	t.Helper()
	for kraj := time.Now().Add(20 * time.Second); p.uRadu.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(kraj) {
			t.Fatal("račun nije završio")
		}
	}
}

type racunFn func(ctx context.Context, sada int64) (*Izdanje, error)

func (f racunFn) Izracunaj(ctx context.Context, sada int64, _ *prognoza.OborinskiIzvor) (*Izdanje, error) {
	return f(ctx, sada)
}

func (racunFn) Ukljucen() bool { return true }

func TestProbaSpremaIzdanje(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)
	put := filepath.Join(t.TempDir(), ImeBaze)
	p := NovaProba(Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), put, praznePrognoze(t))
	ctx, otkazi := context.WithCancel(context.Background())
	p.Pokreni(ctx, satProbe+6, probnaKisa()) // jutarnje, jer se ostala stara izdanja odmah brišu
	otkazi()                                 // krug koji ga je pokrenuo je gotov, a račun ide dalje
	docekaj(t, p)
	db, err := OtvoriBazu(put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provjeriRed(t, db, "288006 98", `SELECT i.izdano, count(*) FROM izdanja i JOIN vrijednosti v USING (izdano)`)
	if z := dnevnik.String(); !strings.Contains(z, "izdanje za 9. 11. u 07:00 spremljeno, letava 2, nepotpunih 0") {
		t.Errorf("u dnevniku piše %q", z)
	}
}

func TestProbaBezParametaraNeOstavljaTrag(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)
	put := filepath.Join(t.TempDir(), ImeBaze)
	prije, _ := potrosnja.Posao(potrosnja.NoviLanac)
	p := NovaProba(Novi(filepath.Join(t.TempDir(), "nema"), mirnaRijeka(), probnaArhiva(t)), put, praznePrognoze(t))
	p.Pokreni(context.Background(), satProbe, probnaKisa())
	docekaj(t, p)
	(*Proba)(nil).Pokreni(context.Background(), satProbe, nil)
	if _, err := os.Stat(put); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("baza je nastala (%v)", err)
	}
	if poslije, _ := potrosnja.Posao(potrosnja.NoviLanac); poslije.Pokretanja != prije.Pokretanja {
		t.Error("posao je upisan među poslove u pozadini")
	}
	if z := dnevnik.String(); z != "" {
		t.Errorf("u dnevniku piše %q", z)
	}
}

// Parametri maknuti tik poslije pokretanja: računa nema, a nema ni greške.
func TestParametriMaknutiUzRacun(t *testing.T) {
	p := &Proba{baza: filepath.Join(t.TempDir(), ImeBaze), racun: Novi(t.TempDir(), mirnaRijeka(), probnaArhiva(t))}
	if err := p.izdaj(context.Background(), satProbe, probnaKisa()); err != nil {
		t.Error(err)
	}
}

func TestGreskaRacunaOstajeUDnevniku(t *testing.T) {
	p := &Proba{baza: filepath.Join(t.TempDir(), ImeBaze), rok: 20 * time.Millisecond}
	for ime, x := range map[string]struct {
		racun  racunFn
		poruka string
	}{
		"greška": {func(context.Context, int64) (*Izdanje, error) { return nil, errors.New("arhiva je zauzeta") }, "arhiva je zauzeta"},
		"panika": {func(context.Context, int64) (*Izdanje, error) { panic("krivi račun") }, "greška u računu: krivi račun"},
		"rok": {func(ctx context.Context, _ int64) (*Izdanje, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}, "context deadline exceeded"},
	} {
		dnevnik := uhvatiDnevnik(t)
		p.racun = x.racun
		p.Pokreni(context.Background(), satProbe, nil)
		docekaj(t, p)
		if z := dnevnik.String(); !strings.Contains(z, "izdanje za 9. 11. u 01:00: "+x.poruka) {
			t.Errorf("%s: u dnevniku piše %q", ime, z)
		}
	}
}

func TestIstodobnoRadiSamoJedanRacun(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)
	pusti, krenuo, puta := make(chan struct{}), make(chan struct{}), 0
	p := &Proba{baza: filepath.Join(t.TempDir(), ImeBaze), rok: time.Minute, racun: racunFn(func(context.Context, int64) (*Izdanje, error) {
		puta++
		close(krenuo)
		<-pusti
		return nil, nil
	})}
	p.Pokreni(context.Background(), satProbe, nil)
	<-krenuo
	p.Pokreni(context.Background(), satProbe+1, nil)
	close(pusti)
	docekaj(t, p)
	if puta != 1 || !strings.Contains(dnevnik.String(), "izdanje za 9. 11. u 02:00 preskočeno") {
		t.Errorf("računa je bilo %d, u dnevniku piše %q", puta, dnevnik.String())
	}
}

func TestProbaJavljaGreskuBaze(t *testing.T) {
	iz, _ := izracunaj(t, Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), satProbe)
	mapa := t.TempDir()
	p := &Proba{baza: mapa, prognoze: praznePrognoze(t), citac: mirnaRijeka()}
	if err := p.spremi(context.Background(), iz); err == nil {
		t.Error("mapa umjesto baze nije javljena")
	}
	p.baza = filepath.Join(mapa, ImeBaze)
	db, err := OtvoriBazu(p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	izvrsi(t, db, `INSERT INTO izdanja VALUES (1, 0, '', '', '', '', 0, '');
		CREATE TRIGGER t BEFORE DELETE ON izdanja WHEN old.izdano = 1 BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	if err := p.spremi(context.Background(), iz); err == nil || !strings.Contains(err.Error(), "izdanje je spremljeno, a dnevni poslovi nisu gotovi: brisanje starih izdanja") {
		t.Errorf("greška brisanja: %v", err)
	}
	izvrsi(t, db, `DROP TRIGGER t`)
	for range 2 { // drugi put istog dana starih izdanja ne dira
		if err := p.spremi(context.Background(), iz); err != nil {
			t.Fatal(err)
		}
	}
	izvrsi(t, db, `CREATE TRIGGER t BEFORE INSERT ON izdanja BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	if err := p.spremi(context.Background(), iz); err == nil {
		t.Error("greška upisa nije javljena")
	}
}

func TestOpisIzdanja(t *testing.T) {
	iz := &Izdanje{Sat: satProbe, Ishodi: []odziv.Ishod{{Razlog: "nema mjerenja"}, {}}, Napomena: "nema temperature", Trajanje: 1240 * time.Millisecond}
	if o, treba := opisIzdanja(iz), "izdanje za 9. 11. u 01:00 spremljeno, letava 2, nepotpunih 1, trajalo 1.2 s; nema temperature"; o != treba {
		t.Errorf("opis je %q, a treba %q", o, treba)
	}
}
