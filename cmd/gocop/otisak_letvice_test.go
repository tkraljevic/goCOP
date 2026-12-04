package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/pomocnik"
)

// otisakOvogIzdanja je otisak upute Letvice i svih alata pomoćnika u ovom
// izdanju. Model (adapter) Letvice uči upravo na toj uputi i tim alatima.
const otisakOvogIzdanja = "sha256:8d417ad981951187fd29c81751bae7b9ee5c5b7be57694f0eaa96fa7198d4050"

// Svaka izmjena upute (internal/pomocnik/uputa_letvice.md) ili popisa
// alata (ime, opis, ulaz) mijenja otisak. Tada model (adapter) učen za
// staro izdanje odgovara lošije, a administrator to vidi u Letvici. Test
// pada da se to ne dogodi nehotice.
func TestOtisakOvogIzdanja(t *testing.T) {
	s, err := servisZaOtisak(bezModula{})
	if err != nil {
		t.Fatal(err)
	}
	z := s.ZaOtisak()
	if strings.Contains(z.System, "Sada je") {
		t.Error("u otisku je redak s vremenom")
	}
	if o := z.Otisak(); o != otisakOvogIzdanja {
		t.Errorf("Promijenjena je uputa Letvice (internal/pomocnik/uputa_letvice.md) ili popis alata pomoćnika, "+
			"pa je otisak sada %s. Za ovo izdanje treba novi model (adapter), učen uz novu uputu i alate "+
			"(gocop -otisak-letvice ih ispisuje). Tek kad se to dogovori, upiši novi otisak u otisakOvogIzdanja.", o)
	}
}

// Bez baze naredba ispiše sve alate, uputu bez vremena i otisak; s bazom i
// korisnikom ono što Letvica šalje tom korisniku, a otisak ostaje isti.
func TestNaredbaOtisakLetvice(t *testing.T) {
	var izlaz bytes.Buffer
	if kod := otisakLetvice("", "", "", &izlaz); kod != 0 {
		t.Fatalf("izlaz %d", kod)
	}
	var svi ispisOtiska
	if err := json.Unmarshal(izlaz.Bytes(), &svi); err != nil {
		t.Fatal(err)
	}
	if svi.Otisak != otisakOvogIzdanja || len(svi.Tools) != len(alatiPomocnika(izvoriPomocnika{}, nil)) ||
		strings.Contains(svi.System, "Sada je") {
		t.Errorf("otisak %s, %d alata", svi.Otisak, len(svi.Tools))
	}

	put := bazaZaOporavak(t)
	izlaz.Reset()
	if kod := otisakLetvice(put, "glavniadmin", "2026-12-03T18:05:00+01:00", &izlaz); kod != 0 {
		t.Fatalf("izlaz %d", kod)
	}
	var admin ispisOtiska
	if err := json.Unmarshal(izlaz.Bytes(), &admin); err != nil {
		t.Fatal(err)
	}
	if admin.Otisak != otisakOvogIzdanja || len(admin.Tools) == 0 ||
		!strings.HasSuffix(admin.System, "Sada je 3. 12. 2026. u 18:05 (po hrvatskom vremenu).\n") {
		t.Errorf("za korisnika: otisak %s, %d alata, uputa %.60q", admin.Otisak, len(admin.Tools),
			admin.System[len(admin.System)-60:])
	}
}

// Krivi poziv naredbe je izlaz 1 s razlogom u dnevniku, bez ispisa.
func TestNaredbaOtisakLetviceGreske(t *testing.T) {
	put := bazaZaOporavak(t)
	for _, c := range []struct{ db, korisnik, vrijeme, razlog string }{
		{put, "", "", "uz -db treba i -korisnik"},
		{"", "glavniadmin", "", "uz -db treba i -korisnik"},
		{put, "glavniadmin", "jučer", "-vrijeme nije RFC 3339"},
		{filepath.Join(t.TempDir(), "nema.db"), "glavniadmin", "", "nema.db"},
		{put, "nitko", "", "u bazi nema korisnika nitko"},
	} {
		d := dnevnikTesta(t)
		var izlaz bytes.Buffer
		if kod := otisakLetvice(c.db, c.korisnik, c.vrijeme, &izlaz); kod != 1 || izlaz.Len() != 0 ||
			!strings.Contains(d.String(), c.razlog) {
			t.Errorf("%+v: izlaz %d, ispis %q, dnevnik %q", c, kod, izlaz.String(), d.String())
		}
	}
	d := dnevnikTesta(t)
	if kod := otisakLetvice("", "", "", pisacKojiNePise{}); kod != 1 || !strings.Contains(d.String(), "pun disk") {
		t.Errorf("ispis koji ne prolazi: izlaz %d, dnevnik %q", kod, d.String())
	}
	zatvorena, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	_ = zatvorena.Close() // zatvorena baza: čitanje korisnika mora javiti grešku
	if _, err := korisnikIzBaze(zatvorena, "glavniadmin"); err == nil {
		t.Error("korisnik iz zatvorene baze")
	}
	if _, err := trenutakUpute(""); err != nil {
		t.Error(err)
	}
	if v, err := (bezModula{}).Visibility(context.Background(), nil, nil); err != nil || len(v) != 0 {
		t.Errorf("bez modula: %v, %v", v, err)
	}
	if err := (bezZapisa{}).Zapisi(context.Background(), pomocnik.Poziv{}); err != nil {
		t.Error(err)
	}
}

