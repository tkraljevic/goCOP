package service

import (
	"context"
	"slices"
	"testing"

	"gocop/internal/models"
)

// planDezurstva je izmišljen plan: glava „Dežurstvo rukovoditelja dionice”
// ima sve riječi upita, ali u točki I. nema nijedne, a u točki II. samo
// jedna. Točka III. u drugoj glavi ima sve tri u svom tekstu.
func planDezurstva() *models.Propis {
	nn := models.IzdanjeNN{Godina: 2026, Broj: 9, Akt: 222}
	return &models.Propis{
		ID: nn.ID(), Adresa: "plan-dezurstva", Naziv: "Plan obrane Izmišljene", Skupina: "O obrani od poplava",
		NN: nn, DatumObjave: "2026-03-01", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "dio-1", Vrsta: models.DioPlana, Naslov: "DEŽURSTVO RUKOVODITELJA DIONICE"},
			{Oznaka: "i", Vrsta: models.DioTocka, Broj: "I.", Roditelj: "dio-1", Stavci: stavak("Vodi se popis.")},
			{Oznaka: "ii", Vrsta: models.DioTocka, Broj: "II.", Roditelj: "dio-1", Stavci: stavak("Dežurstvo traje dok traje obrana.")},
			{Oznaka: "dio-2", Vrsta: models.DioPlana, Naslov: "OSTALO"},
			{Oznaka: "iii", Vrsta: models.DioTocka, Broj: "III.", Roditelj: "dio-2",
				Stavci: stavak("Rukovoditelj dionice određuje dežurstvo.")},
		},
	}
}

// Naslov glave sam ne dovodi stavku: točka I. bez ijedne riječi upita ne
// dolazi, a točka II. s jednom riječju dolazi iza točke III., koja ima sve
// riječi u svom tekstu, iako je u kazalu prije nje. Sama glava dolazi, jer
// su riječi u njezinu naslovu.
func TestPretragaNaslovGlaveSamNeDovodi(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDezurstva())
	rez, err := s.Trazi(context.Background(), "dežurstvo rukovoditelja dionice", "")
	if err != nil || len(rez.PoPropisu) != 1 {
		t.Fatalf("rezultat %+v, %v", rez, err)
	}
	var adrese []string
	for _, pg := range rez.PoPropisu[0].Pogoci {
		adrese = append(adrese, pg.Adresa)
	}
	// sama glava ima sve riječi u svom naslovu, pa smije doći
	treca, druga := slices.Index(adrese, "/propisi/plan-dezurstva/iii"), slices.Index(adrese, "/propisi/plan-dezurstva/ii")
	if treca < 0 || druga < 0 || treca > druga {
		t.Errorf("redoslijed %v", adrese)
	}
	if slices.Contains(adrese, "/propisi/plan-dezurstva/i") {
		t.Errorf("točka bez riječi upita došla: %v", adrese)
	}
}

// Upit od jedne riječi zadrži i točke kojima riječ daje samo naslov glave
// (glava NADZOR), ali na kraju popisa, iza točaka koje je imaju u tekstu
func TestPretragaJednaRijecNaslovGlaveNaKraju(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDezurstva())
	rez, err := s.Trazi(context.Background(), "dežurstvo", "")
	if err != nil || len(rez.PoPropisu) != 1 {
		t.Fatalf("rezultat %+v, %v", rez, err)
	}
	var adrese []string
	for _, pg := range rez.PoPropisu[0].Pogoci {
		adrese = append(adrese, pg.Adresa)
	}
	if n := len(adrese); n < 3 || adrese[n-1] != "/propisi/plan-dezurstva/i" ||
		!slices.Contains(adrese, "/propisi/plan-dezurstva/ii") || !slices.Contains(adrese, "/propisi/plan-dezurstva/iii") {
		t.Errorf("dežurstvo: %v", adrese)
	}
}

// Iznimka vrijedi samo za jednu riječ: uz upit od dvije riječi točka I.,
// kojoj obje daje samo naslov glave, ne dolazi
func TestPretragaDvijeRijeciNaslovGlaveSamNeDovodi(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	spremiPropise(t, repo, planDezurstva())
	rez, err := s.Trazi(context.Background(), "rukovoditelja dionice", "")
	if err != nil || len(rez.PoPropisu) != 1 {
		t.Fatalf("rezultat %+v, %v", rez, err)
	}
	var adrese []string
	for _, pg := range rez.PoPropisu[0].Pogoci {
		adrese = append(adrese, pg.Adresa)
	}
	if !slices.Contains(adrese, "/propisi/plan-dezurstva/iii") || slices.Contains(adrese, "/propisi/plan-dezurstva/i") {
		t.Errorf("dvije riječi: %v", adrese)
	}
}

// Riječ samo u naslovu samog članka nalazi taj članak: naslov članka je
// dio njegova teksta u kazalu
func TestPretragaNaslovClanka(t *testing.T) {
	s, repo, _ := servisPropisa(t)
	nn := models.IzdanjeNN{Godina: 2026, Broj: 11, Akt: 333}
	spremiPropise(t, repo, &models.Propis{
		ID: nn.ID(), Adresa: "zakon-primjer", Naziv: "Zakon o primjeru", Skupina: "O vodama",
		NN: nn, DatumObjave: "2026-04-01", Izvor: models.IzvorPropisaNN,
		Dijelovi: []models.DioPropisa{
			{Oznaka: "glava-1", Vrsta: models.DioGlava, Naslov: "OPĆE ODREDBE"},
			{Oznaka: "clanak-1", Vrsta: models.DioClanak, Broj: "1.", Roditelj: "glava-1", Stavci: stavak("Ovim se zakonom uređuje primjer.")},
			{Oznaka: "clanak-2", Vrsta: models.DioClanak, Broj: "2.", Roditelj: "glava-1", Naslov: "Zamjena odsutnih",
				Stavci: stavak("Javlja se voditelju.")},
		},
	})
	rez, err := s.Trazi(context.Background(), "zamjena odsutnih", "")
	if err != nil || len(rez.PoPropisu) != 1 || len(rez.PoPropisu[0].Pogoci) != 1 ||
		rez.PoPropisu[0].Pogoci[0].Adresa != "/propisi/zakon-primjer/clanak-2" {
		t.Errorf("naslov članka: %+v, %v", rez, err)
	}
}
