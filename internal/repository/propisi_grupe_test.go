package repository

import (
	"testing"

	"gocop/internal/models"
)

// Cjeline kazala su dijelovi osnovnog teksta pod kojima stoje drugi
// dijelovi; TraziGrupe uzima iz grupe bilo koji korijen, a dio pod
// cjelinom s popisa grupe prolazi i bez riječi u svom tekstu.
func TestTraziGrupeICjeline(t *testing.T) {
	_, repo := cvorPropisa(t, "ured")
	p := zakonNasipa(models.IzdanjeNN{Godina: 2026, Broj: 12, Akt: 201})
	nuzno(t, repo.Spremi(ctxRaz, p))

	cjeline, err := repo.CjelineKazala(ctxRaz)
	nuzno(t, err)
	if len(cjeline) != 1 || cjeline[0].Oznaka != "glava-i" || cjeline[0].Naslov != "OPĆE ODREDBE" {
		t.Fatalf("cjeline: %+v", cjeline)
	}
	// „čuvanje” ili „proglašava” u tekstu, uz „nasip” ili cjelinu glava-i
	pogoci, err := repo.TraziGrupe(ctxRaz, [][]string{{"cuvanj", "proglasav"}, {"nasip"}},
		[][]string{nil, {p.ID + "#glava-i"}}, "", 0)
	nuzno(t, err)
	if len(pogoci) != 2 || pogoci[0].Oznaka != "clanak-1" || pogoci[1].Oznaka != "clanak-2" {
		t.Errorf("pogoci: %+v", pogoci)
	}
	if pogoci, err := repo.TraziGrupe(ctxRaz, nil, nil, "", 0); err != nil || pogoci != nil {
		t.Errorf("bez grupa: %+v %v", pogoci, err)
	}
}
