package svjeza

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
)

// Letva s trajnom greškom u sredini popisa se preskoči: letve iza nje i
// oborinska točka ipak dobiju arhivu, a preskočena letva ostaje s razlogom i
// nije zapamćena, pa je iduće ulaganje uzme od zadnjeg uloženog dana.
func TestLetvaSGreskomNeZaustavljaOstale(t *testing.T) {
	u, koren := cvor(t)
	for _, l := range []string{"alfa", "beta", "gama"} {
		if _, err := u.Baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
			VALUES (?, ?, ?, datetime('now'), datetime('now'))`, "st-"+l, l, "Letva "+l); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(koren, "dunav", l), 0o755); err != nil {
			t.Fatal(err)
		}
		dani(t, u, l, javnivodostaji.Podrijetlo, zg(2026, 11, 22, 0), 200, 210)
	}
	// beta: zatečeni niz u stablu s retkom koji se ne da pročitati
	put, err := arhiva.Upisi(koren, "dunav", "beta", "hv-uzivo", "vodostaj", "satni",
		[]arhiva.Redak{{Vrijeme: zg(2026, 11, 1, 0), Vrijednost: 190}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(put, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("nije-datum;1\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	pokvaren, err := os.ReadFile(put)
	if err != nil {
		t.Fatal(err)
	}
	for h := 0; h < 24; h += 6 {
		if _, err := u.Oborine.Exec(`INSERT INTO satne (kisomjer, sat, oborina, snijeg, temperatura, prognoza, preuzeto)
			VALUES ('k-proba-1', ?, 1, 0, 3, 0, 0)`, zg(2026, 11, 23, h).Unix()/3600); err != nil {
			t.Fatal(err)
		}
	}

	iz, err := u.Ulozi(zg(2026, 11, 24, 1), true, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.Letve, []string{"alfa", "gama"}) || !slices.Equal(iz.Tocke, []string{"k-proba-1"}) {
		t.Errorf("uložene letve %v i točke %v", iz.Letve, iz.Tocke)
	}
	if !preskocenaSamo(iz, "beta") || !strings.Contains(iz.Preskocene[0].Greska.Error(), "ne da pročitati") {
		t.Fatalf("preskočene: %+v", iz.Preskocene)
	}
	if n := len(redci(t, koren, "dunav", "gama", "hv-uzivo", "vodostaj")); n != 8 {
		t.Errorf("letva iza pokvarene: %d očitanja u stablu, želim 8", n)
	}
	if n := len(redci(t, koren, "drava", "k-proba-1", IzvorOpenMeteo, "oborina")); n != 4 {
		t.Errorf("točka: %d sati u stablu, želim 4", n)
	}
	if b, err := os.ReadFile(put); err != nil || string(b) != string(pokvaren) {
		t.Errorf("pokvaren niz je promijenjen: %v", err)
	}
	if z, err := u.zapis("beta"); err != nil || z.ima {
		t.Errorf("preskočena letva je zapamćena kao uložena: %+v %v", z, err)
	}
}

// Oborinska točka s trajnom greškom u sredini popisa se preskoči: točka iza
// nje ipak dobije arhivu, a preskočena nije zapamćena kao uložena.
func TestTockaSGreskomNeZaustavljaOstale(t *testing.T) {
	u, koren := cvor(t)
	tocke := []string{"k-proba-0", "k-proba-1", "k-proba-2"}
	for _, k := range tocke {
		if err := os.MkdirAll(filepath.Join(koren, "drava", k), 0o755); err != nil {
			t.Fatal(err)
		}
		for h := 0; h < 24; h += 6 {
			if _, err := u.Oborine.Exec(`INSERT INTO satne (kisomjer, sat, oborina, snijeg, temperatura, prognoza, preuzeto)
				VALUES (?, ?, 1, 0, 3, 0, 0)`, k, zg(2026, 11, 23, h).Unix()/3600); err != nil {
				t.Fatal(err)
			}
		}
	}
	pokvarena := filepath.Join(koren, "drava", "k-proba-1", "k-proba-1_openmeteo_oborina_satni_2026.csv")
	if err := os.WriteFile(pokvarena, []byte("vrijeme_utc;oborina_mm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	iz, err := u.Ulozi(zg(2026, 11, 24, 1), false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.Tocke, []string{"k-proba-0", "k-proba-2"}) {
		t.Errorf("uložene točke %v", iz.Tocke)
	}
	if !preskocenaSamo(iz, "k-proba-1") || !strings.Contains(iz.Preskocene[0].Greska.Error(), "ne da pročitati") {
		t.Fatalf("preskočene: %+v", iz.Preskocene)
	}
	if n := len(redci(t, koren, "drava", "k-proba-2", IzvorOpenMeteo, "oborina")); n != 4 {
		t.Errorf("točka iza pokvarene: %d sati u stablu, želim 4", n)
	}
	if z, err := u.zapis("k-proba-1"); err != nil || z.ima {
		t.Errorf("preskočena točka je zapamćena kao uložena: %+v %v", z, err)
	}
}

// U jednom retku su prve tri preskočene letve s razlogom i broj ostalih;
// razlog u više redaka ostaje u istom retku.
func TestPreskoceneUkratko(t *testing.T) {
	iz := Ishod{Preskocene: []Preskok{
		{Kljuc: "a", Greska: errors.New("prvi")},
		{Kljuc: "b", Greska: errors.Join(errors.New("drugi"), errors.New("treći"))},
		{Kljuc: "c", Greska: errors.New("četvrti")},
		{Kljuc: "d", Greska: errors.New("peti")},
		{Kljuc: "e", Greska: errors.New("šesti")},
	}}
	if got, want := iz.PreskoceneUkratko(), "a (prvi), b (drugi; treći), c (četvrti), i još 2"; got != want {
		t.Errorf("%q, želim %q", got, want)
	}
	iz.Preskocene = iz.Preskocene[:1]
	if got := iz.PreskoceneUkratko(); got != "a (prvi)" {
		t.Errorf("jedna letva: %q", got)
	}
}

// Letve i točke bez mape broje se odvojeno, uz prve tri šifre i broj ostalih.
func TestBezMapeUkratko(t *testing.T) {
	iz := Ishod{BezMape: []string{"a", "b", "c", "k-1", "k-2"}, BezMapeTocaka: 2}
	if got, want := iz.BezMapeUkratko(), "3 letvi i 2 točaka nema mapu u stablu, a nova se ne pravi jer već imaju podatke u arhivi ili paket s drugog računala, pa se ne ulažu: a, b, c, i još 2"; got != want {
		t.Errorf("%q, želim %q", got, want)
	}
}

// I nove mape broje letve i točke odvojeno; nizovi koje arhiva već drži
// nabrajaju se kao i letve.
func TestNoveMapeIZateceniUkratko(t *testing.T) {
	iz := Ishod{NoveMape: []string{"a", "k-1"}, NoveMapeTocaka: 1, CekajuMapu: []string{"b"},
		Zateceni: []string{"a hv-uzivo/protok"}}
	if got, want := iz.NoveMapeUkratko(), "napravljena je mapa u stablu za 1 letvi i 1 točaka: a, k-1; još 1 čeka iduće ulaganje, jer jedno ulaganje pravi najviše 10 novih mapa"; got != want {
		t.Errorf("%q, želim %q", got, want)
	}
	if got, want := iz.ZateceniUkratko(), "1 nizova nije uloženo, jer u stablu nemaju datoteku, a arhiva ih već drži, pa bi ih gradnja svela na nove dane: a hv-uzivo/protok"; got != want {
		t.Errorf("%q, želim %q", got, want)
	}
}
