package service

import (
	"context"
	"slices"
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
			{Oznaka: "dio-3", Vrsta: models.DioPlana, Naslov: "ZAVRŠNE ODREDBE"},
			{Oznaka: "xl", Vrsta: models.DioTocka, Broj: "XL.", Roditelj: "dio-3",
				Stavci: stavak("Pravilnik o ovlaštenjima donosi ministar.")},
			{Oznaka: "xli", Vrsta: models.DioTocka, Broj: "XLI.", Roditelj: "dio-3",
				Stavci: stavak("Vodočuvar pravovremeno javlja pravnim osobama.")},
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
	if g := propisi.Istoznacnice("obvez"); len(g) != 5 || g[0] != "obvez" || g[2] != "duznost" {
		t.Errorf("obveze: %v", g)
	}
	if g := propisi.Istoznacnice("ovlastenj"); len(g) != 6 || g[1] != "pravo$" {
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

// „ovlaštenja” uz istoznačnicu prava nalazi samo cijele oblike imenice
// pravo: točka o pravilniku stoji zbog „ovlaštenjima”, a točka u kojoj su
// samo „pravovremeno” i „pravnim” ne dolazi. „obaveze” je isto što i
// obveze.
func TestPretragaKratkaIstoznacnicaCijela(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDuznosti())
	adrese := func(upit string) []string {
		rez, err := s.Trazi(context.Background(), upit, "")
		if err != nil {
			t.Fatalf("%s: %v", upit, err)
		}
		var out []string
		for _, pp := range rez.PoPropisu {
			for _, pg := range pp.Pogoci {
				out = append(out, pg.Adresa)
			}
		}
		return out
	}
	ovl := adrese("ovlaštenja")
	if slices.Contains(ovl, "/propisi/plan-duznosti/xli") || !slices.Contains(ovl, "/propisi/plan-duznosti/xl") ||
		!slices.Contains(ovl, "/propisi/plan-duznosti/xxx") {
		t.Errorf("ovlaštenja: %v", ovl)
	}
	if ob := adrese("obaveze rukovoditelja dionice"); len(ob) == 0 || ob[0] != "/propisi/plan-duznosti/xxx" {
		t.Errorf("obaveze: %v", ob)
	}
}

// Riječ koja je samo u naslovu glave nalazi točke pod njom: u točki XXXI.
// nema ni prava ni ovlasti, ali glava nad njom je „Obveze i prava”
func TestPretragaRijecSamoUNaslovuGlave(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDuznosti())
	rez, err := s.Trazi(context.Background(), "zamjenik prava", "")
	if err != nil || len(rez.PoPropisu) != 1 || len(rez.PoPropisu[0].Pogoci) != 1 ||
		rez.PoPropisu[0].Pogoci[0].Adresa != "/propisi/plan-duznosti/xxxi" {
		t.Errorf("zamjenik prava: %+v, %v", rez, err)
	}
}

// pravilnikLedaIzvanNN je izmišljen akt izvan Narodnih novina s obvezama
// rukovoditelja; oznaka mu počinje s „akt-”, pa ga kazalo daje prvoga
func pravilnikLedaIzvanNN() *models.Propis {
	return &models.Propis{ID: models.IDAktaIzvanNN("pravilnik-leda", "2019-10-03"), Adresa: "pravilnik-leda",
		Naziv: "Pravilnik za obranu od leda Primjerova", Skupina: "Ostali", IzvanNN: "Zapisnik izmišljene komisije, 2019.",
		DatumObjave: "2019-10-03", Izvor: models.IzvorPropisaTekst,
		Dijelovi: []models.DioPropisa{{Oznaka: "clanak-6", Vrsta: models.DioClanak, Broj: "6.",
			Stavci: stavak("Rukovoditelj dionice ima obveze u obrani od leda.")}}}
}

// Akt izvan Narodnih novina ide iza propisa iz NN, osim kad sve riječi
// upita stoje u njegovu nazivu
func TestPretragaAktIzvanNNIza(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDuznosti(), pravilnikLedaIzvanNN())
	prvi := func(upit string) string {
		t.Helper()
		rez, err := s.Trazi(context.Background(), upit, "")
		if err != nil || len(rez.PoPropisu) != 2 {
			t.Fatalf("%q: %+v, %v", upit, rez, err)
		}
		return rez.PoPropisu[0].Adresa
	}
	if p := prvi("obveze rukovoditelja dionice"); p != "plan-duznosti" {
		t.Errorf("akt izvan NN ispred plana: %s", p)
	}
	if p := prvi("obrana"); p != "pravilnik-leda" {
		t.Errorf("akt imenovan upitom nije prvi: %s", p)
	}
}
