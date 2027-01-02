package novilanac

import (
	"bytes"
	"context"
	"database/sql"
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
	p := NovaProba(context.Background(), Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), put, praznePrognoze(t))
	for range 2 { // drugi put kao „Generiraj”: izdanje istog sata zamijeni prvo
		p.Pokreni(satProbe+6, probnaKisa()) // jutarnje, jer se ostala stara izdanja odmah brišu
		docekaj(t, p)
	}
	db, err := OtvoriBazu(context.Background(), put)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provjeriRed(t, db, "288006 98 0", `SELECT i.izdano, count(*), (SELECT count(*) FROM preskocena) FROM izdanja i JOIN vrijednosti v USING (izdano)`)
	z := dnevnik.String()
	if n := strings.Count(z, "izdanje za 9. 11. u 07:00 spremljeno, letava 2, nepotpunih 0"); n != 2 {
		t.Errorf("u dnevniku piše %q", z)
	}
	if n := strings.Count(z, "učitani su parametri lanac-"); n != 1 {
		t.Errorf("učitavanje parametara javljeno je %d puta: %q", n, z)
	}
}

func TestProbaBezParametaraNeOstavljaTrag(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)
	put := filepath.Join(t.TempDir(), ImeBaze)
	prije, _ := potrosnja.Posao(potrosnja.NoviLanac)
	p := NovaProba(context.Background(), Novi(filepath.Join(t.TempDir(), "nema"), mirnaRijeka(), probnaArhiva(t)), put, praznePrognoze(t))
	p.Pokreni(satProbe, probnaKisa())
	docekaj(t, p)
	(*Proba)(nil).Pokreni(satProbe, nil)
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

// Parametri maknuti tik poslije pokretanja: izdanja nema, a zapisano je zašto.
func TestParametriMaknutiUzRacun(t *testing.T) {
	p := probaUz(t, Novi(t.TempDir(), mirnaRijeka(), probnaArhiva(t)))
	if err := p.izdaj(context.Background(), satProbe, probnaKisa()); !errors.Is(err, errBezParametara) {
		t.Error(err)
	}
	provjeriPreskoceno(t, p, "288000 datoteka parametara više nema")
}

func probaUz(t *testing.T, r racunalo) *Proba {
	t.Helper()
	return &Proba{program: context.Background(), racun: r, baza: filepath.Join(t.TempDir(), ImeBaze), rok: time.Minute, prognoze: praznePrognoze(t), citac: mirnaRijeka()}
}

