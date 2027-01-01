package repository

import (
	"encoding/json"
	"slices"
	"testing"
	_ "unsafe" // go:linkname

	"gocop/internal/ledger"
)

// entitetiSVremenom su vrste zapisa s vremenom u sadržaju, kako ih vidi knjiga
//
//go:linkname entitetiSVremenom gocop/internal/ledger.entitetiSVremenom
func entitetiSVremenom() string

// Verzija kojoj je vrijeme u sadržaju daleko ispred nastanka ne vrijedi, a
// starije izdanje programa moglo ju je upisati. Sažimanje zato takvoj vrsti
// zapisa čuva svaki različit sadržaj, ili je ne sažima uopće: inače bi ta
// verzija ostala umjesto one koja vrijedi.
func TestVrsteSVremenomNeSazimajuSe(t *testing.T) {
	var vrste []string
	nuzno(t, json.Unmarshal([]byte(entitetiSVremenom()), &vrste))
	if !slices.Contains(vrste, EntityPotvrdePrava) {
		t.Fatalf("među vrstama s vremenom nema potvrde prava: %v", vrste)
	}
	for _, vrsta := range vrste {
		if !slices.ContainsFunc(pravilaSazimanja, func(p ledger.ZadrziPo) bool {
			return p.Entity == vrsta && (p.Kljuc == "$" || p.Kljuc == "")
		}) {
			t.Errorf("%s: vrsta ima vrijeme u sadržaju (PostaviVrijemeZapisa), a pravilaSazimanja ne čuvaju svaki njezin sadržaj", vrsta)
		}
	}
}
