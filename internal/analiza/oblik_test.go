package analiza

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

func TestOblikVrijednosti(t *testing.T) {
	jedan := 1.5
	slucajevi := [][2]string{
		{rkm("rkm 1.234,56"), "1234.56"},
		{rkm(" rkm 123+456 "), "123.456"},
		{rkm("rkm 12,345"), "12.345"},
		{rkm("rkm 12.5"), "12.5"},
		{rkm("rkm 1.234"), "1234"},
		{rkm("rkm x+1"), ""},
		{rkm("rkm 1+y"), ""},
		{rkm("rkm abc"), ""},
		{rkm("km 3"), ""},
		{pbroj(nil), ""},
		{pbroj(&jedan), "1.5"},
		{vrijeme(time.Time{}), ""},
		{vrijeme(time.Unix(7200, 0)), "1970-01-01T02:00:00Z"},
		{krajKvara(nil), ""},
		{danPo(false, "UTC"), "utc"},
		{danPo(true, "UTC"), "izvor"},
		{danPo(true, "Europe/Zagreb"), "lokalni"},
		{jedanRed(" a\n  b "), "a b"},
		{decimalnaTocka("1.234,5"), "1234.5"},
		{decimalnaTocka("0.84"), "0.84"},
	}
	for i, c := range slucajevi {
		if c[0] != c[1] {
			t.Errorf("%d: %q, želim %q", i, c[0], c[1])
		}
	}
	for ulaz, zeli := range map[string]string{"": "", "1,5": "1.5", "1.234,5": "1234.5", "250,0": "250.0", "12": "12"} {
		if got, err := tocka(ulaz); err != nil || got != zeli {
			t.Errorf("tocka(%q) = %q, %v", ulaz, got, err)
		}
	}
	if _, err := tocka("1,2,3"); err == nil {
		t.Error("tocka(1,2,3) bez greške")
	}
	for vel, zeli := range map[string]string{"kota": "kota", "protok": "protok vodostaj", "": "vodostaj protok", "vodostaj": "vodostaj protok"} {
		if got := redVelicina(vel); joinRazmak(got) != zeli {
			t.Errorf("%q: %v", vel, got)
		}
	}
}

func joinRazmak(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += " "
		}
		out += v
	}
	return out
}

