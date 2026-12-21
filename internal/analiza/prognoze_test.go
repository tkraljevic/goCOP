package analiza

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Sve vrijednosti u testovima su izmišljene.

// punjenjeTocaka: dnevni nizovi točaka kiše i SNOWGRID-a. Dan k-a2 3. 1. je
// zapis vlastitog niza (ocitanja), a dan k-b1 2. 1. izveden je iz satnog niza
// u kojem je sat u kvaru. Niza k-x9 nema u registru točaka, pa ne ide u
// paket, a k-a3 je u registru bez težine: ide u paket, ali ne u kišu
// sliva. Temperatura k-a1 3. i 4. 1. izvedena je iz satnog niza: 3. 1. su
// svi sati 3 °C osim krivog sata u 05 UTC, a sat u 10 UTC ima lošiju
// točnost; 4. 1. je 6 °C.
const punjenjeTocaka = `
INSERT INTO nizovi (id, zona, sliv, letva, izvor, velicina, vrsta, po_danu) VALUES
	(10, 'UTC', 'drava', 'k-a1', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(11, 'UTC', 'drava', 'k-a1', 'openmeteo-era5', 'snijeg', 'zbroj', 1),
	(12, 'UTC', 'drava', 'k-a1', 'openmeteo-era5', 'temperatura-zraka', 'srednjak', 1),
	(13, 'UTC', 'drava', 'snowgrid-k-a1', 'snowgrid', 'snijeg-na-tlu', 'dnevni', 1),
	(14, 'UTC', 'drava', 'k-a2', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(15, 'UTC', 'drava', 'k-b1', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(16, 'UTC', 'drava', 'k-x9', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(17, 'UTC', 'drava', 'k-a3', 'openmeteo-era5', 'oborina', 'zbroj', 1);
INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (14, 0, 5), (14, 172800, 2);
INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES
	('k-a1', 'oborina', 'dnevni', 0, 10, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'oborina', 'dnevni', 86400, 4, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'oborina', 'dnevni', 172800, 0, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'snijeg', 'dnevni', 0, 6, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'snijeg', 'dnevni', 86400, 0, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 0, -2, 'openmeteo-era5', 'srednjak', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 86400, 5, 'openmeteo-era5', 'srednjak', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 172800, 4, 'openmeteo-era5', 'srednjak', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 259200, 6, 'openmeteo-era5', 'srednjak', 50),
	('snowgrid-k-a1', 'snijeg-na-tlu', 'dnevni', 0, 20, 'snowgrid', 'dnevni', 60),
	('k-a2', 'oborina', 'dnevni', 0, 5, 'openmeteo-era5', 'zbroj', 50),
	('k-a2', 'oborina', 'dnevni', 172800, 2, 'openmeteo-era5', 'zbroj', 50),
	('k-a2', 'oborina', 'dnevni', 259200, 3, 'openmeteo-era5', 'zbroj', 50),
	('k-b1', 'oborina', 'satni', 90000, 8, 'openmeteo-era5', 'zbroj', 50),
	('k-b1', 'oborina', 'dnevni', 86400, 8, 'openmeteo-era5', 'zbroj', 50),
	('k-b1', 'oborina', 'dnevni', 172800, 6, 'openmeteo-era5', 'zbroj', 50),
	('k-x9', 'oborina', 'dnevni', 0, 1, 'openmeteo-era5', 'zbroj', 50),
	('k-a3', 'oborina', 'dnevni', 0, 9, 'openmeteo-era5', 'zbroj', 50);
WITH RECURSIVE h(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM h WHERE n < 47)
INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost)
	SELECT 'k-a1', 'temperatura-zraka', 'satni', 172800 + n*3600,
		CASE WHEN n = 5 THEN 27 WHEN n < 24 THEN 3 ELSE 6 END, 'openmeteo-era5', 'srednjak',
		CASE WHEN n = 10 THEN 60 ELSE 50 END FROM h;
`

// kvaroviTocaka su retci ručnog popisa za točke: zapis k-a2 3. 1., sat
// k-b1 2. 1. u 01 UTC, jedan sat temperature k-a1 3. 1. (srednjak ostaje iz
// 23 sata) i pet sati 4. 1. (ostaje 19 sati, premalo za srednjak). Popis
// vrijeme Open-Meteo čita u UTC-u.
const kvaroviTocaka = "k-a2;openmeteo-era5;oborina;1970-01-03;1970-01-03;;;krivo\n" +
	"k-b1;openmeteo-era5;oborina;1970-01-02 01:00;1970-01-02 01:00;;;stoji\n" +
	"k-a1;openmeteo-era5;temperatura-zraka;1970-01-03 05:00;1970-01-03 05:00;;;stoji\n" +
	"k-a1;openmeteo-era5;temperatura-zraka;1970-01-04 00:00;1970-01-04 04:00;;;stoji\n"

// kvaroviIzdanja su retci ručnog popisa koji diraju izmjereno uz izdanja.
// Redak alfe drugog izvora u h0−22 prvi je sat dana 0 izdanja h0+1; popis
// ga čita u Zagrebu. Dan 0 izdanja h0 (cilj h0+2) prazan je zbog skoka u
// satu cilja (kvarovi.csv stabla). Točke i kišomjere Open-Meteo čita u
// UTC-u. Uz izdanje h0: k-a2 u h0−24 zadnji je sat dana −1, a ne dana 0,
// k-a3 nema težine, ali kvar gleda i nju, kz-1 u h0−23 prvi je sat dana 0
// samog kišomjera, a neaktivni kz-2 dobiva kvar usred dana 0. Dan 0 sliva B
// kvar ne dira.
const kvaroviIzdanja = "alfa;his2000;vodostaj;2026-09-25 04:00;2026-09-25 04:00;;;proba\n" +
	"k-a2;openmeteo-era5;oborina;2026-09-25 00:00;2026-09-25 00:00;;;proba\n" +
	"k-a3;openmeteo-era5;oborina;2026-09-25 12:00;2026-09-25 12:00;;;proba\n" +
	"kz-1;openmeteo-era5;oborina;2026-09-25 01:00;2026-09-25 01:00;;;proba\n" +
	"kz-2;openmeteo-era5;oborina;2026-09-25 12:00;2026-09-25 12:00;;;proba\n"

