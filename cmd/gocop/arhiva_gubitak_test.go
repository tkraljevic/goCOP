package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/sadrzaj"
)

// Paket koji bi iz arhive odnio očitanja: uloge prijeđu na računalo čije je
// stablo zastarjelo, ono letvu sagradi iznova i izda paket s većim brojem, a
// u njemu nema razdoblja koje je prethodni izdavatelj već objavio. Brojevi
// su izmišljeni; važna su samo vremena očitanja.

const pocetakGubitka = int64(1_800_000_000)

// cvorArhive je čvor s arhivom, mapom paketa i razmjenom arhive
type cvorArhive struct {
	t      *testing.T
	rec    *ledger.Recorder
	sp     *sadrzaj.Spremiste
	put    string
	arh    *sql.DB
	paketi string
	r      *razmjenaArhive
}

// noviCvorArhive je čvor koji ne preuzima vodostaje i prati sve pakete
func noviCvorArhive(t *testing.T, ime string) *cvorArhive {
	t.Helper()
	baza, rec, _ := cvorZaTest(t, ime)
	dir := t.TempDir()
	put := filepath.Join(dir, "vodostaji.db")
	arh, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arh.Close() })
	if err := arhiva.PripremiPraznu(arh); err != nil {
		t.Fatal(err)
	}
	sp, err := sadrzaj.Otvori("")
	if err != nil {
		t.Fatal(err)
	}
	c := &cvorArhive{t: t, rec: rec, sp: sp, put: put, arh: arh, paketi: filepath.Join(dir, "pakete")}
	c.r = &razmjenaArhive{baza: baza, rec: rec, sp: sp, arhivaPut: put, paketiDir: c.paketi,
		javljeno: map[string]bool{}, zapele: map[string]zapeliPaket{},
		preuzima: func() bool { return false },
		zeli:     func(context.Context, string, string) bool { return true },
		ugradi: func(s *arhiva.Sadrzaj) error {
			db, err := sql.Open("sqlite", put)
			if err != nil {
				return err
			}
			defer db.Close()
			return arhiva.Ugradi(db, put, s)
		}}
	return c
}

// sati su sati od pocetakGubitka do do (uključivo), bez zadanih
func sati(do int, bez ...int) []int {
	var s []int
	for h := 0; h <= do; h++ {
		if !slices.Contains(bez, h) {
			s = append(s, h)
		}
	}
	return s
}

// gradi letvu iz stabla ovog čvora, kao ulaganje: niz se gradi cijeli, a
// stari sadržaj se miče
func (c *cvorArhive) gradi(letva string, s []int) {
	c.t.Helper()
	if _, err := c.arh.Exec(`DELETE FROM ocitanja WHERE niz IN (SELECT id FROM nizovi WHERE letva = ?)`, letva); err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.arh.Exec(`DELETE FROM nizovi WHERE letva = ?`, letva); err != nil {
		c.t.Fatal(err)
	}
	dan := func(h int) string { return time.Unix(pocetakGubitka+int64(h)*3600, 0).UTC().Format("2006-01-02") }
	res, err := c.arh.Exec(`INSERT INTO nizovi (zona, sliv, letva, izvor, velicina, vrsta, od, do_, zapisa, osvjezeno)
		VALUES ('UTC', 'drava', ?, 'cop', 'vodostaj', 'satni', ?, ?, ?, ?)`,
		letva, dan(s[0]), dan(s[len(s)-1]), len(s), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		c.t.Fatal(err)
	}
	niz, err := res.LastInsertId()
	if err != nil {
		c.t.Fatal(err)
	}
	for _, h := range s {
		if _, err := c.arh.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?, ?, ?)`,
			niz, pocetakGubitka+int64(h)*3600, float64(200+h)); err != nil {
			c.t.Fatal(err)
		}
	}
}

// dodajNiz dodaje letvi još jedan satni niz vodostaja iz izvora izvor, a
// postojeće nizove ostavlja
func (c *cvorArhive) dodajNiz(letva, izvor string, s []int) {
	c.t.Helper()
	dan := func(h int) string { return time.Unix(pocetakGubitka+int64(h)*3600, 0).UTC().Format("2006-01-02") }
	res, err := c.arh.Exec(`INSERT INTO nizovi (zona, sliv, letva, izvor, velicina, vrsta, od, do_, zapisa, osvjezeno)
		VALUES ('UTC', 'drava', ?, ?, 'vodostaj', 'satni', ?, ?, ?, ?)`,
		letva, izvor, dan(s[0]), dan(s[len(s)-1]), len(s), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		c.t.Fatal(err)
	}
	niz, err := res.LastInsertId()
	if err != nil {
		c.t.Fatal(err)
	}
	for _, h := range s {
		if _, err := c.arh.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?, ?, ?)`,
			niz, pocetakGubitka+int64(h)*3600, float64(300+h)); err != nil {
			c.t.Fatal(err)
		}
	}
}

// izdajIObjavi izdaje arhivu i objavljuje pakete; vraća koliko je objavljeno
func (c *cvorArhive) izdajIObjavi() int {
	c.t.Helper()
	if _, err := arhiva.Izdaj(c.arh, c.paketi, c.rec.Cvor(), "", false, c.r.uKazalu, io.Discard); err != nil {
		c.t.Fatal(err)
	}
	n, err := c.r.objavi(context.Background())
	if err != nil {
		c.t.Fatal(err)
	}
	return n
}

