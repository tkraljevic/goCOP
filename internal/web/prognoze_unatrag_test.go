package web

import (
	"testing"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Kartica Nagybajcsa kaže dokle je lanac i odakle je dalje računat, a
// napomena izdanja zašto dalje prognoze nema.
func TestTekstPrognozeUnatrag(t *testing.T) {
	postaje := map[string]models.Station{
		"nagybajcs": {Code: "nagybajcs", Name: "Nagybajcs (Mađarska)"},
		"komarom":   {Code: "komarom", Name: "Komárom (Mađarska)"},
	}
	izbor := map[string]prognoza.Izbor{prognoza.KljucUnatrag + "nagybajcs": {Inacica: 1, Opis: "komarom|15.9|3625|2|10|5"}}
	want := "Dalje od 10 h računato iz naše prognoze Komároma (voda do njega putuje 5 h); dnevni vodostaji dviju letava obično se razilaze do 16 cm."
	if got := opisUnatrag(izbor, "nagybajcs", postaje); got != want {
		t.Errorf("kartica: %q, želim %q", got, want)
	}
	if got := opisUnatrag(izbor, "komarom", postaje); got != "" {
		t.Errorf("Komárom nije računat unatrag, a ima %q", got)
	}
	bez := map[string]prognoza.Izbor{prognoza.KljucUnatrag + "nagybajcs": {Inacica: -1, Opis: "dalje od 10 h nema prognoze: komarom nema svježih mjerenja"}}
	if got := opisUnatrag(bez, "nagybajcs", postaje); got != "" {
		t.Errorf("bez računa unatrag kartica ima %q", got)
	}
	u := prognoza.Upozorenje{Vrsta: prognoza.VrstaUnatrag, Letva: "nagybajcs", Opis: bez[prognoza.KljucUnatrag+"nagybajcs"].Opis}
	if got, want := (pisacUpozorenja{postaje: postaje}).sto(u), "Nagybajcs: dalje od 10 h nema prognoze: Komárom nema svježih mjerenja."; got != want {
		t.Errorf("napomena: %q, želim %q", got, want)
	}
	for opis, want := range map[string]string{
		"komarom":              "Dalje od lanca računato iz naše prognoze nizvodne letve.",
		"komarom|x|300|0|10|5": "Dalje od 10 h računato iz naše prognoze Komároma (voda do njega putuje 5 h).",
	} {
		iz := map[string]prognoza.Izbor{prognoza.KljucUnatrag + "nagybajcs": {Inacica: 1, Opis: opis}}
		if got := opisUnatrag(iz, "nagybajcs", postaje); got != want {
			t.Errorf("opis %q: %q, želim %q", opis, got, want)
		}
	}
	for ime, want := range map[string]string{"Komárom": "Komároma", "Batina": "Batine", "Ilok": "Iloka", "Esztergom": "Esztergoma",
		"Budapest": "Budapesta", "Dunaszekcső": "Dunaszekcső", "Letva 2": "Letva 2"} {
		if got := genitivLetve(ime); got != want {
			t.Errorf("genitiv %s: %q, želim %q", ime, got, want)
		}
	}
}