// h0 je sat prvog dana zapisanih izdanja.
var h0 = pocetakIzdanih.Unix() / 3600

// satSnimkeProbe je sat snimke baze prognoza u testovima (postaviTrenutak).
var satSnimkeProbe = h0 + 4

// postaviTrenutak namjesti sat računala na pola sata iza satSnimkeProbe i
// vrati ga nakon testa.
func postaviTrenutak(t *testing.T) {
	t.Helper()
	staro := trenutak
	trenutak = func() time.Time { return time.Unix(satSnimkeProbe*3600+1800, 0) }
	t.Cleanup(func() { trenutak = staro })
}

// satiAlfe je satni niz alfe oko h0: puni sati od h0−21 do h0−1, pa
// očitanja deset minuta od h0 i h0+1, a u h0+2 očitanje u kvaru (102,5 je u
// rasponu ručnog popisa) i drugo dvadeset minuta poslije.
func satiAlfe() string {
	var b strings.Builder
	b.WriteString("INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES ")
	for h := h0 - 21; h < h0; h++ {
		fmt.Fprintf(&b, "('alfa', 'vodostaj', 'satni', %d, 300, 'geolux', 'trenutna', 99), ", h*3600)
	}
	fmt.Fprintf(&b, "('alfa', 'vodostaj', 'satni', %d, 206, 'geolux', 'trenutna', 99), ", h0*3600+600)
	fmt.Fprintf(&b, "('alfa', 'vodostaj', 'satni', %d, 202, 'geolux', 'trenutna', 99), ", (h0+1)*3600-600)
	fmt.Fprintf(&b, "('alfa', 'vodostaj', 'satni', %d, 102.5, 'geolux', 'trenutna', 99), ", (h0+2)*3600)
	fmt.Fprintf(&b, "('alfa', 'vodostaj', 'satni', %d, 204, 'geolux', 'trenutna', 99);", (h0+2)*3600+1200)
	return b.String()
}

// zapisiModela su retci modela kakve model uzima: dnevni model Vuke, glavna
// letva beta samo iz alfe i odvojeni račun delte s rezervom iz game. Model
// ne uzima dnevni zapis bez bloka (beketinci), račun u protoku bez satnog
// protoka u arhivi (epsilon) ni zapis koji se ne da pročitati (hrastin).
func zapisiModela(t *testing.T) map[string]string {
	t.Helper()
	pojas := func(letva, ulaz, velicina string) prognoza.Pojas {
		return prognoza.Pojas{Letva: letva, Velicina: velicina, Od: -1000, Do: 1000, Rasap: 3,
			Ulazi: []prognoza.Ulaz{{Letva: ulaz, Velicina: velicina, PomakH: 2, Sirina: 1, Nagib: 1}}}
	}
	dnevni, err := json.Marshal(prognoza.DnevniLetve{Ulazi: []string{"bracevci", "hu:mohacs"}, Slivovi: []string{"V"}})
	if err != nil {
		t.Fatal(err)
	}
	zapisi := []prognoza.ZapisLetve{
		{Letva: "vuka", Metoda: prognoza.MetodaDnevni, Velicina: "vodostaj", Dnevni: dnevni},
		{Letva: "beketinci", Metoda: prognoza.MetodaDnevni, Velicina: "vodostaj"},
		{Letva: "beta", Metoda: prognoza.MetodaLanac, Velicina: "vodostaj", Racun: prognoza.RacunLetve{Ulazi: []string{"alfa"}, Doseg: 12}},
		{Letva: "delta", Metoda: prognoza.MetodaLanac, Velicina: "vodostaj",
			Racun:   prognoza.RacunLetve{Ulazi: []string{"alfa"}, Rezerve: [][]string{{"gama"}}, Doseg: 12},
			Brojevi: prognoza.BrojeviLetve{Inacice: [][]prognoza.Pojas{{pojas("delta", "alfa", "vodostaj")}, {pojas("delta", "gama", "vodostaj")}}}},
		{Letva: "epsilon", Metoda: prognoza.MetodaLanac, Velicina: "protok", Racun: prognoza.RacunLetve{Ulazi: []string{"alfa"}, Doseg: 12},
			Brojevi: prognoza.BrojeviLetve{Inacice: [][]prognoza.Pojas{{pojas("epsilon", "alfa", "protok")}}}},
	}
	out := map[string]string{"hrastin": "{"}
	for _, z := range zapisi {
		z.Oblik = prognoza.OblikModelaLetve
		b, err := json.Marshal(z)
		if err != nil {
			t.Fatal(err)
		}
		out[z.Letva] = string(b)
	}
	return out
}