// prenesi daje čvoru d kazalo ovog čvora, a s bajtovima i pakete
func (c *cvorArhive) prenesi(d *cvorArhive, sBajtovima bool) {
	c.t.Helper()
	ctx := context.Background()
	sve, err := c.rec.Since(ctx, "", 0)
	if err != nil {
		c.t.Fatal(err)
	}
	var verzije []ledger.Version
	for _, v := range sve {
		if v.NodeID != d.rec.Cvor() {
			verzije = append(verzije, v)
		}
	}
	if _, err := d.rec.Apply(ctx, verzije); err != nil {
		c.t.Fatal(err)
	}
	if !sBajtovima {
		return
	}
	for _, v := range verzije {
		var p paketUKnjizi
		if v.Entity != EntitetArhive || json.Unmarshal(v.Payload, &p) != nil || p.Sadrzaj == "" ||
			!c.sp.Ima(ctx, p.Sadrzaj) || d.sp.Ima(ctx, p.Sadrzaj) {
			continue
		}
		b, vrsta, err := c.sp.Citaj(ctx, p.Sadrzaj)
		if err != nil {
			c.t.Fatal(err)
		}
		if err := d.sp.UpisiProvjereno(ctx, p.Sadrzaj, vrsta, b, c.rec.Cvor()); err != nil {
			c.t.Fatal(err)
		}
	}
}

// ocitanja je broj očitanja letve u arhivi
func (c *cvorArhive) ocitanja(letva string) int {
	c.t.Helper()
	var n int
	if err := c.arh.QueryRow(`SELECT count(*) FROM ocitanja WHERE niz IN (SELECT id FROM nizovi WHERE letva = ?)`, letva).Scan(&n); err != nil {
		c.t.Fatal(err)
	}
	return n
}

func (c *cvorArhive) primljeno(letva string) *arhiva.PrimljenoIzdanje {
	c.t.Helper()
	p, err := arhiva.Primljeno(c.arh, letva)
	if err != nil {
		c.t.Fatal(err)
	}
	return p
}

