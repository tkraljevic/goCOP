package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// izvoriDogadaja su lažni akti, letve i arhiva za prepoznavanje
type izvoriDogadaja struct {
	akti   []models.Akt
	letve  []models.Station
	nizovi map[string][]models.HidroTocka
	rucni  []string // dani označeni rukom
	greska error    // vraća je izvor iz polja kvar
	kvar   string
	poziva int
}

func (z *izvoriDogadaja) prepoznavanje(pb *sql.DB) *prepoznavanjeDogadaja {
	return &prepoznavanjeDogadaja{
		prognoze: pb,
		akti: func(context.Context) ([]models.Akt, error) {
			z.poziva++
			if z.kvar == "akti" {
				return nil, z.greska
			}
			return z.akti, nil
		},
		letve: func(context.Context) ([]models.Station, error) {
			if z.kvar == "letve" {
				return nil, z.greska
			}
			return z.letve, nil
		},
		rucniDani: func(context.Context) ([]string, error) {
			if z.kvar == "rucni" {
				return nil, z.greska
			}
			return z.rucni, nil
		},
		nizovi: func(_ context.Context, letve []string, svaki func(string, []models.HidroTocka)) error {
			if z.kvar == "nizovi" {
				return z.greska
			}
			for _, l := range letve {
				svaki(l, z.nizovi[l])
			}
			return nil
		},
	}
}

