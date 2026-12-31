package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kad se baza prognoza ne da pročitati, „Slaganje računa” javlja da se računi
// trenutačno ne daju pročitati, ne pokazuje oznaku „Još nema račun”, ne nudi
// spremanje praznog obrasca i odbija POST kako postojeći račun ne bi bio
// prepisan. Tekst greške baze ide samo u dnevnik programa.
func TestSlaganjeRacunaGreskaBaze(t *testing.T) {
	h, u := rukovateljRacuna(t)
	c := h.citac()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	dnevnik := hvatajDnevnik(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	// GET stranice: poruka bez teksta baze, bez „Još nema račun” i bez obrasca za spremanje.
	w := httptest.NewRecorder()
	r := zahtjevOsobe(http.MethodGet, adresaRacuna("B", oznakaImena("Potok Lug"), "potok-srednji"), "", admin)
	h.ShowRacun(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET Slaganje računa: %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "ne daju pročitati") || !strings.Contains(body, "Pokušaj ponovno") {
		t.Errorf("stranica ne javlja da se računi ne daju pročitati")
	}
	if strings.Contains(body, oznakaBezRac.Natpis) {
		t.Errorf("uz grešku čitanja ne smije pisati %q", oznakaBezRac.Natpis)
	}
	if strings.Contains(body, "<form method=\"POST\"") || strings.Contains(body, "Spremi nacrt") {
		t.Errorf("uz grešku čitanja ne smije se nuditi obrazac za spremanje")
	}
	if strings.Contains(body, "sql:") {
		t.Errorf("tekst greške baze procurio je na stranicu")
	}
	if !strings.Contains(dnevnik.String(), "sql:") {
		t.Errorf("greška čitanja nije zapisana u dnevnik programa: %q", dnevnik.String())
	}

	// POST spremanja dok se baza ne da pročitati mora biti odbijen bez upisa.
	f := url.Values{
		"sektor":   {"B"},
		"vodotok":  {oznakaImena("Potok Lug")},
		"letva":    {"potok-srednji"},
		"radnja":   {"spremi"},
		"velicina": {"vodostaj"},
		"ulaz":     {"potok-gornji"},
	}
	lok := posaljiRacun(h, f, admin, false)
	if !strings.Contains(lok, "error=") || !strings.Contains(lok, "ne daju pročitati") {
		t.Errorf("POST pri grešci čitanja mora vratiti poruku greške, dobio %q", lok)
	}
	if strings.Contains(lok, "sql:") {
		t.Errorf("tekst greške baze procurio je u poruku preusmjeravanja: %q", lok)
	}
	if len(u.spremljeni) != 0 {
		t.Errorf("nacrt je spremljen iako se baza nije dala pročitati: %d", len(u.spremljeni))
	}
}

// Kad se baza prognoza ne da pročitati, „Model prognoze” javlja da se računi
// trenutačno ne daju pročitati i ne prikazuje oznaku „Još nema prognoze” uz
// vodotoke; tekst greške baze ide samo u dnevnik programa.
func TestModelPrognozeGreskaBaze(t *testing.T) {
	h, _ := rukovateljRacuna(t)
	h.SetModel(predlozakStranice(t, "prognoze_model.html"))
	// Još jedna letva na istom vodotoku nije nužna, ali provjeravamo i odabrani vodotok.
	st := &models.Station{ID: uuid.New(), Code: "potok-drugi", Name: "Drugi Lug", Watercourse: "Potok Lug", Stationing: "rkm 2+000", PrateSektori: []string{"B"}}
	if err := h.stations.CreateStation(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, st, ""); err != nil {
		t.Fatal(err)
	}
	c := h.citac()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	dnevnik := hvatajDnevnik(t)
	admin := &models.UserPermissions{IsGlobalAdmin: true}

	w := httptest.NewRecorder()
	r := zahtjevOsobe(http.MethodGet, adresaModela("B", oznakaImena("Potok Lug")), "", admin)
	h.ShowModel(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET Model prognoze: %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "ne daju pročitati") || !strings.Contains(body, "Pokušaj ponovno") {
		t.Errorf("stranica Model prognoze ne javlja da se računi ne daju pročitati")
	}
	if strings.Contains(body, oznakaNema.Natpis) {
		t.Errorf("uz grešku čitanja ne smije pisati %q", oznakaNema.Natpis)
	}
	if strings.Contains(body, "sql:") {
		t.Errorf("tekst greške baze procurio je na stranicu Model prognoze")
	}
	if !strings.Contains(dnevnik.String(), "sql:") {
		t.Errorf("greška čitanja nije zapisana u dnevnik programa: %q", dnevnik.String())
	}
	// I pomoćne metode čitanja dnevnih zapisa/nacrta na zatvorenoj bazi vraćaju
	// prazno bez panike i bilježe grešku u dnevnik programa.
	if h.zapisiModela() != nil || h.imaDnevniBlok("potok-srednji") {
		t.Error("zatvorena baza ne smije vratiti zapise ni dnevni blok")
	}
	if _, ima := h.dnevniNacrt("potok-srednji"); ima {
		t.Error("zatvorena baza ne smije vratiti dnevni nacrt")
	}

	// Kad citac vrati nil (baza još nije otvorena), nije greška čitanja.
	bez := &PrognozeHandler{citac: func() *CitacPrognoza { return nil }}
	if rm := bez.racuniModela(); rm.neprocitano || len(rm.glavni)+len(rm.nacrti)+len(rm.zapisi) != 0 {
		t.Errorf("nil čitač za racuniModela: %+v", rm)
	}
	if st := bez.stanjaModela(); st.neprocitano || len(st.izdane)+len(st.racun)+len(st.neprovjerene) != 0 {
		t.Errorf("nil čitač za stanjaModela: %+v", st)
	}

	// Otvorena baza s izdanjem i namještenim pojasima puni izdane i racun bez greške.
	put := bazaPrognozaIzmisljena(t, 490000)
	otvorena, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = otvorena.Close() })
	okH := &PrognozeHandler{citac: func() *CitacPrognoza { return otvorena }}
	if st := okH.stanjaModela(); st.neprocitano || !st.izdane["s-donja"] || !st.racun["s-donja"] {
		t.Errorf("otvorena baza s izdanjem i pojasima: %+v", st)
	}
	if z := okH.zapisiModela(); z == nil {
		t.Error("otvorena baza za zapisiModela mora vratiti praznu mapu, ne nil")
	}
}
