package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// pitanjeZaServis pošalje pitanje i vrati ga; odgovor po želji. Opis nosi i
// odgovor, jer isto pitanje poslano dvaput u deset minuta ostaje jedna prijava.
func pitanjeZaServis(t *testing.T, s *PrijavaGreskeService, u *models.User, odgovor string) *models.PrijavaGreske {
	t.Helper()
	ctx := context.Background()
	p, err := s.Posalji(ctx, u, UlazPrijaveGreske{Vrsta: models.VrstaPrijavePitanje, Opis: "Što znači ljubičasta crta? " + odgovor, Stranica: "/prognoze"})
	if err != nil {
		t.Fatal(err)
	}
	if odgovor != "" {
		if p, err = s.Odgovori(ctx, u, p.ID, models.StanjePrijaveURadu, odgovor); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestObjaviPitanje(t *testing.T) {
	s, u := servisPrijavaGreske(t)
	ctx := context.Background()
	admin := &models.User{FullName: "Iva Primjer"}
	s.sat = func() time.Time { return time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC) }
	p := pitanjeZaServis(t, s, u, "To je vodostaj jutros u 7 sati.")

	o, err := s.Objavi(ctx, admin, p.ID, true, "  Što znači ljubičasta crta na profilu?\r\n", "prognoza")
	if err != nil {
		t.Fatal(err)
	}
	if !o.UPomoci || o.PitanjeZaObjavu != "Što znači ljubičasta crta na profilu?" || o.OdgovorZaObjavu != "To je vodostaj jutros u 7 sati." ||
		o.TemaObjave != "prognoza" || o.Objavio != "Iva Primjer" || o.ObjavljenoKad() != "3. 12. 2026." {
		t.Fatalf("uvršteno: %+v", o)
	}
	// novi odgovor pitaču ne mijenja Pomoć dok se ponovno ne spremi
	if _, err := s.Odgovori(ctx, u, p.ID, models.StanjePrijaveRijeseno, "Crta je vodostaj u 7 sati; prekinuta je gdje nema očitanja."); err != nil {
		t.Fatal(err)
	}
	nakon, err := s.Get(ctx, p.ID)
	if err != nil || nakon.OdgovorZaObjavu != "To je vodostaj jutros u 7 sati." || !nakon.UPomoci {
		t.Fatalf("odgovor nakon uvrštavanja promijenio je objavu: %+v %v", nakon, err)
	}
	ponovno, err := s.Objavi(ctx, admin, p.ID, true, nakon.PitanjeZaObjavu, "prognoza")
	if err != nil || ponovno.OdgovorZaObjavu != "Crta je vodostaj u 7 sati; prekinuta je gdje nema očitanja." {
		t.Fatalf("ponovno spremanje: %+v %v", ponovno, err)
	}

	// skidanje kvačice: pitanje nije u Pomoći, a polja ostaju
	povuceno, err := s.Objavi(ctx, admin, p.ID, false, "", "")
	if err != nil || povuceno.UPomoci || povuceno.PitanjeZaObjavu == "" || povuceno.OdgovorZaObjavu == "" || povuceno.TemaObjave != "prognoza" {
		t.Fatalf("povlačenje: %+v %v", povuceno, err)
	}
	if procitano, err := s.Get(ctx, p.ID); err != nil || procitano.UPomoci {
		t.Error("povučeno pitanje i dalje je u Pomoći")
	}
}

// Isto spremanje dvaput, i povlačenje neuvrštenog, ne pišu novu verziju
func TestObjaviBezPromjeneBezVerzije(t *testing.T) {
	s, u, baza := servisPrijavaGreskeSBazom(t)
	ctx := context.Background()
	admin := &models.User{FullName: "Iva Primjer"}
	p := pitanjeZaServis(t, s, u, "Odgovor.")
	broj := func() int {
		var n int
		if err := baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = 'prijave_gresaka' AND entity_id = ?`, p.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	pocetak := broj()
	if _, err := s.Objavi(ctx, admin, p.ID, false, "", ""); err != nil || broj() != pocetak {
		t.Errorf("povlačenje neuvrštenog: %d verzija, %v", broj()-pocetak, err)
	}
	for range 2 {
		if _, err := s.Objavi(ctx, admin, p.ID, true, "Pitanje?", "ostalo"); err != nil {
			t.Fatal(err)
		}
	}
	if broj() != pocetak+1 {
		t.Errorf("isto uvrštavanje dvaput: %d novih verzija", broj()-pocetak)
	}
}

func TestObjaviOdbija(t *testing.T) {
	s, u := servisPrijavaGreske(t)
	ctx := context.Background()
	admin := &models.User{FullName: "Iva Primjer"}
	bezOdgovora := pitanjeZaServis(t, s, u, "")
	odgovoreno := pitanjeZaServis(t, s, u, "Odgovor.")
	greska, err := s.Posalji(ctx, u, UlazPrijaveGreske{Vrsta: models.VrstaPrijaveGreska, Opis: "Graf se ne crta."})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Odgovori(ctx, u, greska.ID, models.StanjePrijaveRijeseno, "Popravljeno."); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		ime     string
		admin   *models.User
		id      string
		pitanje string
		tema    string
		zeli    error
	}{
		{"bez administratora", nil, odgovoreno.ID, "Pitanje?", "ostalo", ErrPrijavaBezKorisnika},
		{"nema prijave", admin, "nema", "Pitanje?", "ostalo", ErrPrijavaNePostoji},
		{"greška nije pitanje", admin, greska.ID, "Pitanje?", "ostalo", ErrNijePitanje},
		{"bez odgovora", admin, bezOdgovora.ID, "Pitanje?", "ostalo", ErrPitanjeBezOdgovora},
		{"prazno pitanje", admin, odgovoreno.ID, " \n ", "ostalo", ErrPitanjeZaObjavuPrazno},
		{"predugo pitanje", admin, odgovoreno.ID, strings.Repeat("ž", models.NajvisePitanjaZaObjavu+1), "ostalo", ErrPitanjeZaObjavuPredugo},
		{"tema izvan popisa", admin, odgovoreno.ID, "Pitanje?", "vrijeme", ErrKrivaTema},
		{"bez teme", admin, odgovoreno.ID, "Pitanje?", "", ErrKrivaTema},
	} {
		if _, err := s.Objavi(ctx, x.admin, x.id, true, x.pitanje, x.tema); !errors.Is(err, x.zeli) {
			t.Errorf("%s: %v, želi %v", x.ime, err, x.zeli)
		}
	}
	if p, err := s.Get(ctx, odgovoreno.ID); err != nil || p.UPomoci {
		t.Error("odbijeno pitanje je uvršteno")
	}
	// pitanje od točno 500 znakova prolazi
	if _, err := s.Objavi(ctx, admin, odgovoreno.ID, true, strings.Repeat("ž", models.NajvisePitanjaZaObjavu), "ostalo"); err != nil {
		t.Errorf("500 znakova: %v", err)
	}
}