// punjenjePrognoza su izdanja oko h0. Izdanje h0 ima dvije verzije. Izdanje
// h0+3 nema zapisa izdanja, a h0+4 je sat snimke (satSnimkeProbe), pa
// njihovi retci ne idu u paket.
func punjenjePrognoza(t *testing.T, db *sql.DB) {
	t.Helper()
	upisi := []struct {
		upit string
		args []any
	}{
		{`INSERT INTO izdanja (izdano, verzija, nastalo, model) VALUES (?, 1, 0, '2026-09-20T10:00:00+02:00'),
			(?, 2, 0, '2026-09-21T10:00:00+02:00'), (?, 1, 0, ''), (?, 1, 0, ''), (?, 1, 0, '')`,
			[]any{h0, h0, h0 - 30, h0 + 1, satSnimkeProbe}},
		{`INSERT INTO izdane (letva, velicina, izdano, ciljni, vrijednost, dolje, gore, racunata, izvan, model) VALUES
			('alfa', 'vodostaj', ?, ?, 210, 200, 220, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 211, 201, 221, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 212, 202, 222, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 213, 203, 223, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 214, 204, 224, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 215, 205, 225, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 216, 206, 226, 0, 0, 'dnevni'),
			('beta', 'protok', ?, ?, 50, 40, 60, 1, 1, 'lanac-1'),
			('bezdan', 'vodostaj', ?, ?, 300, 290, 310, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 217, 207, 227, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 218, 208, 228, 0, 0, 'lanac-1')`,
			[]any{h0, h0 + 1, h0, h0 + 2, h0, h0 + 5, h0 + 1, h0 + 2, h0, h0, h0 - 24, h0 - 23, h0, h0 + 3, h0, h0 + 1, h0, h0 + 1,
				h0 + 3, h0 + 5, satSnimkeProbe, satSnimkeProbe + 1}},
		{`INSERT INTO izbor (izdano, letva, inacica) VALUES (?, 'beta', 1)`, []any{h0}},
		{`INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, protok, protok_dolje, protok_gore, model) VALUES
			('alfa', ?, 0, ?, 279, 269, 289, NULL, NULL, NULL, 'dnevni-1'),
			('alfa', ?, 0, ?, 280, 270, 290, 10, 9, 11, 'dnevni-1'),
			('alfa', ?, 1, ?, 281, 271, 291, NULL, NULL, NULL, 'dnevni-1'),
			('alfa', ?, 0, ?, 284, 274, 294, 12, 11, 13, 'dnevni-1'),
			('alfa', ?, 1, ?, 282, 272, 292, NULL, NULL, NULL, 'dnevni-1'),
			('alfa', ?, 1, ?, 283, 273, 293, NULL, NULL, NULL, 'dnevni-1')`,
			[]any{h0 - 30, h0 - 30, h0, h0 + 2, h0, h0 + 3, h0 + 1, h0 + 1, h0 + 3, h0 + 27, satSnimkeProbe, satSnimkeProbe + 24}},
		{`INSERT INTO kisa_izdanja (izdano, verzija, sliv, dan, mm) VALUES (?, 1, 'oborina:A', 0, 1.5),
			(?, 2, 'oborina:A', 0, 2.5), (?, 2, 'oborina:A', -1, 0.5), (?, 2, 'oborina:B', 1, 4),
			(?, 2, 'oborina:kisomjer:kz-1', -1, 0.7), (?, 2, 'oborina:kisomjer:kz-1', 0, 0.9),
			(?, 2, 'oborina:kisomjer:kz-2', 0, 1.1), (?, 2, 'oborina:B', 0, 3),
			(?, 1, 'oborina:A', 0, 7), (?, 1, 'oborina:A', 0, 8)`, []any{h0, h0, h0, h0, h0, h0, h0, h0, h0 + 3, satSnimkeProbe}},
		{`INSERT INTO promasaji (letva, velicina, doseg_h, pomak, rasap, postojanost, slucaja, mjereno) VALUES
			('alfa', 'vodostaj', 24, -1.5, 6, 8, 9, ''), ('alfa', 'vodostaj', 1, 0.5, 2.25, 3, 10, '2026-09')`, nil},
		{`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, nepovezan, inacica, namjesteno) VALUES
			('beta', 'vodostaj', 0, 500, 10.5, 0.9, 4.5, 720, 0, 0, '2026-09-21T10:00:00+02:00'),
			('beta', 'vodostaj', 0, 500, 0, 0, 0, 0, 1, 1, '')`, nil},
		{`INSERT INTO ulazi (letva, velicina, pojas_od, redni, uzvodna, uz_velicina, pomak_h, sirina_h, nagib, inacica) VALUES
			('beta', 'vodostaj', 0, 1, 'gama', 'protok', 12, 1, 0.05, 0),
			('beta', 'vodostaj', 0, 0, 'alfa', 'vodostaj', 6, 3, 0.8, 0),
			('beta', 'vodostaj', 0, 0, 'alfa', 'vodostaj', 6, 1, 1, 1)`, nil},
	}
	for _, u := range upisi {
		if _, err := db.Exec(u.upit, u.args...); err != nil {
			t.Fatalf("%s: %v", u.upit, err)
		}
	}
	for l, z := range zapisiModela(t) {
		if _, err := db.Exec(`INSERT INTO model_letve (letva, sadrzaj) VALUES (?, ?)`, l, z); err != nil {
			t.Fatal(err)
		}
	}
}

