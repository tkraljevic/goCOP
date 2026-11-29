package models

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Sektori i područja koji objekt prate uz matično područje (Odluke
// (29. 11. 2026.), 3): ista pravila kao kod letve.

func TestPracenjeObjekta(t *testing.T) {
	s := Structure{AreaID: 1, PrateSektori: []string{" Q", "P", "", "Q"}, PratePodrucja: []int{3, 0, 1, 3, -2}}
	if !s.ImaPracenje() {
		t.Fatal("objekt s upisanim praćenjem")
	}
	s.UrediPracenje()
	if !reflect.DeepEqual(s.PrateSektori, []string{"P", "Q"}) || !reflect.DeepEqual(s.PratePodrucja, []int{1, 3}) {
		t.Errorf("uređeno praćenje: %v %v", s.PrateSektori, s.PratePodrucja)
	}
	if !s.PratiSektor("Q") || s.PratiSektor("E") || !s.PratiPodrucje(3) || s.PratiPodrucje(2) {
		t.Error("PratiSektor i PratiPodrucje za obrazac")
	}
	if got := s.SektoriPracenja(map[int]string{1: "P", 3: "R"}); !reflect.DeepEqual(got, []string{"P", "Q", "R"}) {
		t.Errorf("sektori praćenja: %v", got)
	}

	u := Structure{AreaID: 1, PratePodrucja: []int{3}}
	if !u.UPodrucju(1) || !u.UPodrucju(3) || u.UPodrucju(2) {
		t.Error("objekt je u matičnom i u području koje ga prati, a ne u drugom")
	}

	prazno := Structure{Name: "CS Proba", PrateSektori: []string{" "}}
	prazno.UrediPracenje()
	if prazno.ImaPracenje() || prazno.PrateSektori != nil {
		t.Errorf("prazno praćenje mora biti nil: %#v", prazno.PrateSektori)
	}
	// objekt bez praćenja u knjizi izgleda kao i prije
	b, err := json.Marshal(prazno)
	if err != nil || strings.Contains(string(b), "prate_") {
		t.Errorf("objekt bez praćenja nosi polja praćenja: %s %v", b, err)
	}
	if b, err = json.Marshal(s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"prate_sektori":["P","Q"]`) || !strings.Contains(string(b), `"prate_podrucja":[1,3]`) {
		t.Errorf("objekt s praćenjem: %s", b)
	}
}

func TestNovoPracenjeObjekta(t *testing.T) {
	staro := &Structure{PrateSektori: []string{"P"}, PratePodrucja: []int{1}}
	novo := Structure{PrateSektori: []string{"P", "Q"}, PratePodrucja: []int{1, 3}}
	if sek, pod := novo.NovoPracenje(staro); !reflect.DeepEqual(sek, []string{"Q"}) || !reflect.DeepEqual(pod, []int{3}) {
		t.Errorf("novo uz staro: %v %v", sek, pod)
	}
	if sek, pod := novo.NovoPracenje(nil); !reflect.DeepEqual(sek, novo.PrateSektori) || !reflect.DeepEqual(pod, novo.PratePodrucja) {
		t.Errorf("novi objekt: sve je novo, dobiveno %v %v", sek, pod)
	}
	if sek, pod := staro.NovoPracenje(&novo); sek != nil || pod != nil {
		t.Errorf("uklonjeno nije novo: %v %v", sek, pod)
	}
}
