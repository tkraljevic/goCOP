package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/prognoza"
)

func probniPragovi() prognoza.PragoviKise {
	return prognoza.PragoviKise{
		Dan1:   [3]float64{25, 45, 70},
		Dan3:   [3]float64{45, 70, 105},
		Godina: 30,
	}
}

// Kartica Jače oborine na Naslovnoj ne smije uz zelenu kvačicu javiti „Nema
// jače kiše.” kad nijedan sliv nema podatke ili usporedbu; kad ih nema samo
// dio, rečenica o ostalima ostaje, a uz nju piše za koje se ne zna.
func TestKarticaJacihOborinaNepoznato(t *testing.T) {
	// Prazni podaci -> ne može se ocijeniti, nikako PraznoGotovo.
	k := karticaJacihOborina(kisaSlivovaPodaci{}, sadNaslovne)
	if k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || strings.Contains(k.Prazno.Tekst, "Nema jače kiše") {
		t.Errorf("prazni podaci: %+v", k.Prazno)
	}

	// Nijedan sliv nema podatke o kiši.
	k = karticaJacihOborina(kisaSlivovaPodaci{Slivovi: []SlivUKisi{
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: false, Pragovi: probniPragovi()}, Naziv: "Gornja Drava"},
	}}, sadNaslovne)
	if k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || !strings.Contains(k.Prazno.Tekst, "ne može ocijeniti") || !strings.Contains(k.Prazno.Tekst, "podaci o kiši") {
		t.Errorf("svi bez podataka: %+v", k.Prazno)
	}

	// Nijedan sliv nema povijest za usporedbu.
	k = karticaJacihOborina(kisaSlivovaPodaci{Slivovi: []SlivUKisi{
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, Palo24: 10}, Naziv: "Gornja Drava"},
	}}, sadNaslovne)
	if k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || !strings.Contains(k.Prazno.Tekst, "ne može ocijeniti") || !strings.Contains(k.Prazno.Tekst, "povijesti") {
		t.Errorf("svi bez usporedbe: %+v", k.Prazno)
	}

	// Mješavina bez ijednog ocijenjenog sliva.
	k = karticaJacihOborina(kisaSlivovaPodaci{Slivovi: []SlivUKisi{
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: false, Pragovi: probniPragovi()}, Naziv: "Gornja Drava"},
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "B", Ima: true}, Naziv: "Mura"},
	}}, sadNaslovne)
	if k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || !strings.Contains(k.Prazno.Tekst, "podaci") || !strings.Contains(k.Prazno.Tekst, "povijesti") {
		t.Errorf("mješavina bez ocijenjenih: %+v", k.Prazno)
	}

	// Dio slivova ocijenjen (nema jače kiše), dio bez podataka i bez usporedbe.
	k = karticaJacihOborina(kisaSlivovaPodaci{Slivovi: []SlivUKisi{
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, Pragovi: probniPragovi()}, Naziv: "Gornja Drava"},
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "B", Ima: false, Pragovi: probniPragovi()}, Naziv: "Mura"},
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "C", Ima: true}, Naziv: "Botovo"},
	}}, sadNaslovne)
	if k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno ||
		!strings.Contains(k.Prazno.Tekst, "Nema jače kiše.") ||
		!strings.Contains(k.Prazno.Tekst, "Mura") || !strings.Contains(k.Prazno.Tekst, "Botovo") {
		t.Errorf("djelomično mirno: %+v", k.Prazno)
	}

	// Dio ima jaku kišu, dio nema podatke: kartica s jakom kišom izgleda kao
	// dosad, a u napomeni stoje neocijenjeni slivovi.
	jaka := SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, Palo24: 55, Razina: 2, Pragovi: probniPragovi()}, Naziv: "Gornja Drava"}
	k = karticaJacihOborina(kisaSlivovaPodaci{
		Slivovi:    []SlivUKisi{jaka, {StanjeSliva: prognoza.StanjeSliva{Sliv: "B", Ima: false}, Naziv: "Mura"}},
		Upozorenja: []SlivUKisi{jaka},
	}, sadNaslovne)
	if k.Tijelo != "kisa" || !strings.Contains(k.Napomena, "Mura") {
		t.Errorf("jaka kiša uz nepoznati sliv: tijelo=%q napomena=%q", k.Tijelo, k.Napomena)
	}

	// Svi slivovi ocijenjeni i nema jače kiše -> zelena kvačica.
	k = karticaJacihOborina(kisaSlivovaPodaci{Slivovi: []SlivUKisi{
		{StanjeSliva: prognoza.StanjeSliva{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true, Pragovi: probniPragovi()}, Naziv: "Gornja Drava"},
	}}, sadNaslovne)
	if k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo || k.Prazno.Tekst != "Nema jače kiše." || k.Napomena != "" {
		t.Errorf("sve ocijenjeno mirno: prazno=%+v napomena=%q", k.Prazno, k.Napomena)
	}
}

