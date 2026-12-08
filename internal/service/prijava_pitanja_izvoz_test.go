package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Izvoz daje samo uvrštena pitanja, bez imena i korisničkog imena pitača
func TestIzvozPitanja(t *testing.T) {
	s, u := servisPrijavaGreske(t)
	u.Username = "mmaric"
	ctx := context.Background()
	admin := &models.User{FullName: "Iva Primjer", Username: "iprimjer"}
	s.sat = func() time.Time { return time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC) } // u Zagrebu već siječanj

	uvrsteno := pitanjeZaServis(t, s, u, "Crta je vodostaj u 7 sati.")
	if _, err := s.Objavi(ctx, admin, uvrsteno.ID, true, "Što znači ljubičasta crta?", "prognoza"); err != nil {
		t.Fatal(err)
	}
	sBrojkama := pitanjeZaServis(t, s, u, "Jutros je bilo 312 cm.")
	if _, err := s.Objavi(ctx, admin, sBrojkama.ID, true, "Koliko je bilo jutros?", "ocitanja"); err != nil {
		t.Fatal(err)
	}
	povuceno := pitanjeZaServis(t, s, u, "Povučeni odgovor.")
	if _, err := s.Objavi(ctx, admin, povuceno.ID, true, "Povučeno pitanje?", "ostalo"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Objavi(ctx, admin, povuceno.ID, false, "", ""); err != nil {
		t.Fatal(err)
	}
	pitanjeZaServis(t, s, u, "Neuvršteni odgovor.")

	naziv, sadrzaj, err := s.IzvozPitanja(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if naziv != "pitanja-korisnika-2027-01.jsonl" {
		t.Errorf("naziv datoteke %q", naziv)
	}
	for _, ne := range []string{"Mara", "Marić", "mmaric", "Iva", "iprimjer", u.ID.String(), "Povučeno", "Neuvršteni"} {
		if bytes.Contains(sadrzaj, []byte(ne)) {
			t.Errorf("u izvozu je %q:\n%s", ne, sadrzaj)
		}
	}
	retci := strings.Split(strings.TrimSpace(string(sadrzaj)), "\n")
	if len(retci) != 2 {
		t.Fatalf("%d redaka, želi 2:\n%s", len(retci), sadrzaj)
	}
	brojke := map[string]bool{}
	for _, r := range retci {
		var x map[string]any
		if err := json.Unmarshal([]byte(r), &x); err != nil {
			t.Fatal(err)
		}
		if len(x) != 11 || x["autor_pitanja"] != "korisnik" || x["stranica"] != "/prognoze" || x["skup"] != "" || !strings.HasPrefix(x["id"].(string), "korisnik-") {
			t.Errorf("redak %s", r)
		}
		brojke[x["pitanje"].(string)] = x["brojke"].(bool)
	}
	if brojke["Što znači ljubičasta crta?"] || !brojke["Koliko je bilo jutros?"] {
		t.Errorf("oznaka brojki: %v", brojke)
	}
}

func TestImaBrojke(t *testing.T) {
	for tekst, zeli := range map[string]bool{
		"Jutros je bilo 312 cm.":            true,
		"Protok je 1.234,5 m³/s.":           true,
		"Palo je 12,5mm kiše.":              true,
		"Kota je 84,2 m n. m.":              true,
		"Crta je vodostaj u 7 sati.":        false,
		"Za 3 mjeseca dolazi nova inačica.": false,
		"Pogledaj stranicu Prognoze.":       false,
	} {
		if imaBrojke(tekst) != zeli {
			t.Errorf("%q: želi %v", tekst, zeli)
		}
	}
}

// Kratki id ostaje cijeli, upit i sidro ne idu u stranicu, a kvar baze je greška
func TestIzvozPitanjaRubovi(t *testing.T) {
	r := redakZaUcenje(&models.PrijavaGreske{ID: "abc", Stranica: "/karta#sloj", TemaObjave: "karte"})
	if r.ID != "korisnik-abc" || r.Stranica != "/karta" || r.Brojke {
		t.Errorf("%+v", r)
	}
	s, _, baza := servisPrijavaGreskeSBazom(t)
	if _, err := baza.Exec(`DROP TABLE prijave_gresaka`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.IzvozPitanja(context.Background()); err == nil {
		t.Error("kvar baze nije javljen")
	}
}