// novePrognoze slaže bazu prognoza s izmišljenim izdanjima, a dodatno se
// izvrši nakon punjenja, i otvara je samo za čitanje.
func novePrognoze(t *testing.T, dodatno string) *sql.DB {
	t.Helper()
	put := filepath.Join(t.TempDir(), "prognoze.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	punjenjePrognoza(t, db)
	if _, err := db.Exec(dodatno); err != nil {
		t.Fatal(err)
	}
	_ = db.Close() // dalje se čita kao na računalu, samo za čitanje
	ro, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	return ro
}

func broj64(v float64) *float64 { return &v }

// registarTocaka: tri točke međusliva A (treća bez težine), jedna u B, te
// stvarni kišomjer, neaktivna točka i točka bez međusliva, koji ne ulaze.
func registarTocaka() []models.Kisomjer {
	return []models.Kisomjer{
		{Code: "k-b1", Naziv: "Točka B1", Sliv: "B", Latitude: 45, Longitude: 16, Tezina: broj64(1), Aktivan: true},
		{Code: "k-a2", Naziv: "Točka A2", Sliv: "A", Latitude: 46, Longitude: 15, Tezina: broj64(0.25), Aktivan: true},
		{Code: "k-a1", Naziv: "Točka A1", Sliv: "A", Pojas: "1000-2000", Latitude: 46.5, Longitude: 14.25,
			Visina: broj64(1500), SrednjaVisina: broj64(1800), Km2: broj64(12.5), Tezina: broj64(0.75), Aktivan: true,
			Napomena: "dva\nretka", Vrsta: models.KisomjerIzvedeni, Izvor: "openmeteo-era5"},
		{Code: "k-a3", Naziv: "Točka A3", Sliv: "A", Latitude: 46.1, Longitude: 15.1, Aktivan: true},
		{Code: "kz-1", Naziv: "Kišomjer", Sliv: "A", Tezina: broj64(1), Aktivan: true, Vrsta: models.KisomjerStvarni},
		{Code: "k-n1", Naziv: "Neaktivna", Sliv: "A", Tezina: broj64(1)},
		{Code: "kz-2", Naziv: "Ugašeni kišomjer", Sliv: "B", Vrsta: models.KisomjerStvarni},
		{Code: "k-s0", Naziv: "Bez međusliva", Tezina: broj64(1), Aktivan: true},
	}
}

// ulazSPrognozama je izmišljeni ulaz s točkama, kvarovima točaka, letvama
// Vuke i delte u registru i bazom prognoza.
func ulazSPrognozama(t *testing.T) Ulaz {
	t.Helper()
	postaviTrenutak(t)
	u := noviUlaz(t)
	u.Arhiva = novaArhiva(t, punjenje+punjenjeTocaka+satiAlfe())
	dodajKvarove(t, u.Stablo, kvaroviTocaka+kvaroviIzdanja)
	u.Letve = append(u.Letve,
		Letva{Sifra: "vuka", Naziv: "Vuka", Rijeka: "Vuka", Drzava: "HR"},
		Letva{Sifra: "bracevci", Naziv: "Bračevci", Rijeka: "Vuka", Drzava: "HR"},
		Letva{Sifra: "delta", Naziv: "Delta", Rijeka: "Drava", Drzava: "HR"})
	u.Prognoze, u.BezPrognoza = novePrognoze(t, ""), false
	u.Tocke = registarTocaka()
	u.ImaSektor = func(string) bool { return true }
	return u
}

func dodajKvarove(t *testing.T, stablo, retci string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(stablo, "kvarovi.csv"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(retci); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// Paket s prognozama i oborinama: iste datoteke i stupci kao izvoz za rad o
// modelu. Vrijednosti točaka u kvaru ne ulaze ni u kišu međusliva. Satu
// izmjerenog uz prognozu ostaje drugo očitanje kad je bliže u kvaru. Letve
// Vuke i delte dobivaju uloge iz zapisa modela.
func TestSloziPrognozeIOborine(t *testing.T) {
	mapa := t.TempDir()
	sazetak, err := Slozi(context.Background(), ulazSPrognozama(t), mapa)
	if err != nil {
		t.Fatal(err)
	}
	for ime, z := range zeljeneDatoteke() {
		if got := procitaj(t, mapa, ime); got != z {
			t.Errorf("%s:\n%s\nželim:\n%s", ime, got, z)
		}
	}
	imaRetke(t, procitaj(t, mapa, "letve.csv"), "letve.csv",
		"alfa,Alfa,Drava,,HU,vodostaj,TRUE,,TRUE,km 3,\"lanac-ulaz,odvojeni-ulaz\",TRUE",
		"beta,Beta,Drava,1234.5,HR,vodostaj,FALSE,alfa,FALSE,\"rkm 1.234,5\",lanac-cilj,TRUE",
		"bracevci,Bračevci,Vuka,,HR,vodostaj,FALSE,,FALSE,,dnevni-ulaz,FALSE",
		"delta,Delta,Drava,,HR,vodostaj,FALSE,alfa,FALSE,,odvojeni-cilj,FALSE",
		"gama,Gama,Drava,12.345,HR,,FALSE,,TRUE,rkm 12+345,lanac-rezerva-ulaz(delta),FALSE",
		"vuka,Vuka,Vuka,,HR,vodostaj,FALSE,,FALSE,,dnevni-cilj,FALSE")
	if kvarovi := procitaj(t, mapa, "kvarovi.csv"); !strings.Contains(kvarovi,
		"\nk-a2,openmeteo-era5,oborina,1970-01-03T00:00:00Z,1970-01-03T23:59:59Z,,,krivo,rucni\n") ||
		!strings.Contains(kvarovi, "\nk-b1,openmeteo-era5,oborina,1970-01-02T01:00:00Z,1970-01-02T01:00:00Z,,,stoji,rucni\n") {
		t.Errorf("kvarovi.csv bez točaka:\n%s", kvarovi)
	}
	if izvori := procitaj(t, mapa, "izvori.csv"); !strings.Contains(izvori, "\nopenmeteo-era5,0,10,TRUE,reanaliza,\"Open-Meteo, CC BY 4.0\",zadano u programu,TRUE,") ||
		!strings.Contains(izvori, "zadano u programu,TRUE,\"SNOWGRID") || !strings.Contains(izvori, "\nopenmeteo,5,25,TRUE,reanaliza,\"Open-Meteo, CC BY 4.0\",zadano u programu,FALSE,") {
		t.Errorf("izvori.csv bez izvora točaka:\n%s", izvori)
	}
	if sazetak["izdane.csv.gz"] != 6 || sazetak["oborina_tocke_dnevno.csv.gz"] != 13 || sazetak["tocke.csv"] != 4 ||
		sazetak[KljucIzvanRegistra] != 1 || sazetak[KljucOdbijeniZapisi] != 3 || len(sazetak) != 19 {
		t.Errorf("sažetak %v", sazetak)
	}
}

// sloziSDnevnikom slaže paket iz ulaza i vraća sažetak i dnevnik slaganja.
func sloziSDnevnikom(t *testing.T, u Ulaz) (Sazetak, string) {
	t.Helper()
	var dnevnik strings.Builder
	u.Dnevnik = &dnevnik
	sazetak, err := Slozi(context.Background(), u, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return sazetak, dnevnik.String()
}

// Bez sektora letava uloge iz zapisa modela ne gledaju sektor, što paket
// kaže u sažetku i dnevniku slaganja; dnevnik nabraja i zapise koje model
// ne uzima.
func TestSloziBezSektora(t *testing.T) {
	u := ulazSPrognozama(t)
	u.ImaSektor = nil
	sazetak, dnevnik := sloziSDnevnikom(t, u)
	if sazetak[KljucBezSektora] != 1 || !strings.Contains(dnevnik, "sektor letava nije zadan") ||
		!strings.Contains(dnevnik, "model ne uzima zapis letve") {
		t.Errorf("sažetak %v, dnevnik:\n%s", sazetak, dnevnik)
	}
}

// Model ne uzima zapis letve bez sektora ni letve koju zadnje izdanje prije
// snimke računa glavnim računom, a paket to kaže u sažetku i dnevniku.
func TestSloziOdbijeniZapisi(t *testing.T) {
	bezSektora, uIzdanju := ulazSPrognozama(t), ulazSPrognozama(t)
	bezSektora.ImaSektor = func(l string) bool { return l != "delta" }
	uIzdanju.Prognoze = novePrognoze(t, fmt.Sprintf(`INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, model)
		VALUES ('delta', %d, 0, %d, 1, 1, 1, 'dnevni-1')`, h0+1, h0+1))
	for ime, u := range map[string]Ulaz{"bez sektora": bezSektora, "u zadnjem izdanju": uIzdanju} {
		sazetak, dnevnik := sloziSDnevnikom(t, u)
		if sazetak[KljucOdbijeniZapisi] != 4 || !strings.Contains(dnevnik, "model ne uzima zapis letve delta") {
			t.Errorf("delta %s: %v, dnevnik:\n%s", ime, sazetak, dnevnik)
		}
	}
}

// Paket bez prognoza uz zadanu bazu prognoza je greška.
func TestSloziBezPrognozaSBazom(t *testing.T) {
	u := ulazSPrognozama(t)
	u.BezPrognoza = true
	if _, err := Slozi(context.Background(), u, t.TempDir()); !errors.Is(err, ErrBezPrognozaSBazom) {
		t.Errorf("bez prognoza uz bazu: %v", err)
	}
}

// zeljeneDatoteke su datoteke paketa iz ulazSPrognozama, cijele.
func zeljeneDatoteke() map[string]string {
	izdano := utc(h0 * 3600)
	sat := func(h int64) string { return utc((h0 + h) * 3600) }
	return map[string]string{
		"oborina_tocke_dnevno.csv.gz": "code,dan_utc,velicina,vrijednost,izvor,vrsta,tocnost,kakvoca\n" +
			"k-a1,1970-01-01,oborina,10,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a1,1970-01-01,snijeg,6,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a1,1970-01-01,snijeg-na-tlu,20,snowgrid,dnevni,60,reanaliza\n" +
			"k-a1,1970-01-01,temperatura-zraka,-2,openmeteo-era5,srednjak,50,reanaliza\n" +
			"k-a1,1970-01-02,oborina,4,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a1,1970-01-02,snijeg,0,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a1,1970-01-02,temperatura-zraka,5,openmeteo-era5,srednjak,50,reanaliza\n" +
			"k-a1,1970-01-03,oborina,0,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a1,1970-01-03,temperatura-zraka,3,openmeteo-era5,srednjak,60,reanaliza\n" +
			"k-a2,1970-01-01,oborina,5,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a2,1970-01-04,oborina,3,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a3,1970-01-01,oborina,9,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-b1,1970-01-03,oborina,6,openmeteo-era5,zbroj,50,reanaliza\n",
		"oborina_slivovi_dnevno.csv": "sliv,dan_utc,palo_mm,u_model_mm,n_tocaka,udio_tezine\n" +
			"A,1970-01-01,8.75,4.25,2,1\n" +
			"A,1970-01-02,4,10,1,0.75\n" +
			"A,1970-01-03,0,0,1,0.75\n" +
			"A,1970-01-04,,,1,0.25\n" +
			"B,1970-01-03,6,6,1,1\n",
		"tocke.csv": "code,sliv,tezina,visina,pojas,srednja_visina,km2,vrsta,izvor,aktivan,latitude,longitude,napomena,naziv,u_izvozu\n" +
			"k-a1,A,0.75,1500,1000-2000,1800,12.5,izvedeni,openmeteo-era5,TRUE,46.5,14.25,dva retka,Točka A1,TRUE\n" +
			"k-a2,A,0.25,,,,,izvedeni,,TRUE,46,15,,Točka A2,TRUE\n" +
			"k-a3,A,,,,,,izvedeni,,TRUE,46.1,15.1,,Točka A3,TRUE\n" +
			"k-b1,B,1,,,,,izvedeni,,TRUE,45,16,,Točka B1,TRUE\n",
		"izdane.csv.gz": "izdano_utc,letva,velicina,ciljni_utc,doseg_h,prognoza,dolje,gore,model,izmjereno,iz_krivulje,izvan,inacica,prenesena\n" +
			izdano + ",alfa,vodostaj," + sat(1) + ",1,210,200,220,2026-09-21T08:00:00Z,202,FALSE,FALSE,0,FALSE\n" +
			izdano + ",alfa,vodostaj," + sat(2) + ",2,211,201,221,2026-09-21T08:00:00Z,204,FALSE,FALSE,0,FALSE\n" +
			izdano + ",alfa,vodostaj," + sat(5) + ",5,212,202,222,2026-09-21T08:00:00Z,,FALSE,FALSE,0,FALSE\n" +
			sat(1) + ",alfa,vodostaj," + sat(2) + ",1,213,203,223,,204,FALSE,FALSE,0,FALSE\n" +
			izdano + ",beta,protok," + sat(1) + ",1,50,40,60,2026-09-21T08:00:00Z,,TRUE,TRUE,1,FALSE\n" +
			izdano + ",bezdan,vodostaj," + sat(1) + ",1,300,290,310,2026-09-21T08:00:00Z,,FALSE,FALSE,0,TRUE\n",
		"dnevne_izdane.csv": "izdano_utc,letva,dan,ciljni_utc,prognoza,dolje,gore,model,izmjereno_24h,protok,protok_dolje,protok_gore\n" +
			sat(-30) + ",alfa,0," + sat(-30) + ",279,269,289,dnevni-1,,,,\n" +
			izdano + ",alfa,0," + sat(2) + ",,,,dnevni-1,288,,,\n" +
			izdano + ",alfa,1," + sat(3) + ",281,271,291,dnevni-1,,,,\n" +
			sat(1) + ",alfa,0," + sat(1) + ",,,,dnevni-1,291.6521739130435,,,\n",
		"kisa_izdanja.csv": "izdano_utc,sliv,dan,mm\n" +
			izdano + ",A,-1,\n" + izdano + ",A,0,\n" + izdano + ",B,0,3\n" + izdano + ",B,1,4\n" +
			izdano + ",kisomjer:kz-1,-1,\n" + izdano + ",kisomjer:kz-1,0,\n" + izdano + ",kisomjer:kz-2,0,\n",
		"promasaji.csv": "letva,velicina,doseg_h,pomak,rasap,postojanost,slucaja,mjereno\n" +
			"alfa,vodostaj,1,0.5,2.25,3,10,2026-09\n" +
			"alfa,vodostaj,24,-1.5,6,8,9,\n",
		"model_lanac.csv": "letva,inacica,pojas_od,pojas_do,uzvodna,pomak_h,sirina_h,nagib,odsjecak,rasap,velicina,redni,uz_velicina,r,sati,nepovezan,namjesteno_utc\n" +
			"beta,0,0,500,alfa,6,3,0.8,10.5,4.5,vodostaj,0,vodostaj,0.9,720,FALSE,2026-09-21T08:00:00Z\n" +
			"beta,0,0,500,gama,12,1,0.05,10.5,4.5,vodostaj,1,protok,0.9,720,FALSE,2026-09-21T08:00:00Z\n" +
			"beta,1,0,500,alfa,6,1,1,0,0,vodostaj,0,vodostaj,0,0,TRUE,\n",
	}
}

// Kiša međuslivova u paketu ista je kao ona koju prognoza računa iz iste
// arhive (DnevneOborine i UkupneDnevneOborine), kad točke nemaju kvarova.
func TestKisaSlivovaKaoPrognoza(t *testing.T) {
	u := ulazSPrognozama(t)
	u.Stablo = novoStablo(t)
	snijeg := prognoza.PostavkeSnijegaURadu()
	u.Snijeg = &snijeg
	mapa := t.TempDir()
	if _, err := Slozi(context.Background(), u, mapa); err != nil {
		t.Fatal(err)
	}
	var tocke []prognoza.OborinskaTocka
	for _, k := range tockeKise(u.Tocke) {
		tocke = append(tocke, oborinskaTocka(k))
	}
	uModel, err := prognoza.DnevneOborine(u.Arhiva, tocke)
	if err != nil {
		t.Fatal(err)
	}
	palo, err := prognoza.UkupneDnevneOborine(u.Arhiva, tocke)
	if err != nil {
		t.Fatal(err)
	}
	paket := map[string]prognoza.DnevniNiz{}
	for _, r := range strings.Split(strings.TrimSpace(procitaj(t, mapa, "oborina_slivovi_dnevno.csv")), "\n")[1:] {
		p := strings.Split(r, ",")
		for i, stupac := range []string{"palo", "model"} {
			if p[2+i] == "" {
				continue
			}
			kljuc := stupac + prognoza.OborinaKljuc(p[0])
			if paket[kljuc] == nil {
				paket[kljuc] = prognoza.DnevniNiz{}
			}
			paket[kljuc][danIzDatuma(t, p[1])] = parsiraj(t, p[2+i])
		}
	}
	usporedi(t, "palo", paket, palo)
	usporedi(t, "model", paket, uModel)
}

func danIzDatuma(t *testing.T, datum string) int64 {
	t.Helper()
	d, err := time.Parse("2006-01-02", datum)
	if err != nil {
		t.Fatal(err)
	}
	return d.Unix() / sekundiDana
}

func parsiraj(t *testing.T, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func usporedi(t *testing.T, stupac string, paket, prog map[string]prognoza.DnevniNiz) {
	t.Helper()
	broj := 0
	for kljuc, niz := range prog {
		for d, v := range niz {
			broj++
			if p, ima := paket[stupac+kljuc][d]; !ima || math.Abs(p-v) > 1e-9 {
				t.Errorf("%s %s dan %d: paket %v (%v), prognoza %v", stupac, kljuc, d, p, ima, v)
			}
		}
		if len(paket[stupac+kljuc]) != len(niz) {
			t.Errorf("%s %s: paket %v, prognoza %v", stupac, kljuc, paket[stupac+kljuc], niz)
		}
	}
	if broj == 0 {
		t.Errorf("%s: prognoza nema nijednog dana", stupac)
	}
}

// Uz poravnanje zaliha na početku dana je SNOWGRID prethodnog dana; bez
// modela snijega u model ide oborina kakva je pala.
func TestUModelTocke(t *testing.T) {
	n := map[string]map[int64]float64{
		"oborina": {0: 10, 1: 4}, "snijeg": {0: 6, 1: 0}, "temperatura-zraka": {0: -2, 1: 5}, "snijeg-na-tlu": {0: 20},
	}
	p := prognoza.PostavkeSnijega{Ukljucen: true, Topljenje: 3, PoravnajSnowgrid: true}
	if got := uModelTocke(n, p); got[0] != 4 || got[1] != 19 || len(got) != 2 {
		t.Errorf("s poravnanjem %v", got)
	}
	p.PoravnajSnowgrid = false
	if got := uModelTocke(n, p); got[0] != 4 || got[1] != 10 {
		t.Errorf("bez poravnanja %v", got)
	}
	if got := uModelTocke(n, prognoza.PostavkeSnijega{}); got[0] != 10 || got[1] != 4 {
		t.Errorf("bez modela snijega %v", got)
	}
}

// Baza prognoza koja se ne da pročitati zaustavlja slaganje s imenom
// datoteke ili dijela.
func TestSloziPrognozeGreske(t *testing.T) {
	slucajevi := map[string]string{
		"DROP TABLE model_letve; CREATE TABLE model_letve (letva TEXT);": "zapisi modela",
		fmt.Sprintf(`INSERT INTO izdane (letva, velicina, izdano, ciljni, vrijednost, dolje, gore, racunata, izvan, model)
			VALUES ('alfa', 'vodostaj', %d, %d, 'nije broj', 0, 0, 0, 0, 'lanac-1');`, h0, h0+9): "izdane.csv.gz",
		fmt.Sprintf(`INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, model)
			VALUES ('alfa', %d, 2, %d, 'nije broj', 0, 0, 'dnevni-1');`, h0, h0+4): "dnevne_izdane.csv",
		"DROP TABLE kisa_izdanja;":            "kisa_izdanja.csv",
		"UPDATE kisa_izdanja SET mm = 'x';":   "kisa_izdanja.csv",
		"DROP TABLE promasaji;":               "zapisi modela",
		"UPDATE promasaji SET slucaja = 'x';": "zapisi modela",
		`DROP TABLE promasaji; CREATE VIEW promasaji AS SELECT 'l' letva, 'vodostaj' velicina, 1 doseg_h, 0.0 pomak,
			1.0 rasap, 1.0 postojanost, 1 slucaja, json_extract('x', '$') mjereno;`: "promasaji.csv",
		"ALTER TABLE pojasi DROP COLUMN namjesteno;": "model_lanac.csv",
		"UPDATE ulazi SET redni = 'x' || redni;":     "model_lanac.csv",
	}
	for dodatno, zeli := range slucajevi {
		u := ulazSPrognozama(t)
		u.Prognoze = novePrognoze(t, dodatno)
		if _, err := Slozi(context.Background(), u, t.TempDir()); err == nil || !strings.Contains(err.Error(), zeli) {
			t.Errorf("%s: %v", dodatno, err)
		}
	}
}

// Dijelovi koje cijeli paket ne dotakne: arhiva bez spojenog niza pri
// čitanju točke i izmjerenog, otkazano slaganje i zatvorena baza prognoza.
func TestPrognozeIOborineDijelovi(t *testing.T) {
	ctx := context.Background()
	p, err := noviPisac(t.TempDir(), "proba.csv", "a")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := novaArhiva(t, punjenje+punjenjeTocaka+"DROP TABLE spoj;").BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // test samo čita
	ptx, err := novePrognoze(t, "").BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer ptx.Rollback() // test samo čita
	s := &slaganje{ctx: ctx, q: tx, pq: ptx, satSnimke: satSnimkeProbe, ob: noveOborineTocaka(), uIzvozu: map[string]bool{},
		poNizu: map[kljucNiza][]arhiva.KvarPrograma{{"k-a1", "oborina"}: {{Letva: "k-a1", Izvor: "x"}}}}
	s.ob.kodovi, s.ob.letve["k-a1"] = []string{"k-a1"}, true
	if err := s.oborinaTocaka(p); err == nil || !strings.Contains(err.Error(), "točka k-a1: k-a1 oborina") {
		t.Errorf("točka bez spojenog niza: %v", err)
	}
	for ime, pisi := range map[string]func(*pisac) error{"izdane": s.izdane, "dnevne": s.dnevneIzdane} {
		if err := pisi(p); err == nil || !strings.Contains(err.Error(), "izmjereno alfa vodostaj") {
			t.Errorf("%s bez spojenog niza: %v", ime, err)
		}
	}
	otkazano, stani := context.WithCancel(ctx)
	stani()
	s.ctx = otkazano
	if err := s.oborinaTocaka(p); !errors.Is(err, context.Canceled) {
		t.Errorf("otkazano: %v", err)
	}
	zatvorena, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	_ = zatvorena.Close() // baza namjerno zatvorena
	u := ulazSPrognozama(t)
	u.Prognoze = zatvorena
	if _, err := Slozi(ctx, u, t.TempDir()); err == nil || !strings.Contains(err.Error(), "baza prognoza") {
		t.Errorf("zatvorena baza prognoza: %v", err)
	}
}

// Izmjereno uz prognozu isti je satni niz koji model čita iz arhive, kad
// popis kvarova niz ne pogađa.
func TestIzmjerenoKaoModel(t *testing.T) {
	ctx := context.Background()
	arh := novaArhiva(t, punjenje+satiAlfe())
	tx, err := arh.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // test samo čita
	bezGranice := int64(math.MinInt64)
	s := &slaganje{ctx: ctx, q: tx, izmjerenoOd: &bezGranice}
	m, err := s.izmjereniNiz("alfa", "vodostaj")
	if err != nil {
		t.Fatal(err)
	}
	model, err := prognoza.NizIzArhive(arh, "alfa", "vodostaj")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.sati) != len(model) || len(model) < 20 {
		t.Fatalf("paket %d sati, model %d", len(m.sati), len(model))
	}
	for h, v := range model {
		if m.sati[h] != v {
			t.Errorf("sat %d: paket %v, model %v", h, m.sati[h], v)
		}
	}
	if m.zadnji != h0+2 {
		t.Errorf("zadnji sat %d", m.zadnji)
	}
	if ponovno, err := s.izmjereniNiz("alfa", "vodostaj"); err != nil || ponovno != m {
		t.Errorf("isti niz nije zapamćen: %v", err)
	}
}

// Izmjereno se čita od dana prije najranijeg ciljnog sata dnevnih izdanja,
// uz rupu koju srednjak smije premostiti; bez dnevnih izdanja od početka
// izdanja satnog lanca.
func TestPocetakIzmjerenog(t *testing.T) {
	ctx := context.Background()
	arh := novaArhiva(t, punjenje+satiAlfe())
	tx, err := arh.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // test samo čita
	for ime, s := range map[string]struct {
		dodatno string
		zeli    int64
	}{
		"dnevna izdanja":   {"", h0 - 30 - 24 - prognoza.NajveciRazmak},
		"bez dnevnih":      {"DELETE FROM dnevne;", h0 - 24 - prognoza.NajveciRazmak},
		"rano, bez zapisa": {fmt.Sprintf("INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, model) VALUES ('alfa', %d, 0, %d, 1, 0, 2, 'm');", h0-90, h0-90), h0 - 30 - 24 - prognoza.NajveciRazmak},
		"poslije satnog":   {"DELETE FROM dnevne WHERE ciljni < " + strconv.FormatInt(h0+1, 10) + ";", h0 - 24 - prognoza.NajveciRazmak},
	} {
		ptx := snimkaPrognoza(t, novePrognoze(t, s.dodatno))
		sl := &slaganje{ctx: ctx, q: tx, pq: ptx, satSnimke: satSnimkeProbe}
		od, err := sl.pocetakIzmjerenog()
		if zeli := (s.zeli-rubRekonstrukcije())*3600 - 1800; err != nil || od != zeli {
			t.Errorf("%s: od %d (želim %d), %v", ime, od, zeli, err)
		}
	}
	sl := &slaganje{ctx: ctx, q: tx, pq: snimkaPrognoza(t, novePrognoze(t, "")), satSnimke: satSnimkeProbe}
	od := (h0 - 5) * 3600
	sl.izmjerenoOd = &od
	m, err := sl.izmjereniNiz("alfa", "vodostaj")
	if err != nil || len(m.sati) != 8 {
		t.Fatalf("izmjereno od h0−5: %d sati, %v", len(m.sati), err)
	}
	ptx := snimkaPrognoza(t, novePrognoze(t, ""))
	_ = ptx.Rollback() // zatvorena snimka
	sl = &slaganje{ctx: ctx, q: tx, pq: ptx, satSnimke: satSnimkeProbe}
	if _, err := sl.izmjereniNiz("alfa", "vodostaj"); err == nil || !strings.Contains(err.Error(), "najraniji ciljni sat") {
		t.Errorf("zatvorena snimka prognoza: %v", err)
	}
}

// Očitanje izmjerenog koje popis kvarova pogađa ne ulazi u niz, ali ostaje
// među očitanjima kakva je model imao, označeno kao loše.
func TestIzmjerenoBiljeziKvar(t *testing.T) {
	ctx := context.Background()
	tx, err := novaArhiva(t, punjenje+satiAlfe()).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // test samo čita
	bezGranice := int64(math.MinInt64)
	kvar := time.Unix((h0-5)*3600, 0)
	s := &slaganje{ctx: ctx, q: tx, izmjerenoOd: &bezGranice, kvarniDani: map[danNiza]bool{}, satiKvara: map[satNiza]bool{},
		poNizu: map[kljucNiza][]arhiva.KvarPrograma{{"alfa", "vodostaj"}: {{Letva: "alfa", Izvor: "geolux", Od: kvar, Do: &kvar}}}}
	m, err := s.izmjereniNiz("alfa", "vodostaj")
	if err != nil {
		t.Fatal(err)
	}
	_, uNizu := m.sati[h0-5]
	if got := []bool{uNizu, m.los(h0 - 5), m.los(h0 - 4)}; !slices.Equal(got, []bool{false, true, false}) {
		t.Errorf("u nizu, loš, idući sat loš: %v", got)
	}
}

// imaRetke javlja svaki redak koji datoteka nema.
func imaRetke(t *testing.T, sadrzaj, ime string, retci ...string) {
	t.Helper()
	for _, redak := range retci {
		if !strings.Contains(sadrzaj, "\n"+redak+"\n") {
			t.Errorf("%s nema %q:\n%s", ime, redak, sadrzaj)
		}
	}
}

// snimkaPrognoza otvara snimku baze prognoza samo za čitanje.
func snimkaPrognoza(t *testing.T, db *sql.DB) *sql.Tx {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() }) // snimka samo čita
	return tx
}

// Međusliv dobiva dan kad točke s podatkom nose barem pola težine, kao u
// prognozi.
func TestKisaSlivovaPolaTezine(t *testing.T) {
	mapa := t.TempDir()
	p, err := noviPisac(mapa, "kisa.csv", "a")
	if err != nil {
		t.Fatal(err)
	}
	s := &slaganje{ob: noveOborineTocaka()}
	s.ob.tezina["C"] = 2
	s.ob.dani["C"] = map[int64]danSliva{0: {palo: 3, uModel: 2, tezina: 1, tocaka: 1}, 1: {palo: 3, uModel: 2, tezina: 0.999, tocaka: 1}}
	if err := s.kisaSlivova(p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.zatvori(); err != nil {
		t.Fatal(err)
	}
	if got := procitaj(t, mapa, "kisa.csv"); got != "a\nC,1970-01-01,3,2,1,0.5\nC,1970-01-02,,,1,0.4995\n" {
		t.Errorf("kisa.csv %q", got)
	}
}

// Redak s vremenom siječe razdoblje i na rubu; redak bez početka vrijedi od
// uvijek, redak bez kraja traje, a redak s rasponom vrijednosti nema vremena.
func TestSijece(t *testing.T) {
	sat := func(h int64) time.Time { return time.Unix(h*3600, 0) }
	do := func(h int64) *time.Time { k := sat(h); return &k }
	jedan := 1.0
	for ime, s := range map[string]struct {
		r    arhiva.KvarPrograma
		zeli bool
	}{
		"unutra":            {arhiva.KvarPrograma{Od: sat(12), Do: do(13)}, true},
		"na početku":        {arhiva.KvarPrograma{Od: sat(5), Do: do(10)}, true},
		"na kraju":          {arhiva.KvarPrograma{Od: sat(24), Do: do(30)}, true},
		"prije":             {arhiva.KvarPrograma{Od: sat(5), Do: do(9)}, false},
		"poslije":           {arhiva.KvarPrograma{Od: sat(25), Do: do(30)}, false},
		"bez početka":       {arhiva.KvarPrograma{Do: do(11)}, true},
		"bez početka prije": {arhiva.KvarPrograma{Do: do(9)}, false},
		"traje":             {arhiva.KvarPrograma{Od: sat(20)}, true},
		"traje poslije":     {arhiva.KvarPrograma{Od: sat(25)}, false},
		"uvijek":            {arhiva.KvarPrograma{}, true},
		"raspon":            {arhiva.KvarPrograma{Najmanje: &jedan}, false},
		"gornja granica":    {arhiva.KvarPrograma{Od: sat(12), Do: do(13), Najvise: &jedan}, false},
	} {
		if got := sijece(s.r, 10*3600, 24*3600); got != s.zeli {
			t.Errorf("%s: %v", ime, got)
		}
	}
}