// Svaki zadani izvor programa ima očekivanu kakvoću; za izvor cop satni niz i
// srednjak nose „izmjereno”, a jutarnji niz „rucno”, dok svi ostali izvori
// ostaju jednaki bez obzira na vrstu niza.
func TestKakvocaZadanihIzvora(t *testing.T) {
	ocekivane := map[string]string{
		"his2000": "ovjereno", "his2000-cs": "ovjereno", "his2000-spojeno": "ovjereno",
		"his2000-ukinuta-nizv": "ovjereno", "his2000-ukinuto": "ovjereno",
		"vituki": "ovjereno", "vizugy-ddvizig": "ovjereno",
		"arso": "ovjereno", "arso-borl": "ovjereno", "arso-borl-i": "ovjereno",
		"ehyd": "ovjereno", "gkd": "ovjereno", "danubehis": "ovjereno", "rhmz": "ovjereno",
		"openmeteo-era5": "reanaliza", "openmeteo-era5land": "reanaliza",
		"openmeteo-cerra": "reanaliza", "openmeteo": "reanaliza", "snowgrid": "reanaliza",
		"hibrid-era5": "popunjeno", "preracun-bezdan": "preracunato",
		"cop-rucno": "rucno", "cop": "izmjereno",
		"letva-dhmz": "izmjereno", "letva-hv": "izmjereno",
		"geolux-seba": "izmjereno", "geolux": "izmjereno", "geolux-radar": "izmjereno",
		"pegelonline": "izmjereno", "viadonau": "izmjereno", "hep-he-dubrava": "izmjereno",
		"kisomjer-dhmz": "izmjereno", "kisomjer-pljusak": "izmjereno", "kisomjer-danubehis": "izmjereno",
		"geolux-uzivo": "izmjereno", "hv-uzivo": "izmjereno", "mletva-uzivo": "izmjereno",
		"rhmz-uzivo": "izmjereno", "arso-uzivo": "izmjereno", "ehyd-uzivo": "izmjereno",
		"gkd-uzivo": "izmjereno", "shmu-uzivo": "izmjereno", "noel-uzivo": "izmjereno",
	}
	zadani := arhiva.ZadaniIzvori()
	if len(zadani) != len(ocekivane) {
		t.Fatalf("zadani izvori (%d) ne poklapaju tablicu u testu (%d)", len(zadani), len(ocekivane))
	}
	for _, i := range zadani {
		zeli, ima := ocekivane[i.Naziv]
		if !ima {
			t.Errorf("izvor %s nedostaje u očekivanim kakvoćama", i.Naziv)
			continue
		}
		provjeriKakvocuIzvora(t, i.Naziv, zeli)
	}
	slucajevi := map[string][2]string{
		"geolux-kvar":          {"u_kvaru", "podaci Hrvatskih voda"},
		"arso-uzivo":           {"izmjereno", "licenca nepoznata"},
		"mletva-uzivo":         {"izmjereno", "licenca nepoznata"},
		"rhmz-uzivo":           {"izmjereno", "RHMZ Srbije, prema dogovoru s RHMZ-om"},
		"hv-uzivo":             {"izmjereno", "podaci Hrvatskih voda"},
		"shmu-uzivo":           {"izmjereno", "SHMÚ, bez suglasnosti SHMÚ-a samo za vlastite potrebe"},
		"ehyd-uzivo":           {"izmjereno", "eHYD, CC BY 4.0, Datenquelle: ehyd.gv.at"},
		"hv-uzivo-ispravljeno": {"ispravljeno", "podaci Hrvatskih voda"},
		"preracun-cop":         {"preracunato", "ručno očitanje upisano u programu, preračunato krivuljom; podaci Hrvatskih voda"},
		"preracun-era5-sliv":   {"preracunato", "izvedeno iz ERA5 (Open-Meteo, CC BY 4.0) i kišomjera, pa nosi i uvjete tih kišomjera"},
		"preracun-gorican":     {"preracunato", "izvedeno iz niza druge letve, pa nosi uvjete izvora tog niza"},
		"sasvim-novi":          {"", "licenca nepoznata"},
	}
	for izvor, zeli := range slucajevi {
		if k, l := kakvoca(izvor, "satni"), licenca(izvor); k != zeli[0] || l != zeli[1] {
			t.Errorf("%s: %q, %q", izvor, k, l)
		}
	}
	if got := napomenaIzvora(arhiva.Izvor{Naziv: "cop", Napomena: "vlastita\nbilješka"}); got != "vlastita bilješka; "+napomenaCop {
		t.Errorf("napomenaIzvora(cop s tekstom) = %q", got)
	}
}

// provjeriKakvocuIzvora provjerava kakvoću izvora kroz sve vrste nizova; jedino
// izvor cop mijenja oznaku na „rucno” za jutarnji niz.
func provjeriKakvocuIzvora(t *testing.T, izvor, osnovna string) {
	t.Helper()
	for _, vrsta := range []string{"", "satni", "srednjak", "jutarnji"} {
		zeli := osnovna
		if izvor == "cop" && vrsta == "jutarnji" {
			zeli = "rucno"
		}
		if got := kakvoca(izvor, vrsta); got != zeli {
			t.Errorf("%s (%q): %q, želim %q", izvor, vrsta, got, zeli)
		}
	}
}

func TestPostavkaIzvora(t *testing.T) {
	zadani := map[string]arhiva.Izvor{"a": {Naziv: "a", Tocnost: 5, Red: 20, Ukljucen: true}}
	slucajevi := map[string]arhiva.Izvor{
		"zadano u programu":                   {Naziv: "a", Tocnost: 5, Red: 20, Ukljucen: true},
		"postavka ovog računala":              {Naziv: "a", Tocnost: 5, Red: 20},
		"nije među zadanim izvorima programa": {Naziv: "b"},
	}
	for zeli, i := range slucajevi {
		if got := postavka(i, zadani); got != zeli {
			t.Errorf("%+v: %q", i, got)
		}
	}
}

