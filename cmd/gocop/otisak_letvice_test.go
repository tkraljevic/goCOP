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
	"gocop/internal/repository"
	"gocop/internal/service"
)

// otisakOvogIzdanja je otisak upute Letvice i svih alata pomoćnika u ovom
// izdanju. Model (adapter) Letvice uči upravo na toj uputi i tim alatima.
const otisakOvogIzdanja = "sha256:778667f2221beab29dae270f9a48938dd2cc2308e8b0422231b1c85683d26d48"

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
	if kod := otisakLetvice("", "", &izlaz); kod != 0 {
		t.Fatalf("izlaz %d", kod)
	}
	var svi ispisOtiska
	if err := json.Unmarshal(izlaz.Bytes(), &svi); err != nil {
		t.Fatal(err)
	}
	letvici := 0 // Letvica ne dobiva alate za upis ni alate samo za /mcp
	for _, a := range alatiPomocnika(izvoriPomocnika{}, nil) {
		if !a.Upis && !a.SamoMCP {
			letvici++
		}
	}
	if svi.Otisak != otisakOvogIzdanja || len(svi.Tools) != letvici ||
		strings.Contains(svi.System, "Sada je") {
		t.Errorf("otisak %s, %d alata", svi.Otisak, len(svi.Tools))
	}

	put := bazaZaOporavak(t)
	izlaz.Reset()
	if kod := otisakLetvice(put, "glavniadmin", &izlaz); kod != 0 {
		t.Fatalf("izlaz %d", kod)
	}
	var admin ispisOtiska
	if err := json.Unmarshal(izlaz.Bytes(), &admin); err != nil {
		t.Fatal(err)
	}
	// uputa korisnika je ista kao uputa otiska: sat ide u pitanje
	if admin.Otisak != otisakOvogIzdanja || len(admin.Tools) == 0 || admin.System != svi.System {
		t.Errorf("za korisnika: otisak %s, %d alata, uputa %.60q", admin.Otisak, len(admin.Tools),
			admin.System[len(admin.System)-60:])
	}
}

// Krivi poziv naredbe je izlaz 1 s razlogom u dnevniku, bez ispisa.
func TestNaredbaOtisakLetviceGreske(t *testing.T) {
	put := bazaZaOporavak(t)
	for _, c := range []struct{ db, korisnik, razlog string }{
		{put, "", "uz -db treba i -korisnik"},
		{"", "glavniadmin", "uz -db treba i -korisnik"},
		{filepath.Join(t.TempDir(), "nema.db"), "glavniadmin", "nema.db"},
		{put, "nitko", "u bazi nema korisnika nitko"},
	} {
		d := dnevnikTesta(t)
		var izlaz bytes.Buffer
		if kod := otisakLetvice(c.db, c.korisnik, &izlaz); kod != 1 || izlaz.Len() != 0 ||
			!strings.Contains(d.String(), c.razlog) {
			t.Errorf("%+v: izlaz %d, ispis %q, dnevnik %q", c, kod, izlaz.String(), d.String())
		}
	}
	d := dnevnikTesta(t)
	if kod := otisakLetvice("", "", pisacKojiNePise{}); kod != 1 || !strings.Contains(d.String(), "pun disk") {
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
	if v, err := (bezModula{}).Visibility(context.Background(), nil, nil); err != nil || len(v) != 0 {
		t.Errorf("bez modula: %v, %v", v, err)
	}
	if err := (bezZapisa{}).Zapisi(context.Background(), pomocnik.Poziv{}); err != nil {
		t.Error(err)
	}
}

// pisacKojiNePise javlja grešku pri svakom pisanju
type pisacKojiNePise struct{}

func (pisacKojiNePise) Write([]byte) (int, error) { return 0, errors.New("pun disk") }

// Izdanje i otisak Letvice samo se ispišu, bez postavki čvora; bez tih
// zastavica program ide dalje
func TestSamoIspis(t *testing.T) {
	var b bytes.Buffer
	if izlaz, ok := samoIspis(zastavice{ispisiIzdanje: true}, &b); !ok || izlaz != 0 || b.String() != redakIzdanja()+"\n" {
		t.Errorf("izdanje: %d %v %q", izlaz, ok, b.String())
	}
	b.Reset()
	if izlaz, ok := samoIspis(zastavice{otisakLetvice: true}, &b); !ok || izlaz != 0 || !strings.Contains(b.String(), otisakOvogIzdanja) {
		t.Errorf("otisak: %d %v", izlaz, ok)
	}
	if _, ok := samoIspis(zastavice{}, &b); ok {
		t.Error("bez zastavica program mora ići dalje")
	}
}

// Letvica nikad ne vidi alat za upis ni alat samo za /mcp: test gleda
// stvarni popis alata pomoćnika, pa ga ni alat dodan sutra ne zaobiđe.
// Korisnik je globalni administrator s ključem za upis, koji vidi najviše.
func TestLetvicaNikadNeVidiUpis(t *testing.T) {
	zabranjeni := map[string]bool{}
	for _, a := range alatiPomocnika(izvoriPomocnika{}, nil) {
		if a.Upis || a.SamoMCP {
			zabranjeni[a.Ime] = true
		}
	}
	if len(zabranjeni) == 0 {
		t.Fatal("nema nijednog alata za upis ni samo za /mcp; test više ništa ne provjerava")
	}
	provjeri := func(kome string, u pomocnik.UputaIAlati) {
		t.Helper()
		if len(u.Tools) == 0 {
			t.Fatalf("%s: nema alata", kome)
		}
		for _, a := range u.Tools {
			if zabranjeni[a.Function.Name] {
				t.Errorf("%s: Letvica dobiva %s", kome, a.Function.Name)
			}
		}
	}
	s, err := servisZaOtisak(bezModula{})
	if err != nil {
		t.Fatal(err)
	}
	provjeri("otisak", s.ZaOtisak())

	baza, err := sql.Open("sqlite", db.SamoZaCitanje(bazaZaOporavak(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	k, err := korisnikIzBaze(baza, "glavniadmin")
	if err != nil {
		t.Fatal(err)
	}
	k.Upis = true
	s, err = servisZaOtisak(service.NewModuleService(repository.NewModuleRepository(baza, nil)))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.ZaKorisnika(context.Background(), k)
	if err != nil {
		t.Fatal(err)
	}
	provjeri("globalni administrator s upisom", u)
}
