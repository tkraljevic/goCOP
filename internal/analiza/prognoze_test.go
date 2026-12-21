package analiza

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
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
// u kojem je sat u kvaru.
const punjenjeTocaka = `
INSERT INTO nizovi (id, zona, sliv, letva, izvor, velicina, vrsta, po_danu) VALUES
	(10, 'UTC', 'drava', 'k-a1', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(11, 'UTC', 'drava', 'k-a1', 'openmeteo-era5', 'snijeg', 'zbroj', 1),
	(12, 'UTC', 'drava', 'k-a1', 'openmeteo-era5', 'temperatura-zraka', 'srednjak', 1),
	(13, 'UTC', 'drava', 'snowgrid-k-a1', 'snowgrid', 'snijeg-na-tlu', 'dnevni', 1),
	(14, 'UTC', 'drava', 'k-a2', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(15, 'UTC', 'drava', 'k-b1', 'openmeteo-era5', 'oborina', 'zbroj', 1),
	(16, 'UTC', 'drava', 'k-x9', 'openmeteo-era5', 'oborina', 'zbroj', 1);
INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (14, 0, 5), (14, 172800, 2);
INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES
	('k-a1', 'oborina', 'dnevni', 0, 10, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'oborina', 'dnevni', 86400, 4, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'oborina', 'dnevni', 172800, 0, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'snijeg', 'dnevni', 0, 6, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'snijeg', 'dnevni', 86400, 0, 'openmeteo-era5', 'zbroj', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 0, -2, 'openmeteo-era5', 'srednjak', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 86400, 5, 'openmeteo-era5', 'srednjak', 50),
	('k-a1', 'temperatura-zraka', 'dnevni', 172800, 3, 'openmeteo-era5', 'srednjak', 50),
	('snowgrid-k-a1', 'snijeg-na-tlu', 'dnevni', 0, 20, 'snowgrid', 'dnevni', 60),
	('k-a2', 'oborina', 'dnevni', 0, 5, 'openmeteo-era5', 'zbroj', 50),
	('k-a2', 'oborina', 'dnevni', 172800, 2, 'openmeteo-era5', 'zbroj', 50),
	('k-a2', 'oborina', 'dnevni', 259200, 3, 'openmeteo-era5', 'zbroj', 50),
	('k-b1', 'oborina', 'satni', 90000, 8, 'openmeteo-era5', 'zbroj', 50),
	('k-b1', 'oborina', 'dnevni', 86400, 8, 'openmeteo-era5', 'zbroj', 50),
	('k-b1', 'oborina', 'dnevni', 172800, 6, 'openmeteo-era5', 'zbroj', 50),
	('k-x9', 'oborina', 'dnevni', 0, 1, 'openmeteo-era5', 'zbroj', 50);
`

// kvaroviTocaka su retci ručnog popisa za točke: zapis k-a2 3. 1. i sat
// k-b1 2. 1. u 01 UTC. Popis vrijeme Open-Meteo čita u UTC-u.
const kvaroviTocaka = "k-a2;openmeteo-era5;oborina;1970-01-03;1970-01-03;;;krivo\n" +
	"k-b1;openmeteo-era5;oborina;1970-01-02 01:00;1970-01-02 01:00;;;stoji\n"

// h0 je sat prvog dana zapisanih izdanja.
var h0 = pocetakIzdanih.Unix() / 3600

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

// zapisiModela: dnevni model Vuke i odvojeni račun delte iz zapisa, te
// zapis koji se ne da pročitati.
var zapisiModela = map[string]string{
	"vuka":    `{"letva":"vuka","metoda":"dnevni","velicina":"vodostaj","dnevni":{"ulazi":["bracevci","hu:mohacs",""],"slivovi":["V"]}}`,
	"delta":   `{"letva":"delta","metoda":"lanac","velicina":"protok","racun":{"ulazi":["alfa:protok"]}}`,
	"hrastin": `{`,
}