// Rečenica o kiši u Excel sažetku javlja kad se kiša ne može ocijeniti,
// a kad fali samo dio slivova navodi koje slivove nije ocijenila.
func TestRecenicaKiseNepoznato(t *testing.T) {
	if s := recenicaKise(nil, nil); s != "" {
		t.Errorf("bez izvora: %q", s)
	}
	if s := recenicaKise(nil, errors.New("sqlite locked")); !strings.Contains(s, "ne može ocijeniti") || strings.Contains(s, "sqlite") {
		t.Errorf("greška izvora: %q", s)
	}
	if s := recenicaKise([]prognoza.StanjeSliva{}, nil); !strings.Contains(s, "ne može ocijeniti") {
		t.Errorf("prazan popis: %q", s)
	}
	if s := recenicaKise([]prognoza.StanjeSliva{{Sliv: "A", Ima: false}}, nil); !strings.Contains(s, "ne može ocijeniti") || !strings.Contains(s, "podaci o kiši") {
		t.Errorf("bez podataka: %q", s)
	}
	if s := recenicaKise([]prognoza.StanjeSliva{{Sliv: "A", Ima: true}}, nil); !strings.Contains(s, "ne može ocijeniti") || !strings.Contains(s, "povijesti") {
		t.Errorf("bez usporedbe: %q", s)
	}
	// Djelomično bez jače kiše.
	s := recenicaKise([]prognoza.StanjeSliva{
		{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true, Pragovi: probniPragovi()},
		{Sliv: "B", Ima: false},
		{Sliv: "C", Ima: true},
	}, nil)
	if !strings.Contains(s, "Na slivovima nema jače kiše") || !strings.Contains(s, "B") || !strings.Contains(s, "C") {
		t.Errorf("djelomično mirno: %q", s)
	}
	// Djelomično uz jaču kišu.
	s = recenicaKise([]prognoza.StanjeSliva{
		{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true, Palo72: 80, Dolazi48: 10, Razina: 2, Pragovi: probniPragovi()},
		{Sliv: "B", Ima: false},
	}, nil)
	if !strings.Contains(s, "Jača kiša na slivovima") || !strings.Contains(s, "B") {
		t.Errorf("djelomično s jakom kišom: %q", s)
	}
	// Sve ocijenjeno i mirno.
	if s := recenicaKise([]prognoza.StanjeSliva{{Sliv: "A", Ima: true, ImaPalo72: true, ImaDolazi48: true, Pragovi: probniPragovi()}}, nil); s != "Na slivovima nema jače kiše, ni u zadnja tri dana ni u prognozi za sljedeća dva." {
		t.Errorf("sve mirno: %q", s)
	}
}

// Pločica kiše po slivovima ne piše „Na međuslivovima nema jače kiše.” kad
// nijedan sliv nema podatke ili usporedbu.
func TestPlocicaKiseSlivovaNepoznato(t *testing.T) {
	s := &Server{kisaSlivova: func(context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
		return []prognoza.StanjeSliva{{Sliv: "A", Ima: true, Palo24: 12}}, nil, nil
	}}
	w := httptest.NewRecorder()
	s.ShowKisaSlivova(w, httptest.NewRequest(http.MethodGet, "/vrijeme/kisa-slivova", nil))
	body := w.Body.String()
	if strings.Contains(body, "Na međuslivovima nema jače kiše") || !strings.Contains(body, "ne može ocijeniti") {
		t.Errorf("pločica bez usporedbe: %s", body)
	}
}

// Na Prognoze › Vrijeme i Slivovi međusliv bez povijesti ne piše „uobičajeno”.
func TestRijetkostKiseBezPovijesti(t *testing.T) {
	bezPraga := redakSliva(SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "G", Ima: true, Palo24: 15, Dolazi48: 5}})
	if bezPraga.Rijetko == "uobičajeno" || !strings.Contains(bezPraga.Rijetko, "povijesti") {
		t.Errorf("bez pragova: %q", bezPraga.Rijetko)
	}
	sPragom := redakSliva(SlivUKisi{StanjeSliva: prognoza.StanjeSliva{Sliv: "G", Ima: true, ImaPalo72: true, ImaDolazi48: true, Palo24: 5, Pragovi: probniPragovi()}})
	if sPragom.Rijetko != "uobičajeno" {
		t.Errorf("s pragovima ispod praga: %q", sPragom.Rijetko)
	}
}