// Ured je izdavao, laptop primao. Uloge prijeđu na kućni server, čije stablo
// nema šest sati koje je ured već objavio. Bez bajtova uredskog paketa kućni
// server ne vidi razliku i objavi; laptop paket ne ugradi i to pokaže na
// pločici. Kad kućni server dopuni stablo, novo izdanje prolazi.
func TestPaketNovogIzdavateljaSRupomSeNeUgraduje(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	ured, laptop, kucni := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop"), noviCvorArhive(t, "kucni")

	ured.gradi("vodograd", sati(19))
	if n := ured.izdajIObjavi(); n != 1 {
		t.Fatalf("ured: objavljeno %d", n)
	}
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if p := laptop.primljeno("vodograd"); p == nil || p.Izdao != "ured" || laptop.ocitanja("vodograd") != 20 {
		t.Fatalf("laptop nije ugradio uredski paket: %+v, %d očitanja", p, laptop.ocitanja("vodograd"))
	}

	ured.prenesi(kucni, false)
	kucni.gradi("vodograd", sati(30, 6, 7, 8, 9, 10, 11))
	if n := kucni.izdajIObjavi(); n != 1 {
		t.Fatalf("kućni server bez uredskog paketa: objavljeno %d", n)
	}
	kucni.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 20 {
		t.Errorf("laptop je ugradio paket s rupom: %d očitanja", n)
	}
	if p := laptop.primljeno("vodograd"); p == nil || p.Izdao != "ured" {
		t.Errorf("primljeno izdanje se promijenilo: %+v", p)
	}
	st := laptop.r.stanje(ctx)
	if st.Odbijeno != 1 || st.Ceka != 0 || len(st.Zapele) != 1 {
		t.Fatalf("stanje nakon odbijanja: %+v", st)
	}
	if z := st.Zapele[0]; z.objava || z.letva != "vodograd" || z.racunalo != "kucni" || z.razdoblje == "" {
		t.Errorf("zapeli paket: %+v", z)
	}
	if !strings.Contains(dnevnik.String(), "nije ugrađen, jer bi nestalo 6 očitanja") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
	laptop.r.primi(ctx)
	if c := strings.Count(dnevnik.String(), "nije ugrađen"); c != 1 {
		t.Errorf("odbijanje zapisano %d puta", c)
	}

	kucni.gradi("vodograd", sati(30))
	if n := kucni.izdajIObjavi(); n != 1 {
		t.Fatalf("kućni server s dopunjenim stablom: objavljeno %d", n)
	}
	kucni.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 31 {
		t.Errorf("potpun paket novog izdavatelja nije ugrađen: %d očitanja", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || len(st.Zapele) != 0 {
		t.Errorf("stanje nakon ugradnje: %+v", st)
	}
}

// Izdavatelj smije sam mijenjati svoje podatke: paket istog izdavatelja
// ugrađuje se i kad je kraći (zamijenjen niz, ukinut ispravak).
func TestPaketIstogIzdavateljaSmijeSmanjiti(t *testing.T) {
	ctx := context.Background()
	ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
	ured.gradi("vodograd", sati(19))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)

	ured.gradi("vodograd", sati(19, 5, 6, 7, 8, 9, 10))
	if n := ured.izdajIObjavi(); n != 1 {
		t.Fatalf("ured: drugo izdanje objavljeno %d", n)
	}
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 14 {
		t.Errorf("paket istog izdavatelja nije ugrađen: %d očitanja", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || len(st.Zapele) != 0 {
		t.Errorf("stanje: %+v", st)
	}
}

// Sat laptopa kasni minutu za uredskim, pa ugrađena letva, koja nosi uredski
// sat, izgleda novija od trenutka primanja. Ured poslije ukine šest sati
// (ispravak): paket istog izdavatelja ugrađuje se kao i prije, ne zapne.
func TestPaketIstogIzdavateljaUzSatKojiKasni(t *testing.T) {
	ctx := context.Background()
	ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
	ured.gradi("vodograd", sati(19))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if _, err := laptop.arh.Exec(`UPDATE primljena_izdanja SET primljeno = ?`,
		time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}

	ured.gradi("vodograd", sati(19, 5, 6, 7, 8, 9, 10))
	if n := ured.izdajIObjavi(); n != 1 {
		t.Fatalf("ured: drugo izdanje objavljeno %d", n)
	}
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 14 {
		t.Errorf("paket istog izdavatelja zapeo uz sat koji kasni: %d očitanja", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || len(st.Zapele) != 0 {
		t.Errorf("stanje: %+v", st)
	}
}

// Računalo nadograđeno s 0.0.87 nema stupaca nastanka dok u arhivu ne ugradi
// paket. Paket istog izdavatelja za letvu koja je već primljena i tada se
// ugrađuje.
func TestPaketIstogIzdavateljaUArhiviBezStupacaNastanka(t *testing.T) {
	ctx := context.Background()
	ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
	ured.gradi("vodograd", sati(19))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	for _, stupac := range []string{"nastalo_otisak", "nastalo"} {
		if _, err := laptop.arh.Exec(`ALTER TABLE primljena_izdanja DROP COLUMN ` + stupac); err != nil {
			t.Fatal(err)
		}
	}

	ured.gradi("vodograd", sati(19, 5, 6, 7, 8, 9, 10))
	if n := ured.izdajIObjavi(); n != 1 {
		t.Fatalf("ured: drugo izdanje objavljeno %d", n)
	}
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 14 {
		t.Errorf("paket istog izdavatelja nije ugrađen u arhivu bez stupaca nastanka: %d očitanja", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || len(st.Zapele) != 0 {
		t.Errorf("stanje: %+v", st)
	}
}

// Kućni server je letvu sagradio iz svog stabla dok je preuzimao. Ured je
// stablo preslikao i dodao nova očitanja: njegov prvi paket ugrađuje se. Paket
// koji seže dalje i ima više zapisa, a nema sredinu, ne ugrađuje se.
func TestPrviPaketNovogIzdavateljaNadLetvomSagradenomOvdje(t *testing.T) {
	ctx := context.Background()
	kucni, ured, drugi := noviCvorArhive(t, "kucni"), noviCvorArhive(t, "ured"), noviCvorArhive(t, "drugi")
	kucni.gradi("vodograd", sati(19))
	kucni.gradi("tvrdja", sati(19))

	ured.gradi("vodograd", sati(25))
	ured.izdajIObjavi()
	ured.prenesi(kucni, true)
	drugi.gradi("tvrdja", sati(30, 6, 7, 8, 9, 10, 11))
	drugi.izdajIObjavi()
	drugi.prenesi(kucni, true)

	kucni.r.primi(ctx)
	if n := kucni.ocitanja("vodograd"); n != 26 {
		t.Errorf("paket koji nosi sve i više nije ugrađen: %d očitanja", n)
	}
	if n := kucni.ocitanja("tvrdja"); n != 20 {
		t.Errorf("paket bez sredine je ugrađen: %d očitanja", n)
	}
	if st := kucni.r.stanje(ctx); st.Odbijeno != 1 || len(st.Zapele) != 1 || st.Zapele[0].letva != "tvrdja" {
		t.Errorf("stanje: %+v", st)
	}
}

// Ured je primao pakete, a poslije je letvu sagradio iz svog stabla. Tada ni
// paket istog izdavatelja ne smije odnijeti ono što je ured dodao.
func TestPaketIstogIzdavateljaNakonGradnjeOvdje(t *testing.T) {
	ctx := context.Background()
	kucni, ured := noviCvorArhive(t, "kucni"), noviCvorArhive(t, "ured")
	kucni.gradi("vodograd", sati(19))
	kucni.izdajIObjavi()
	kucni.prenesi(ured, true)
	ured.r.primi(ctx)
	// paket je nastao ranije, pa se gradnja ureda vidi i kad je u istoj sekundi
	if _, err := ured.arh.Exec(`UPDATE primljena_izdanja SET nastalo = '2026-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	ured.gradi("vodograd", sati(25))

	kucni.gradi("vodograd", sati(19, 3, 4, 5, 6, 7, 8))
	kucni.izdajIObjavi()
	kucni.prenesi(ured, true)
	ured.r.primi(ctx)
	if n := ured.ocitanja("vodograd"); n != 26 {
		t.Errorf("paket je odnio ono što je ured sagradio: %d očitanja", n)
	}
	if st := ured.r.stanje(ctx); st.Odbijeno != 1 {
		t.Errorf("stanje: %+v", st)
	}
}

// Ured odbije zastarjeli paket kućnog servera, a poslije sam objavi letvu
// s većim brojem. Odbijeni paket tada više nije važan, pa ga pločica ureda
// ne pokazuje, iako primanje vlastiti paket preskače.
func TestVlastitaObjavaMicePaketKojiNijeUgraden(t *testing.T) {
	ctx := context.Background()
	kucni, ured := noviCvorArhive(t, "kucni"), noviCvorArhive(t, "ured")
	kucni.gradi("vodograd", sati(19))
	kucni.izdajIObjavi()
	kucni.prenesi(ured, true)
	ured.r.primi(ctx)
	// paket je nastao ranije, pa se gradnja ureda vidi i kad je u istoj sekundi
	if _, err := ured.arh.Exec(`UPDATE primljena_izdanja SET nastalo = '2026-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	ured.gradi("vodograd", sati(25))

	kucni.gradi("vodograd", sati(19, 3, 4, 5, 6, 7, 8))
	kucni.izdajIObjavi()
	kucni.prenesi(ured, true)
	ured.r.primi(ctx)
	if st := ured.r.stanje(ctx); st.Odbijeno != 1 || len(st.Zapele) != 1 {
		t.Fatalf("ured nije odbio zastarjeli paket: %+v", st)
	}

	if n := ured.izdajIObjavi(); n != 1 {
		t.Fatalf("ured: objavljeno %d", n)
	}
	st := ured.r.stanje(ctx)
	if st.Odbijeno != 0 || st.Vlastitih != 1 || len(st.Zapele) != 0 {
		t.Errorf("nakon vlastite objave: %+v", st)
	}
}

// Ured je izdavao, kućni server preuzeo uloge i letvi dodao živi niz. Ured
// sa zastarjelim stablom za taj niz ne zna: njegov paket bez živog niza
// laptop ugrađuje, a živi niz ostaje, jer ga paket ne nosi. Drugo računalo s
// bajtovima kućnog paketa paket bez živog niza ne objavljuje, jer bi ga
// računalo na 0.0.88 ugradnjom izgubilo. Kad kućni server sam makne niz,
// micanje stiže popisom maknutih i laptop ga briše.
func TestPaketDrugogIzdavateljaBezCijelogNiza(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	ured, kucni, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "kucni"), noviCvorArhive(t, "laptop")
	ured.gradi("vodograd", sati(19))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	ured.prenesi(kucni, true)
	laptop.r.primi(ctx)

	kucni.gradi("vodograd", sati(19))
	kucni.dodajNiz("vodograd", "hv-uzivo", sati(19))
	if n := kucni.izdajIObjavi(); n != 1 {
		t.Fatalf("kućni server: objavljeno %d", n)
	}
	kucni.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 40 {
		t.Fatalf("laptop nije ugradio paket kućnog servera: %d očitanja", n)
	}

	kucni.prenesi(ured, false)
	ured.gradi("vodograd", sati(25))
	if n := ured.izdajIObjavi(); n != 1 {
		t.Fatalf("ured bez kućnog paketa: objavljeno %d", n)
	}
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 46 {
		t.Errorf("laptop: %d očitanja, želim 26 iz paketa ureda i 20 živog niza", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || len(st.Zapele) != 0 {
		t.Errorf("stanje nakon paketa ureda: %+v", st)
	}

	drugi := noviCvorArhive(t, "drugi-ured")
	kucni.prenesi(drugi, true)
	drugi.gradi("vodograd", sati(25))
	if n := drugi.izdajIObjavi(); n != 0 {
		t.Errorf("objavljen paket bez živog niza koji je objavio kućni server (%d)", n)
	}
	if st := drugi.r.stanje(ctx); len(st.Zapele) != 1 || !st.Zapele[0].objava ||
		!slices.Equal(st.Zapele[0].nizovi, []string{"hv-uzivo (vodostaj)"}) {
		t.Errorf("stanje drugog računala: %+v", st)
	}
	if !strings.Contains(dnevnik.String(), "U paketu nema niza hv-uzivo (vodostaj). Na ovom računalu treba dopuniti") {
		t.Errorf("dnevnik: %s", dnevnik)
	}

	ured.prenesi(kucni, false)
	kucni.makni("vodograd", "hv-uzivo")
	kucni.gradi("vodograd", sati(25))
	if n := kucni.izdajIObjavi(); n != 1 {
		t.Fatalf("kućni server bez živog niza: objavljeno %d", n)
	}
	kucni.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 26 {
		t.Errorf("niz koji je kućni server maknuo ostao je na laptopu: %d očitanja", n)
	}
}

// makni namjerno miče satni niz vodostaja letve, kao čovjek na stranici
// nizova bez datoteke. U stablu letva ima samo niz cop, pa je niz izvor bez
// datoteke.
func (c *cvorArhive) makni(letva, izvor string) {
	c.t.Helper()
	koren := c.t.TempDir()
	cop := []arhiva.Redak{{Vrijeme: time.Unix(pocetakGubitka, 0).UTC(), Vrijednost: 200}}
	if _, err := arhiva.Upisi(koren, "drava", letva, "cop", "vodostaj", "satni", cop); err != nil {
		c.t.Fatal(err)
	}
	if _, err := arhiva.MakniNiz(c.arh, c.put, koren, letva, izvor, "vodostaj", "satni"); err != nil {
		c.t.Fatal(err)
	}
}

// Novi izdavatelj ne objavljuje paket kojem nedostaje ono što je prethodni
// izdavatelj objavio, i to javi na pločici. Kad dopuni stablo, objavljuje.
func TestObjavaNeOdnosiTudaOcitanja(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	ured, kucni := noviCvorArhive(t, "ured"), noviCvorArhive(t, "kucni")
	kucni.r.zapele = nil // razmjena složena bez mape, kao u starijim testovima
	ured.gradi("vodograd", sati(19))
	ured.izdajIObjavi()
	ured.prenesi(kucni, true)

	kucni.gradi("vodograd", sati(30, 6, 7, 8, 9, 10, 11))
	if n := kucni.izdajIObjavi(); n != 0 {
		t.Fatalf("objavljen paket bez šest uredskih sati (%d)", n)
	}
	if n, err := kucni.r.objavi(ctx); n != 0 || err != nil {
		t.Fatalf("drugi krug objavio paket (%d, %v)", n, err)
	}
	if c := strings.Count(dnevnik.String(), "nije objavljen"); c != 1 {
		t.Errorf("neobjavljeni paket zapisan %d puta: %s", c, dnevnik)
	}
	st := kucni.r.stanje(ctx)
	if len(st.Zapele) != 1 || !st.Zapele[0].objava || st.Zapele[0].racunalo != "ured" {
		t.Fatalf("pločica: %+v", st.Zapele)
	}

	kucni.gradi("vodograd", sati(30))
	if n := kucni.izdajIObjavi(); n != 1 {
		t.Fatalf("potpun paket nije objavljen (%d)", n)
	}
	if st := kucni.r.stanje(ctx); len(st.Zapele) != 0 {
		t.Errorf("pločica nakon objave: %+v", st.Zapele)
	}
}

// Bez bajtova prethodnog paketa nema usporedbe: objava ide kao prije, a
// zaštitu daje primanje na drugim računalima.
func TestObjavaBezPrethodnogPaketa(t *testing.T) {
	ured, kucni := noviCvorArhive(t, "ured"), noviCvorArhive(t, "kucni")
	ured.gradi("vodograd", sati(19))
	ured.izdajIObjavi()
	ured.prenesi(kucni, false)
	kucni.gradi("vodograd", sati(30, 6, 7, 8, 9, 10, 11))
	if n := kucni.izdajIObjavi(); n != 1 {
		t.Errorf("objava bez prethodnog paketa u spremištu: %d", n)
	}
}

func TestNajviseZapelih(t *testing.T) {
	zapele := []string{"a", "b", "c", "d", "e", "f", "g"}
	if p, jos := najviseZapelih(zapele); len(p) != zapelihNaPlocici || jos != 2 {
		t.Errorf("sedam rečenica: %v, još %d", p, jos)
	}
	if p, jos := najviseZapelih(zapele[:3]); len(p) != 3 || jos != 0 {
		t.Errorf("tri rečenice: %v, još %d", p, jos)
	}
}

// kazaloOd upisuje čvoru c kazalo letve kao da ga je razmjenom poslalo
// računalo izdao, novije od svega što c ima
func (c *cvorArhive) kazaloOd(izdao string, p paketUKnjizi) {
	c.t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.rec.Apply(context.Background(), []ledger.Version{{VersionID: "ffffffff-0000-7000-8000-000000000001",
		Entity: EntitetArhive, EntityID: p.Letva, NodeID: izdao, Payload: b, SchemaVersion: ledger.SchemaVersion}}); err != nil {
		c.t.Fatal(err)
	}
}

// pokvarenPaket stavlja u spremište čvora c bajtove koji nisu paket i vraća
// njihov otisak
func (c *cvorArhive) pokvarenPaket() string {
	c.t.Helper()
	otisak, err := c.sp.Upisi(context.Background(), VrstaPaketa, []byte("ovo nije paket"), "ured",
		sadrzaj.Veza{Entitet: EntitetArhive, EntitetID: "vodograd", Uloga: "paket"})
	if err != nil {
		c.t.Fatal(err)
	}
	return otisak
}

// zadnjeKazalo je zadnje kazalo letve u knjizi čvora c
func (c *cvorArhive) zadnjeKazalo(letva string) paketUKnjizi {
	c.t.Helper()
	v, err := c.rec.Latest(context.Background(), EntitetArhive, letva)
	if err != nil {
		c.t.Fatal(err)
	}
	var p paketUKnjizi
	if err := json.Unmarshal(v.Payload, &p); err != nil {
		c.t.Fatal(err)
	}
	return p
}

// Paket koji se ne da pročitati, koji nije ono što kazalo kaže, koji je
// izdalo drugo računalo nego ono koje ga je upisalo u kazalo, ili se ne da
// ugraditi, ne ugrađuje se i ostaje zapisan u dnevniku.
func TestPaketKojiSeNeDaUgraditi(t *testing.T) {
	for ime, pripremi := range map[string]func(ured, laptop *cvorArhive){
		"pokvaren paket": func(_, laptop *cvorArhive) {
			laptop.kazaloOd("ured", paketUKnjizi{Letva: "vodograd", Izdanje: 1, Otisak: "x", Sadrzaj: laptop.pokvarenPaket(), Izdao: "ured"})
		},
		"kazalo kaže drugo izdanje": func(ured, laptop *cvorArhive) {
			p := ured.zadnjeKazalo("vodograd")
			p.Izdanje = 5
			laptop.kazaloOd("ured", p)
		},
		"starije izdanje pri ugradnji": func(_, laptop *cvorArhive) {
			laptop.r.ugradi = func(*arhiva.Sadrzaj) error {
				return &arhiva.Unatrag{Letva: "vodograd", Imamo: &arhiva.PrimljenoIzdanje{Izdanje: 2}, Stize: arhiva.Manifest{Izdanje: 1}}
			}
		},
		"neispravan sadržaj pri ugradnji": func(_, laptop *cvorArhive) {
			if _, err := laptop.arh.Exec(`CREATE TRIGGER odbij_redak BEFORE INSERT ON ocitanja BEGIN SELECT RAISE(ABORT, 'neispravan sadržaj'); END`); err != nil {
				laptop.t.Fatal(err)
			}
		},
		"upisalo ga je drugo računalo": func(ured, laptop *cvorArhive) {
			laptop.kazaloOd("kucni", ured.zadnjeKazalo("vodograd"))
		},
	} {
		t.Run(ime, func(t *testing.T) {
			ctx := context.Background()
			dnevnik := zapisDnevnika(t)
			ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
			ured.gradi("vodograd", sati(9))
			ured.izdajIObjavi()
			ured.prenesi(laptop, true)
			pripremi(ured, laptop)

			laptop.r.primi(ctx)
			if n := laptop.ocitanja("vodograd"); n != 0 {
				t.Errorf("ugrađeno %d očitanja", n)
			}
			if !strings.Contains(dnevnik.String(), "nije ugrađen") {
				t.Errorf("dnevnik: %s", dnevnik)
			}
			if st := laptop.r.stanje(ctx); st.Odbijeno != 1 || len(st.Zapele) != 0 {
				t.Errorf("stanje: %+v", st)
			}
		})
	}
}

// Letva koju je laptop sagradio sam ima niz koji drugo računalo ne zna. Paket
// ureda tog niza ne nosi, pa se ugrađuje, a niz laptopa ostaje.
func TestPaketNeOdnosiVlastitiNiz(t *testing.T) {
	ctx := context.Background()
	ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
	laptop.gradi("vodograd", sati(9))
	laptop.dodajNiz("vodograd", "hv-uzivo", sati(9))
	ured.gradi("vodograd", sati(25))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)

	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 36 {
		t.Errorf("laptop: %d očitanja, želim 26 iz paketa ureda i 10 svojih", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || len(st.Zapele) != 0 {
		t.Errorf("stanje: %+v", st)
	}
}

// Kad se arhiva s kojom se paket uspoređuje ne da pročitati, paket se ne
// ugrađuje, ali ni ne odbija: čeka idući krug i ugradi se kad se arhiva opet
// da pročitati.
func TestPaketCekaArhivuKojaSeNeDaProcitati(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
	ured.gradi("vodograd", sati(9))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	laptop.r.arhivaPut = filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(laptop.r.arhivaPut, []byte("ovo nije baza"), 0o600); err != nil {
		t.Fatal(err)
	}

	laptop.r.primi(ctx)
	if !strings.Contains(dnevnik.String(), "čeka idući krug, ugradnja nije uspjela: arhiva se ne da pročitati") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || st.Ceka != 1 || len(st.Zapele) != 1 {
		t.Errorf("stanje: %+v", st)
	}
	laptop.r.arhivaPut = laptop.put
	laptop.r.primi(ctx)
	if st := laptop.r.stanje(ctx); len(st.Zapele) != 0 {
		t.Errorf("upozorenje je ostalo: %+v", st.Zapele)
	}
	if n := laptop.ocitanja("vodograd"); n != 10 {
		t.Errorf("idući krug ugradio je %d očitanja, želim 10", n)
	}
}

// Paket odbijen pri ugradnji zbog punog diska ne odbija se trajno: u dnevnik
// ide jednom, ostaje na čekanju i ugradi se čim se disk oslobodi, bez
// ponovnog pokretanja.
func TestPaketSePonovnoUgradiNakonPunogDiska(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
	ured.gradi("vodograd", sati(9))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)

	prava := laptop.r.ugradi
	punDisk := true
	laptop.r.ugradi = func(s *arhiva.Sadrzaj) error {
		if punDisk {
			return errors.New("database or disk is full")
		}
		return prava(s)
	}

	laptop.r.primi(ctx)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 0 {
		t.Fatalf("dok je disk pun ugrađeno %d očitanja", n)
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || st.Ceka != 1 || st.Stiglo != 1 {
		t.Errorf("stanje dok je disk pun: %+v", st)
	}
	if c := strings.Count(dnevnik.String(), "database or disk is full"); c != 1 {
		t.Errorf("greška punog diska u dnevniku %d puta, želim 1:\n%s", c, dnevnik)
	}

	zelim := "Paket letve vodograd nije ugrađen. Program će pokušati ponovno. Provjeri ima li na disku mjesta ili javi administratoru."
	if z := laptop.r.zapeleRijecima(ctx, laptop.r.stanje(ctx).Zapele, nil); !slices.Equal(z, []string{zelim}) {
		t.Errorf("na pločici: %q", z)
	}

	punDisk = false
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 10 {
		t.Fatalf("nakon oslobađanja diska ugrađeno %d očitanja, želim 10", n)
	}
	if st := laptop.r.stanje(ctx); st.Ugradjeno != 1 || st.Ceka != 0 || st.Odbijeno != 0 {
		t.Errorf("stanje nakon ugradnje: %+v", st)
	} else if len(st.Zapele) != 0 {
		t.Errorf("upozorenje je ostalo i nakon ugradnje: %+v", st.Zapele)
	}
}

// Upozorenje na pločici vrijedi dok paket ovdje još treba. Nestane i kad je
// ugrađen sa stranice Paket, a ne razmjenom, i kad se letva više ne prati.
func TestUpozorenjeNestaneKadPaketViseNeTreba(t *testing.T) {
	ctx := context.Background()
	for ime, rijesi := range map[string]func(c *cvorArhive, prava func(*arhiva.Sadrzaj) error, s *arhiva.Sadrzaj) error{
		"ugrađen mimo razmjene": func(_ *cvorArhive, prava func(*arhiva.Sadrzaj) error, s *arhiva.Sadrzaj) error { return prava(s) },
		"letva se više ne prati": func(c *cvorArhive, _ func(*arhiva.Sadrzaj) error, _ *arhiva.Sadrzaj) error {
			c.r.zeli = func(context.Context, string, string) bool { return false }
			return nil
		},
	} {
		t.Run(ime, func(t *testing.T) {
			ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
			ured.gradi("vodograd", sati(9))
			ured.izdajIObjavi()
			ured.prenesi(laptop, true)
			var stigao *arhiva.Sadrzaj
			prava := laptop.r.ugradi
			laptop.r.ugradi = func(s *arhiva.Sadrzaj) error { stigao = s; return errors.New("prekinuto") }
			laptop.r.zapamtiZapelu("objava:mlinovi", zapeliPaket{objava: true, letva: "mlinovi"})
			laptop.r.primi(ctx)
			if st := laptop.r.stanje(ctx); len(st.Zapele) != 2 {
				t.Fatalf("poslije neuspjele ugradnje: %+v", st.Zapele)
			}
			if err := rijesi(laptop, prava, stigao); err != nil {
				t.Fatal(err)
			}
			laptop.r.primi(ctx)
			if st := laptop.r.stanje(ctx); len(st.Zapele) != 1 || !st.Zapele[0].objava {
				t.Errorf("na pločici treba ostati samo neobjavljeni paket: %+v", st.Zapele)
			}
		})
	}
}

// punaBaza je prava greška SQLitea kad na disku nema mjesta
func punaBaza(t *testing.T) error {
	t.Helper()
	baza, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "puna.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	baza.SetMaxOpenConns(1)
	if _, err := baza.Exec(`CREATE TABLE redci (sadrzaj BLOB); PRAGMA max_page_count = 2`); err != nil {
		t.Fatal(err)
	}
	_, err = baza.Exec(`INSERT INTO redci VALUES (zeroblob(1000000))`)
	if err == nil {
		t.Fatal("upis u punu bazu je prošao")
	}
	return err
}

// Smetnja diska srušila bi svaki paket, pa se ostali u istom krugu ne
// pokušavaju. Greška jednog paketa ne zaustavlja ostale.
func TestSmetnjaDiskaZaustavljaKrug(t *testing.T) {
	ctx := context.Background()
	for ime, c := range map[string]struct {
		greska   error
		pokusaja int
	}{
		"nema mjesta za arhivu": {fmt.Errorf("upis: %w", punaBaza(t)), 1},
		"nema mjesta za bravu":  {&os.PathError{Op: "open", Path: "vodostaji.db.lock", Err: errors.New("no space left on device")}, 1},
		"nešto u jednom paketu": {errors.New("prekinuto"), 2},
	} {
		t.Run(ime, func(t *testing.T) {
			ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
			ured.gradi("vodograd", sati(9))
			ured.gradi("mlinovi", sati(9))
			ured.izdajIObjavi()
			ured.prenesi(laptop, true)
			prava, pokusaja := laptop.r.ugradi, 0
			laptop.r.ugradi = func(*arhiva.Sadrzaj) error { pokusaja++; return c.greska }
			laptop.r.primi(ctx)
			if st := laptop.r.stanje(ctx); pokusaja != c.pokusaja || st.Ceka != 2 || st.Odbijeno != 0 || len(st.Zapele) != c.pokusaja {
				t.Errorf("pokušaja %d, želim %d; stanje %+v", pokusaja, c.pokusaja, st)
			}
			laptop.r.ugradi = prava
			laptop.r.primi(ctx)
			if st := laptop.r.stanje(ctx); st.Ugradjeno != 2 || len(st.Zapele) != 0 {
				t.Errorf("nakon smetnje: %+v", st)
			}
		})
	}
}

// Tuđi ili vlastiti paket koji se ne da pročitati ne zaustavlja objavu:
// bez usporedbe objava ide kao i prije.
func TestObjavaUzPokvarenPaket(t *testing.T) {
	t.Run("tuđi", func(t *testing.T) {
		kucni := noviCvorArhive(t, "kucni")
		kucni.kazaloOd("ured", paketUKnjizi{Letva: "vodograd", Izdanje: 1, Otisak: "x", Sadrzaj: kucni.pokvarenPaket(), Izdao: "ured"})
		kucni.gradi("vodograd", sati(9))
		if n := kucni.izdajIObjavi(); n != 1 {
			t.Errorf("objavljeno %d", n)
		}
	})
	t.Run("vlastiti", func(t *testing.T) {
		ured, kucni := noviCvorArhive(t, "ured"), noviCvorArhive(t, "kucni")
		ured.gradi("vodograd", sati(19))
		ured.izdajIObjavi()
		ured.prenesi(kucni, true)
		kucni.gradi("vodograd", sati(30, 6, 7, 8, 9, 10, 11))
		if _, err := arhiva.Izdaj(kucni.arh, kucni.paketi, "kucni", "", false, kucni.r.uKazalu, io.Discard); err != nil {
			t.Fatal(err)
		}
		k, err := arhiva.UcitajKatalog(kucni.paketi)
		if err != nil || len(k.Paketi) != 1 {
			t.Fatalf("katalog: %+v %v", k, err)
		}
		if err := os.WriteFile(filepath.Join(kucni.paketi, k.Paketi[0].Datoteka), []byte("ovo nije paket"), 0o600); err != nil {
			t.Fatal(err)
		}
		if n, err := kucni.r.objavi(context.Background()); n != 1 || err != nil {
			t.Errorf("objavljeno %d, %v", n, err)
		}
	})
}

// Dežurni letvu i računalo zna po nazivu, ne po šifri: rečenica na pločici
// nosi naziv letve iz registra i naziv računala kako ga pločica inače piše.
// Bez naziva ostaje šifra.
func TestZapeleRijecima(t *testing.T) {
	ctx := context.Background()
	c := noviCvorArhive(t, "laptop")
	if _, err := c.r.baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('s-1', 'vodograd', 'Vodograd most', datetime('now'), datetime('now'))`); err != nil {
		t.Fatal(err)
	}
	cvorovi := naziviCvorova([]peers.PeerStatus{{NodeID: "kucni", Name: "Kućni server"}, {NodeID: "ured"}})
	zapele := []zapeliPaket{
		{letva: "vodograd", racunalo: "kucni", razdoblje: "za 15. 12. 2026."},
		{objava: true, letva: "tvrdja", racunalo: "ured", razdoblje: "od 14. 12. 2026. do 15. 12. 2026."},
		{objava: true, letva: "tvrdja", racunalo: "ured", razdoblje: "za 15. 12. 2026.", nizovi: []string{"dhmz (oborina)", "hv-uzivo (vodostaj)"}},
		{objava: true, letva: "tvrdja", racunalo: "ured", razdoblje: "za 15. 12. 2026.", nizovi: []string{"geolux-uzivo (vodostaj)"}},
	}
	r := c.r.zapeleRijecima(ctx, zapele, cvorovi)
	ocekivano := []string{
		"Odbijeno: paket letve Vodograd most s računala Kućni server nije ugrađen, jer bi nestala očitanja za 15. 12. 2026. " +
			"Na računalu Kućni server treba dopuniti izvorne datoteke (javi administratoru). Ovdje ostaju dosadašnja očitanja.",
		"Nije objavljeno: paket letve tvrdja nema očitanja od 14. 12. 2026. do 15. 12. 2026. koja je objavilo računalo ured. " +
			"Na ovom računalu treba dopuniti izvorne datoteke (javi administratoru). Na drugim računalima ostaju dosadašnja očitanja.",
		"Nije objavljeno: paket letve tvrdja nema očitanja za 15. 12. 2026. koja je objavilo računalo ured. " +
			"U paketu nema nizova dhmz (oborina), hv-uzivo (vodostaj). " +
			"Na ovom računalu treba dopuniti izvorne datoteke (javi administratoru). Na drugim računalima ostaju dosadašnja očitanja.",
		"Nije objavljeno: paket letve tvrdja nema očitanja za 15. 12. 2026. koja je objavilo računalo ured. " +
			"U paketu nema niza geolux-uzivo (vodostaj). " +
			"Na ovom računalu treba dopuniti izvorne datoteke (javi administratoru). Na drugim računalima ostaju dosadašnja očitanja.",
	}
	if !slices.Equal(r, ocekivano) {
		t.Errorf("rečenice:\n%q\nočekivano:\n%q", r, ocekivano)
	}
	c.r.baza = nil
	if r := c.r.zapeleRijecima(ctx, zapele[:1], nil); !strings.Contains(r[0], "letve vodograd s računala kucni") {
		t.Errorf("bez registra i naziva: %q", r)
	}
}

// Ako slaganje iste letve uloži nova očitanja između početne provjere i
// početka transakcije ugradnje paketa, ponovljena provjera pod bravom mora
// zaustaviti stariji paket prije brisanja i javiti gubitak, dok paket bez
// gubitka prolazi kao i prije.
func TestUgradiPaketPonavljaProvjeruPodBravom(t *testing.T) {
	ctx := context.Background()
	dnevnik := zapisDnevnika(t)
	ured, drugi, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "drugi"), noviCvorArhive(t, "laptop")

	// Početno stanje: ured izdaje v1 (sati 0..5), laptop ga ugrađuje.
	ured.gradi("vodograd", sati(5))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 6 {
		t.Fatalf("početno na laptopu %d očitanja, očekivano 6", n)
	}

	// Drugi čvor prima v1, gradi v2 sa satima 0..8 i objavljuje ga.
	ured.prenesi(drugi, true)
	drugi.r.primi(ctx)
	drugi.gradi("vodograd", sati(8))
	drugi.izdajIObjavi()
	drugi.prenesi(laptop, true)

	// Simulira slaganje na laptopu koje završi (sati 0..15) upravo između
	// gubitakPrimanja(ro, s) i početka ugradnje pod bravom.
	praviUgradi := laptop.r.ugradi
	umetnuto := false
	laptop.r.ugradi = func(s *arhiva.Sadrzaj) error {
		if !umetnuto {
			umetnuto = true
			laptop.gradi("vodograd", sati(15))
		}
		return praviUgradi(s)
	}

	laptop.r.primi(ctx)
	if n := laptop.ocitanja("vodograd"); n != 16 {
		t.Fatalf("nakon utrke ostalo %d očitanja, očekivano 16 (nova očitanja su pregažena)", n)
	}
	if !strings.Contains(dnevnik.String(), "nije ugrađen, jer bi nestalo") {
		t.Errorf("dnevnik nema poruku o odbijenom paketu:\n%s", dnevnik.String())
	}
	if st := laptop.r.stanje(ctx); st.Odbijeno != 1 {
		t.Errorf("stanje nakon odbijanja pod bravom: %+v, očekivano Odbijeno=1", st)
	}

	// Paket bez gubitka (druga letva bez utrke) ugrađuje se kao i prije.
	ured.gradi("mirna", sati(4))
	ured.izdajIObjavi()
	ured.prenesi(laptop, true)
	laptop.r.ugradi = praviUgradi
	laptop.r.primi(ctx)
	if n := laptop.ocitanja("mirna"); n != 5 {
		t.Errorf("letva bez gubitka ima %d očitanja, očekivano 5", n)
	}
}