// punjenjePrognoza su izdanja oko h0. Izdanje h0 ima dvije verzije, a
// izdanje h0+1 nema zapisa izdanja.
func punjenjePrognoza(t *testing.T, db *sql.DB) {
	t.Helper()
	upisi := []struct {
		upit string
		args []any
	}{
		{`INSERT INTO izdanja (izdano, verzija, nastalo, model) VALUES (?, 1, 0, '2026-09-20T10:00:00+02:00'),
			(?, 2, 0, '2026-09-21T10:00:00+02:00')`, []any{h0, h0}},
		{`INSERT INTO izdane (letva, velicina, izdano, ciljni, vrijednost, dolje, gore, racunata, izvan, model) VALUES
			('alfa', 'vodostaj', ?, ?, 210, 200, 220, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 211, 201, 221, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 212, 202, 222, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 213, 203, 223, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 214, 204, 224, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 215, 205, 225, 0, 0, 'lanac-1'),
			('alfa', 'vodostaj', ?, ?, 216, 206, 226, 0, 0, 'dnevni'),
			('beta', 'protok', ?, ?, 50, 40, 60, 1, 1, 'lanac-1'),
			('bezdan', 'vodostaj', ?, ?, 300, 290, 310, 0, 0, 'lanac-1')`,
			[]any{h0, h0 + 1, h0, h0 + 2, h0, h0 + 5, h0 + 1, h0 + 2, h0, h0, h0 - 24, h0 - 23, h0, h0 + 3, h0, h0 + 1, h0, h0 + 1}},
		{`INSERT INTO izbor (izdano, letva, inacica) VALUES (?, 'beta', 1)`, []any{h0}},
		{`INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, protok, protok_dolje, protok_gore, model) VALUES
			('alfa', ?, 0, ?, 279, 269, 289, NULL, NULL, NULL, 'dnevni-1'),
			('alfa', ?, 0, ?, 280, 270, 290, 10, 9, 11, 'dnevni-1'),
			('alfa', ?, 1, ?, 281, 271, 291, NULL, NULL, NULL, 'dnevni-1')`,
			[]any{h0 - 12, h0 - 10, h0, h0 + 2, h0, h0 + 3}},
		{`INSERT INTO kisa_izdanja (izdano, verzija, sliv, dan, mm) VALUES (?, 1, 'oborina:A', 0, 1.5),
			(?, 2, 'oborina:A', 0, 2.5), (?, 2, 'oborina:A', -1, 0.5), (?, 2, 'oborina:B', 1, 4)`, []any{h0, h0, h0, h0}},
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
	for l, z := range zapisiModela {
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
		{Code: "k-s0", Naziv: "Bez međusliva", Tezina: broj64(1), Aktivan: true},
	}
}

// ulazSPrognozama je izmišljeni ulaz s točkama, kvarovima točaka, letvama
// Vuke i delte u registru i bazom prognoza.
func ulazSPrognozama(t *testing.T) Ulaz {
	t.Helper()
	u := noviUlaz(t)
	u.Arhiva = novaArhiva(t, punjenje+punjenjeTocaka+satiAlfe())
	dodajKvarove(t, u.Stablo, kvaroviTocaka)
	u.Letve = append(u.Letve,
		Letva{Sifra: "vuka", Naziv: "Vuka", Rijeka: "Vuka", Drzava: "HR"},
		Letva{Sifra: "bracevci", Naziv: "Bračevci", Rijeka: "Vuka", Drzava: "HR"},
		Letva{Sifra: "delta", Naziv: "Delta", Rijeka: "Drava", Drzava: "HR"})
	u.Prognoze = novePrognoze(t, "")
	u.Tocke = registarTocaka()
	u.Snijeg = prognoza.ZadanePostavkeSnijega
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
	letve := procitaj(t, mapa, "letve.csv")
	for _, redak := range []string{
		"alfa,Alfa,Drava,,HU,vodostaj,TRUE,,TRUE,km 3,\"lanac-ulaz,odvojeni-ulaz\",TRUE",
		"bracevci,Bračevci,Vuka,,HR,vodostaj,FALSE,,FALSE,,dnevni-ulaz,FALSE",
		"delta,Delta,Drava,,HR,protok,FALSE,alfa:protok,FALSE,,odvojeni-cilj,FALSE",
		"vuka,Vuka,Vuka,,HR,vodostaj,FALSE,,FALSE,,dnevni-cilj,FALSE",
	} {
		if !strings.Contains(letve, "\n"+redak+"\n") {
			t.Errorf("letve.csv nema %q:\n%s", redak, letve)
		}
	}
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
		sazetak[KljucIzvanRegistra] != 0 || len(sazetak) != 18 {
		t.Errorf("sažetak %v", sazetak)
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
			"k-a1,1970-01-03,temperatura-zraka,3,openmeteo-era5,srednjak,50,reanaliza\n" +
			"k-a2,1970-01-01,oborina,5,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-a2,1970-01-04,oborina,3,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-b1,1970-01-03,oborina,6,openmeteo-era5,zbroj,50,reanaliza\n" +
			"k-x9,1970-01-01,oborina,1,openmeteo-era5,zbroj,50,reanaliza\n",
		"oborina_slivovi_dnevno.csv": "sliv,dan_utc,palo_mm,u_model_mm,n_tocaka,udio_tezine\n" +
			"A,1970-01-01,8.75,4.25,2,1\n" +
			"A,1970-01-02,4,10,1,0.75\n" +
			"A,1970-01-03,0,0,1,0.75\n" +
			"A,1970-01-04,,,1,0.25\n" +
			"B,1970-01-03,6,6,1,1\n",
		"tocke.csv": "code,sliv,tezina,visina,pojas,srednja_visina,km2,vrsta,izvor,aktivan,latitude,longitude,napomena,naziv,u_izvozu\n" +
			"k-a1,A,0.75,1500,1000-2000,1800,12.5,izvedeni,openmeteo-era5,TRUE,46.5,14.25,dva retka,Točka A1,TRUE\n" +
			"k-a2,A,0.25,,,,,izvedeni,,TRUE,46,15,,Točka A2,TRUE\n" +
			"k-a3,A,,,,,,izvedeni,,TRUE,46.1,15.1,,Točka A3,FALSE\n" +
			"k-b1,B,1,,,,,izvedeni,,TRUE,45,16,,Točka B1,TRUE\n",
		"izdane.csv.gz": "izdano_utc,letva,velicina,ciljni_utc,doseg_h,prognoza,dolje,gore,model,izmjereno,iz_krivulje,izvan,inacica,prenesena\n" +
			izdano + ",alfa,vodostaj," + sat(1) + ",1,210,200,220,2026-09-21T08:00:00Z,202,FALSE,FALSE,0,FALSE\n" +
			izdano + ",alfa,vodostaj," + sat(2) + ",2,211,201,221,2026-09-21T08:00:00Z,204,FALSE,FALSE,0,FALSE\n" +
			izdano + ",alfa,vodostaj," + sat(5) + ",5,212,202,222,2026-09-21T08:00:00Z,,FALSE,FALSE,0,FALSE\n" +
			sat(1) + ",alfa,vodostaj," + sat(2) + ",1,213,203,223,,204,FALSE,FALSE,0,FALSE\n" +
			izdano + ",beta,protok," + sat(1) + ",1,50,40,60,2026-09-21T08:00:00Z,,TRUE,TRUE,1,FALSE\n" +
			izdano + ",bezdan,vodostaj," + sat(1) + ",1,300,290,310,2026-09-21T08:00:00Z,,FALSE,FALSE,0,TRUE\n",
		"dnevne_izdane.csv": "izdano_utc,letva,dan,ciljni_utc,prognoza,dolje,gore,model,izmjereno_24h,protok,protok_dolje,protok_gore\n" +
			sat(-12) + ",alfa,0," + sat(-10) + ",279,269,289,dnevni-1,,,,\n" +
			izdano + ",alfa,0," + sat(2) + ",280,270,290,dnevni-1,288,10,9,11\n" +
			izdano + ",alfa,1," + sat(3) + ",281,271,291,dnevni-1,,,,\n",
		"kisa_izdanja.csv": "izdano_utc,sliv,dan,mm\n" +
			izdano + ",A,-1,0.5\n" + izdano + ",A,0,2.5\n" + izdano + ",B,1,4\n",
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
	u.Snijeg = prognoza.PostavkeSnijegaURadu()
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

// Uloge iz zapisa: dnevni cilj i ulazi bez mađarske prognoze i praznog
// mjesta, dnevni zapis bez bloka samo kao cilj, odvojeni račun s ulazima i
// veličinom iz zapisa, a letva glavnog lanca ostaje kakva je. Uloge iz
// programa se ne mijenjaju.
func TestUlogeSaZapisima(t *testing.T) {
	glavna := prognoza.Tokovi[0].Racuni[0].Letva
	program := map[string]prognoza.UlogaLetve{
		"alfa": {Uloge: make([]string, 1, 4)},
		"gama": {Velicina: "vodostaj", Uloge: []string{"lanac-cilj"}},
		glavna: {Uloge: []string{"lanac-cilj"}},
	}
	program["alfa"].Uloge[0] = "lanac-ulaz"
	zapisi := map[string]prognoza.ZapisLetve{
		"vuka":      {Letva: "vuka", Metoda: prognoza.MetodaDnevni, Dnevni: []byte(`{"ulazi":["alfa","hu:x","",""]}`)},
		"beketinci": {Letva: "beketinci", Metoda: prognoza.MetodaDnevni},
		"gama":      {Letva: "gama", Metoda: prognoza.MetodaLanac, Velicina: "protok", Racun: prognoza.RacunLetve{Ulazi: []string{" alfa : protok"}}},
		glavna:      {Letva: glavna, Metoda: prognoza.MetodaLanac, Racun: prognoza.RacunLetve{Ulazi: []string{"nova"}}},
	}
	out := ulogeSaZapisima(program, zapisi)
	zeli := map[string]string{
		"alfa":      "lanac-ulaz,odvojeni-ulaz,dnevni-ulaz",
		"vuka":      "dnevni-cilj",
		"beketinci": "dnevni-cilj",
		"gama":      "lanac-cilj,odvojeni-cilj",
		glavna:      "lanac-cilj",
	}
	for l, z := range zeli {
		if got := strings.Join(out[l].Uloge, ","); got != z {
			t.Errorf("%s: %q, želim %q", l, got, z)
		}
	}
	if _, ima := out["nova"]; ima || len(out) != len(zeli) {
		t.Errorf("uloge %v", out)
	}
	if g := out["gama"]; g.Velicina != "vodostaj" || strings.Join(g.Ulazi, ",") != " alfa : protok" {
		t.Errorf("gama %+v", g)
	}
	if strings.Join(program["alfa"].Uloge[:2], ",") != "lanac-ulaz," || len(program["gama"].Uloge) != 1 {
		t.Errorf("uloge programa su se promijenile: %v", program)
	}
	if got := ulogeSaZapisima(nil, map[string]prognoza.ZapisLetve{"vuka": zapisi["vuka"]}); len(got) != 2 {
		t.Errorf("bez uloga programa: %v", got)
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
		"DROP TABLE kisa_izdanja;": "kisa_izdanja.csv",
		"DROP TABLE promasaji;":    "promasaji.csv",
		"DROP TABLE ulazi;":        "model_lanac.csv",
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
	s := &slaganje{ctx: ctx, q: tx, pq: ptx, ob: noveOborineTocaka(), uIzvozu: map[string]bool{},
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
	s.u.Prognoze, s.ctx = zatvorena, ctx
	if err := s.izSnimkePrognoza(); err == nil {
		t.Error("zatvorena baza prognoza prošla")
	}
	if err := s.ucitajUloge(); err == nil || !strings.Contains(err.Error(), "zapisi modela") {
		t.Errorf("uloge iz zatvorene baze: %v", err)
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
	s := &slaganje{ctx: ctx, q: tx}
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
	s.ob.dani["C"] = map[int64]*danSliva{0: {palo: 3, uModel: 2, tezina: 1, tocaka: 1}, 1: {palo: 3, uModel: 2, tezina: 0.999, tocaka: 1}}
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
