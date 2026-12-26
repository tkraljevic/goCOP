package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Izvoz očitanja piše kakvoću, vrstu bilješke, kvar uređaja i vrijednost
// prije ispravka na kraj datoteke.
func TestIzvozOcitanjaPiseKvalitetu(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	sirovo := 355
	p.upisi(t, "dežurni", time.Date(2014, 3, 2, 19, 30, 0, 0, models.Zagreb), 312, func(rd *models.Reading) {
		rd.SirovoCm, rd.Quality, rd.VrstaBiljeske = &sirovo, models.QualityUncertain, models.BiljeskaNepouzdano
	})
	w := p.posalji("dežurni", http.MethodGet, "/readings/station/"+p.letva.ID.String()+"/ocitanja.csv", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("izvoz: %d", w.Code)
	}
	redci := citajCSV(t, w.Body.String())
	if len(redci) != 2 {
		t.Fatalf("redaka %d", len(redci))
	}
	if !strings.Contains(strings.Join(redci[0], ";"), "kakvoca;vrsta_biljeske;kvar_uredjaja;sirovo_cm") {
		t.Errorf("zaglavlje nema nove stupce: %q", redci[0])
	}
	red := redci[1]
	k := len(red) - 6
	if strings.Join(red[k:k+4], "|") != "sumnjivo|nepouzdano očitanje||355" {
		t.Errorf("stupci kakvoće: %q", red[k:k+4])
	}
}

// Kvar je samo ono što je uređaj javio dok je po ručnoj oznaci bio u kvaru.
// Ispravljeno očitanje i ručno očitanje iz istog vremena vrijede.
func TestIzvozOcitanjaPiseKvarUredjaja(t *testing.T) {
	p, letva, oznake := postavaOznake(t, &kvaroviSPamcenjem{})
	p.mux.HandleFunc("GET /readings/station/{id}/ocitanja.csv", p.h.HandleOcitanjaIzvoz)
	sat := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	ctx, tko := context.Background(), uuid.NewString()
	upisi := func(h int, izvor string, sirovo *int) {
		t.Helper()
		cm := 100 + h
		if err := p.ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: sat.Add(time.Duration(h) * time.Hour),
			LevelCm: &cm, SirovoCm: sirovo, Source: izvor}); err != nil {
			t.Fatal(err)
		}
	}
	sirovo := 90
	upisi(0, models.ReadingSourceAutomatic, &sirovo) // ispravljeno, prije kvara
	upisi(5, models.ReadingSourceAutomatic, nil)     // u kvaru
	upisi(6, models.ReadingSourceManual, nil)        // ručno za vrijeme kvara
	upisi(10, models.ReadingSourceAutomatic, nil)    // uređaj opet radi
	upisi(25, models.ReadingSourceAutomatic, nil)    // kvar koji još traje
	do := sat.Add(8 * time.Hour)
	for _, k := range []*models.KvarUredjaja{
		{Letva: letva.Code, Od: sat.Add(4 * time.Hour), Do: &do, Razlog: "stoji", Oznacio: "Ana", OznacioID: tko},
		{Letva: letva.Code, Od: sat.Add(24 * time.Hour), Razlog: "stoji", Oznacio: "Ana", OznacioID: tko},
	} {
		if err := oznake.Oznaci(ctx, k, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	put := "/readings/station/" + letva.ID.String() + "/ocitanja.csv"
	ima := map[string]string{}
	redci := citajCSV(t, kaoKorisnik(p.mux, http.MethodGet, put, nil, true).Body.String())
	iKvar := slices.Index(redci[0], "kvar_uredjaja")
	for _, red := range redci[1:] {
		ima[red[2]] = red[iKvar]
	}
	for cm, zeli := range map[string]string{"100": "", "105": "da", "106": "", "110": "", "125": "da"} {
		if v, ok := ima[cm]; !ok || v != zeli {
			t.Errorf("%s cm: kvar %q, u datoteci %v", cm, v, ok)
		}
	}

	// oznake se ne daju pročitati: datoteka ne smije tvrditi da kvara nema
	if _, err := p.baza.Exec(`ALTER TABLE kvarovi_uredjaja RENAME TO kvarovi_stari`); err != nil {
		t.Fatal(err)
	}
	if w := kaoKorisnik(p.mux, http.MethodGet, put, nil, true); w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Datoteka nije složena") {
		t.Errorf("bez oznaka: %d %q", w.Code, w.Body.String())
	}
}

