package prognoza

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Svaka letva koju prognoza čita ima ulogu, a popis je svaki put isti.
func TestUlogeLetavaPokrivajuPrognozu(t *testing.T) {
	uloge := UlogeLetava()
	for l := range letvePrognoze() {
		if u, ima := uloge[l]; !ima || !u.UPrognozi || len(u.Uloge) == 0 {
			t.Errorf("%s: %+v", l, u)
		}
	}
	for l := range uloge {
		if l == "" || strings.ContainsAny(l, ": ") {
			t.Errorf("šifra letve %q", l)
		}
	}
	if !reflect.DeepEqual(uloge, UlogeLetava()) {
		t.Error("dva slaganja daju različit popis")
	}
}

// Račun satnog lanca: cilj nosi ulaze računa, ulaz ulogu ulaza; elektrana
// s letvom razine daje toj letvi ulogu razine.
func TestUlogeLetavaRacunIOperater(t *testing.T) {
	uloge := UlogeLetava()
	r := Tokovi[0].Racuni[0]
	cilj := uloge[r.Letva]
	if !slices.Contains(cilj.Uloge, "lanac-cilj") || !reflect.DeepEqual(cilj.Ulazi, r.Ulazi) {
		t.Errorf("cilj %s: %+v", r.Letva, cilj)
	}
	if !slices.Contains(uloge[sifraLetve(r.Ulazi[0])].Uloge, "lanac-ulaz") {
		t.Errorf("ulaz %s: %+v", r.Ulazi[0], uloge[r.Ulazi[0]])
	}
	for _, o := range Operateri {
		if o.Razina != "" && !slices.Contains(uloge[o.Razina].Uloge, "operater-razina") {
			t.Errorf("razina %s: %+v", o.Razina, uloge[o.Razina])
		}
	}
}

// Mađarska prognoza na pričuvnom putu nije letva, a prazna letva se ne
// upisuje.
func TestUlogeLetavaBezMadjarskeIPraznog(t *testing.T) {
	u := &ulogeLetava{uloge: map[string][]string{}, ulazi: map[string][]string{}}
	u.dodaj("pricuvni-ulaz", Madjarska+"botovo", "", "ortilos", "ortilos:protok")
	if !reflect.DeepEqual(u.uloge, map[string][]string{"ortilos": {"pricuvni-ulaz"}}) {
		t.Errorf("uloge %v", u.uloge)
	}
}

func TestVelicinaModela(t *testing.T) {
	slucajevi := []struct {
		u    UlogaLetve
		zeli string
	}{
		{UlogaLetve{Velicina: "protok", Uloge: []string{"dnevni-cilj"}}, "protok"},
		{UlogaLetve{Uloge: []string{"operater-razina"}}, "kota"},
		{UlogaLetve{Uloge: []string{"operater-ulaz"}}, "protok"},
		{UlogaLetve{Uloge: []string{"par-obala", "dnevni-cilj"}}, "vodostaj"},
		{UlogaLetve{Uloge: []string{"operater-ulaz", "prenesena-cilj"}}, "vodostaj"},
		{UlogaLetve{Uloge: []string{"par-obala"}}, ""},
	}
	for _, s := range slucajevi {
		if got := s.u.VelicinaModela(); got != s.zeli {
			t.Errorf("%v: %q, želim %q", s.u.Uloge, got, s.zeli)
		}
	}
}

// Ulazi su kopija: izmjena popisa koji vrati UlogeLetava ne dira račune
// modela.
func TestUlogeLetavaKopijaUlaza(t *testing.T) {
	for l, u := range UlogeLetava() {
		if len(u.Ulazi) == 0 {
			continue
		}
		prije := slices.Clone(u.Ulazi)
		u.Ulazi[0] = "izmijenjeno"
		poslije := slices.Clone(UlogeLetava()[l].Ulazi) // kopija prije vraćanja izmjene
		u.Ulazi[0] = prije[0]
		if !slices.Equal(poslije, prije) {
			t.Fatalf("izmjena ulaza letve %s promijenila je račun modela: %v", l, poslije)
		}
		return
	}
	t.Fatal("nijedna letva nema ulaza")
}
