package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// hvatacTijeka pamti tijekove koje dobije
type hvatacTijeka struct{ tijekovi []Tijek }

func (h *hvatacTijeka) ZapisiTijek(_ context.Context, t Tijek) { h.tijekovi = append(h.tijekovi, t) }

// Kad model ni poslije najviše koraka ne prestane zvati alate, završni
// odgovor bez alata ide zapisivaču bez poziva, kao u sakupljaču
func TestZavrsniOdgovorBezPoziva(t *testing.T) {
	var odgovori []Poruka
	for i := range najviseKoraka {
		odgovori = append(odgovori, Poruka{Role: "assistant", ToolCalls: []PozivAlat{poziv(fmt.Sprint(i), "get_readings", `{}`)}})
	}
	odgovori = append(odgovori, Poruka{Role: "assistant", Content: "Voda je 312 cm.",
		ToolCalls: []PozivAlat{poziv("x", "get_readings", `{}`)}})
	r, k, _, _ := probniRazgovor(t, &lazniModel{odgovori: odgovori})
	h := &hvatacTijeka{}
	r.PostaviZapisivac(h)
	if _, err := r.Pitaj(context.Background(), k, "Koliko je voda?", nil); err != nil {
		t.Fatal(err)
	}
	zadnja := h.tijekovi[0].Poruke[len(h.tijekovi[0].Poruke)-1]
	if zadnja.Content != "Voda je 312 cm." || len(zadnja.ToolCalls) != 0 {
		t.Errorf("završni odgovor za zapisivač: %+v", zadnja)
	}
}

// Zapisivač dobiva oznaku razgovora, redni broj pitanja, stranicu i
// broj ranijih poruka (prazna otpada); oznaka ide i u odgovor, da sljedeće pitanje ostane u
// istom razgovoru
func TestTijekZaZapisivac(t *testing.T) {
	r, k, _, _ := probniRazgovor(t, &lazniModel{odgovori: []Poruka{pozivModela(), tekstModela("Prvi."),
		pozivModela(), tekstModela("Drugi."), pozivModela(), tekstModela("Treći.")}})
	h := &hvatacTijeka{}
	r.PostaviZapisivac(h)
	povijest := []Izmjena{{Uloga: "user", Tekst: "Prvo?"}, {Uloga: "assistant", Tekst: "Da."},
		{Uloga: "user", Tekst: " "}, {Uloga: "user", Tekst: "Drugo?"}}
	odg, err := r.PitajUpit(context.Background(), k, Upit{Pitanje: "Treće?", Povijest: povijest, Stranica: "/stations"})
	if err != nil {
		t.Fatal(err)
	}
	prvi := h.tijekovi[0]
	if !oznakaRazgovora.MatchString(prvi.Razgovor) || odg.Razgovor != prvi.Razgovor {
		t.Errorf("oznaka %q, u odgovoru %q", prvi.Razgovor, odg.Razgovor)
	}
	if prvi.Redni != 3 || prvi.Stranica != "/stations" || prvi.Kontekst != 3 || prvi.Prekid != "" {
		t.Errorf("tijek: redni %d, stranica %q, kontekst %d, prekid %q", prvi.Redni, prvi.Stranica, prvi.Kontekst, prvi.Prekid)
	}

	// oznaka iz preglednika ostaje, a redni broj iz preglednika vrijedi
	// kad je veći od izbrojenog i nije besmislen
	for _, c := range []struct{ redni, want int }{{7, 7}, {najviseRednih, 1}} {
		if _, err := r.PitajUpit(context.Background(), k, Upit{Pitanje: "Još?", Razgovor: prvi.Razgovor, Redni: c.redni}); err != nil {
			t.Fatal(err)
		}
		z := h.tijekovi[len(h.tijekovi)-1]
		if z.Razgovor != prvi.Razgovor || z.Redni != c.want {
			t.Errorf("redni %d: oznaka %q, redni %d, a treba %d", c.redni, z.Razgovor, z.Redni, c.want)
		}
	}
}

// Pitanje bez odgovora ide zapisivaču s razlogom, i uz grešku nosi oznaku
func TestPrekidZaZapisivac(t *testing.T) {
	for _, c := range []struct {
		ime  string
		m    *lazniModel
		want string
	}{
		{"greška modela", &lazniModel{err: errors.New("pao")}, PrekidModel},
		{"prazan odgovor", &lazniModel{odgovori: []Poruka{pozivModela(), tekstModela("  ")}}, PrekidPrazno},
		{"rok", &lazniModel{err: context.DeadlineExceeded}, PrekidRok},
	} {
		r, k, _, _ := probniRazgovor(t, c.m)
		h := &hvatacTijeka{}
		r.PostaviZapisivac(h)
		odg, err := r.PitajUpit(context.Background(), k, Upit{Pitanje: "Koliko je voda?"})
		if err == nil || len(h.tijekovi) != 1 || h.tijekovi[0].Prekid != c.want || odg.Razgovor != h.tijekovi[0].Razgovor {
			t.Errorf("%s: greška %v, tijekovi %+v, odgovor %+v", c.ime, err, h.tijekovi, odg)
		}
	}
}

// Nova oznaka nosi datum po našem vremenu i nasumični dio; neispravna
// oznaka iz preglednika se ne uzima
func TestOznakaRazgovora(t *testing.T) {
	sad := time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC) // 13. 12. u 0:30 kod nas
	a, b := OznakaRazgovora("", sad), OznakaRazgovora("razgovor-x", sad)
	if !strings.HasPrefix(a, "razgovor-20261213-") || !oznakaRazgovora.MatchString(a) || a == b {
		t.Errorf("oznake %q, %q", a, b)
	}
	if o := "razgovor-20261212-0123456789ab"; OznakaRazgovora(o, sad) != o {
		t.Error("ispravna oznaka iz preglednika nije ostala")
	}
}

// Poziv bez id-a i vrste dobije ih, a postojeći ostaju
func TestOznaciPozive(t *testing.T) {
	pozivi := []PozivAlat{{Function: FunkcijaPoziv{Name: "get_readings"}}, poziv("p", "get_rain", `{}`)}
	oznaciPozive(pozivi, 4)
	if pozivi[0].ID != "poziv-4-1" || pozivi[0].Type != "function" || pozivi[1].ID != "p" {
		t.Errorf("pozivi: %+v", pozivi)
	}
}

// Alat s neispravnom shemom ne ide modelu: greška stiže prije upita
func TestModelAPINeispravnaShema(t *testing.T) {
	m, err := NoviModelAPI(PostavkeModela{Adresa: "http://127.0.0.1:9/v1", Model: "m"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	alati := []OpisAlata{{Type: "function", Function: FunkcijaAlat{Name: "x", Parameters: json.RawMessage(`{`)}}}
	if _, err := m.Odgovori(context.Background(), nil, alati, AlatPoIzboru); err == nil || strings.Contains(err.Error(), "ne javlja") {
		t.Errorf("%v", err)
	}
}
