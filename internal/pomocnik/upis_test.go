package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

func TestPrijedlozi(t *testing.T) {
	sad := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	p := NoviPrijedlozi(func() time.Time { return sad })
	ana := upisniKorisnik(korisnik("ana", false))

	oznaka, istjece := p.Spremi(ana, "update_station", 7)
	if len(oznaka) != 10 || !istjece.Equal(sad.Add(TrajanjePrijedloga)) {
		t.Fatalf("oznaka %q, istječe %v", oznaka, istjece)
	}
	bora := upisniKorisnik(korisnik("bora", false))
	drugiKljuc := ana
	drugiKljuc.KljucID = uuid.NewString()
	for _, s := range []struct {
		k    Korisnik
		alat string
	}{{bora, "update_station"}, {drugiKljuc, "update_station"}, {ana, "drugi_alat"}} {
		if _, err := p.Uzmi(s.k, s.alat, oznaka); !errors.Is(err, ErrPrijedlog) {
			t.Errorf("%s/%s: %v", s.k.User.Username, s.alat, err)
		}
	}
	if v, err := p.Uzmi(ana, "update_station", oznaka); err != nil || v != 7 {
		t.Fatalf("Uzmi: %v, %v", v, err)
	}
	if _, err := p.Uzmi(ana, "update_station", oznaka); !errors.Is(err, ErrPrijedlog) {
		t.Error("prijedlog vrijedi dvaput")
	}

	// istekao prijedlog se ne vraća, a sljedeće spremanje ga počisti
	oznaka, _ = p.Spremi(ana, "update_station", 1)
	sad = sad.Add(TrajanjePrijedloga)
	if _, err := p.Uzmi(ana, "update_station", oznaka); !errors.Is(err, ErrPrijedlog) {
		t.Error("istekao prijedlog")
	}
	staro, _ := p.Spremi(bora, "update_station", 1)
	sad = sad.Add(TrajanjePrijedloga)
	p.Spremi(ana, "update_station", 1)
	if _, ima := p.m[staro]; ima {
		t.Error("istekao prijedlog nije počišćen")
	}

	// jedan korisnik drži najviše najvisePrijedloga; najstariji ispada
	var prvi string
	for i := range najvisePrijedloga + 1 {
		sad = sad.Add(time.Second)
		o, _ := p.Spremi(bora, "update_station", i)
		if i == 0 {
			prvi = o
		}
	}
	if _, ima := p.m[prvi]; ima {
		t.Error("najstariji prijedlog nije ispao")
	}
	if n := brojPrijedloga(p, bora); n != najvisePrijedloga {
		t.Errorf("bora drži %d prijedloga", n)
	}
	if korisnikID(Korisnik{}) != "" {
		t.Error("korisnik bez računa")
	}
	if NoviPrijedlozi(nil).sat == nil {
		t.Error("prazan sat")
	}
}

func brojPrijedloga(p *Prijedlozi, k Korisnik) int {
	n := 0
	for _, pr := range p.m {
		if pr.korisnik == korisnikID(k) {
			n++
		}
	}
	return n
}

func TestPotvrdaUpisa(t *testing.T) {
	for _, s := range []struct {
		p       PotvrdaUpisa
		potvrda bool
		greska  bool
	}{
		{PotvrdaUpisa{}, false, false},
		{PotvrdaUpisa{Proposal: "p-1", Confirm: true}, true, false},
		{PotvrdaUpisa{Confirm: true}, false, true},
		{PotvrdaUpisa{Proposal: " p-1 "}, false, true},
	} {
		potvrda, err := s.p.Potvrda()
		if potvrda != s.potvrda || (err != nil) != s.greska {
			t.Errorf("%+v: %v, %v", s.p, potvrda, err)
		}
	}
}

// Alat mora ili samo čitati ili upisivati; alat za upis mora navesti briše li
// ili zamjenjuje postojeće podatke (Ucinak).
func TestAlatCitaIliUpisuje(t *testing.T) {
	izvedba := func(context.Context, Korisnik, json.RawMessage) (any, error) { return nil, nil }
	for _, a := range []Alat{
		{Ime: "oba", Opis: "x", Modul: Uvijek, SamoCita: true, Upis: true, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba},
		{Ime: "nijedno", Opis: "x", Modul: Uvijek, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba},
		{Ime: "upis_bez_ucinka", Opis: "x", Modul: models.ModuleRegisters, Upis: true, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba},
		{Ime: "cita_s_ucinkom", Opis: "x", Modul: models.ModuleRegisters, SamoCita: true, Ucinak: UpisMijenja, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba},
	} {
		if err := provjeriAlat(&a); err == nil {
			t.Errorf("%s prošao", a.Ime)
		}
	}
	for _, ucinak := range []UcinakUpisa{UpisSamoDodaje, UpisMijenja} {
		upis := Alat{Ime: "upis", Opis: "x", Modul: models.ModuleRegisters, Upis: true, Ucinak: ucinak, Ulaz: json.RawMessage(`{}`), Izvedi: izvedba}
		if err := provjeriAlat(&upis); err != nil {
			t.Errorf("ucinak %d: %v", ucinak, err)
		}
	}
}

// Ključ s upisom dobiva uputu o prijedlogu i potvrdi, a ključ bez upisa
// ostaje „sve samo čitaš”
func TestUputaZaKljuc(t *testing.T) {
	if u := uputaZa(Korisnik{}); !strings.Contains(u, "sve samo čitaš") || strings.Contains(u, "confirm=true") {
		t.Errorf("bez upisa: %q", u)
	}
	if u := uputaZa(Korisnik{Upis: true}); strings.Contains(u, "sve samo čitaš") || !strings.Contains(u, "Nikad ne potvrđuj sam") {
		t.Errorf("s upisom: %q", u)
	}
}
