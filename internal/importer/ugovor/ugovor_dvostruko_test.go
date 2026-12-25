package ugovor

import (
	"context"
	"fmt"
	"testing"

	"gocop/internal/models"
)

// ugovorSLokacijama gradi ugovor s popisom lokacija pod zadanim nazivima,
// svaka kao nov zapis.
func ugovorSLokacijama(t *testing.T, imena ...string) string {
	t.Helper()
	tros := [][]string{{"#E"}}
	tros = append(tros, blok("A.02.01.01.01.01.01.", "1.1.", "Potok Graničnik", "Vodotok")...)
	lok := [][]string{
		{"POPIS LOKACIJA IZVRŠENJA USLUGA"}, {},
		{"RED VODE", "VRSTA VODE", "", "NAZIV VODE"},
		{"VODE I. REDA - Međudržavne vode"},
		{"", "1. Vodotoci"},
	}
	for i, ime := range imena {
		lok = append(lok, []string{"", "", fmt.Sprintf("%d.1.", i+1), ime})
	}
	return napisiXlsx(t, map[string][][]string{
		"PPI_POSTAVKE":  {{"BP:", "1"}, {"Naziv:", "Branjeno područje br. 1"}},
		"TROŠKOVNIK":    tros,
		"LOKACIJE_BP_1": lok,
	}, []string{"PPI_POSTAVKE", "TROŠKOVNIK", "LOKACIJE_BP_1"})
}

// kodoviLokacije vraća šifre na koje su vezane sve lokacije zadanog imena.
func kodoviLokacije(rep Report, ime string) []string {
	var out []string
	for _, m := range rep.Locations {
		if m.Location.Name == ime {
			out = append(out, m.Code)
		}
	}
	return out
}

// brojVoda broji vode registra zadanog službenog naziva.
func brojVoda(vode []models.Watercourse, ime string) int {
	n := 0
	for _, w := range vode {
		if w.OfficialName == ime {
			n++
		}
	}
	return n
}

// brojNasipa broji nasipe registra zadanog naziva.
func brojNasipa(nasipi []models.Structure, ime string) int {
	n := 0
	for _, s := range nasipi {
		if s.Name == ime {
			n++
		}
	}
	return n
}

// Isti novi naziv vode dvaput u jednom ugovoru stvara jednu vodu, a obje
// lokacije vežu se na nju.
func TestUvozUgovoraDvostrukaNovaVoda(t *testing.T) {
	deps := pripremi(t)
	ctx := context.Background()
	rep, err := Run(ctx, Options{Path: ugovorSLokacijama(t, "Kanal K-8", "Kanal K-8"), Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	kodovi := kodoviLokacije(rep, "Kanal K-8")
	if len(kodovi) != 2 || kodovi[0] == "" || kodovi[0] != kodovi[1] {
		t.Fatalf("veze lokacija: %v", kodovi)
	}
	vode, err := deps.Waters.ListWatercourses(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if n := brojVoda(vode, "Kanal K-8"); n != 1 {
		t.Errorf("voda „Kanal K-8” stvorena %d puta, očekivano 1", n)
	}
}

// Isti novi naziv nasipa dvaput ne smije pasti na šifri objekta: stvara se
// jedan nasip, a obje lokacije vežu se na njega.
func TestUvozUgovoraDvostrukiNoviNasip(t *testing.T) {
	deps := pripremi(t)
	ctx := context.Background()
	rep, err := Run(ctx, Options{Path: ugovorSLokacijama(t, "Nasip Probni", "Nasip Probni"), Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	kodovi := kodoviLokacije(rep, "Nasip Probni")
	if len(kodovi) != 2 || kodovi[0] == "" || kodovi[0] != kodovi[1] {
		t.Fatalf("veze lokacija: %v", kodovi)
	}
	nasipi, err := deps.Structures.ListMaticne(ctx, "", 1, models.StructureKindEmbankment, "")
	if err != nil {
		t.Fatal(err)
	}
	if n := brojNasipa(nasipi, "Nasip Probni"); n != 1 {
		t.Errorf("nasip „Nasip Probni” stvoren %d puta, očekivano 1", n)
	}
}

// Dvije nove vode istog osnovnog imena, a različitog pojašnjenja u zagradi,
// dvije su različite stvari: stvaraju se obje.
func TestUvozUgovoraDvijeVodeIstogImena(t *testing.T) {
	deps := pripremi(t)
	ctx := context.Background()
	_, err := Run(ctx, Options{Path: ugovorSLokacijama(t, "Kanal K-8 (Istok)", "Kanal K-8 (Zapad)"), Deps: deps})
	if err != nil {
		t.Fatal(err)
	}
	vode, err := deps.Waters.ListWatercourses(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, ime := range []string{"Kanal K-8 (Istok)", "Kanal K-8 (Zapad)"} {
		if n := brojVoda(vode, ime); n != 1 {
			t.Errorf("voda „%s” stvorena %d puta, očekivano 1", ime, n)
		}
	}
}
