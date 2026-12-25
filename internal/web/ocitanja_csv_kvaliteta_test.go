package web

import (
	"net/http"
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
	if !strings.HasSuffix(strings.Join(redci[0], ";"), "kakvoca;vrsta_biljeske;kvar_uredjaja;sirovo_cm") {
		t.Errorf("zaglavlje nema nove stupce: %q", redci[0])
	}
	red := redci[1]
	zadnji := red[len(red)-4:]
	if strings.Join(zadnji, "|") != "sumnjivo|nepouzdano očitanje|da|355" {
		t.Errorf("zadnji stupci: %q", zadnji)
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