func bazaPrognozaDogadaja(t *testing.T) *sql.DB {
	t.Helper()
	pb, err := prognoza.Otvori(filepath.Join(t.TempDir(), "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pb.Close() })
	return pb
}

func studeni(dan, sat int) time.Time { return time.Date(2026, 11, dan, sat, 0, 0, 0, models.Zagreb) }

func izdanjeNa(t *testing.T, pb *sql.DB, letva string, kad time.Time, cm float64) {
	t.Helper()
	sat := kad.Unix() / 3600
	if err := prognoza.SpremiIzdane(pb, []prognoza.Izdana{{Letva: letva, Velicina: "vodostaj", Izdano: sat, Ciljni: sat + 1,
		Vrijednost: cm, Dolje: cm, Gore: cm, Model: "test"}}); err != nil {
		t.Fatal(err)
	}
}

// nizSkokom: godinu i pol jednak vodostaj, pa skok za metar na dan skok
func nizSkokom(skok time.Time) []models.HidroTocka {
	var niz []models.HidroTocka
	for kad := skok.AddDate(0, -18, 0); !kad.After(skok.AddDate(0, 0, 3)); kad = kad.AddDate(0, 0, 1) {
		cm := 100.0
		if !kad.Before(skok) {
			cm = 200
		}
		niz = append(niz, models.HidroTocka{Kad: kad, Vrijednost: cm})
	}
	return niz
}

// zapisaniDaniDogadaja su zapisani dani kao „dan vrsta”, redom
func zapisaniDaniDogadaja(t *testing.T, pb *sql.DB) []string {
	t.Helper()
	rows, err := pb.Query(`SELECT DISTINCT dan || ' ' || vrsta FROM dani_dogadaja ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func prag(cm int) models.Threshold { return models.Threshold{Cm: &cm} }

// Iz akata, arhive i izdanja zapisuju se dani obrane, akata, izmjerenog i
// prognoziranog praga; ništa prije tjedna prije prvog izdanja
func TestPrepoznajDaneDogadaja(t *testing.T) {
	pb := bazaPrognozaDogadaja(t)
	izdanjeNa(t, pb, "batina", studeni(10, 7), 250)
	izdanjeNa(t, pb, "batina", studeni(15, 7), 320)
	z := &izvoriDogadaja{
		akti: []models.Akt{
			{ID: "staro", Radnja: models.AktUspostava, Stupanj: models.PhasePrep, Status: models.AktOvjeren,
				Vrijedi: studeni(1, 8), Dionice: []models.AktDionica{{Code: "P.1.1"}}},
			{ID: "kraj", Radnja: models.AktPrekid, Stupanj: models.PhasePrep, Status: models.AktOvjeren,
				Vrijedi: studeni(4, 8), Dionice: []models.AktDionica{{Code: "P.1.1"}}},
		},
		letve: []models.Station{{Code: "batina", Prep: prag(300)}, {Code: "bez-praga"},
			{Code: "dalj", SectionCodes: []string{"P.1.1"}}},
		nizovi: map[string][]models.HidroTocka{
			"batina": {{Kad: studeni(1, 6), Vrijednost: 400}, {Kad: studeni(12, 6), Vrijednost: 305}},
			"dalj":   nizSkokom(studeni(13, 7)),
		},
	}
	p := z.prepoznavanje(pb)
	novih, potpuno, err := p.prepoznaj(context.Background(), studeni(20, 12))
	if err != nil {
		t.Fatal(err)
	}
	got := zapisaniDaniDogadaja(t, pb)
	want := []string{
		"2026-11-03 obrana", "2026-11-04 akt", "2026-11-04 obrana",
		"2026-11-12 prag", "2026-11-13 porast", "2026-11-15 prognoza-praga",
	}
	if !slices.Equal(got, want) || novih != len(want) || !potpuno {
		t.Errorf("dani %v (novih %d), treba %v", got, novih, want)
	}
}

// Prepoznaje se jednom dnevno; greška izvora ne pamti dan, pa se ponovi
func TestPrepoznavanjeJednomDnevno(t *testing.T) {
	pb := bazaPrognozaDogadaja(t)
	izdanjeNa(t, pb, "batina", studeni(10, 7), 250)
	z := &izvoriDogadaja{greska: errors.New("baza zauzeta"), kvar: "akti"}
	p := z.prepoznavanje(pb)
	ctx := context.Background()
	p.jednomDnevno(ctx, studeni(20, 9))
	z.kvar = ""
	p.jednomDnevno(ctx, studeni(20, 10))
	p.jednomDnevno(ctx, studeni(20, 23))
	if z.poziva != 2 {
		t.Errorf("isti dan: %d prepoznavanja, treba 2 (greška pa uspjeh)", z.poziva)
	}
	p.jednomDnevno(ctx, studeni(21, 0))
	if z.poziva != 3 {
		t.Errorf("novi dan: %d prepoznavanja, treba 3", z.poziva)
	}
	// dok jedno prepoznavanje traje, drugo ne kreće
	p.mu.Lock()
	p.jednomDnevno(ctx, studeni(22, 0))
	p.mu.Unlock()
	if z.poziva != 3 {
		t.Errorf("usporedno: %d prepoznavanja, treba 3", z.poziva)
	}
}

// arhivaDogadaja je najmanja arhiva sa spojenim nizom; bez spoja čitanje
// niza javlja grešku
func arhivaDogadaja(t *testing.T, sSpojem bool) string {
	t.Helper()
	put := filepath.Join(t.TempDir(), "arhiva.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	q := []string{`CREATE TABLE nizovi (id INTEGER PRIMARY KEY)`}
	if sSpojem {
		q = append(q, `CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL)`,
			fmt.Sprintf(`INSERT INTO spoj VALUES ('batina', 'vodostaj', 'satni', %d, 350)`, studeni(12, 6).Unix()))
	}
	for _, s := range q {
		if _, err := a.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return put
}

// Pravi izvori: ovjereni akti i letve iz registra, izmjereni vodostaj iz
// arhive; bez arhive prepoznavanje nije potpuno
func TestNovoPrepoznavanjeDogadaja(t *testing.T) {
	registar, err := db.OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer registar.Close()
	if err := db.InitSchema(registar); err != nil {
		t.Fatal(err)
	}
	pb := bazaPrognozaDogadaja(t)
	izdanjeNa(t, pb, "batina", studeni(10, 7), 250)
	ctx := context.Background()

	p := novoPrepoznavanjeDogadaja(pb, registar, arhivaDogadaja(t, true))
	if _, _, err := p.prepoznaj(ctx, studeni(20, 12)); err != nil {
		t.Fatal(err)
	}
	akti, err := p.akti(ctx)
	if err != nil || len(akti) != 0 {
		t.Errorf("akti %v, %v", akti, err)
	}
	if err := repository.NewCuvaniDaniRepository(registar, ledger.New(registar, "ured")).Oznaci(ctx,
		&models.CuvaniDan{Dan: "2026-11-10", Razlog: "proba"}); err != nil {
		t.Fatal(err)
	}
	if rucni, err := p.rucniDani(ctx); err != nil || len(rucni) != 1 || rucni[0] != "2026-11-10" {
		t.Errorf("dani označeni rukom %v, %v", rucni, err)
	}
	var niz []models.HidroTocka
	if err := p.nizovi(ctx, []string{"batina"}, func(_ string, n []models.HidroTocka) { niz = n }); err != nil || len(niz) != 1 {
		t.Errorf("niz iz arhive %v, %v", niz, err)
	}
	if err := novoPrepoznavanjeDogadaja(pb, registar, arhivaDogadaja(t, false)).nizovi(ctx, []string{"batina"},
		func(string, []models.HidroTocka) {}); err == nil {
		t.Error("arhiva bez spoja prošla bez greške")
	}
	bez := novoPrepoznavanjeDogadaja(pb, registar, filepath.Join(t.TempDir(), "nema.db"))
	if err := bez.nizovi(ctx, []string{"batina"}, func(string, []models.HidroTocka) { t.Error("bez arhive nema niza") }); !errors.Is(err, errBezArhive) {
		t.Errorf("bez arhive: %v", err)
	}
	if _, potpuno, err := bez.prepoznaj(ctx, studeni(20, 12)); potpuno || err != nil {
		t.Errorf("bez arhive: potpuno %v, %v", potpuno, err)
	}
}

// Greška bilo kojeg izvora zaustavi prepoznavanje bez zapisa; baza bez
// izdanja nema što čuvati
func TestPrepoznavanjeGreske(t *testing.T) {
	ctx := context.Background()
	for _, kvar := range []string{"akti", "letve", "nizovi"} {
		pb := bazaPrognozaDogadaja(t)
		izdanjeNa(t, pb, "batina", studeni(10, 7), 350)
		z := &izvoriDogadaja{greska: errors.New("kvar"), kvar: kvar, letve: []models.Station{{Code: "batina", Prep: prag(300)}}}
		if _, _, err := z.prepoznavanje(pb).prepoznaj(ctx, studeni(20, 12)); err == nil {
			t.Errorf("%s: greška izvora nije javljena", kvar)
		}
	}
	z := &izvoriDogadaja{}
	if n, _, err := z.prepoznavanje(bazaPrognozaDogadaja(t)).prepoznaj(ctx, studeni(20, 12)); n != 0 || err != nil || z.poziva != 0 {
		t.Errorf("bez izdanja: %d, %v, akti čitani %d puta", n, err, z.poziva)
	}
}

// Pozadinsko prepoznavanje čeka odgodu, prepozna i stane kad se ugasi. Sat je
// zadan: s pravim bi test pao noću, kad prepoznavanje čeka termin sažimanja.
func TestPokreniPrepoznavanje(t *testing.T) {
	staro, razmak := odgodaPrepoznavanja, razmakPrepoznavanja
	odgodaPrepoznavanja, razmakPrepoznavanja = time.Millisecond, time.Millisecond
	t.Cleanup(func() { odgodaPrepoznavanja, razmakPrepoznavanja = staro, razmak })

	pb := bazaPrognozaDogadaja(t)
	izdanjeNa(t, pb, "batina", studeni(20, 11), 250)
	p := (&izvoriDogadaja{}).prepoznavanje(pb)
	p.sat = func() time.Time { return studeni(20, 12) }
	ctx, gasi := context.WithCancel(context.Background())
	gotovo := make(chan struct{})
	go func() { pokreniPrepoznavanjeDogadaja(ctx, p); close(gotovo) }()
	rok := time.After(5 * time.Second)
	for {
		var n int
		if err := pb.QueryRow(`SELECT count(*) FROM dani_dogadaja_do`).Scan(&n); err == nil && n > 0 {
			break
		}
		select {
		case <-rok:
			t.Fatal("prepoznavanje nije krenulo")
		case <-time.After(5 * time.Millisecond):
		}
	}
	gasi()
	<-gotovo
	if p.dan != "2026-11-20" {
		t.Errorf("dan prepoznavanja %q nije po satu posla", p.dan)
	}

	// ugašeno prije odgode: ne prepoznaje ništa
	odgodaPrepoznavanja = time.Hour
	ugaseno, g := context.WithCancel(context.Background())
	g()
	z2 := &izvoriDogadaja{}
	pokreniPrepoznavanjeDogadaja(ugaseno, z2.prepoznavanje(pb))
	if z2.poziva != 0 {
		t.Error("ugašeno prije odgode, a prepoznavalo je")
	}
}

// brojIzdanja je broj izdanih sati u bazi
func brojIzdanja(t *testing.T, pb *sql.DB) int {
	t.Helper()
	var n int
	if err := pb.QueryRow(`SELECT count(DISTINCT izdano) FROM izdane`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Nakon prepoznavanja s arhivom izdanja starija od 90 dana se prorijede;
// bez arhive i dok traje obrana ostaju sva
func TestPrepoznavanjeProrjedjuje(t *testing.T) {
	ctx := context.Background()
	pb := bazaPrognozaDogadaja(t)
	for h := 0; h < 24; h++ {
		izdanjeNa(t, pb, "batina", studeni(10, h), 250)
	}
	sad := time.Date(2027, 3, 1, 12, 0, 0, 0, models.Zagreb)

	bez := &izvoriDogadaja{greska: errBezArhive, kvar: "nizovi"}
	bez.prepoznavanje(pb).jednomDnevno(ctx, sad)
	if n := brojIzdanja(t, pb); n != 24 {
		t.Fatalf("bez arhive ostalo %d izdanja, treba 24", n)
	}

	obrana := &izvoriDogadaja{akti: []models.Akt{{ID: "u", Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
		Status: models.AktOvjeren, Vrijedi: sad.AddDate(0, 0, -1), Dionice: []models.AktDionica{{Code: "P.1.1"}}}}}
	p := obrana.prepoznavanje(pb)
	p.jednomDnevno(ctx, sad)
	if n := brojIzdanja(t, pb); n != 24 {
		t.Fatalf("za obrane ostalo %d izdanja, treba 24", n)
	}
	if _, err := pb.Exec(`DELETE FROM dani_dogadaja WHERE vrsta = 'obrana'`); err != nil {
		t.Fatal(err)
	}
	obrana.rucni, obrana.kvar, obrana.greska = []string{"2026-11-10"}, "rucni", errors.New("glavna baza zaključana")
	p.prorijedi(ctx, sad, true)
	if n := brojIzdanja(t, pb); n != 24 {
		t.Fatalf("bez dana označenih rukom ostalo %d izdanja, treba 24", n)
	}
	obrana.kvar, obrana.rucni = "", []string{"2026-11-11"} // drugi dan; da je 10. 11., ostao bi cijeli
	p.prorijedi(ctx, sad, true)
	if n := brojIzdanja(t, pb); n != 1 {
		t.Errorf("mirni dan: ostalo %d izdanja, treba 1", n)
	}

	if _, err := pb.Exec(`DROP TABLE dani_dogadaja_do`); err != nil {
		t.Fatal(err)
	}
	p.prorijedi(ctx, sad, true) // greška se samo zapiše
	_ = pb.Close()
	p.prorijedi(ctx, sad, true)
}
