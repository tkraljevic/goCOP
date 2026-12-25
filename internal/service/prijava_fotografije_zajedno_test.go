package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// dodajSliku dodaje jednu fotografiju nacrtu, kao obrazac u kojem je sve drugo ostalo isto
func dodajSliku(ctx context.Context, s *PrijavaService, u *models.User, id, naziv string, podaci []byte) (*models.PrijavaSTerena, error) {
	p, err := s.nacrtVlasnika(ctx, u, id)
	if err != nil {
		return nil, err
	}
	f, err := PripremiFotografiju(naziv, podaci)
	if err != nil {
		return nil, err
	}
	return p, s.spremiSFotografijama(ctx, p, []NovaFotografija{f})
}

func probneFotografije(t *testing.T, nazivi ...string) []NovaFotografija {
	t.Helper()
	var out []NovaFotografija
	for _, n := range nazivi {
		f, err := PripremiFotografiju(n, sivaFotografija(t))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// Tekst i fotografije idu u istu verziju prijave: računalo koje je dobije zna
// za sve fotografije
func TestPrijavaSFotografijamaJeJednaVerzija(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	unos := UnosPrijave{Vrsta: models.PrijavaObavijest, Naslov: "Oštećena rampa", Opis: "brava odrezana", Datum: time.Now()}
	verzija := func(id string) (n int) {
		t.Helper()
		if err := o.baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity_id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	p, err := o.prijave.Spremi(ctx, o.pero, "", unos, probneFotografije(t, "rampa.png", "brava.png")...)
	if err != nil || len(p.Slike) != 2 || p.CreatedAt.IsZero() {
		t.Fatalf("nova prijava: %+v %v", p, err)
	}
	if n := verzija(p.ID); n != 1 {
		t.Errorf("nova prijava s dvije fotografije ima %d verzija, želim 1", n)
	}
	unos.Opis = "brava zamijenjena"
	if p, err = o.prijave.Spremi(ctx, o.pero, p.ID, unos, probneFotografije(t, "nova.png")...); err != nil {
		t.Fatal(err)
	}
	if n := verzija(p.ID); n != 2 || len(p.Slike) != 3 || len(o.prijave.Slike(ctx, p)) != 3 {
		t.Errorf("izmjena: %d verzija, %d fotografija", n, len(p.Slike))
	}
}

// Kad se išta ne da spremiti, ne ostaje ni prijava ni sadržaj fotografija
func TestPrijavaSFotografijamaSveIliNista(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	unos := UnosPrijave{Vrsta: models.PrijavaObavijest, Naslov: "Oštećena rampa", Opis: "brava odrezana", Datum: time.Now()}
	nemaNicega := func(sto string, nove []NovaFotografija) {
		t.Helper()
		var n int
		if err := o.baza.QueryRow(`SELECT COUNT(*) FROM prijave`).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: ostalo je %d prijava, %v", sto, n, err)
		}
		for _, f := range nove {
			if b, err := o.repo.Slika(ctx, f.opis.ID); err != nil || len(b) > 0 {
				t.Errorf("%s: fotografija %s je ostala, %v", sto, f.opis.Naziv, err)
			}
		}
	}

	previse := probneFotografije(t, "1", "2", "3", "4", "5", "6", "7")
	if _, err := o.prijave.Spremi(ctx, o.pero, "", unos, previse...); err == nil || !strings.Contains(err.Error(), "najviše 6 fotografija, a s ovima bi ih imala 7") {
		t.Errorf("previše fotografija: %v", err)
	}
	nemaNicega("previše", previse)

	dvije := probneFotografije(t, "rampa.png", "brava.png")
	dvije[1].jpg = nil // spremište ne prima prazan sadržaj
	if _, err := o.prijave.Spremi(ctx, o.pero, "", unos, dvije...); err == nil || !strings.Contains(err.Error(), "fotografiju brava.png program nije mogao zapisati") {
		t.Errorf("fotografija koja se ne da spremiti: %v", err)
	}
	nemaNicega("fotografija", dvije)

	if _, err := o.baza.Exec(`CREATE TRIGGER ne_prima BEFORE INSERT ON prijave BEGIN SELECT RAISE(ABORT, 'pun disk'); END`); err != nil {
		t.Fatal(err)
	}
	dvije = probneFotografije(t, "rampa.png", "brava.png")
	if _, err := o.prijave.Spremi(ctx, o.pero, "", unos, dvije...); err == nil {
		t.Error("upis prijave je prošao")
	}
	nemaNicega("prijava", dvije)
}