// Stupac kvara vrijedi po istom pravilu kao prognoza: oznaka od punog sata
// vrijedi i za očitanje koje mu je najbliže, a zatvorena usred sata do te
// minute.
func TestKvarUredjajaUIzvozuPoPraviluPrognoze(t *testing.T) {
	od := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	do := od.Add(2*time.Hour + 15*time.Minute)
	oznake := []models.KvarUredjaja{{Od: od, Do: &do}}
	for min, zeli := range map[int]string{-40: "", -20: "da", 0: "da", 134: "da", 136: ""} {
		rd := models.Reading{Source: models.ReadingSourceAutomatic, MeasuredAt: od.Add(time.Duration(min) * time.Minute)}
		if ima := kvarUredjaja(rd, oznake); ima != zeli {
			t.Errorf("%d min od početka oznake: %q, želim %q", min, ima, zeli)
		}
		rd.Source = models.ReadingSourceManual
		if ima := kvarUredjaja(rd, oznake); ima != "" {
			t.Errorf("ručno očitanje %d min od početka oznake: %q", min, ima)
		}
	}
}

// Vraćena datoteka s novim stupcima ih ne čita i ništa ne mijenja, a stara
// datoteka bez njih i dalje prolazi.
func TestVracenaDatotekaNeDiraKvalitetu(t *testing.T) {
	kad := time.Date(2026, 9, 7, 8, 0, 0, 0, models.Zagreb)
	sirovo := 355
	rd := ocitanjeZaTest(kad, 312)
	rd.SirovoCm, rd.Quality, rd.VrstaBiljeske = &sirovo, models.QualityUncertain, models.BiljeskaNepouzdano
	postojeca := map[uuid.UUID]models.Reading{rd.ID: rd}

	// puna datoteka: u novim stupcima stoje druge vrijednosti, ali čitanje ih
	// ne uzima — kakvoća, vrsta bilješke i ispravak ostaju kakvi su bili
	puna := redakOcitanjaCSV(rd.ID.String(), map[int]string{
		0: rd.ID.String(), 1: "2026-09-07 08:00", 2: "312", 6: "vodočuvar",
		12: "izmjereno", 13: "obična napomena", 15: "999",
	})
	redci, err := citajOcitanja([]byte(strings.Join(stupciOcitanja, ";")+"\n"+puna+"\n"), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || redci[0].Mijenja() {
		t.Fatalf("novi stupci su promijenili očitanje: %+v", redci)
	}

	// stara datoteka bez novih stupaca i dalje prolazi i ne dira ih
	staraGlava := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi"
	stara := rd.ID.String() + ";2026-09-07 08:00;312;;vodočuvar;;\n"
	redci, err = citajOcitanja([]byte(staraGlava+"\n"+stara), postojeca)
	if err != nil {
		t.Fatal(err)
	}
	if len(redci) != 1 || redci[0].Mijenja() {
		t.Fatalf("stara datoteka je promijenila očitanje: %+v", redci)
	}
	if redci[0].Novo.Quality != models.QualityUncertain || redci[0].Novo.VrstaBiljeske != models.BiljeskaNepouzdano ||
		redci[0].Novo.SirovoCm == nil || *redci[0].Novo.SirovoCm != 355 {
		t.Errorf("stara datoteka je dirnula kakvoću: %+v", redci[0].Novo)
	}
}

// redakOcitanjaCSV slaže redak s onoliko stupaca koliko ih izvoz piše.
func redakOcitanjaCSV(id string, polja map[int]string) string {
	red := make([]string, len(stupciOcitanja))
	for i := range red {
		red[i] = ""
	}
	for i, v := range polja {
		red[i] = v
	}
	return strings.Join(red, ";")
}
