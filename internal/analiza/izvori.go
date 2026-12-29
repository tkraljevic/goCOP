package analiza

import (
	"slices"
	"strings"

	"gocop/internal/arhiva"
)

// praviloIzvora pogađa izvor po imenu: točno ime, početak ili kraj imena.
type praviloIzvora struct {
	tocno, prefiksi, sufiksi []string
	vrijednost               string
}

func (p praviloIzvora) pogada(izvor string) bool {
	return slices.Contains(p.tocno, izvor) ||
		slices.ContainsFunc(p.prefiksi, func(s string) bool { return strings.HasPrefix(izvor, s) }) ||
		slices.ContainsFunc(p.sufiksi, func(s string) bool { return strings.HasSuffix(izvor, s) })
}

// prvoPravilo je vrijednost prvog pravila koje pogađa izvor.
func prvoPravilo(pravila []praviloIzvora, izvor, inace string) string {
	for _, p := range pravila {
		if p.pogada(izvor) {
			return p.vrijednost
		}
	}
	return inace
}

// kakvoce: niz kvara, vodostaj ispravljen po ručnom očitanju, preračun,
// mjerenje uživo, ovjereni niz, ručno očitanje, mjerenje, reanaliza i
// popunjeni niz. Redoslijed odlučuje: arso-uzivo je mjerenje uživo, a ne
// ovjereni niz. Ispravljeno nije preračun: mjereno je na istoj letvi.
// Izvor cop nosi „izmjereno” (satni niz i srednjak), dok mu jutarnji niz
// u kakvoca ostaje „rucno”.
var kakvoce = []praviloIzvora{
	{sufiksi: []string{"-kvar"}, vrijednost: "u_kvaru"},
	{sufiksi: []string{"-ispravljeno"}, vrijednost: "ispravljeno"},
	{prefiksi: []string{"preracun-"}, vrijednost: "preracunato"},
	{sufiksi: []string{"-uzivo"}, vrijednost: "izmjereno"},
	{tocno: []string{"rhmz", "vituki", "vizugy-ddvizig", "ehyd", "gkd", "danubehis"},
		prefiksi: []string{"his2000", "arso"}, vrijednost: "ovjereno"},
	{tocno: []string{"cop-rucno"}, vrijednost: "rucno"},
	{tocno: []string{"cop", "hep-he-dubrava", "pegelonline", "viadonau"},
		prefiksi: []string{"letva-", "geolux", "kisomjer-"}, vrijednost: "izmjereno"},
	{tocno: []string{"snowgrid"}, prefiksi: []string{"openmeteo"}, vrijednost: "reanaliza"},
	{tocno: []string{"hibrid-era5"}, vrijednost: "popunjeno"},
}

// kakvoca je vrsta podatka po izvoru i vrsti niza; nepoznat izvor ostaje
// prazan. Izvor cop nosi „izmjereno” za satni niz (i srednjak iz njega),
// a „rucno” za jutarnji niz; izvor cop-rucno je uvijek „rucno”.
func kakvoca(izvor, vrsta string) string {
	if izvor == "cop" && vrsta == "jutarnji" {
		return "rucno"
	}
	return prvoPravilo(kakvoce, izvor, "")
}

const napomenaCop = "satni niz nosi oznaku izmjereno (dojavljena očitanja), a jutarnji rucno"

// napomenaIzvora je napomena izvora u izvori.csv, uz pojašnjenje za izvor cop
// da mu satni i jutarnji niz nose različitu oznaku kakvoće.
func napomenaIzvora(i arhiva.Izvor) string {
	n := jedanRed(i.Napomena)
	if i.Naziv != "cop" {
		return n
	}
	if n == "" {
		return napomenaCop
	}
	return n + "; " + napomenaCop
}

// licence prepisuju uvjete onako kako su zapisani u programu (NOTICE,
// napomene zadanih izvora i Pomoć). Preračun nosi uvjete niza iz kojeg je
// izveden. Izvor bez zapisanih uvjeta dobiva „licenca nepoznata”.
var licence = []praviloIzvora{
	{tocno: []string{"danubehis", "kisomjer-danubehis"},
		vrijednost: "ICPDR DanubeHIS, CC BY-NC-SA 4.0: samo nekomercijalno, uz navođenje izvora, izvedeno pod istim uvjetima"},
	{prefiksi: []string{"openmeteo"}, vrijednost: "Open-Meteo, CC BY 4.0"},
	{tocno: []string{"snowgrid"}, vrijednost: "SNOWGRID, GeoSphere Austria, CC BY 4.0"},
	{tocno: []string{"pegelonline"}, vrijednost: "PEGELONLINE, DL-DE->Zero-2.0"},
	{tocno: []string{"ehyd"}, vrijednost: "eHYD, CC BY 4.0, Datenquelle: ehyd.gv.at"},
	{tocno: []string{"rhmz"}, vrijednost: "RHMZ Srbije, prema dogovoru s RHMZ-om"},
	{tocno: []string{"shmu"}, vrijednost: "SHMÚ, bez suglasnosti SHMÚ-a samo za vlastite potrebe"},
	{tocno: []string{"kisomjer-dhmz"}, prefiksi: []string{"his2000", "letva-dhmz"},
		vrijednost: "DHMZ, po ugovoru o uzajamnom korištenju s Hrvatskim vodama; ne dijeli se dalje bez dopuštenja izvora"},
	{tocno: []string{"vituki", "vizugy-ddvizig"},
		vrijednost: "mađarska vodna služba; prema zamolbi Hrvatskih voda samo za analizu vodnih valova, ne daje se trećima"},
	{tocno: []string{"preracun-bezdan", "preracun-backa-palanka"},
		vrijednost: "izvedeno iz niza RHMZ Srbije, pa nosi uvjete RHMZ-a"},
	{tocno: []string{"preracun-mohacs"},
		vrijednost: "izvedeno iz mađarskog niza (Mohács), pa nosi uvjete mađarskih nizova"},
	{tocno: []string{"preracun-hq"},
		vrijednost: "izvedeno krivuljom iz vodostaja iste letve, pa nosi uvjete izvora tog vodostaja (za Batinu 1901.–2001. preracun-mohacs)"},
	{tocno: []string{"preracun-cop"},
		vrijednost: "ručno očitanje upisano u programu, preračunato krivuljom; podaci Hrvatskih voda"},
	{prefiksi: []string{"preracun-era5"},
		vrijednost: "izvedeno iz ERA5 (Open-Meteo, CC BY 4.0) i kišomjera, pa nosi i uvjete tih kišomjera"},
	{prefiksi: []string{"preracun-"}, vrijednost: "izvedeno iz niza druge letve, pa nosi uvjete izvora tog niza"},
	{tocno: []string{"cop", "cop-rucno", "letva-hv", "hv"}, prefiksi: []string{"geolux"},
		vrijednost: "podaci Hrvatskih voda"},
}

// licenca su uvjeti korištenja izvora. Niz kvara, ispravak i preuzimanje
// uživo nose uvjete osnovnog izvora; izvor bez zapisanih uvjeta ostaje
// „licenca nepoznata”.
func licenca(izvor string) string {
	for _, nastavak := range []string{"-kvar", "-ispravljeno", "-uzivo"} {
		izvor = strings.TrimSuffix(izvor, nastavak)
	}
	return prvoPravilo(licence, izvor, "licenca nepoznata")
}