// Satni niz izvora cop (i iz njega izveden dnevni srednjak) nosi „izmjereno”,
// jutarnji niz izvora cop i svi nizovi izvora cop-rucno nose „rucno”, a
// izvori.csv to opisuje uz izvor cop.
func TestKakvocaCopUPaketu(t *testing.T) {
	programProbe(t)
	sqlCop := `
INSERT INTO nizovi (id, zona, sliv, letva, izvor, velicina, vrsta, po_danu) VALUES
	(1, 'Europe/Zagreb', 'drava', 'alfa', 'cop', 'vodostaj', 'satni', 0),
	(2, 'Europe/Zagreb', 'drava', 'alfa', 'cop', 'vodostaj', 'jutarnji', 1),
	(3, 'Europe/Zagreb', 'drava', 'alfa', 'cop-rucno', 'vodostaj', 'satni', 0),
	(4, 'Europe/Zagreb', 'drava', 'alfa', 'cop-rucno', 'vodostaj', 'jutarnji', 1);
INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (2, 0, 110), (4, 86400, 115);
INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor, vrsta, tocnost) VALUES
	('alfa', 'vodostaj', 'satni', 32400, 101, 'cop', 'trenutna', 3),
	('alfa', 'vodostaj', 'satni', 36000, 102, 'cop-rucno', 'trenutna', 1),
	('alfa', 'vodostaj', 'dnevni', 0, 110, 'cop', 'jutarnji', 3),
	('alfa', 'vodostaj', 'dnevni', 86400, 115, 'cop-rucno', 'jutarnji', 1),
	('alfa', 'vodostaj', 'dnevni', 172800, 120, 'cop', 'srednjak', 3);
`
	mapa := t.TempDir()
	u := Ulaz{
		Arhiva: novaArhiva(t, sqlCop), Stablo: novoStablo(t),
		Letve:       []Letva{{Sifra: "alfa", Naziv: "Alfa", Rijeka: "Drava", Drzava: "HR"}},
		BezPrognoza: true, Snijeg: snijegProbe(),
	}
	if _, err := Slozi(context.Background(), u, mapa); err != nil {
		t.Fatal(err)
	}
	zeliSatni := "letva,velicina,vrijeme_utc,vrijednost,izvor,vrsta,tocnost,kakvoca\n" +
		"alfa,vodostaj,1970-01-01T09:00:00Z,101,cop,satni,3,izmjereno\n" +
		"alfa,vodostaj,1970-01-01T10:00:00Z,102,cop-rucno,satni,1,rucno\n"
	if got := procitaj(t, mapa, "satni.csv.gz"); got != zeliSatni {
		t.Errorf("satni.csv.gz:\n%s\nželim:\n%s", got, zeliSatni)
	}
	zeliDnevni := "letva,velicina,datum,dan_po,vrijednost,izvor,vrsta,tocnost,kakvoca\n" +
		"alfa,vodostaj,1970-01-01,lokalni,110,cop,jutarnji,3,rucno\n" +
		"alfa,vodostaj,1970-01-02,lokalni,115,cop-rucno,jutarnji,1,rucno\n" +
		"alfa,vodostaj,1970-01-03,utc,120,cop,srednjak,3,izmjereno\n"
	if got := procitaj(t, mapa, "dnevni.csv.gz"); got != zeliDnevni {
		t.Errorf("dnevni.csv.gz:\n%s\nželim:\n%s", got, zeliDnevni)
	}
	izvori := procitaj(t, mapa, "izvori.csv")
	for _, want := range []string{
		"\ncop,3,20,TRUE,izmjereno,podaci Hrvatskih voda,zadano u programu,TRUE,\"satni niz nosi oznaku izmjereno (dojavljena očitanja), a jutarnji rucno\"",
		"\ncop-rucno,1,15,TRUE,rucno,podaci Hrvatskih voda,zadano u programu,TRUE,",
	} {
		if !strings.Contains(izvori, want) {
			t.Errorf("izvori.csv nema %q:\n%s", want, izvori)
		}
	}
}