// provjeriPreskoceno provjeri da izdanja nema i što je uz njega zapisano.
func provjeriPreskoceno(t *testing.T, p *Proba, treba string) {
	t.Helper()
	db, err := OtvoriBazu(context.Background(), p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provjeriRed(t, db, "0", `SELECT count(*) FROM izdanja`)
	provjeriRed(t, db, treba, `SELECT izdano, razlog FROM preskocena ORDER BY izdano DESC LIMIT 1`)
}

func TestGreskaRacunaOstajeUDnevniku(t *testing.T) {
	p := probaUz(t, nil)
	for ime, x := range map[string]struct {
		racun           racunFn
		rok             time.Duration
		poruka, zapisan string
	}{
		"greška": {func(context.Context, int64) (*Izdanje, error) { return nil, errors.New("arhiva je zauzeta") }, time.Minute, "arhiva je zauzeta", "arhiva je zauzeta"},
		"panika": {func(context.Context, int64) (*Izdanje, error) { panic("krivi račun") }, time.Minute, "greška u računu: krivi račun\ngoroutine", "greška u računu: krivi račun"},
		"rok":    {cekajKraj, 20 * time.Millisecond, "račun nije završio na vrijeme: context deadline exceeded", "račun nije završio na vrijeme"},
	} {
		dnevnik := uhvatiDnevnik(t)
		p.racun, p.rok = x.racun, x.rok
		p.Pokreni(satProbe, nil)
		docekaj(t, p)
		if z := dnevnik.String(); !strings.Contains(z, "izdanje za 9. 11. u 01:00: "+x.poruka) {
			t.Errorf("%s: u dnevniku piše %q", ime, z)
		}
		provjeriPreskoceno(t, p, "288000 "+x.zapisan)
	}
}

// cekajKraj je račun koji sam nikad ne završi.
func cekajKraj(ctx context.Context, _ int64) (*Izdanje, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// Gašenje programa prekine račun odmah, a zapis zašto izdanja nema već postoji, pa
// ostane i kad program stane bez ijednog daljnjeg koraka.
func TestGasenjeProgramaPrekineRacun(t *testing.T) {
	uhvatiDnevnik(t)
	program, ugasi := context.WithCancel(context.Background())
	krenuo := make(chan struct{})
	p := probaUz(t, racunFn(func(ctx context.Context, sat int64) (*Izdanje, error) {
		close(krenuo)
		return cekajKraj(ctx, sat)
	}))
	p.program = program
	p.Pokreni(satProbe, nil)
	<-krenuo
	provjeriPreskoceno(t, p, "288000 program je ugašen usred računa")
	ugasi()
	docekaj(t, p)
	provjeriPreskoceno(t, p, "288000 program je ugašen usred računa")
}

// Dok bazu probe drži netko drugi, račun čeka u pozadini, a onaj tko ga je pokrenuo
// ne čeka.
func TestZauzetaBazaProbe(t *testing.T) {
	uhvatiDnevnik(t)
	p := probaUz(t, Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)))
	db, err := OtvoriBazu(context.Background(), p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin() // uzme bazu za pisanje
	if err != nil {
		t.Fatal(err)
	}
	p.Pokreni(satProbe+6, probnaKisa())
	if !p.uRadu.Load() {
		t.Error("račun nije u tijeku")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	docekaj(t, p)
	provjeriRed(t, db, "288006", `SELECT izdano FROM izdanja`)
}

// Kad bazu probe netko drži dulje, izdanje od nje odustane u svom roku.
func TestZauzetaBazaNeProduljiRok(t *testing.T) {
	iz, _ := izracunaj(t, Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), satProbe)
	p := probaUz(t, racunFn(func(context.Context, int64) (*Izdanje, error) { return iz, nil }))
	db, err := OtvoriBazu(context.Background(), p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin() // uzme bazu za pisanje
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for ime, posao := range map[string]func(context.Context) error{
		"cijelo izdanje": func(ctx context.Context) error { return p.izdaj(ctx, satProbe, nil) },
		"zapis": func(ctx context.Context) error {
			return p.uBazi(ctx, func(db *sql.DB) error { return p.spremi(ctx, db, iz) })
		},
	} {
		ctx, otkazi := context.WithTimeout(context.Background(), 100*time.Millisecond)
		pocetak := time.Now()
		err := posao(ctx)
		if d := time.Since(pocetak); err == nil || d > najduljeCekanje/2 {
			t.Errorf("%s: čekalo se %v, greška %v", ime, d, err)
		}
		otkazi()
	}
}

// Bez baze pravih prognoza nema usporedbe, a izdanje se svejedno spremi.
func TestProbaBezBazePravihPrognoza(t *testing.T) {
	uhvatiDnevnik(t)
	p := probaUz(t, Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)))
	p.prognoze = nil
	db, err := OtvoriBazu(context.Background(), p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	jucer := time.Now().AddDate(0, 0, -1).Unix() / 3600
	izvrsi(t, db, `INSERT INTO izdanja VALUES (?, 0, '', '', '', '', 0, '')`, jucer)
	izvrsi(t, db, `INSERT INTO vrijednosti (izdano, letva, doseg, vodostaj_mm, izvor) VALUES (?, 'gornja', 0, 2000, 'vrh')`, jucer)
	if err := p.izdaj(context.Background(), satProbe+6, probnaKisa()); err != nil {
		t.Error(err)
	}
	provjeriRed(t, db, "1 0", `SELECT (SELECT count(*) FROM izdanja WHERE izdano = 288006), (SELECT count(*) FROM usporedeni_dani)`)
}

func TestIstodobnoRadiSamoJedanRacun(t *testing.T) {
	dnevnik := uhvatiDnevnik(t)
	pusti, krenuo, puta := make(chan struct{}), make(chan struct{}), 0
	p := probaUz(t, racunFn(func(context.Context, int64) (*Izdanje, error) {
		puta++
		close(krenuo)
		<-pusti
		return nil, errors.New("arhiva je zauzeta")
	}))
	p.Pokreni(satProbe, nil)
	<-krenuo
	p.Pokreni(satProbe, nil) // „Generiraj” za isti sat: zapis računa u tijeku ostaje
	p.Pokreni(satProbe+1, nil)
	for kraj := time.Now().Add(20 * time.Second); strings.Count(dnevnik.String(), "preskočeno jer prošlo još nije gotovo") < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(kraj) {
			t.Fatalf("u dnevniku piše %q", dnevnik.String())
		}
	}
	provjeriPreskoceno(t, p, "288001 prošli račun još nije bio gotov")
	close(pusti)
	docekaj(t, p)
	db, err := OtvoriBazu(context.Background(), p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	provjeriRed(t, db, "2 arhiva je zauzeta", `SELECT (SELECT count(*) FROM preskocena), razlog FROM preskocena WHERE izdano = 288000`)
	if puta != 1 {
		t.Errorf("računa je bilo %d", puta)
	}
}

func TestProbaJavljaGreskuBaze(t *testing.T) {
	iz, _ := izracunaj(t, Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), satProbe)
	dnevnik := uhvatiDnevnik(t)
	p := probaUz(t, nil)
	prava := p.baza
	p.baza = t.TempDir()
	if err := p.izdaj(context.Background(), satProbe, nil); err == nil {
		t.Error("mapa umjesto baze nije javljena")
	}
	if p.preskoci(satProbe); strings.Count(dnevnik.String(), "izdanje za 9. 11. u 01:00") != 2 {
		t.Errorf("u dnevniku piše %q", dnevnik.String())
	}
	p.baza = prava
	db, err := OtvoriBazu(context.Background(), p.baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	izvrsi(t, db, `INSERT INTO izdanja VALUES (1, 0, '', '', '', '', 0, '');
		CREATE TRIGGER t BEFORE DELETE ON izdanja WHEN old.izdano = 1 BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	if err := p.spremi(context.Background(), db, iz); err == nil || !strings.Contains(err.Error(), "izdanje je spremljeno, a dnevni poslovi nisu gotovi: brisanje starih izdanja") {
		t.Errorf("greška brisanja: %v", err)
	}
	izvrsi(t, db, `DROP TRIGGER t`)
	for range 2 { // drugi put istog dana starih izdanja ne dira
		if err := p.spremi(context.Background(), db, iz); err != nil {
			t.Fatal(err)
		}
	}
	izvrsi(t, db, `CREATE TRIGGER t BEFORE INSERT ON izdanja BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	p.racun = racunFn(func(context.Context, int64) (*Izdanje, error) { return iz, nil })
	if err := p.izdaj(context.Background(), satProbe, nil); err == nil {
		t.Error("greška upisa nije javljena")
	}
	provjeriRed(t, db, "zapis probnog izdanja: constraint failed: zabranjeno (1811)", `SELECT razlog FROM preskocena`)
	izvrsi(t, db, `CREATE TRIGGER p BEFORE INSERT ON preskocena BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	if err := p.izdaj(context.Background(), satProbe, nil); err == nil || !strings.Contains(err.Error(), "zapis preskočenog izdanja") {
		t.Errorf("greška zapisa razloga: %v", err)
	}
}

func TestOpisIzdanja(t *testing.T) {
	iz := &Izdanje{Sat: satProbe, Ishodi: []odziv.Ishod{{Razlog: "nema mjerenja"}, {}}, Napomena: "nema temperature", Trajanje: 1240 * time.Millisecond}
	if o, treba := opisIzdanja(iz), "izdanje za 9. 11. u 01:00 spremljeno, letava 2, nepotpunih 1, trajalo 1.2 s; nema temperature"; o != treba {
		t.Errorf("opis je %q, a treba %q", o, treba)
	}
}
