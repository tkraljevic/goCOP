package analiza

import (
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
	for t0, zeli := range map[int64]int64{0: 0, 86399: 0, 86400: 86400, -1: -86400, -86400: -86400, -86401: -172800} {
		if got := pocetakDana(t0); got != zeli {
			t.Errorf("pocetakDana(%d) = %d", t0, got)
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

// Svaki zadani izvor programa ima kakvoću; novi izvor bez nje ruši test.
func TestKakvocaZadanihIzvora(t *testing.T) {
	for _, i := range arhiva.ZadaniIzvori() {
		if kakvoca(i.Naziv) == "" {
			t.Errorf("izvor %s nema kakvoću", i.Naziv)
		}
	}
	slucajevi := map[string][2]string{
		"geolux-kvar":         {"u_kvaru", "podaci Hrvatskih voda"},
		"arso-uzivo":          {"izmjereno", "licenca nepoznata"},
		"mletva-uzivo":        {"izmjereno", "licenca nepoznata"},
		"rhmz-uzivo":          {"izmjereno", "RHMZ Srbije, prema dogovoru s RHMZ-om"},
		"hv-uzivo":            {"izmjereno", "podaci Hrvatskih voda"},
		"shmu-uzivo":          {"izmjereno", "SHMÚ, bez suglasnosti SHMÚ-a samo za vlastite potrebe"},
		"ehyd-uzivo":          {"izmjereno", "eHYD, CC BY 4.0, Datenquelle: ehyd.gv.at"},
		"his2000-ispravljeno": {"preracunato", licenca("his2000")},
		"preracun-cop":        {"preracunato", "ručno očitanje upisano u programu, preračunato krivuljom; podaci Hrvatskih voda"},
		"preracun-era5-sliv":  {"preracunato", "izvedeno iz ERA5 (Open-Meteo, CC BY 4.0) i kišomjera, pa nosi i uvjete tih kišomjera"},
		"preracun-gorican":    {"preracunato", "izvedeno iz niza druge letve, pa nosi uvjete izvora tog niza"},
		"sasvim-novi":         {"", "licenca nepoznata"},
	}
	for izvor, zeli := range slucajevi {
		if k, l := kakvoca(izvor), licenca(izvor); k != zeli[0] || l != zeli[1] {
			t.Errorf("%s: %q, %q", izvor, k, l)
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
