package pomocnik

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Naselje uz četiri nasipa nije više četiri puta na poddionici: svako stoji
// uz svoj nasip, a na poddionici samo ona bez nasipa (izmišljena naselja)
func TestNaseljaPoNasipu(t *testing.T) {
	naselje := func(id int, nasip string) models.PartTerritory {
		return models.PartTerritory{CountyID: 901, MunicipalityID: 9011, SettlementID: &id, OnEmbankment: nasip}
	}
	naselja := map[string]string{}
	for id, ime := range map[int]string{1: "Gornje Selo", 2: "Donje Selo", 3: "Lug", 4: "Brijeg"} {
		naselja[naselje(id, "").Key()] = ime
	}
	p := models.SectionPart{
		Embankments: []models.PartEmbankment{{Name: "Nasip Gornji"}, {Name: "Nasip Donji"}, {Name: "Nasip Lug", UgrozenoPoddionice: true}, {Name: "Nasip Brijeg"}},
		Territories: []models.PartTerritory{naselje(1, "Nasip Gornji"), naselje(2, "nasip  donji"), naselje(1, "Nasip Donji"),
			naselje(3, "Nasip-Lug"), naselje(4, ""), naselje(4, ""), naselje(2, "Nasip kojeg više nema"), naselje(9, "Nasip Brijeg")},
	}
	nasipi := nasipiPoddionice(p.Embankments)
	poddionica := naseljaPoNasipu(p, naselja, nasipi)
	if got := strings.Join(poddionica, "|"); got != "Brijeg|Donje Selo" {
		t.Errorf("na poddionici: %s", got)
	}
	for i, want := range []string{"Gornje Selo", "Donje Selo|Gornje Selo", "Lug|Brijeg", ""} {
		if got := strings.Join(nasipi[i].Territory, "|"); got != want {
			t.Errorf("%s: %q, treba %q", nasipi[i].Name, got, want)
		}
	}
}
