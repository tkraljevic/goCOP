package service

import (
	"context"
	"testing"

	"gocop/internal/models"
	"gocop/internal/propisi"
	"gocop/internal/repository"
)

// planDuznosti je izmišljen plan kao državni: u točki o pripremnom stanju
// rukovoditelj dionice ima obveze, a prava točka o njegovim dužnostima
// stoji u glavi „Obveze i prava rukovoditelja”, pa sama riječ „obveze” u
// njoj nije
func planDuznosti() *models.Propis {
	nn := models.IzdanjeNN{Godina: 2026, Broj: 7, Akt: 111}
	return &models.Propis{
		ID: nn.ID(), Adresa: "plan-duznosti", Naziv: "Plan obrane Primjerske", Skupina: "O obrani od poplava",
		NN: nn, DatumObjave: "2026-02-01", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "dio-1", Vrsta: models.DioPlana, Naslov: "STADIJI OBRANE"},
			{Oznaka: "xxii", Vrsta: models.DioTocka, Broj: "XXII.", Roditelj: "dio-1",
				Stavci: stavak("U pripremnom stanju rukovoditelj dionice ima obveze dežurstva.")},
			{Oznaka: "dio-2", Vrsta: models.DioPlana, Naslov: "OBVEZE I PRAVA RUKOVODITELJA OBRANE OD POPLAVA"},
			{Oznaka: "odj-1", Vrsta: models.DioOdjeljak, Roditelj: "dio-2", Naslov: "Rukovoditelji na branjenom području"},
			{Oznaka: "xxx", Vrsta: models.DioTocka, Broj: "XXX.", Roditelj: "odj-1",
				Stavci: stavak("Rukovoditelj obrane od poplava dionice ima ove dužnosti i ovlaštenja: vodi obranu na dionici.")},
			{Oznaka: "xxxi", Vrsta: models.DioTocka, Broj: "XXXI.", Roditelj: "dio-2",
				Stavci: stavak("Zamjenik preuzima zadaće kad je rukovoditelj odsutan.")},
		},
	}
}

// „rukovoditelj dionice obveze” nalazi točku XXX. prvu: obveze su u
// naslovu glave dvije razine iznad nje, a u tekstu su dužnosti. Točka
// XXII. ostaje u rezultatu, iza nje.
func TestPretragaUzimaNaslovGlaveIIstoznacnice(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDuznosti())
	rez, err := s.Trazi(context.Background(), "rukovoditelj dionice obveze", "")
	if err != nil || len(rez.PoPropisu) != 1 {
		t.Fatalf("rezultat %+v, %v", rez, err)
	}
	pp := rez.PoPropisu[0].Pogoci
	if len(pp) != 2 || pp[0].Adresa != "/propisi/plan-duznosti/xxx" || pp[1].Adresa != "/propisi/plan-duznosti/xxii" {
		t.Fatalf("pogoci %+v", pp)
	}
	if !istaknuto(pp[0], "dužnosti") || !istaknuto(pp[0], "Rukovoditelj") {
		t.Errorf("isječak ne ističe istoznačnicu: %+v", pp[0].Isjecak)
	}
	// istoznačnica u tekstu: „ovlasti” nalazi „ovlaštenja” i „prava” iz naslova
	if rez, err := s.Trazi(context.Background(), "ovlasti rukovoditelja dionice", ""); err != nil ||
		len(rez.PoPropisu) != 1 || rez.PoPropisu[0].Pogoci[0].Adresa != "/propisi/plan-duznosti/xxx" {
		t.Errorf("ovlasti: %+v, %v", rez, err)
	}
}

// Istoznačnice: korijen sa svojom skupinom, kratki korijen samo cijeli
func TestIstoznacnice(t *testing.T) {
	if g := propisi.Istoznacnice("obvez"); len(g) != 4 || g[0] != "obvez" || g[1] != "duznost" {
		t.Errorf("obveze: %v", g)
	}
	if g := propisi.Istoznacnice("ovlastenj"); len(g) != 2 || g[1] != "prav" {
		t.Errorf("ovlaštenja: %v", g)
	}
	if g := propisi.Istoznacnice("pravilnik"); len(g) != 1 {
		t.Errorf("pravilnik nije pravo: %v", g)
	}
	n := nasloviCjelina([]repository.RedakKazala{{PropisID: "p", Oznaka: "a", Roditelj: "a", Naslov: "Krug"}})
	if n["p#a"] == "" {
		t.Errorf("cjelina koja je sama sebi roditelj: %v", n)
	}
}