// Čvor usporedi otisak upisan uz model s otiskom izdanja: Letvica radi u
// svakom slučaju, a razlika ide u dnevnik i webu.
func TestLetvicaCvoraOtisak(t *testing.T) {
	s, err := servisZaOtisak(bezModula{})
	if err != nil {
		t.Fatal(err)
	}
	for otisak, c := range map[string]struct {
		stanje  pomocnik.StanjeOtiska
		dnevnik string
	}{
		otisakOvogIzdanja: {pomocnik.OtisakIsti, ""},
		"sha256:staro":    {pomocnik.OtisakDrugi, "model (adapter) je učen uz drukčiju uputu ili alate (otisak modela sha256:staro"},
		"":                {pomocnik.OtisakNepoznat, "nije poznato za koje je izdanje model (adapter) učen"},
	} {
		mapa := t.TempDir()
		if err := pomocnik.ZapisiPostavkeModela(mapa, pomocnik.PostavkeModela{Adresa: "http://127.0.0.1:8000/v1",
			Model: "m", Otisak: otisak}); err != nil {
			t.Fatal(err)
		}
		d := dnevnikTesta(t)
		r, stanje, verzija := letvicaCvora(s, mapa)
		if r == nil || stanje != c.stanje || verzija != "" {
			t.Errorf("%q: razgovor %v, stanje %v, verzija %q", otisak, r, stanje, verzija)
		}
		upozorenje := strings.Contains(d.String(), "Letvica: ")
		if (c.dnevnik == "") == upozorenje || !strings.Contains(d.String(), c.dnevnik) {
			t.Errorf("%q: dnevnik %q", otisak, d.String())
		}
		if w := (&pomocnikCvora{letvica: r, otisak: stanje}).Web(); w.OtisakLetvice != c.stanje {
			t.Errorf("%q: web %v", otisak, w.OtisakLetvice)
		}
	}
	if r, stanje, verzija := letvicaCvora(s, t.TempDir()); r != nil || stanje != pomocnik.OtisakIsti || verzija != "" {
		t.Errorf("bez modela: %v, %v, %q", r, stanje, verzija)
	}
}

// Verzija modela (adaptera) ide u dnevnik i webu; bez nje dnevnik kaže da
// je nema.
func TestLetvicaCvoraVerzija(t *testing.T) {
	s, err := servisZaOtisak(bezModula{})
	if err != nil {
		t.Fatal(err)
	}
	for verzija, redak := range map[string]string{
		"0.1": "Letvica je uključena: osnovni model Gemma, model (adapter) 0.1",
		"":    "Letvica je uključena: osnovni model Gemma, model (adapter) bez oznake verzije",
	} {
		mapa := t.TempDir()
		if err := pomocnik.ZapisiPostavkeModela(mapa, pomocnik.PostavkeModela{Adresa: "http://127.0.0.1:8000/v1",
			Model: "m", Naziv: "Gemma", Otisak: otisakOvogIzdanja, Verzija: verzija}); err != nil {
			t.Fatal(err)
		}
		d := dnevnikTesta(t)
		r, _, v := letvicaCvora(s, mapa)
		if v != verzija || !strings.Contains(d.String(), redak) {
			t.Errorf("%q: verzija %q, dnevnik %q", verzija, v, d.String())
		}
		if w := (&pomocnikCvora{letvica: r, verzija: v}).Web(); w.VerzijaLetvice != verzija {
			t.Errorf("%q: web %q", verzija, w.VerzijaLetvice)
		}
	}
}

// pisacKojiNePise javlja grešku pri svakom pisanju
type pisacKojiNePise struct{}

func (pisacKojiNePise) Write([]byte) (int, error) { return 0, errors.New("pun disk") }
