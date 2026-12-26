package models

import (
	"testing"
	"time"
)

// OtisakNacrta mijenja se pri promjeni sadržaja (tekst, vodostaj, dionice,
// „Vrijedi od”, led, napomena), a ostaje jednak pri promjeni vremena spremanja
// ili popisa primatelja.
func TestAktOtisakNacrta(t *testing.T) {
	v := 410
	osnova := func() Akt {
		return Akt{
			ID: "a1", Sektor: "P", AreaID: 1, Radnja: AktUspostava, Stupanj: PhasePrep,
			StationID: "st-1", StationName: "Primjerovo", Watercourse: "r. Primjerica",
			VodostajCm: &v, VodostajKad: time.Date(2026, 4, 10, 7, 0, 0, 0, time.UTC),
			Vrijedi:   time.Date(2026, 4, 10, 8, 0, 0, 0, time.UTC),
			Uvod:      "Uvodni tekst",
			Zavrsno:   "Završni tekst",
			Napomena:  "Napomena",
			Potpisnik: "Rukovoditelj",
			Dionice:   []AktDionica{{Code: "P.1.1", Opis: "dionica 1"}},
			UpdatedAt: time.Date(2026, 4, 10, 7, 5, 0, 0, time.UTC),
		}
	}
	a0 := osnova()
	ot0 := a0.OtisakNacrta()
	if ot0 == "" {
		t.Fatal("prazan otisak nacrta")
	}

	// Promjena vremena spremanja ili primatelja ne mijenja otisak nacrta
	istogSadrzaja := osnova()
	istogSadrzaja.UpdatedAt = istogSadrzaja.UpdatedAt.Add(time.Hour)
	istogSadrzaja.CreatedAt = istogSadrzaja.CreatedAt.Add(time.Hour)
	istogSadrzaja.Primatelji = []AktPrimatelj{{Naziv: "Primatelj", Email: "p@primjer.hr"}}
	if istogSadrzaja.OtisakNacrta() != ot0 {
		t.Error("promjena vremena ili primatelja ne smije mijenjati otisak nacrta")
	}

	// Promjena bilo kojeg vidljivog polja mijenja otisak
	for naziv, mij := range map[string]func(*Akt){
		"uvod":      func(a *Akt) { a.Uvod = "Drugi uvod" },
		"zavrsno":   func(a *Akt) { a.Zavrsno = "Drugo završno" },
		"napomena":  func(a *Akt) { a.Napomena = "Druga napomena" },
		"vodostaj":  func(a *Akt) { v2 := 420; a.VodostajCm = &v2 },
		"led":       func(a *Akt) { a.Led = true },
		"vrijedi":   func(a *Akt) { a.Vrijedi = a.Vrijedi.Add(time.Hour) },
		"dionice":   func(a *Akt) { a.Dionice = append(a.Dionice, AktDionica{Code: "P.1.2", Opis: "druga"}) },
		"potpisnik": func(a *Akt) { a.Potpisnik = "Drugi potpisnik" },
	} {
		a := osnova()
		mij(&a)
		if a.OtisakNacrta() == ot0 {
			t.Errorf("promjena %q nije promijenila otisak nacrta", naziv)
		}
	}
}
